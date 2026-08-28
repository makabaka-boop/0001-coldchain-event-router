package domain

import (
	"fmt"
	"time"
)

type AppError struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Field   string         `json:"field,omitempty"`
	Details map[string]any `json:"details,omitempty"`
	Status  int            `json:"status"`
	Cause   error          `json:"-"`
}

func (e *AppError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Cause)
	}
	return e.Message
}

func Validation(field, reason string) *AppError {
	return &AppError{Code: "VALIDATION_FAILED", Message: reason, Field: field, Status: 422}
}

func NewError(status int, code, message string) *AppError {
	return &AppError{Code: code, Message: message, Status: status}
}

type CandidateSnapshot struct {
	RuleID           string `json:"rule_id"`
	Version          int    `json:"version"`
	Kind             string `json:"kind"`
	Priority         int    `json:"priority"`
	LogicalCreatedAt string `json:"logical_created_at"`
	Channel          string `json:"channel"`
}

type DecisionSnapshot struct {
	ThresholdCandidates []CandidateSnapshot `json:"threshold_candidates"`
	DefaultCandidates   []CandidateSnapshot `json:"default_candidates"`
	UsedDefault         bool                `json:"used_default"`
	Reason              string              `json:"reason"`
}

type RouteResult struct {
	EventID          string           `json:"event_id"`
	Outcome          string           `json:"outcome"`
	RuleID           *string          `json:"rule_id,omitempty"`
	RuleVersion      *int             `json:"rule_version,omitempty"`
	Channel          *string          `json:"channel,omitempty"`
	ReasonCode       string           `json:"reason_code"`
	DecisionSnapshot DecisionSnapshot `json:"decision_snapshot"`
	RoutedAt         string           `json:"routed_at"`
	Duplicate        bool             `json:"duplicate"`
	PayloadMismatch  bool             `json:"payload_mismatch"`
	Reason           string           `json:"reason"`
}

type ResultDetail struct {
	Event  StoredEvent `json:"event"`
	Result RouteResult `json:"result"`
}

func (r RouteResult) ValidateStored() error {
	if r.EventID == "" {
		return fmt.Errorf("route result has empty event_id")
	}
	if _, err := time.Parse(time.RFC3339Nano, r.RoutedAt); err != nil {
		return fmt.Errorf("route result %s has invalid routed_at", r.EventID)
	}
	switch r.Outcome {
	case "ROUTED":
		if r.RuleID == nil || *r.RuleID == "" || r.RuleVersion == nil || *r.RuleVersion <= 0 || r.Channel == nil || *r.Channel == "" {
			return fmt.Errorf("routed result %s is missing rule identity or channel", r.EventID)
		}
		if r.ReasonCode != "THRESHOLD_MATCH" && r.ReasonCode != "DEFAULT_FALLBACK" {
			return fmt.Errorf("routed result %s has invalid reason code", r.EventID)
		}
	case "NO_ROUTE":
		if r.RuleID != nil || r.RuleVersion != nil || r.Channel != nil {
			return fmt.Errorf("no-route result %s unexpectedly references a rule", r.EventID)
		}
		if r.ReasonCode != "NO_MATCHING_RULE" {
			return fmt.Errorf("no-route result %s has invalid reason code", r.EventID)
		}
	default:
		return fmt.Errorf("route result %s has invalid outcome %q", r.EventID, r.Outcome)
	}
	if r.DecisionSnapshot.Reason == "" {
		return fmt.Errorf("route result %s has empty decision reason", r.EventID)
	}
	return nil
}

func (d ResultDetail) ValidateStored() error {
	if err := d.Event.ValidateStored(); err != nil {
		return err
	}
	if err := d.Result.ValidateStored(); err != nil {
		return err
	}
	if d.Event.EventID != d.Result.EventID || d.Event.Status != d.Result.Outcome {
		return fmt.Errorf("event/result identity or status mismatch for %s", d.Event.EventID)
	}
	return nil
}

type DuplicateAttempt struct {
	AttemptID       int64  `json:"attempt_id"`
	EventID         string `json:"event_id"`
	AttemptedAt     string `json:"attempted_at"`
	RequestHash     string `json:"request_hash"`
	PayloadMismatch bool   `json:"payload_mismatch"`
	RequestID       string `json:"request_id"`
}

func (a DuplicateAttempt) ValidateStored() error {
	if a.AttemptID <= 0 || a.EventID == "" {
		return fmt.Errorf("duplicate attempt identity is invalid")
	}
	if _, err := time.Parse(time.RFC3339Nano, a.AttemptedAt); err != nil {
		return fmt.Errorf("duplicate attempt %d has invalid attempted_at", a.AttemptID)
	}
	if len(a.RequestHash) != 64 || a.RequestID == "" {
		return fmt.Errorf("duplicate attempt %d has invalid request metadata", a.AttemptID)
	}
	return nil
}

type RuleChange struct {
	ChangeID    int64          `json:"change_id"`
	RuleID      string         `json:"rule_id"`
	FromVersion *int           `json:"from_version,omitempty"`
	ToVersion   int            `json:"to_version"`
	Action      string         `json:"action"`
	Operator    string         `json:"operator_name"`
	ChangedAt   string         `json:"changed_at"`
	Summary     map[string]any `json:"summary"`
}

func (c RuleChange) ValidateStored() error {
	if c.ChangeID <= 0 || c.RuleID == "" || c.ToVersion <= 0 || c.Operator == "" {
		return fmt.Errorf("rule change identity is invalid")
	}
	if c.FromVersion != nil && (*c.FromVersion <= 0 || *c.FromVersion >= c.ToVersion) {
		return fmt.Errorf("rule change %d has invalid version transition", c.ChangeID)
	}
	if c.Action != "CREATE" && c.Action != "UPDATE" && c.Action != "DEACTIVATE" && c.Action != "REACTIVATE" {
		return fmt.Errorf("rule change %d has invalid action", c.ChangeID)
	}
	if c.Action == "CREATE" && c.FromVersion != nil {
		return fmt.Errorf("create change %d cannot have from_version", c.ChangeID)
	}
	if c.Action != "CREATE" && c.FromVersion == nil {
		return fmt.Errorf("change %d must have from_version", c.ChangeID)
	}
	if _, err := time.Parse(time.RFC3339Nano, c.ChangedAt); err != nil {
		return fmt.Errorf("rule change %d has invalid changed_at", c.ChangeID)
	}
	if c.Summary == nil {
		return fmt.Errorf("rule change %d has empty summary", c.ChangeID)
	}
	return nil
}
