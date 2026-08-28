package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type DB struct {
	sql  *sql.DB
	path string
}

func Open(ctx context.Context, path string, busyTimeout time.Duration) (*DB, error) {
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	database, err := sql.Open("sqlite", sqliteDSN(path, busyTimeout))
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	database.SetMaxOpenConns(4)
	database.SetMaxIdleConns(4)
	db := &DB{sql: database, path: path}
	pragmas := []string{
		"PRAGMA foreign_keys = ON",
		fmt.Sprintf("PRAGMA busy_timeout = %d", busyTimeout.Milliseconds()),
		"PRAGMA journal_mode = WAL",
		"PRAGMA synchronous = NORMAL",
	}
	for _, statement := range pragmas {
		if _, err := database.ExecContext(ctx, statement); err != nil {
			database.Close()
			return nil, fmt.Errorf("configure sqlite: %w", err)
		}
	}
	if err := db.migrate(ctx); err != nil {
		database.Close()
		return nil, err
	}
	if _, err := db.Health(ctx); err != nil {
		database.Close()
		return nil, fmt.Errorf("database startup verification: %w", err)
	}
	return db, nil
}

func (db *DB) Close() error {
	return db.sql.Close()
}

func (db *DB) Begin(ctx context.Context) (*sql.Tx, error) {
	return db.sql.BeginTx(ctx, nil)
}

func (db *DB) SchemaVersion(ctx context.Context) (int, error) {
	var version int
	err := db.sql.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&version)
	return version, err
}

func (db *DB) Health(ctx context.Context) (int, error) {
	version, err := db.SchemaVersion(ctx)
	if err != nil {
		return 0, err
	}
	if version != schemaVersion {
		return 0, fmt.Errorf("schema version is %d, expected %d", version, schemaVersion)
	}
	var foreignKeys int
	if err := db.sql.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		return 0, err
	}
	if foreignKeys != 1 {
		return 0, fmt.Errorf("sqlite foreign keys are disabled")
	}
	var journalMode string
	if err := db.sql.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		return 0, err
	}
	if strings.ToLower(journalMode) != "wal" {
		return 0, fmt.Errorf("sqlite journal mode is %s, expected wal", journalMode)
	}
	rows, err := db.sql.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return 0, err
	}
	if rows.Next() {
		rows.Close()
		return 0, fmt.Errorf("sqlite foreign key check failed")
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	var incompleteEvents int
	if err := db.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM events e LEFT JOIN route_results r ON r.event_id=e.event_id WHERE r.event_id IS NULL`).Scan(&incompleteEvents); err != nil {
		return 0, err
	}
	if incompleteEvents != 0 {
		return 0, fmt.Errorf("database contains %d events without route results", incompleteEvents)
	}
	var invalidHeads int
	if err := db.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM rule_heads h LEFT JOIN rule_versions v ON v.rule_id=h.rule_id AND v.version=h.current_version WHERE v.id IS NULL`).Scan(&invalidHeads); err != nil {
		return 0, err
	}
	if invalidHeads != 0 {
		return 0, fmt.Errorf("database contains %d rule heads without current versions", invalidHeads)
	}
	var statusMismatches int
	if err := db.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM events e JOIN route_results r ON r.event_id=e.event_id WHERE e.status<>r.outcome`).Scan(&statusMismatches); err != nil {
		return 0, err
	}
	if statusMismatches != 0 {
		return 0, fmt.Errorf("database contains %d event/result status mismatches", statusMismatches)
	}
	if err := db.writeProbe(ctx); err != nil {
		return 0, err
	}
	return version, nil
}

func (db *DB) Checkpoint(ctx context.Context) error {
	_, err := db.sql.ExecContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)")
	return err
}

func (db *DB) CleanupDuplicateAttempts(ctx context.Context, before time.Time) (int64, error) {
	result, err := db.sql.ExecContext(ctx, "DELETE FROM duplicate_attempts WHERE attempted_at < ?", timestamp(before))
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (db *DB) writeProbe(ctx context.Context) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT INTO health_probes(checked_at) VALUES (?)", timestamp(time.Now().UTC())); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM health_probes"); err != nil {
		return err
	}
	return tx.Commit()
}

func IsBusy(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "database is locked") || strings.Contains(message, "database is busy") || strings.Contains(message, "sqlite_busy")
}

func rollback(tx *sql.Tx, errp *error) {
	if tx == nil {
		return
	}
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) && *errp == nil {
		*errp = err
	}
}

func timestamp(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func sqliteDSN(path string, busyTimeout time.Duration) string {
	dsn := &url.URL{Scheme: "file", Path: path}
	query := dsn.Query()
	query.Add("_pragma", "foreign_keys(1)")
	query.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()))
	query.Add("_pragma", "journal_mode(WAL)")
	query.Add("_pragma", "synchronous(NORMAL)")
	dsn.RawQuery = query.Encode()
	return dsn.String()
}
