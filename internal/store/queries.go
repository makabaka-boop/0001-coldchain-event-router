package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"coldchain-event-router/internal/domain"
)

type ResultListFilter struct {
	SiteID   string
	DeviceID string
	Outcome  string `json:"outcome"`
	From     *time.Time
	To       *time.Time
	Limit    int
	Cursor   string
}

type HistoryFilter struct {
	RuleID       string
	OperatorName string
	Action       string
	From         *time.Time
	To           *time.Time
	Limit        int
	Cursor       int64
}

func (db *DB) ListResults(ctx context.Context, filter ResultListFilter) ([]domain.ResultDetail, string, error) {
	limit := normalizeLimit(filter.Limit)
	query := `SELECT e.event_id,e.occurred_at,e.received_at,e.site_id,e.device_id,e.device_type,e.event_type,e.metric,e.value,e.unit,e.request_hash,e.canonical_payload_json,e.status,
		r.outcome,r.rule_id,r.rule_version,r.channel,r.reason_code,r.decision_snapshot_json,r.routed_at
		FROM events e JOIN route_results r ON r.event_id=e.event_id WHERE 1=1`
	var args []any
	if filter.SiteID != "" {
		query += ` AND e.site_id=?`
		args = append(args, filter.SiteID)
	}
	if filter.DeviceID != "" {
		query += ` AND e.device_id=?`
		args = append(args, filter.DeviceID)
	}
	if filter.Outcome != "" {
		query += ` AND r.outcome=?`
		args = append(args, filter.Outcome)
	}
	if filter.From != nil {
		query += ` AND e.received_at>=?`
		args = append(args, timestamp(*filter.From))
	}
	if filter.To != nil {
		query += ` AND e.received_at<=?`
		args = append(args, timestamp(*filter.To))
	}
	if filter.Cursor != "" {
		query += ` AND (e.received_at || '|' || e.event_id) < ?`
		args = append(args, filter.Cursor)
	}
	query += ` ORDER BY e.received_at DESC,e.event_id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var items []domain.ResultDetail
	for rows.Next() {
		item, err := scanResult(rows)
		if err != nil {
			return nil, "", err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) > limit {
		last := items[limit-1].Event
		next = last.ReceivedAt + "|" + last.EventID
		items = items[:limit]
	}
	return items, next, nil
}

func (db *DB) ListRuleHistory(ctx context.Context, filter HistoryFilter) ([]domain.RuleChange, int64, error) {
	limit := normalizeLimit(filter.Limit)
	query := `SELECT change_id,rule_id,from_version,to_version,action,operator,changed_at,summary_json FROM rule_changes WHERE 1=1`
	var args []any
	if filter.RuleID != "" {
		query += ` AND rule_id=?`
		args = append(args, filter.RuleID)
	}
	if filter.OperatorName != "" {
		query += ` AND operator=?`
		args = append(args, filter.OperatorName)
	}
	if filter.Action != "" {
		query += ` AND action=?`
		args = append(args, filter.Action)
	}
	if filter.From != nil {
		query += ` AND changed_at>=?`
		args = append(args, timestamp(*filter.From))
	}
	if filter.To != nil {
		query += ` AND changed_at<=?`
		args = append(args, timestamp(*filter.To))
	}
	if filter.Cursor > 0 {
		query += ` AND change_id<?`
		args = append(args, filter.Cursor)
	}
	query += ` ORDER BY change_id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var changes []domain.RuleChange
	for rows.Next() {
		var change domain.RuleChange
		var from sql.NullInt64
		var summary string
		if err := rows.Scan(&change.ChangeID, &change.RuleID, &from, &change.ToVersion, &change.Action, &change.Operator, &change.ChangedAt, &summary); err != nil {
			return nil, 0, err
		}
		if from.Valid {
			value := int(from.Int64)
			change.FromVersion = &value
		}
		if err := json.Unmarshal([]byte(summary), &change.Summary); err != nil {
			return nil, 0, fmt.Errorf("decode rule change: %w", err)
		}
		if err := change.ValidateStored(); err != nil {
			return nil, 0, fmt.Errorf("stored rule change integrity check: %w", err)
		}
		changes = append(changes, change)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var next int64
	if len(changes) > limit {
		next = changes[limit-1].ChangeID
		changes = changes[:limit]
	}
	return changes, next, nil
}

func (db *DB) ListDuplicates(ctx context.Context, eventID string) ([]domain.DuplicateAttempt, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT attempt_id,event_id,attempted_at,request_hash,payload_mismatch,request_id FROM duplicate_attempts WHERE event_id=? ORDER BY attempt_id DESC`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var attempts []domain.DuplicateAttempt
	for rows.Next() {
		var item domain.DuplicateAttempt
		if err := rows.Scan(&item.AttemptID, &item.EventID, &item.AttemptedAt, &item.RequestHash, &item.PayloadMismatch, &item.RequestID); err != nil {
			return nil, err
		}
		if err := item.ValidateStored(); err != nil {
			return nil, fmt.Errorf("stored duplicate integrity check: %w", err)
		}
		attempts = append(attempts, item)
	}
	return attempts, rows.Err()
}

func ParseTimeFilter(value string) (*time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil, fmt.Errorf("must be RFC3339: %w", err)
	}
	parsed = parsed.UTC()
	return &parsed, nil
}
