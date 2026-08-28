#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TEMP_DIR="$(mktemp -d)"
PID=""
BASE_URL="http://127.0.0.1:8080"
LOG_FILE="$TEMP_DIR/router.log"
DB_FILE="$TEMP_DIR/router.db"
BIN_FILE="$TEMP_DIR/router"

cleanup() {
  if [[ -n "$PID" ]] && kill -0 "$PID" 2>/dev/null; then
    kill "$PID" 2>/dev/null || true
    wait "$PID" 2>/dev/null || true
  fi
  rm -rf "$TEMP_DIR"
}
trap cleanup EXIT INT TERM

command -v curl >/dev/null || { echo "curl is required" >&2; exit 1; }
command -v python3 >/dev/null || { echo "python3 is required" >&2; exit 1; }

GO_ROOT="$(go env GOROOT)"
GO_BIN="$GO_ROOT/bin/go"
export GOCACHE="$TEMP_DIR/go-cache"
cd "$ROOT_DIR"
"$GO_BIN" build -o "$BIN_FILE" ./cmd/router

start_service() {
  ROUTER_DB_PATH="$DB_FILE" ROUTER_MAINTENANCE_INTERVAL=30m "$BIN_FILE" >"$LOG_FILE" 2>&1 &
  PID=$!
  for _ in $(seq 1 80); do
    if ! kill -0 "$PID" 2>/dev/null; then
      echo "service exited during startup" >&2
      cat "$LOG_FILE" >&2
      exit 1
    fi
    if curl -fsS "$BASE_URL/healthz" >/dev/null 2>&1 && kill -0 "$PID" 2>/dev/null; then
      return 0
    fi
    sleep 0.125
  done
  echo "health check timed out" >&2
  cat "$LOG_FILE" >&2
  exit 1
}

stop_service() {
  if [[ -n "$PID" ]] && kill -0 "$PID" 2>/dev/null; then
    kill "$PID"
    wait "$PID"
  fi
  PID=""
}

assert_json() {
  local json="$1"
  local expression="$2"
  local label="$3"
  if ! python3 -c 'import json, sys
j = json.load(sys.stdin)
allowed = {
    "j": j,
    "isinstance": isinstance,
    "len": len,
    "str": str,
    "int": int,
    "float": float,
    "bool": bool,
    "dict": dict,
    "list": list,
}
sys.exit(0 if eval(sys.argv[1], {"__builtins__": {}}, allowed) else 1)' "$expression" <<<"$json"; then
    echo "assertion failed: $label" >&2
    python3 -m json.tool <<<"$json" >&2 || printf '%s\n' "$json" >&2
    exit 1
  fi
}

json_value() {
  local json="$1"
  local expression="$2"
  python3 -c 'import json, sys
j = json.load(sys.stdin)
print(eval(sys.argv[1], {"__builtins__": {}}, {"j": j}))' "$expression" <<<"$json"
}

start_service

HEALTH="$(curl -fsS "$BASE_URL/healthz")"
assert_json "$HEALTH" 'isinstance(j.get("request_id"), str)' 'health request_id is string'
assert_json "$HEALTH" 'j.get("data", {}).get("status") == "ok"' 'page health status'
assert_json "$HEALTH" 'j.get("data", {}).get("database") == "ok"' 'page database status'
assert_json "$HEALTH" 'isinstance(j.get("data", {}).get("schema_version"), (int, float)) and j["data"]["schema_version"] >= 1' 'page schema version'
test -s "$DB_FILE"

PAGE="$(curl -fsS "$BASE_URL/")"
grep -q '冷链事件分流器' <<<"$PAGE"
SCRIPT="$(curl -fsS "$BASE_URL/app.js")"
grep -q 'health.schema_version' <<<"$SCRIPT"
grep -q 'data.items' <<<"$SCRIPT"
grep -q 'result.decision_snapshot' <<<"$SCRIPT"

THRESHOLD="$(curl -fsS -X POST "$BASE_URL/v1/rules" -H 'Content-Type: application/json' -d '{"kind":"threshold","site_selector":"shanghai-01","device_type_selector":"reefer","metric":"temperature","operator":"gte","value":8,"priority":200,"channel":"urgent-temperature","operator_name":"smoke-admin","change_note":"smoke threshold"}')"
assert_json "$THRESHOLD" 'isinstance(j.get("data", {}).get("rule_id"), str) and len(j["data"]["rule_id"]) > 0' 'page rule_id'
assert_json "$THRESHOLD" 'j.get("data", {}).get("version") == 1' 'page rule version'
assert_json "$THRESHOLD" 'j.get("data", {}).get("enabled") is True' 'page rule enabled'
assert_json "$THRESHOLD" 'isinstance(j.get("data", {}).get("created_at"), str) and len(j["data"]["created_at"]) > 0' 'page created_at'
RULE_ID="$(json_value "$THRESHOLD" 'j["data"]["rule_id"]')"
RULE_VERSION="$(json_value "$THRESHOLD" 'j["data"]["version"]')"

DEFAULT_RULE="$(curl -fsS -X POST "$BASE_URL/v1/rules" -H 'Content-Type: application/json' -d '{"kind":"default","site_selector":"*","device_type_selector":"*","priority":10,"channel":"default-operations","operator_name":"smoke-admin","change_note":"smoke default"}')"
assert_json "$DEFAULT_RULE" 'j.get("data", {}).get("kind") == "default" and isinstance(j["data"].get("channel"), str)' 'default rule response'

NOW="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
EVENT_BODY="$(printf '{"event_id":"smoke-threshold-001","occurred_at":"%s","site_id":"shanghai-01","device_id":"sensor-001","device_type":"reefer","event_type":"telemetry","metric":"temperature","value":8,"unit":"C"}' "$NOW")"
ROUTED="$(curl -fsS -X POST "$BASE_URL/v1/events" -H 'Content-Type: application/json' -d "$EVENT_BODY")"
assert_json "$ROUTED" 'j.get("data", {}).get("event_id") == "smoke-threshold-001"' 'page event_id'
assert_json "$ROUTED" 'j.get("data", {}).get("outcome") == "ROUTED"' 'page event outcome'
assert_json "$ROUTED" 'j.get("data", {}).get("channel") == "urgent-temperature"' 'threshold channel'
assert_json "$ROUTED" 'isinstance(j.get("data", {}).get("rule_id"), str) and len(j["data"]["rule_id"]) > 0' 'page result rule_id'
assert_json "$ROUTED" 'j.get("data", {}).get("rule_version") == 1' 'page result rule_version'
assert_json "$ROUTED" 'j.get("data", {}).get("duplicate") is False' 'first event duplicate false'
assert_json "$ROUTED" 'j.get("data", {}).get("payload_mismatch") is False' 'page payload_mismatch'
assert_json "$ROUTED" 'isinstance(j.get("data", {}).get("reason"), str) and len(j["data"]["reason"]) > 0' 'page route reason'
assert_json "$ROUTED" 'j.get("data", {}).get("decision_snapshot", {}).get("used_default") is False' 'page decision used_default'

DUPLICATE="$(curl -fsS -X POST "$BASE_URL/v1/events" -H 'Content-Type: application/json' -d "$EVENT_BODY")"
assert_json "$DUPLICATE" "j.get(\"data\", {}).get(\"duplicate\") is True and j[\"data\"].get(\"payload_mismatch\") is False and j[\"data\"].get(\"rule_version\") == $RULE_VERSION" 'duplicate returns original version'

DEFAULT_BODY="$(printf '{"event_id":"smoke-default-001","occurred_at":"%s","site_id":"shanghai-01","device_id":"humidity-001","device_type":"reefer","event_type":"telemetry","metric":"humidity","value":55,"unit":"%%RH"}' "$NOW")"
DEFAULT_EVENT="$(curl -fsS -X POST "$BASE_URL/v1/events" -H 'Content-Type: application/json' -d "$DEFAULT_BODY")"
assert_json "$DEFAULT_EVENT" 'j.get("data", {}).get("channel") == "default-operations" and j["data"].get("reason_code") == "DEFAULT_FALLBACK" and j["data"].get("decision_snapshot", {}).get("used_default") is True' 'default fallback'

DETAIL="$(curl -fsS "$BASE_URL/v1/results/smoke-threshold-001")"
assert_json "$DETAIL" 'isinstance(j.get("data", {}).get("event"), dict)' 'page detail event object'
assert_json "$DETAIL" 'isinstance(j["data"]["event"].get("site_id"), str)' 'page detail site_id'
assert_json "$DETAIL" 'isinstance(j["data"]["event"].get("device_id"), str)' 'page detail device_id'
assert_json "$DETAIL" 'isinstance(j["data"]["event"].get("metric"), str)' 'page detail metric'
assert_json "$DETAIL" 'isinstance(j["data"]["event"].get("value"), (int, float))' 'page detail value'
assert_json "$DETAIL" 'isinstance(j.get("data", {}).get("result"), dict)' 'page detail result object'
assert_json "$DETAIL" 'j["data"]["result"].get("outcome") == "ROUTED" and isinstance(j["data"]["result"].get("decision_snapshot"), dict)' 'page immutable result'

LIST="$(curl -fsS "$BASE_URL/v1/results?site_id=shanghai-01&limit=20")"
assert_json "$LIST" 'isinstance(j.get("data", {}).get("items"), list) and len(j["data"]["items"]) == 2' 'page result list items'
assert_json "$LIST" 'isinstance(j.get("data", {}).get("next_cursor"), str)' 'page result next cursor'

VERSIONS="$(curl -fsS "$BASE_URL/v1/rules/$RULE_ID/versions")"
assert_json "$VERSIONS" 'isinstance(j.get("data", {}).get("items"), list) and len(j["data"]["items"]) == 1 and j["data"]["items"][0].get("version") == 1' 'page versions array'

HISTORY="$(curl -fsS "$BASE_URL/v1/history/rules?limit=20")"
assert_json "$HISTORY" 'isinstance(j.get("data", {}).get("items"), list) and len(j["data"]["items"]) == 2' 'page history items'
assert_json "$HISTORY" 'isinstance(j["data"]["items"][0].get("operator_name"), str)' 'page history operator_name'
assert_json "$HISTORY" 'isinstance(j["data"]["items"][0].get("summary", {}).get("change_note"), str)' 'page history change note'

stop_service
start_service

PERSISTED="$(curl -fsS "$BASE_URL/v1/results/smoke-threshold-001")"
assert_json "$PERSISTED" "j.get(\"data\", {}).get(\"event\", {}).get(\"event_id\") == \"smoke-threshold-001\" and j[\"data\"].get(\"result\", {}).get(\"rule_id\") == \"$RULE_ID\" and j[\"data\"][\"result\"].get(\"rule_version\") == 1" 'result survives restart'
PERSISTED_VERSIONS="$(curl -fsS "$BASE_URL/v1/rules/$RULE_ID/versions")"
assert_json "$PERSISTED_VERSIONS" 'len(j.get("data", {}).get("items", [])) == 1 and j["data"]["items"][0].get("version") == 1' 'rule history survives restart'

echo "RunSmoke PASS: health, page fields, routing, idempotency, fallback, history and restart persistence verified"
