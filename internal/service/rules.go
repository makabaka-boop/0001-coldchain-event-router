package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"coldchain-event-router/internal/domain"
	"coldchain-event-router/internal/store"
)

type Service struct {
	store *store.DB
	now   func() time.Time
}

func New(database *store.DB) *Service {
	return &Service{store: database, now: func() time.Time { return time.Now().UTC() }}
}

func (s *Service) CreateRule(ctx context.Context, input domain.RuleInput) (domain.Rule, *domain.AppError) {
	input.Enabled = boolPointer(true)
	if appErr := input.Validate(); appErr != nil {
		return domain.Rule{}, appErr
	}
	ruleID, err := generateID("rule")
	if err != nil {
		return domain.Rule{}, internalError(err)
	}
	rule, err := s.store.CreateRule(ctx, ruleID, input, s.now())
	if err != nil {
		return domain.Rule{}, persistenceError(err)
	}
	return rule, nil
}

func (s *Service) UpdateRule(ctx context.Context, ruleID string, input domain.RuleUpdate) (domain.Rule, *domain.AppError) {
	if appErr := validateRuleID(ruleID); appErr != nil {
		return domain.Rule{}, appErr
	}
	if input.ExpectedVersion <= 0 {
		return domain.Rule{}, domain.Validation("expected_version", "must be a positive integer")
	}
	if input.Enabled == nil {
		input.Enabled = boolPointer(true)
	}
	if appErr := input.RuleInput.Validate(); appErr != nil {
		return domain.Rule{}, appErr
	}
	rule, current, err := s.store.UpdateRule(ctx, ruleID, input.ExpectedVersion, input.RuleInput, s.now())
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Rule{}, domain.NewError(404, "RULE_NOT_FOUND", "rule was not found")
	}
	if errors.Is(err, store.ErrVersionConflict) {
		appErr := domain.NewError(409, "RULE_VERSION_CONFLICT", "rule has been modified")
		appErr.Details = map[string]any{"expected_version": input.ExpectedVersion, "current_version": current}
		return domain.Rule{}, appErr
	}
	if err != nil {
		return domain.Rule{}, persistenceError(err)
	}
	return rule, nil
}

func (s *Service) DeactivateRule(ctx context.Context, ruleID string, input domain.DeactivateInput) (domain.Rule, *domain.AppError) {
	if appErr := validateRuleID(ruleID); appErr != nil {
		return domain.Rule{}, appErr
	}
	if input.ExpectedVersion <= 0 {
		return domain.Rule{}, domain.Validation("expected_version", "must be a positive integer")
	}
	if input.OperatorName == "" || len(input.OperatorName) > 128 {
		return domain.Rule{}, domain.Validation("operator_name", "must be 1-128 characters")
	}
	if len(input.ChangeNote) > 512 {
		return domain.Rule{}, domain.Validation("change_note", "must be at most 512 characters")
	}
	rule, current, err := s.store.DeactivateRule(ctx, ruleID, input.ExpectedVersion, input.OperatorName, input.ChangeNote, s.now())
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return domain.Rule{}, domain.NewError(404, "RULE_NOT_FOUND", "rule was not found")
	case errors.Is(err, store.ErrVersionConflict):
		appErr := domain.NewError(409, "RULE_VERSION_CONFLICT", "rule has been modified")
		appErr.Details = map[string]any{"expected_version": input.ExpectedVersion, "current_version": current}
		return domain.Rule{}, appErr
	case errors.Is(err, store.ErrAlreadyInactive):
		return domain.Rule{}, domain.NewError(409, "RULE_ALREADY_INACTIVE", "rule is already inactive")
	case err != nil:
		return domain.Rule{}, persistenceError(err)
	default:
		return rule, nil
	}
}

func (s *Service) GetRule(ctx context.Context, ruleID string) (domain.Rule, *domain.AppError) {
	if appErr := validateRuleID(ruleID); appErr != nil {
		return domain.Rule{}, appErr
	}
	rule, err := s.store.GetRule(ctx, ruleID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Rule{}, domain.NewError(404, "RULE_NOT_FOUND", "rule was not found")
	}
	if err != nil {
		return domain.Rule{}, persistenceError(err)
	}
	return rule, nil
}

func (s *Service) RuleVersions(ctx context.Context, ruleID string) ([]domain.Rule, *domain.AppError) {
	if appErr := validateRuleID(ruleID); appErr != nil {
		return nil, appErr
	}
	rules, err := s.store.ListRuleVersions(ctx, ruleID)
	if err != nil {
		return nil, persistenceError(err)
	}
	if len(rules) == 0 {
		return nil, domain.NewError(404, "RULE_NOT_FOUND", "rule was not found")
	}
	return rules, nil
}

func generateID(prefix string) (string, error) {
	buffer := make([]byte, 12)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	return prefix + "_" + hex.EncodeToString(buffer), nil
}

func boolPointer(value bool) *bool { return &value }

func validateRuleID(ruleID string) *domain.AppError {
	if len(ruleID) < 1 || len(ruleID) > 64 {
		return domain.Validation("rule_id", "must be 1-64 characters")
	}
	for _, character := range ruleID {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '_' && character != '-' {
			return domain.Validation("rule_id", "contains unsupported characters")
		}
	}
	return nil
}

func persistenceError(err error) *domain.AppError {
	if store.IsBusy(err) {
		appErr := domain.NewError(503, "DATABASE_BUSY", "database is temporarily busy; retry later")
		appErr.Cause = err
		return appErr
	}
	appErr := domain.NewError(500, "INTERNAL_ERROR", "an internal error occurred")
	appErr.Cause = err
	return appErr
}

func internalError(err error) *domain.AppError {
	appErr := domain.NewError(500, "INTERNAL_ERROR", "an internal error occurred")
	appErr.Cause = err
	return appErr
}
