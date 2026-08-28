package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"coldchain-event-router/internal/domain"
	"coldchain-event-router/internal/store"
)

func newTestService(t *testing.T, path string, now time.Time) (*store.DB, *Service) {
	t.Helper()
	db, err := store.Open(context.Background(), path, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(db)
	svc.now = func() time.Time { return now }
	return db, svc
}

func TestRuleVersionEventIdempotencyAndRestart(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "router.db")
	db, svc := newTestService(t, path, now)
	threshold, appErr := svc.CreateRule(ctx, domain.RuleInput{Kind: "threshold", SiteSelector: "site", DeviceTypeSelector: "reefer", Metric: "temperature", Operator: "gte", Value: ptr(8), Priority: 100, Channel: "urgent", OperatorName: "admin", ChangeNote: "create"})
	if appErr != nil {
		t.Fatal(appErr)
	}
	event := domain.Event{EventID: "event-1", OccurredAt: now.Format(time.RFC3339Nano), SiteID: "site", DeviceID: "sensor", DeviceType: "reefer", EventType: "telemetry", Metric: "temperature", Value: 8, Unit: "C"}
	first, appErr := svc.SubmitEvent(ctx, event, "request-1")
	if appErr != nil {
		t.Fatal(appErr)
	}
	if first.Duplicate || first.RuleVersion == nil || *first.RuleVersion != 1 {
		t.Fatalf("unexpected first result: %#v", first)
	}
	duplicate, appErr := svc.SubmitEvent(ctx, event, "request-2")
	if appErr != nil {
		t.Fatal(appErr)
	}
	if !duplicate.Duplicate || duplicate.PayloadMismatch {
		t.Fatalf("unexpected duplicate: %#v", duplicate)
	}
	changed := event
	changed.Value = 9
	mismatch, appErr := svc.SubmitEvent(ctx, changed, "request-3")
	if appErr != nil {
		t.Fatal(appErr)
	}
	if !mismatch.Duplicate || !mismatch.PayloadMismatch || *mismatch.RuleVersion != 1 {
		t.Fatalf("mismatch: %#v", mismatch)
	}
	update := domain.RuleUpdate{ExpectedVersion: 1, RuleInput: domain.RuleInput{Kind: "threshold", SiteSelector: "site", DeviceTypeSelector: "reefer", Metric: "temperature", Operator: "gte", Value: ptr(10), Priority: 100, Channel: "urgent-v2", OperatorName: "admin", ChangeNote: "raise threshold"}}
	versionTwo, appErr := svc.UpdateRule(ctx, threshold.RuleID, update)
	if appErr != nil || versionTwo.Version != 2 {
		t.Fatalf("update: %#v %v", versionTwo, appErr)
	}
	_, conflict := svc.UpdateRule(ctx, threshold.RuleID, update)
	if conflict == nil || conflict.Code != "RULE_VERSION_CONFLICT" {
		t.Fatalf("expected conflict: %#v", conflict)
	}
	versions, appErr := svc.RuleVersions(ctx, threshold.RuleID)
	if appErr != nil || len(versions) != 2 || versions[1].Version != 1 {
		t.Fatalf("versions: %#v %v", versions, appErr)
	}
	attempts, appErr := svc.DuplicateHistory(ctx, event.EventID)
	if appErr != nil || len(attempts) != 2 || !attempts[0].PayloadMismatch {
		t.Fatalf("attempts: %#v %v", attempts, appErr)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db2, svc2 := newTestService(t, path, now.Add(time.Minute))
	defer db2.Close()
	detail, appErr := svc2.GetResult(ctx, event.EventID)
	if appErr != nil || detail.Result.RuleVersion == nil || *detail.Result.RuleVersion != 1 {
		t.Fatalf("persisted result: %#v %v", detail, appErr)
	}
	history, _, appErr := svc2.RuleHistory(ctx, store.HistoryFilter{RuleID: threshold.RuleID})
	if appErr != nil || len(history) != 2 {
		t.Fatalf("history: %#v %v", history, appErr)
	}
}

func TestNoRouteRemainsIdempotent(t *testing.T) {
	now := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	db, svc := newTestService(t, filepath.Join(t.TempDir(), "db.sqlite"), now)
	defer db.Close()
	e := domain.Event{EventID: "none", OccurredAt: now.Format(time.RFC3339Nano), SiteID: "s", DeviceID: "d", DeviceType: "x", EventType: "offline", Metric: "connectivity", Value: 0}
	first, err := svc.SubmitEvent(context.Background(), e, "one")
	if err != nil || first.Outcome != "NO_ROUTE" || first.Duplicate {
		t.Fatalf("first: %#v %v", first, err)
	}
	_, createErr := svc.CreateRule(context.Background(), domain.RuleInput{Kind: "default", SiteSelector: "*", DeviceTypeSelector: "*", Priority: 1, Channel: "fallback", OperatorName: "a"})
	if createErr != nil {
		t.Fatal(createErr)
	}
	second, err := svc.SubmitEvent(context.Background(), e, "two")
	if err != nil || second.Outcome != "NO_ROUTE" || !second.Duplicate {
		t.Fatalf("second: %#v %v", second, err)
	}
}

func TestStablePaginationAndBusyMapping(t *testing.T) {
	now := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	db, svc := newTestService(t, filepath.Join(t.TempDir(), "page.db"), now)
	defer db.Close()
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		_, appErr := svc.CreateRule(ctx, domain.RuleInput{Kind: "default", SiteSelector: "site", DeviceTypeSelector: "*", Priority: i, Channel: "channel", OperatorName: "pager"})
		if appErr != nil {
			t.Fatal(appErr)
		}
	}
	firstRules, cursor, appErr := svc.ListRules(ctx, store.RuleListFilter{Limit: 2})
	if appErr != nil || len(firstRules) != 2 || cursor == "" {
		t.Fatalf("first rule page: %#v %q %v", firstRules, cursor, appErr)
	}
	secondRules, next, appErr := svc.ListRules(ctx, store.RuleListFilter{Limit: 2, Cursor: cursor})
	if appErr != nil || len(secondRules) != 1 || next != "" || secondRules[0].RuleID <= cursor {
		t.Fatalf("second rule page: %#v %q %v", secondRules, next, appErr)
	}
	for _, id := range []string{"event-a", "event-b", "event-c"} {
		event := domain.Event{EventID: id, OccurredAt: now.Format(time.RFC3339Nano), SiteID: "site", DeviceID: id, DeviceType: "reefer", EventType: "offline", Metric: "connectivity", Value: 0}
		if _, appErr := svc.SubmitEvent(ctx, event, id); appErr != nil {
			t.Fatal(appErr)
		}
	}
	firstResults, resultCursor, appErr := svc.ListResults(ctx, store.ResultListFilter{Limit: 2})
	if appErr != nil || len(firstResults) != 2 || resultCursor == "" {
		t.Fatalf("first result page: %#v %q %v", firstResults, resultCursor, appErr)
	}
	secondResults, resultNext, appErr := svc.ListResults(ctx, store.ResultListFilter{Limit: 2, Cursor: resultCursor})
	if appErr != nil || len(secondResults) != 1 || resultNext != "" {
		t.Fatalf("second result page: %#v %q %v", secondResults, resultNext, appErr)
	}
	busy := persistenceError(errors.New("SQLITE_BUSY: database is locked"))
	if busy.Status != 503 || busy.Code != "DATABASE_BUSY" {
		t.Fatalf("busy mapping: %#v", busy)
	}
}
