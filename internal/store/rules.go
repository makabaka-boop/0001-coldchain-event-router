package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"coldchain-event-router/internal/domain"
)

const ruleColumns = `rv.rule_id, rv.version, rv.kind, rv.site_selector, rv.device_type_selector,
	rv.metric, rv.operator, rv.value, rv.min_value, rv.max_value, rv.priority, rv.channel,
	rv.enabled, rv.change_note, rv.created_at, rv.created_by, rh.created_at`

type RuleListFilter struct {
	Enabled *bool
	Kind    string
	Site    string
	Metric  string
	Limit   int
	Cursor  string
}

func (db *DB) CreateRule(ctx context.Context, ruleID string, in domain.RuleInput, now time.Time) (rule domain.Rule, err error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return rule, err
	}
	defer rollback(tx, &err)
	created := timestamp(now)
	if _, err = tx.ExecContext(ctx, `INSERT INTO rule_heads(rule_id,current_version,created_at,created_by) VALUES(?,1,?,?)`, ruleID, created, in.OperatorName); err != nil {
		return rule, err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if err = insertRuleVersion(ctx, tx, ruleID, 1, in, enabled, created); err != nil {
		return rule, err
	}
	if err = insertRuleChange(ctx, tx, ruleID, nil, 1, "CREATE", in.OperatorName, in.ChangeNote, created); err != nil {
		return rule, err
	}
	if err = tx.Commit(); err != nil {
		return rule, err
	}
	return db.GetRule(ctx, ruleID)
}

func (db *DB) UpdateRule(ctx context.Context, ruleID string, expected int, in domain.RuleInput, now time.Time) (rule domain.Rule, current int, err error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return rule, 0, err
	}
	defer rollback(tx, &err)
	var oldEnabled bool
	err = tx.QueryRowContext(ctx, `SELECT rh.current_version, rv.enabled FROM rule_heads rh JOIN rule_versions rv ON rv.rule_id=rh.rule_id AND rv.version=rh.current_version WHERE rh.rule_id=?`, ruleID).Scan(&current, &oldEnabled)
	if errors.Is(err, sql.ErrNoRows) {
		return rule, 0, sql.ErrNoRows
	}
	if err != nil {
		return rule, 0, err
	}
	if current != expected {
		return rule, current, ErrVersionConflict
	}
	newVersion := current + 1
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	created := timestamp(now)
	if err = insertRuleVersion(ctx, tx, ruleID, newVersion, in, enabled, created); err != nil {
		return rule, current, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE rule_heads SET current_version=? WHERE rule_id=? AND current_version=?`, newVersion, ruleID, expected)
	if err != nil {
		return rule, current, err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 {
		return rule, current, ErrVersionConflict
	}
	action := "UPDATE"
	if !oldEnabled && enabled {
		action = "REACTIVATE"
	}
	if err = insertRuleChange(ctx, tx, ruleID, &current, newVersion, action, in.OperatorName, in.ChangeNote, created); err != nil {
		return rule, current, err
	}
	if err = tx.Commit(); err != nil {
		return rule, current, err
	}
	rule, err = db.GetRule(ctx, ruleID)
	return rule, newVersion, err
}

func (db *DB) DeactivateRule(ctx context.Context, ruleID string, expected int, operator, note string, now time.Time) (rule domain.Rule, current int, err error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return rule, 0, err
	}
	defer rollback(tx, &err)
	existing, err := getRuleWith(ctx, tx, ruleID, 0)
	if errors.Is(err, sql.ErrNoRows) {
		return rule, 0, sql.ErrNoRows
	}
	if err != nil {
		return rule, 0, err
	}
	current = existing.Version
	if current != expected {
		return rule, current, ErrVersionConflict
	}
	if !existing.Enabled {
		return rule, current, ErrAlreadyInactive
	}
	newVersion := current + 1
	created := timestamp(now)
	in := domain.RuleInput{
		Kind: existing.Kind, SiteSelector: existing.SiteSelector, DeviceTypeSelector: existing.DeviceTypeSelector,
		Metric: existing.Metric, Operator: existing.Operator, Value: existing.Value, MinValue: existing.MinValue,
		MaxValue: existing.MaxValue, Priority: existing.Priority, Channel: existing.Channel,
		OperatorName: operator, ChangeNote: note,
	}
	if err = insertRuleVersion(ctx, tx, ruleID, newVersion, in, false, created); err != nil {
		return rule, current, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE rule_heads SET current_version=? WHERE rule_id=? AND current_version=?`, newVersion, ruleID, expected)
	if err != nil {
		return rule, current, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return rule, current, err
	}
	if changed != 1 {
		return rule, current, ErrVersionConflict
	}
	if err = insertRuleChange(ctx, tx, ruleID, &current, newVersion, "DEACTIVATE", operator, note, created); err != nil {
		return rule, current, err
	}
	if err = tx.Commit(); err != nil {
		return rule, current, err
	}
	rule, err = db.GetRule(ctx, ruleID)
	return rule, newVersion, err
}

var ErrVersionConflict = errors.New("rule version conflict")
var ErrAlreadyInactive = errors.New("rule already inactive")

func (db *DB) GetRule(ctx context.Context, ruleID string) (domain.Rule, error) {
	return getRuleWith(ctx, db.sql, ruleID, 0)
}

func (db *DB) ListRuleVersions(ctx context.Context, ruleID string) ([]domain.Rule, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT `+ruleColumns+` FROM rule_versions rv JOIN rule_heads rh ON rh.rule_id=rv.rule_id WHERE rv.rule_id=? ORDER BY rv.version DESC`, ruleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rules []domain.Rule
	for rows.Next() {
		rule, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}

func (db *DB) ListCurrentRulesTx(ctx context.Context, tx *sql.Tx, enabledOnly bool) ([]domain.Rule, error) {
	query := `SELECT ` + ruleColumns + ` FROM rule_versions rv JOIN rule_heads rh ON rh.rule_id=rv.rule_id AND rh.current_version=rv.version`
	if enabledOnly {
		query += ` WHERE rv.enabled=1`
	}
	query += ` ORDER BY rv.priority DESC, rh.created_at ASC, rv.rule_id ASC`
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rules []domain.Rule
	for rows.Next() {
		rule, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}

func (db *DB) ListRules(ctx context.Context, filter RuleListFilter) ([]domain.Rule, string, error) {
	limit := normalizeLimit(filter.Limit)
	query := `SELECT ` + ruleColumns + ` FROM rule_versions rv JOIN rule_heads rh ON rh.rule_id=rv.rule_id AND rh.current_version=rv.version WHERE 1=1`
	args := make([]any, 0)
	if filter.Enabled != nil {
		query += ` AND rv.enabled=?`
		args = append(args, *filter.Enabled)
	}
	if filter.Kind != "" {
		query += ` AND rv.kind=?`
		args = append(args, filter.Kind)
	}
	if filter.Site != "" {
		query += ` AND (rv.site_selector=? OR rv.site_selector='*')`
		args = append(args, filter.Site)
	}
	if filter.Metric != "" {
		query += ` AND rv.metric=?`
		args = append(args, filter.Metric)
	}
	if filter.Cursor != "" {
		query += ` AND rv.rule_id > ?`
		args = append(args, filter.Cursor)
	}
	query += ` ORDER BY rv.rule_id ASC LIMIT ?`
	args = append(args, limit+1)
	rows, err := db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var rules []domain.Rule
	for rows.Next() {
		rule, err := scanRule(rows)
		if err != nil {
			return nil, "", err
		}
		rules = append(rules, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(rules) > limit {
		next = rules[limit-1].RuleID
		rules = rules[:limit]
	}
	return rules, next, nil
}

func getRuleWith(ctx context.Context, queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, ruleID string, version int) (domain.Rule, error) {
	query := `SELECT ` + ruleColumns + ` FROM rule_versions rv JOIN rule_heads rh ON rh.rule_id=rv.rule_id `
	args := []any{ruleID}
	if version > 0 {
		query += `WHERE rv.rule_id=? AND rv.version=?`
		args = append(args, version)
	} else {
		query += `WHERE rv.rule_id=? AND rv.version=rh.current_version`
	}
	return scanRule(queryer.QueryRowContext(ctx, query, args...))
}

type scanner interface{ Scan(...any) error }

func scanRule(row scanner) (domain.Rule, error) {
	var rule domain.Rule
	var metric, operator sql.NullString
	var value, minValue, maxValue sql.NullFloat64
	var enabled int
	err := row.Scan(&rule.RuleID, &rule.Version, &rule.Kind, &rule.SiteSelector, &rule.DeviceTypeSelector,
		&metric, &operator, &value, &minValue, &maxValue, &rule.Priority, &rule.Channel, &enabled,
		&rule.ChangeNote, &rule.CreatedAt, &rule.CreatedBy, &rule.LogicalCreatedAt)
	if err != nil {
		return rule, err
	}
	rule.Metric, rule.Operator, rule.Enabled = metric.String, operator.String, enabled == 1
	if value.Valid {
		v := value.Float64
		rule.Value = &v
	}
	if minValue.Valid {
		v := minValue.Float64
		rule.MinValue = &v
	}
	if maxValue.Valid {
		v := maxValue.Float64
		rule.MaxValue = &v
	}
	if err := rule.ValidateStored(); err != nil {
		return rule, ruleCorrupt(rule.RuleID, rule.Version, err)
	}
	return rule, nil
}

func insertRuleVersion(ctx context.Context, tx *sql.Tx, ruleID string, version int, in domain.RuleInput, enabled bool, created string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO rule_versions(rule_id,version,kind,site_selector,device_type_selector,metric,operator,value,min_value,max_value,priority,channel,enabled,change_note,created_at,created_by)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, ruleID, version, in.Kind, in.SiteSelector, in.DeviceTypeSelector,
		nullString(in.Metric), nullString(in.Operator), in.Value, in.MinValue, in.MaxValue, in.Priority, in.Channel, enabled,
		in.ChangeNote, created, in.OperatorName)
	return err
}

func insertRuleChange(ctx context.Context, tx *sql.Tx, ruleID string, from *int, to int, action, operator, note, changed string) error {
	summary, err := json.Marshal(map[string]any{"change_note": note, "action": action})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO rule_changes(rule_id,from_version,to_version,action,operator,changed_at,summary_json) VALUES(?,?,?,?,?,?,?)`, ruleID, from, to, action, operator, changed, string(summary))
	return err
}

func nullString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func normalizeLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	if limit > 200 {
		return 200
	}
	return limit
}

func ruleCorrupt(ruleID string, version int, err error) error {
	return fmt.Errorf("corrupt rule %s version %d: %w", ruleID, version, err)
}
