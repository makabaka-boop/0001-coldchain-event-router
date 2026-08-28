package service

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"coldchain-event-router/internal/domain"
)

type EventSubmission struct {
	Result   domain.RouteResult
	AppError *domain.AppError
}

func (s *Service) SubmitEventAsync(ctx context.Context, event domain.Event, requestID string) chan EventSubmission {
	resultCh := make(chan EventSubmission)
	go func() {
		result, appErr := s.SubmitEvent(ctx, event, requestID)
		submission := EventSubmission{Result: result, AppError: appErr}
		select {
		case resultCh <- submission:
		case <-ctx.Done():
			// The request was cancelled (client disconnect or timeout). The
			// caller owns the channel and may have closed it, so sending would
			// panic; drop the result and let the channel be garbage collected
			// instead of blocking the goroutine forever.
		}
	}()
	return resultCh
}

func (s *Service) SubmitEvent(ctx context.Context, event domain.Event, requestID string) (result domain.RouteResult, appErr *domain.AppError) {
	now := s.now()
	if validation := event.Validate(now); validation != nil {
		validation.Code = "EVENT_INVALID"
		return result, validation
	}
	event, err := event.Normalize()
	if err != nil {
		return result, internalError(err)
	}
	canonical, requestHash, err := event.Canonical()
	if err != nil {
		return result, internalError(err)
	}
	tx, err := s.store.Begin(ctx)
	if err != nil {
		return result, persistenceError(err)
	}
	committed := false
	defer func() {
		if !committed {
			tx.Rollback()
		}
	}()
	existing, found, err := s.store.FindResultTx(ctx, tx, event.EventID)
	if err != nil {
		return result, persistenceError(err)
	}
	if found {
		mismatch := existing.Event.RequestHash != requestHash
		if err := s.store.InsertDuplicateTx(ctx, tx, event.EventID, requestHash, mismatch, requestID, now); err != nil {
			return result, persistenceError(err)
		}
		if err := tx.Commit(); err != nil {
			return result, persistenceError(err)
		}
		committed = true
		result = existing.Result
		result.Duplicate = true
		result.PayloadMismatch = mismatch
		return result, nil
	}
	rules, err := s.store.ListCurrentRulesTx(ctx, tx, true)
	if err != nil {
		return result, persistenceError(err)
	}
	result = Route(event, rules)
	result.RoutedAt = now.Format(time.RFC3339Nano)
	if err := result.ValidateStored(); err != nil {
		return result, internalError(err)
	}
	stored := domain.StoredEvent{
		Event: event, ReceivedAt: now.Format(time.RFC3339Nano), RequestHash: requestHash,
		CanonicalJSON: string(canonical), Status: result.Outcome,
	}
	if err := s.store.InsertEventResultTx(ctx, tx, stored, result); err != nil {
		if isConstraint(err) {
			tx.Rollback()
			return s.retryDuplicate(ctx, event, requestHash, requestID, now)
		}
		return result, persistenceError(err)
	}
	if err := tx.Commit(); err != nil {
		return result, persistenceError(err)
	}
	committed = true
	return result, nil
}

func (s *Service) retryDuplicate(ctx context.Context, event domain.Event, requestHash, requestID string, now time.Time) (domain.RouteResult, *domain.AppError) {
	tx, err := s.store.Begin(ctx)
	if err != nil {
		return domain.RouteResult{}, persistenceError(err)
	}
	defer tx.Rollback()
	existing, found, err := s.store.FindResultTx(ctx, tx, event.EventID)
	if err != nil {
		return domain.RouteResult{}, persistenceError(err)
	}
	if !found {
		return domain.RouteResult{}, persistenceError(errors.New("event insert conflicted but original result was not found"))
	}
	mismatch := existing.Event.RequestHash != requestHash
	if err := s.store.InsertDuplicateTx(ctx, tx, event.EventID, requestHash, mismatch, requestID, now); err != nil {
		return domain.RouteResult{}, persistenceError(err)
	}
	if err := tx.Commit(); err != nil {
		return domain.RouteResult{}, persistenceError(err)
	}
	result := existing.Result
	result.Duplicate, result.PayloadMismatch = true, mismatch
	return result, nil
}

func isConstraint(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, sql.ErrNoRows) || containsAny(err.Error(), "constraint failed", "UNIQUE constraint", "SQLITE_CONSTRAINT")
}

func containsAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if len(value) >= len(needle) && stringsContainsFold(value, needle) {
			return true
		}
	}
	return false
}

func stringsContainsFold(value, needle string) bool {
	for i := 0; i+len(needle) <= len(value); i++ {
		if equalFoldASCII(value[i:i+len(needle)], needle) {
			return true
		}
	}
	return false
}

func equalFoldASCII(left, right string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		a, b := left[i], right[i]
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if a != b {
			return false
		}
	}
	return true
}
