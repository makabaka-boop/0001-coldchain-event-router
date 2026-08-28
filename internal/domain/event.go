package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
)

var eventIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]+$`)

type Event struct {
	EventID    string  `json:"event_id"`
	OccurredAt string  `json:"occurred_at"`
	SiteID     string  `json:"site_id"`
	DeviceID   string  `json:"device_id"`
	DeviceType string  `json:"device_type"`
	EventType  string  `json:"event_type"`
	Metric     string  `json:"metric"`
	Value      float64 `json:"value"`
	Unit       string  `json:"unit,omitempty"`
}

type StoredEvent struct {
	Event         `json:"event"`
	ReceivedAt    string `json:"received_at"`
	RequestHash   string `json:"request_hash"`
	CanonicalJSON string `json:"-"`
	Status        string `json:"status"`
}

// MarshalJSON keeps the result API's event object flat while retaining an
// explicit JSON contract on the embedded domain event field.
func (e StoredEvent) MarshalJSON() ([]byte, error) {
	type eventFields Event
	type flatStoredEvent struct {
		eventFields
		ReceivedAt  string `json:"received_at"`
		RequestHash string `json:"request_hash"`
		Status      string `json:"status"`
	}
	return json.Marshal(flatStoredEvent{
		eventFields: eventFields(e.Event), ReceivedAt: e.ReceivedAt, RequestHash: e.RequestHash, Status: e.Status,
	})
}

func (e Event) Validate(now time.Time) *AppError {
	if appErr := ValidateEventID(e.EventID); appErr != nil {
		return appErr
	}
	for field, value := range map[string]string{"site_id": e.SiteID, "device_id": e.DeviceID, "device_type": e.DeviceType} {
		if strings.TrimSpace(value) == "" || len(value) > 64 {
			return Validation(field, "must be non-empty and at most 64 characters")
		}
	}
	occurred, err := time.Parse(time.RFC3339Nano, e.OccurredAt)
	if err != nil || !hasTimezone(e.OccurredAt) {
		return Validation("occurred_at", "must be RFC3339 with a timezone")
	}
	if occurred.Before(now.Add(-90 * 24 * time.Hour)) {
		return Validation("occurred_at", "must not be older than 90 days")
	}
	if occurred.After(now.Add(5 * time.Minute)) {
		return Validation("occurred_at", "must not be more than 5 minutes in the future")
	}
	if math.IsNaN(e.Value) || math.IsInf(e.Value, 0) {
		return Validation("value", "must be a finite number")
	}
	switch e.EventType {
	case "telemetry":
		switch e.Metric {
		case "temperature":
			if e.Unit != "C" {
				return Validation("unit", "temperature unit must be C")
			}
			if e.Value < -80 || e.Value > 80 {
				return Validation("value", "temperature must be between -80 and 80")
			}
		case "humidity":
			if e.Unit != "%RH" {
				return Validation("unit", "humidity unit must be %RH")
			}
			if e.Value < 0 || e.Value > 100 {
				return Validation("value", "humidity must be between 0 and 100")
			}
		default:
			return Validation("metric", "telemetry metric must be temperature or humidity")
		}
	case "offline":
		if e.Metric != "connectivity" {
			return Validation("metric", "offline metric must be connectivity")
		}
		if e.Value != 0 {
			return Validation("value", "offline value must be 0")
		}
		if e.Unit != "" {
			return Validation("unit", "offline unit must be omitted")
		}
	default:
		return Validation("event_type", "must be telemetry or offline")
	}
	return nil
}

func ValidateEventID(value string) *AppError {
	if len(value) < 1 || len(value) > 64 || !eventIDPattern.MatchString(value) {
		return Validation("event_id", "must be 1-64 characters using letters, digits, dot, underscore, colon or hyphen")
	}
	return nil
}

func (e Event) Normalize() (Event, error) {
	occurred, err := time.Parse(time.RFC3339Nano, e.OccurredAt)
	if err != nil {
		return Event{}, fmt.Errorf("normalize occurred_at: %w", err)
	}
	e.OccurredAt = occurred.UTC().Format(time.RFC3339Nano)
	return e, nil
}

func (e StoredEvent) ValidateStored() error {
	if e.EventID == "" {
		return fmt.Errorf("stored event has empty event_id")
	}
	if e.Status != "ROUTED" && e.Status != "NO_ROUTE" {
		return fmt.Errorf("stored event %s has invalid status %q", e.EventID, e.Status)
	}
	if _, err := time.Parse(time.RFC3339Nano, e.OccurredAt); err != nil {
		return fmt.Errorf("stored event %s has invalid occurred_at: %w", e.EventID, err)
	}
	if _, err := time.Parse(time.RFC3339Nano, e.ReceivedAt); err != nil {
		return fmt.Errorf("stored event %s has invalid received_at: %w", e.EventID, err)
	}
	if len(e.RequestHash) != 64 {
		return fmt.Errorf("stored event %s has invalid request hash", e.EventID)
	}
	if !json.Valid([]byte(e.CanonicalJSON)) {
		return fmt.Errorf("stored event %s has invalid canonical JSON", e.EventID)
	}
	return nil
}

func (e Event) Canonical() ([]byte, string, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(e); err != nil {
		return nil, "", fmt.Errorf("encode canonical event: %w", err)
	}
	payload := bytes.TrimSpace(buffer.Bytes())
	sum := sha256.Sum256(payload)
	return payload, hex.EncodeToString(sum[:]), nil
}

func hasTimezone(value string) bool {
	if strings.HasSuffix(value, "Z") || strings.HasSuffix(value, "z") {
		return true
	}
	t := strings.LastIndex(value, "T")
	if t < 0 {
		return false
	}
	return strings.ContainsAny(value[t+1:], "+-")
}
