package domain

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type Rule struct {
	RuleID             string   `json:"rule_id"`
	Version            int      `json:"version"`
	Kind               string   `json:"kind"`
	SiteSelector       string   `json:"site_selector"`
	DeviceTypeSelector string   `json:"device_type_selector"`
	Metric             string   `json:"metric,omitempty"`
	Operator           string   `json:"operator,omitempty"`
	Value              *float64 `json:"value,omitempty"`
	MinValue           *float64 `json:"min_value,omitempty"`
	MaxValue           *float64 `json:"max_value,omitempty"`
	Priority           int      `json:"priority"`
	Channel            string   `json:"channel"`
	Enabled            bool     `json:"enabled"`
	ChangeNote         string   `json:"change_note,omitempty"`
	CreatedAt          string   `json:"created_at"`
	CreatedBy          string   `json:"created_by"`
	LogicalCreatedAt   string   `json:"logical_created_at"`
}

type RuleInput struct {
	Kind               string   `json:"kind"`
	SiteSelector       string   `json:"site_selector"`
	DeviceTypeSelector string   `json:"device_type_selector"`
	Metric             string   `json:"metric,omitempty"`
	Operator           string   `json:"operator,omitempty"`
	Value              *float64 `json:"value,omitempty"`
	MinValue           *float64 `json:"min_value,omitempty"`
	MaxValue           *float64 `json:"max_value,omitempty"`
	Priority           int      `json:"priority"`
	Channel            string   `json:"channel"`
	OperatorName       string   `json:"operator_name"`
	ChangeNote         string   `json:"change_note,omitempty"`
	Enabled            *bool    `json:"enabled,omitempty"`
}

type RuleUpdate struct {
	ExpectedVersion int `json:"expected_version"`
	RuleInput
}

type DeactivateInput struct {
	ExpectedVersion int    `json:"expected_version"`
	OperatorName    string `json:"operator_name"`
	ChangeNote      string `json:"change_note,omitempty"`
}

func (in RuleInput) Validate() *AppError {
	if in.Kind != "threshold" && in.Kind != "default" {
		return Validation("kind", "must be threshold or default")
	}
	if !validSelector(in.SiteSelector) {
		return Validation("site_selector", "must be * or a non-empty value up to 64 characters")
	}
	if !validSelector(in.DeviceTypeSelector) {
		return Validation("device_type_selector", "must be * or a non-empty value up to 64 characters")
	}
	if in.Priority < 0 || in.Priority > 1000 {
		return Validation("priority", "must be between 0 and 1000")
	}
	if strings.TrimSpace(in.Channel) == "" || len(in.Channel) > 128 {
		return Validation("channel", "must be 1-128 characters")
	}
	if strings.TrimSpace(in.OperatorName) == "" || len(in.OperatorName) > 128 {
		return Validation("operator_name", "must be 1-128 characters")
	}
	if len(in.ChangeNote) > 512 {
		return Validation("change_note", "must be at most 512 characters")
	}
	if in.Kind == "default" {
		if in.Metric != "" || in.Operator != "" || in.Value != nil || in.MinValue != nil || in.MaxValue != nil {
			return Validation("kind", "default rules cannot contain metric, operator or thresholds")
		}
		return nil
	}
	if in.Metric != "temperature" && in.Metric != "humidity" && in.Metric != "connectivity" {
		return Validation("metric", "must be temperature, humidity or connectivity")
	}
	if !oneOf(in.Operator, "gt", "gte", "lt", "lte", "eq", "between") {
		return Validation("operator", "must be gt, gte, lt, lte, eq or between")
	}
	if in.Operator == "between" {
		if in.Value != nil || in.MinValue == nil || in.MaxValue == nil {
			return Validation("min_value", "between requires min_value and max_value only")
		}
		if *in.MinValue > *in.MaxValue {
			return Validation("min_value", "must be less than or equal to max_value")
		}
	} else if in.Value == nil || in.MinValue != nil || in.MaxValue != nil {
		return Validation("value", "operator requires value and forbids min_value/max_value")
	}
	for field, value := range map[string]*float64{"value": in.Value, "min_value": in.MinValue, "max_value": in.MaxValue} {
		if value != nil {
			if math.IsNaN(*value) || math.IsInf(*value, 0) {
				return Validation(field, "must be finite")
			}
			if err := validateMetricValue(in.Metric, *value); err != nil {
				return Validation(field, err.Error())
			}
		}
	}
	return nil
}

func (r Rule) Matches(e Event) bool {
	if !r.Enabled || r.Kind != "threshold" || !selectorMatches(r.SiteSelector, e.SiteID) || !selectorMatches(r.DeviceTypeSelector, e.DeviceType) || r.Metric != e.Metric {
		return false
	}
	switch r.Operator {
	case "gt":
		return r.Value != nil && e.Value > *r.Value
	case "gte":
		return r.Value != nil && e.Value >= *r.Value
	case "lt":
		return r.Value != nil && e.Value < *r.Value
	case "lte":
		return r.Value != nil && e.Value <= *r.Value
	case "eq":
		return r.Value != nil && e.Value == *r.Value
	case "between":
		return r.MinValue != nil && r.MaxValue != nil && e.Value >= *r.MinValue && e.Value <= *r.MaxValue
	default:
		return false
	}
}

func (r Rule) DefaultMatches(e Event) bool {
	return r.Enabled && r.Kind == "default" && selectorMatches(r.SiteSelector, e.SiteID) && selectorMatches(r.DeviceTypeSelector, e.DeviceType)
}

func (r Rule) ValidateStored() error {
	if r.RuleID == "" || r.Version <= 0 {
		return fmt.Errorf("rule identity is invalid")
	}
	if _, err := time.Parse(time.RFC3339Nano, r.CreatedAt); err != nil {
		return fmt.Errorf("rule %s version %d has invalid created_at", r.RuleID, r.Version)
	}
	if _, err := time.Parse(time.RFC3339Nano, r.LogicalCreatedAt); err != nil {
		return fmt.Errorf("rule %s version %d has invalid logical created_at", r.RuleID, r.Version)
	}
	enabled := r.Enabled
	input := RuleInput{
		Kind: r.Kind, SiteSelector: r.SiteSelector, DeviceTypeSelector: r.DeviceTypeSelector,
		Metric: r.Metric, Operator: r.Operator, Value: r.Value, MinValue: r.MinValue, MaxValue: r.MaxValue,
		Priority: r.Priority, Channel: r.Channel, OperatorName: r.CreatedBy, ChangeNote: r.ChangeNote, Enabled: &enabled,
	}
	if appErr := input.Validate(); appErr != nil {
		return fmt.Errorf("rule %s version %d is invalid: %s", r.RuleID, r.Version, appErr.Message)
	}
	return nil
}

func (r Rule) CreatedTime() time.Time {
	parsed, _ := time.Parse(time.RFC3339Nano, r.LogicalCreatedAt)
	return parsed
}

func validateMetricValue(metric string, value float64) error {
	switch metric {
	case "temperature":
		if value < -80 || value > 80 {
			return fmt.Errorf("temperature threshold must be between -80 and 80")
		}
	case "humidity":
		if value < 0 || value > 100 {
			return fmt.Errorf("humidity threshold must be between 0 and 100")
		}
	case "connectivity":
		if value != 0 {
			return fmt.Errorf("connectivity threshold must be 0")
		}
	}
	return nil
}

func validSelector(value string) bool {
	return value == "*" || (strings.TrimSpace(value) != "" && len(value) <= 64)
}

func selectorMatches(selector, value string) bool {
	return selector == "*" || selector == value
}

func oneOf(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}
