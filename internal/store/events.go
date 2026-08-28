package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"coldchain-event-router/internal/domain"
)

func (db *DB) FindResultTx(ctx context.Context, tx *sql.Tx, eventID string) (domain.ResultDetail, bool, error) {
	detail, err := getResultWith(ctx, tx, eventID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ResultDetail{}, false, nil
	}
	return detail, err == nil, err
}

func (db *DB) InsertEventResultTx(ctx context.Context, tx *sql.Tx, event domain.StoredEvent, result domain.RouteResult) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO events(event_id,occurred_at,received_at,site_id,device_id,device_type,event_type,metric,value,unit,request_hash,canonical_payload_json,status)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, event.EventID, event.OccurredAt, event.ReceivedAt, event.SiteID, event.DeviceID,
		event.DeviceType, event.EventType, event.Metric, event.Value, event.Unit, event.RequestHash, event.CanonicalJSON, event.Status)
	if err != nil {
		return err
	}
	snapshot, err := json.Marshal(result.DecisionSnapshot)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO route_results(event_id,outcome,rule_id,rule_version,channel,reason_code,decision_snapshot_json,routed_at)
		VALUES(?,?,?,?,?,?,?,?)`, result.EventID, result.Outcome, result.RuleID, result.RuleVersion, result.Channel,
		result.ReasonCode, string(snapshot), result.RoutedAt)
	return err
}

func (db *DB) InsertDuplicateTx(ctx context.Context, tx *sql.Tx, eventID, hash string, mismatch bool, requestID string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO duplicate_attempts(event_id,attempted_at,request_hash,payload_mismatch,request_id) VALUES(?,?,?,?,?)`, eventID, timestamp(now), hash, mismatch, requestID)
	return err
}

func (db *DB) GetResult(ctx context.Context, eventID string) (domain.ResultDetail, error) {
	return getResultWith(ctx, db.sql, eventID)
}

type resultQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func getResultWith(ctx context.Context, queryer resultQueryer, eventID string) (domain.ResultDetail, error) {
	row := queryer.QueryRowContext(ctx, `SELECT e.event_id,e.occurred_at,e.received_at,e.site_id,e.device_id,e.device_type,e.event_type,e.metric,e.value,e.unit,e.request_hash,e.canonical_payload_json,e.status,
		r.outcome,r.rule_id,r.rule_version,r.channel,r.reason_code,r.decision_snapshot_json,r.routed_at
		FROM events e JOIN route_results r ON r.event_id=e.event_id WHERE e.event_id=?`, eventID)
	return scanResult(row)
}

func scanResult(row scanner) (domain.ResultDetail, error) {
	var detail domain.ResultDetail
	var ruleID, channel sql.NullString
	var ruleVersion sql.NullInt64
	var snapshot string
	err := row.Scan(&detail.Event.EventID, &detail.Event.OccurredAt, &detail.Event.ReceivedAt, &detail.Event.SiteID,
		&detail.Event.DeviceID, &detail.Event.DeviceType, &detail.Event.EventType, &detail.Event.Metric,
		&detail.Event.Value, &detail.Event.Unit, &detail.Event.RequestHash, &detail.Event.CanonicalJSON, &detail.Event.Status,
		&detail.Result.Outcome, &ruleID, &ruleVersion, &channel, &detail.Result.ReasonCode, &snapshot, &detail.Result.RoutedAt)
	if err != nil {
		return detail, err
	}
	detail.Result.EventID = detail.Event.EventID
	if ruleID.Valid {
		value := ruleID.String
		detail.Result.RuleID = &value
	}
	if ruleVersion.Valid {
		value := int(ruleVersion.Int64)
		detail.Result.RuleVersion = &value
	}
	if channel.Valid {
		value := channel.String
		detail.Result.Channel = &value
	}
	if err := json.Unmarshal([]byte(snapshot), &detail.Result.DecisionSnapshot); err != nil {
		return detail, fmt.Errorf("decode decision snapshot: %w", err)
	}
	detail.Result.Reason = detail.Result.DecisionSnapshot.Reason
	if err := detail.ValidateStored(); err != nil {
		return detail, fmt.Errorf("stored result integrity check: %w", err)
	}
	return detail, nil
}
