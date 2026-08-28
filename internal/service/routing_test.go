package service

import (
	"testing"
	"time"

	"coldchain-event-router/internal/domain"
)

func ptr(value float64) *float64 { return &value }

func routeRule(id string, priority int, created string) domain.Rule {
	return domain.Rule{RuleID: id, Version: 1, Kind: "threshold", SiteSelector: "*", DeviceTypeSelector: "*", Metric: "temperature", Operator: "gte", Value: ptr(8), Priority: priority, Channel: id, Enabled: true, LogicalCreatedAt: created}
}

func TestRouteOrdering(t *testing.T) {
	event := domain.Event{EventID: "e", SiteID: "s", DeviceType: "d", Metric: "temperature", Value: 8}
	early := time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	late := time.Date(2026, 8, 27, 11, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	tests := []struct {
		name  string
		rules []domain.Rule
		want  string
	}{
		{"priority descending", []domain.Rule{routeRule("low", 10, early), routeRule("high", 20, late)}, "high"},
		{"created ascending", []domain.Rule{routeRule("late", 20, late), routeRule("early", 20, early)}, "early"},
		{"id ascending", []domain.Rule{routeRule("rule-b", 20, early), routeRule("rule-a", 20, early)}, "rule-a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Route(event, tt.rules)
			if result.RuleID == nil || *result.RuleID != tt.want {
				t.Fatalf("got %#v want %s", result.RuleID, tt.want)
			}
		})
	}
}

func TestRouteBetweenIncludesBothBoundaries(t *testing.T) {
	rule := routeRule("band", 10, "2026-08-27T10:00:00Z")
	rule.Operator = "between"
	rule.Value = nil
	rule.MinValue = ptr(2)
	rule.MaxValue = ptr(8)
	for _, tt := range []struct {
		name  string
		value float64
		want  string
	}{{"min_boundary", 2, "ROUTED"}, {"max_boundary", 8, "ROUTED"}, {"below", 1.9, "NO_ROUTE"}, {"above", 8.1, "NO_ROUTE"}} {
		t.Run(tt.name, func(t *testing.T) {
			event := domain.Event{EventID: tt.name, SiteID: "s", DeviceType: "d", Metric: "temperature", Value: tt.value}
			if got := Route(event, []domain.Rule{rule}).Outcome; got != tt.want {
				t.Fatalf("got %s want %s", got, tt.want)
			}
		})
	}
}

func TestDefaultOnlyAfterNoThreshold(t *testing.T) {
	event := domain.Event{EventID: "e", SiteID: "s", DeviceType: "reefer", Metric: "temperature", Value: 9}
	threshold := routeRule("threshold", 1, "2026-08-27T10:00:00Z")
	defaultRule := domain.Rule{RuleID: "default", Version: 1, Kind: "default", SiteSelector: "*", DeviceTypeSelector: "*", Priority: 1000, Channel: "fallback", Enabled: true, LogicalCreatedAt: "2026-08-27T09:00:00Z"}
	result := Route(event, []domain.Rule{defaultRule, threshold})
	if result.RuleID == nil || *result.RuleID != "threshold" || result.DecisionSnapshot.UsedDefault {
		t.Fatalf("threshold must win: %#v", result)
	}
	event.Value = 1
	result = Route(event, []domain.Rule{defaultRule, threshold})
	if result.RuleID == nil || *result.RuleID != "default" || !result.DecisionSnapshot.UsedDefault {
		t.Fatalf("default expected: %#v", result)
	}
	if got := Route(event, nil).Outcome; got != "NO_ROUTE" {
		t.Fatalf("got %s", got)
	}
}
