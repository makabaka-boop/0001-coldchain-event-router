package store

import (
	"context"
	"fmt"
	"time"
)

const schemaVersion = 1

func (db *DB) migrate(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS rule_heads (
			rule_id TEXT PRIMARY KEY,
			current_version INTEGER NOT NULL CHECK(current_version > 0),
			created_at TEXT NOT NULL,
			created_by TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS rule_versions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			rule_id TEXT NOT NULL REFERENCES rule_heads(rule_id),
			version INTEGER NOT NULL CHECK(version > 0),
			kind TEXT NOT NULL CHECK(kind IN ('threshold','default')),
			site_selector TEXT NOT NULL,
			device_type_selector TEXT NOT NULL,
			metric TEXT,
			operator TEXT,
			value REAL,
			min_value REAL,
			max_value REAL,
			priority INTEGER NOT NULL CHECK(priority BETWEEN 0 AND 1000),
			channel TEXT NOT NULL,
			enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
			change_note TEXT NOT NULL,
			created_at TEXT NOT NULL,
			created_by TEXT NOT NULL,
			UNIQUE(rule_id, version)
		)`,
		`CREATE TABLE IF NOT EXISTS rule_changes (
			change_id INTEGER PRIMARY KEY AUTOINCREMENT,
			rule_id TEXT NOT NULL REFERENCES rule_heads(rule_id),
			from_version INTEGER,
			to_version INTEGER NOT NULL,
			action TEXT NOT NULL CHECK(action IN ('CREATE','UPDATE','DEACTIVATE','REACTIVATE')),
			operator TEXT NOT NULL,
			changed_at TEXT NOT NULL,
			summary_json TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS events (
			event_id TEXT PRIMARY KEY,
			occurred_at TEXT NOT NULL,
			received_at TEXT NOT NULL,
			site_id TEXT NOT NULL,
			device_id TEXT NOT NULL,
			device_type TEXT NOT NULL,
			event_type TEXT NOT NULL,
			metric TEXT NOT NULL,
			value REAL NOT NULL,
			unit TEXT NOT NULL,
			request_hash TEXT NOT NULL,
			canonical_payload_json TEXT NOT NULL,
			status TEXT NOT NULL CHECK(status IN ('ROUTED','NO_ROUTE'))
		)`,
		`CREATE TABLE IF NOT EXISTS route_results (
			event_id TEXT PRIMARY KEY REFERENCES events(event_id),
			outcome TEXT NOT NULL CHECK(outcome IN ('ROUTED','NO_ROUTE')),
			rule_id TEXT,
			rule_version INTEGER,
			channel TEXT,
			reason_code TEXT NOT NULL,
			decision_snapshot_json TEXT NOT NULL,
			routed_at TEXT NOT NULL,
			FOREIGN KEY(rule_id, rule_version) REFERENCES rule_versions(rule_id, version)
		)`,
		`CREATE TABLE IF NOT EXISTS duplicate_attempts (
			attempt_id INTEGER PRIMARY KEY AUTOINCREMENT,
			event_id TEXT NOT NULL REFERENCES events(event_id),
			attempted_at TEXT NOT NULL,
			request_hash TEXT NOT NULL,
			payload_mismatch INTEGER NOT NULL CHECK(payload_mismatch IN (0,1)),
			request_id TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS health_probes (
			checked_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_rule_versions_current ON rule_versions(rule_id, version DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_rule_changes_order ON rule_changes(changed_at DESC, change_id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_events_order ON events(received_at DESC, event_id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_events_filters ON events(site_id, device_id, status)`,
		`CREATE INDEX IF NOT EXISTS idx_duplicate_attempts_event ON duplicate_attempts(event_id, attempted_at DESC)`,
		`CREATE TRIGGER IF NOT EXISTS protect_rule_versions_update
			BEFORE UPDATE ON rule_versions
			BEGIN SELECT RAISE(ABORT, 'rule versions are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS protect_rule_versions_delete
			BEFORE DELETE ON rule_versions
			BEGIN SELECT RAISE(ABORT, 'rule versions are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS protect_rule_changes_update
			BEFORE UPDATE ON rule_changes
			BEGIN SELECT RAISE(ABORT, 'rule changes are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS protect_rule_changes_delete
			BEFORE DELETE ON rule_changes
			BEGIN SELECT RAISE(ABORT, 'rule changes are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS protect_events_update
			BEFORE UPDATE ON events
			BEGIN SELECT RAISE(ABORT, 'events are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS protect_events_delete
			BEFORE DELETE ON events
			BEGIN SELECT RAISE(ABORT, 'events are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS protect_route_results_update
			BEFORE UPDATE ON route_results
			BEGIN SELECT RAISE(ABORT, 'route results are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS protect_route_results_delete
			BEFORE DELETE ON route_results
			BEGIN SELECT RAISE(ABORT, 'route results are immutable'); END`,
	}
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	defer rollback(tx, &err)
	for _, statement := range statements {
		if _, err = tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("apply migration: %w", err)
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO schema_migrations(version, applied_at) VALUES (?, ?)", schemaVersion, timestamp(time.Now().UTC())); err != nil {
		return fmt.Errorf("record migration: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit migration: %w", err)
	}
	return nil
}
