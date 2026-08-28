package domain

import "testing"

func number(value float64) *float64 { return &value }

func TestRuleInputValidation(t *testing.T) {
	base := RuleInput{Kind: "threshold", SiteSelector: "*", DeviceTypeSelector: "reefer", Metric: "temperature", Operator: "gte", Value: number(8), Priority: 100, Channel: "ops", OperatorName: "admin"}
	tests := []struct {
		name   string
		change func(*RuleInput)
		field  string
	}{
		{"valid", func(*RuleInput) {}, ""},
		{"default valid", func(r *RuleInput) { r.Kind = "default"; r.Metric = ""; r.Operator = ""; r.Value = nil }, ""},
		{"default fields", func(r *RuleInput) { r.Kind = "default" }, "kind"},
		{"between valid", func(r *RuleInput) {
			r.Operator = "between"
			r.Value = nil
			r.MinValue = number(2)
			r.MaxValue = number(8)
		}, ""},
		{"between inverted", func(r *RuleInput) {
			r.Operator = "between"
			r.Value = nil
			r.MinValue = number(9)
			r.MaxValue = number(8)
		}, "min_value"},
		{"priority", func(r *RuleInput) { r.Priority = 1001 }, "priority"},
		{"temperature range", func(r *RuleInput) { r.Value = number(81) }, "value"},
		{"channel", func(r *RuleInput) { r.Channel = "" }, "channel"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := base
			tt.change(&input)
			err := input.Validate()
			if tt.field == "" && err != nil {
				t.Fatalf("unexpected: %v", err)
			}
			if tt.field != "" && (err == nil || err.Field != tt.field) {
				t.Fatalf("want %s got %#v", tt.field, err)
			}
		})
	}
}

func TestRuleSelectorsAndOperators(t *testing.T) {
	e := Event{SiteID: "site-a", DeviceType: "reefer", Metric: "temperature", Value: 8}
	for _, tt := range []struct {
		op              string
		value, min, max *float64
		want            bool
	}{
		{"gt", number(8), nil, nil, false}, {"gte", number(8), nil, nil, true}, {"lt", number(8), nil, nil, false},
		{"lte", number(8), nil, nil, true}, {"eq", number(8), nil, nil, true}, {"between", nil, number(2), number(8), true},
	} {
		t.Run(tt.op, func(t *testing.T) {
			r := Rule{Kind: "threshold", Enabled: true, SiteSelector: "*", DeviceTypeSelector: "reefer", Metric: "temperature", Operator: tt.op, Value: tt.value, MinValue: tt.min, MaxValue: tt.max}
			if got := r.Matches(e); got != tt.want {
				t.Fatalf("got %v want %v", got, tt.want)
			}
		})
	}
	wrong := Rule{Kind: "threshold", Enabled: true, SiteSelector: "site-b", DeviceTypeSelector: "*", Metric: "temperature", Operator: "eq", Value: number(8)}
	if wrong.Matches(e) {
		t.Fatal("exact site selector should not match")
	}
}
