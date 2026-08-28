package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"coldchain-event-router/internal/domain"
)

func TestImmutableTablesAndHealth(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "router.db"), 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rule, err := db.CreateRule(ctx, "rule_immutable", domain.RuleInput{Kind: "default", SiteSelector: "*", DeviceTypeSelector: "*", Priority: 1, Channel: "ops", OperatorName: "test"}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.sql.ExecContext(ctx, `UPDATE rule_versions SET channel='changed' WHERE rule_id=?`, rule.RuleID); err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("expected immutable update error, got %v", err)
	}
	version, err := db.Health(ctx)
	if err != nil || version != schemaVersion {
		t.Fatalf("health: version=%d err=%v", version, err)
	}
}
