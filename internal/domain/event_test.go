package domain

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEventValidation(t *testing.T) {
	now := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	base := Event{EventID: "evt-1", OccurredAt: now.Format(time.RFC3339Nano), SiteID: "site", DeviceID: "dev", DeviceType: "reefer", EventType: "telemetry", Metric: "temperature", Value: 0, Unit: "C"}
	tests := []struct {
		name   string
		change func(*Event)
		field  string
	}{
		{"valid temperature lower", func(e *Event) { e.Value = -80 }, ""},
		{"valid temperature upper", func(e *Event) { e.Value = 80 }, ""},
		{"temperature too low", func(e *Event) { e.Value = -80.1 }, "value"},
		{"humidity lower", func(e *Event) { e.Metric = "humidity"; e.Unit = "%RH"; e.Value = 0 }, ""},
		{"humidity upper", func(e *Event) { e.Metric = "humidity"; e.Unit = "%RH"; e.Value = 100 }, ""},
		{"humidity too high", func(e *Event) { e.Metric = "humidity"; e.Unit = "%RH"; e.Value = 101 }, "value"},
		{"offline valid", func(e *Event) { e.EventType = "offline"; e.Metric = "connectivity"; e.Value = 0; e.Unit = "" }, ""},
		{"offline unit", func(e *Event) { e.EventType = "offline"; e.Metric = "connectivity"; e.Value = 0 }, "unit"},
		{"bad id", func(e *Event) { e.EventID = "bad id" }, "event_id"},
		{"too old", func(e *Event) { e.OccurredAt = now.Add(-91 * 24 * time.Hour).Format(time.RFC3339Nano) }, "occurred_at"},
		{"too new", func(e *Event) { e.OccurredAt = now.Add(6 * time.Minute).Format(time.RFC3339Nano) }, "occurred_at"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := base
			tt.change(&e)
			err := e.Validate(now)
			if tt.field == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.field != "" && (err == nil || err.Field != tt.field) {
				t.Fatalf("want field %s, got %#v", tt.field, err)
			}
		})
	}
}

func TestCanonicalEventStable(t *testing.T) {
	e := Event{EventID: "evt", OccurredAt: "2026-08-27T12:00:00Z", SiteID: "s", DeviceID: "d", DeviceType: "x", EventType: "offline", Metric: "connectivity", Value: 0}
	one, hashOne, err := e.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	two, hashTwo, err := e.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	if string(one) != string(two) || hashOne != hashTwo || len(hashOne) != 64 {
		t.Fatalf("canonical payload is not stable")
	}
}

func TestStoredEventJSONKeepsPublicFieldsFlat(t *testing.T) {
	stored := StoredEvent{
		Event:       Event{EventID: "evt-json", SiteID: "site-a"},
		ReceivedAt:  "2026-08-28T00:00:00Z",
		RequestHash: "hash",
		Status:      "ROUTED",
	}
	payload, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["event_id"] != "evt-json" || decoded["site_id"] != "site-a" || decoded["status"] != "ROUTED" {
		t.Fatalf("unexpected stored event JSON: %s", payload)
	}
	if _, nested := decoded["event"]; nested {
		t.Fatalf("stored event JSON unexpectedly nested event payload: %s", payload)
	}
}
