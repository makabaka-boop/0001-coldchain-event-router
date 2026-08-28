package service

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"coldchain-event-router/internal/domain"
	"coldchain-event-router/internal/store"
)

func (s *Service) ListRules(ctx context.Context, filter store.RuleListFilter) ([]domain.Rule, string, *domain.AppError) {
	if filter.Kind != "" && filter.Kind != "threshold" && filter.Kind != "default" {
		return nil, "", domain.Validation("kind", "must be threshold or default")
	}
	if filter.Metric != "" && filter.Metric != "temperature" && filter.Metric != "humidity" && filter.Metric != "connectivity" {
		return nil, "", domain.Validation("metric", "must be temperature, humidity or connectivity")
	}
	if len(filter.Site) > 64 {
		return nil, "", domain.Validation("site", "must be at most 64 characters")
	}
	if len(filter.Cursor) > 64 {
		return nil, "", domain.Validation("cursor", "must be at most 64 characters")
	}
	rules, next, err := s.store.ListRules(ctx, filter)
	if err != nil {
		return nil, "", persistenceError(err)
	}
	return rules, next, nil
}

func (s *Service) GetResult(ctx context.Context, eventID string) (domain.ResultDetail, *domain.AppError) {
	if appErr := domain.ValidateEventID(eventID); appErr != nil {
		return domain.ResultDetail{}, appErr
	}
	detail, err := s.store.GetResult(ctx, eventID)
	if errors.Is(err, sql.ErrNoRows) {
		return detail, domain.NewError(404, "RESULT_NOT_FOUND", "event result was not found")
	}
	if err != nil {
		return detail, persistenceError(err)
	}
	return detail, nil
}

func (s *Service) ListResults(ctx context.Context, filter store.ResultListFilter) ([]domain.ResultDetail, string, *domain.AppError) {
	if filter.Outcome != "" && filter.Outcome != "ROUTED" && filter.Outcome != "NO_ROUTE" {
		return nil, "", domain.Validation("outcome", "must be ROUTED or NO_ROUTE")
	}
	if len(filter.SiteID) > 64 {
		return nil, "", domain.Validation("site_id", "must be at most 64 characters")
	}
	if len(filter.DeviceID) > 64 {
		return nil, "", domain.Validation("device_id", "must be at most 64 characters")
	}
	if filter.From != nil && filter.To != nil && filter.From.After(*filter.To) {
		return nil, "", domain.Validation("from", "must not be later than to")
	}
	if filter.Cursor != "" && (!strings.Contains(filter.Cursor, "|") || len(filter.Cursor) > 160) {
		return nil, "", domain.Validation("cursor", "is not a valid result cursor")
	}
	items, next, err := s.store.ListResults(ctx, filter)
	if err != nil {
		return nil, "", persistenceError(err)
	}
	return items, next, nil
}

func (s *Service) RuleHistory(ctx context.Context, filter store.HistoryFilter) ([]domain.RuleChange, string, *domain.AppError) {
	if filter.Action != "" && filter.Action != "CREATE" && filter.Action != "UPDATE" && filter.Action != "DEACTIVATE" && filter.Action != "REACTIVATE" {
		return nil, "", domain.Validation("action", "invalid rule change action")
	}
	if len(filter.RuleID) > 64 {
		return nil, "", domain.Validation("rule_id", "must be at most 64 characters")
	}
	if len(filter.OperatorName) > 128 {
		return nil, "", domain.Validation("operator_name", "must be at most 128 characters")
	}
	if filter.From != nil && filter.To != nil && filter.From.After(*filter.To) {
		return nil, "", domain.Validation("from", "must not be later than to")
	}
	items, next, err := s.store.ListRuleHistory(ctx, filter)
	if err != nil {
		return nil, "", persistenceError(err)
	}
	nextCursor := ""
	if next > 0 {
		nextCursor = strconv.FormatInt(next, 10)
	}
	return items, nextCursor, nil
}

func (s *Service) DuplicateHistory(ctx context.Context, eventID string) ([]domain.DuplicateAttempt, *domain.AppError) {
	if appErr := domain.ValidateEventID(eventID); appErr != nil {
		return nil, appErr
	}
	if _, appErr := s.GetResult(ctx, eventID); appErr != nil {
		return nil, appErr
	}
	items, err := s.store.ListDuplicates(ctx, eventID)
	if err != nil {
		return nil, persistenceError(err)
	}
	return items, nil
}

func (s *Service) Health(ctx context.Context) (int, *domain.AppError) {
	version, err := s.store.Health(ctx)
	if err != nil {
		appErr := persistenceError(err)
		appErr.Status = 503
		appErr.Code = "DATABASE_UNAVAILABLE"
		appErr.Message = "database health check failed"
		return 0, appErr
	}
	return version, nil
}
