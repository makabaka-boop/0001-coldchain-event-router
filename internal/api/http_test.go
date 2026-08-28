package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"coldchain-event-router/internal/service"
	"coldchain-event-router/internal/store"
	"coldchain-event-router/internal/web"
)

func testHandler(t *testing.T) http.Handler {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "router.db"), 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return New(service.New(db), 64*1024, web.Handler()).Handler()
}
func request(t *testing.T, h http.Handler, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var data map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &data); err != nil {
		t.Fatalf("decode %s: %v: %s", path, err, rec.Body.String())
	}
	return rec.Code, data
}
func nested(data map[string]any, key string) map[string]any { return data[key].(map[string]any) }

func TestHTTPValidationAndRequestID(t *testing.T) {
	h := testHandler(t)
	status, body := request(t, h, "GET", "/healthz", "")
	if status != 200 || nested(body, "data")["status"] != "ok" || body["request_id"] == "" {
		t.Fatalf("health: %d %#v", status, body)
	}
	status, body = request(t, h, "POST", "/v1/rules", `{"kind":"default","site_selector":"*","device_type_selector":"*","priority":1,"channel":"x","operator_name":"a","unknown":true}`)
	if status != 400 || nested(body, "error")["code"] != "INVALID_JSON" || nested(body, "error")["request_id"] == "" {
		t.Fatalf("unknown: %d %#v", status, body)
	}
	large := `{"padding":"` + strings.Repeat("x", 70*1024) + `"}`
	status, body = request(t, h, "POST", "/v1/events", large)
	if status != 413 || nested(body, "error")["code"] != "REQUEST_TOO_LARGE" {
		t.Fatalf("large: %d %#v", status, body)
	}
	status, body = request(t, h, "POST", "/v1/events", `{"event_id":"bad id"}`)
	if status != 422 || nested(body, "error")["code"] != "EVENT_INVALID" {
		t.Fatalf("invalid event: %d %#v", status, body)
	}
	old := `{"event_id":"old-event","occurred_at":"2020-01-01T00:00:00Z","site_id":"s","device_id":"d","device_type":"x","event_type":"offline","metric":"connectivity","value":0}`
	status, body = request(t, h, "POST", "/v1/events", old)
	if status != 422 || nested(body, "error")["field"] != "occurred_at" {
		t.Fatalf("old event: %d %#v", status, body)
	}
	req := httptest.NewRequest("POST", "/v1/events", bytes.NewReader([]byte{'{', '"', 'x', '"', ':', '"', 0xff, '"', '}'}))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 400 || !bytes.Contains(rec.Body.Bytes(), []byte("INVALID_UTF8")) {
		t.Fatalf("invalid utf8: %d %s", rec.Code, rec.Body.String())
	}
}

func TestFrontendWorkflowUsesRealAPIs(t *testing.T) {
	h := testHandler(t)
	status, body := request(t, h, "POST", "/v1/rules", `{"kind":"threshold","site_selector":"*","device_type_selector":"*","metric":"temperature","operator":"gte","value":8,"priority":100,"channel":"ops","operator_name":"ui-admin","change_note":"created in UI"}`)
	if status != 201 {
		t.Fatalf("create: %d %#v", status, body)
	}
	rule := nested(body, "data")
	ruleID := rule["rule_id"].(string)
	version := int(rule["version"].(float64))
	now := time.Now().UTC().Format(time.RFC3339Nano)
	eventBody := map[string]any{"event_id": "ui-event", "occurred_at": now, "site_id": "site", "device_id": "device", "device_type": "reefer", "event_type": "telemetry", "metric": "temperature", "value": 8, "unit": "C"}
	encoded, _ := json.Marshal(eventBody)
	status, body = request(t, h, "POST", "/v1/events", string(encoded))
	if status != 201 || nested(body, "data")["channel"] != "ops" {
		t.Fatalf("event: %d %#v", status, body)
	}
	status, body = request(t, h, "GET", "/v1/results/ui-event", "")
	if status != 200 || nested(nested(body, "data"), "result")["outcome"] != "ROUTED" {
		t.Fatalf("result: %d %#v", status, body)
	}
	deactivate, _ := json.Marshal(map[string]any{"expected_version": version, "operator_name": "ui-admin", "change_note": "disabled in UI"})
	status, body = request(t, h, "POST", "/v1/rules/"+ruleID+"/deactivate", string(deactivate))
	if status != 200 || nested(body, "data")["enabled"] != false {
		t.Fatalf("deactivate: %d %#v", status, body)
	}
	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte("事件模拟")) {
		t.Fatalf("frontend not served: %d", rec.Code)
	}
}

func TestCanceledSubmitEventDoesNotCrashAndActiveSubmitPersists(t *testing.T) {
	h := testHandler(t)
	encodeOfflineEvent := func(eventID string) []byte {
		t.Helper()
		payload := map[string]any{
			"event_id":    eventID,
			"occurred_at": time.Now().UTC().Format(time.RFC3339Nano),
			"site_id":     "site",
			"device_id":   "device-" + eventID,
			"device_type": "reefer",
			"event_type":  "offline",
			"metric":      "connectivity",
			"value":       0,
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal offline event %q: %v", eventID, err)
		}
		return encoded
	}

	activeID := "active-offline-event"
	status, body := request(t, h, http.MethodPost, "/v1/events", string(encodeOfflineEvent(activeID)))
	if status != http.StatusUnprocessableEntity || nested(body, "error")["code"] != "NO_ROUTE" {
		t.Fatalf("active submit: status=%d body=%#v", status, body)
	}
	status, body = request(t, h, http.MethodGet, "/v1/results/"+activeID, "")
	if status != http.StatusOK {
		t.Fatalf("active result lookup: status=%d body=%#v", status, body)
	}
	data := nested(body, "data")
	if nested(data, "event")["event_id"] != activeID || nested(data, "result")["outcome"] != "NO_ROUTE" {
		t.Fatalf("active result was not persisted unchanged: %#v", body)
	}

	const canceledRequests = 8
	start := make(chan struct{})
	returned := make(chan struct{}, canceledRequests)
	var handlers sync.WaitGroup
	handlers.Add(canceledRequests)
	for i := 0; i < canceledRequests; i++ {
		eventID := "canceled-offline-" + strconv.Itoa(i)
		req := httptest.NewRequest(http.MethodPost, "/v1/events", bytes.NewReader(encodeOfflineEvent(eventID)))
		req.Header.Set("Content-Type", "application/json")
		ctx, cancel := context.WithCancel(req.Context())
		cancel()
		req = req.WithContext(ctx)
		go func() {
			defer handlers.Done()
			<-start
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			returned <- struct{}{}
		}()
	}
	close(start)
	handlers.Wait()
	close(returned)

	completed := 0
	for range returned {
		completed++
	}
	if completed != canceledRequests {
		t.Fatalf("canceled handlers returned=%d, want=%d", completed, canceledRequests)
	}

	asyncWindow := time.NewTimer(500 * time.Millisecond)
	defer asyncWindow.Stop()
	<-asyncWindow.C
}
