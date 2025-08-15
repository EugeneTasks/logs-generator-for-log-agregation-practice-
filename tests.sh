#!/usr/bin/env bash
set -euo pipefail

EMULATOR_URL="${EMULATOR_URL:-http://localhost:8083}"
have() { command -v "$1" >/dev/null 2>&1; }
have jq || { echo "Need jq"; exit 1; }
have uuidgen || { echo "Need uuidgen"; exit 1; }

pass() { echo "PASS: $*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }

json_post() {
  local body="$1"
  curl -sS -D /tmp/h.$$ -H 'Content-Type: application/json' -d "$body" "$EMULATOR_URL/v1/run"
}

# 1) Health
HEALTH=$(curl -sS "$EMULATOR_URL/v1/health")
echo "$HEALTH" | jq -e '.status=="ok" and .service=="emulator"' >/dev/null || fail "health"
pass "health"

# 2) X-Request-ID propagation
RID=$(uuidgen)
RESP=$(curl -sS -D /tmp/h_rid.$$ -H "X-Request-ID: $RID" -H 'Content-Type: application/json' -d '{"mode":"sequential"}' "$EMULATOR_URL/v1/run")
echo "$RESP" | jq -e --arg rid "$RID" '.ok==true and .request_id==$rid' >/dev/null || fail "X-Request-ID in body"
grep -qi "^X-Request-ID: $RID" /tmp/h_rid.$$ || fail "X-Request-ID header"
pass "X-Request-ID"

# 3) Sequential default steps
RESP=$(json_post '{"mode":"sequential","delay_ms":10}')
echo "$RESP" | jq -e '.ok==true and (.results|length)>=1' >/dev/null || fail "sequential"
pass "sequential"

# 4) Parallel subset
RESP=$(json_post '{"mode":"parallel","steps":["python","java"],"payload":{"x":1}}')
echo "$RESP" | jq -e '.ok==true and (.results|length)==2' >/dev/null || fail "parallel subset"
pass "parallel subset"

# 5) Invalid steps -> 400
CODE=$(curl -sS -o /tmp/badsteps.$$ -w '%{http_code}' -H 'Content-Type: application/json' -d '{"mode":"parallel","steps":["rust"]}' "$EMULATOR_URL/v1/run")
test "$CODE" = "400" || fail "invalid steps -> 400"
pass "invalid steps -> 400"

# 6) Upstream timeout (single step -> expect 502)
CODE=$(curl -sS -o /tmp/timeout.$$ -w '%{http_code}' -H 'Content-Type: application/json' -d '{"mode":"sequential","steps":["python"],"delay_ms":6000}' "$EMULATOR_URL/v1/run" || true)
test "$CODE" = "502" || fail "timeout -> 502 on single step"
jq -e '.results[0].status==599 and .results[0].error.code=="UPSTREAM_TIMEOUT"' </tmp/timeout.$$ >/dev/null || fail "timeout result shape"
pass "upstream timeout (single step)"

# 7) Body limit >1MiB -> 400
python3 - <<'PY' | tee /tmp/big.json >/dev/null
import json
print(json.dumps({"mode":"sequential","payload":{"blob":"a"*1200000}}))
PY
CODE=$(curl -sS -o /tmp/bigresp.$$ -w '%{http_code}' -H 'Content-Type: application/json' --data-binary @/tmp/big.json "$EMULATOR_URL/v1/run" || true)
test "$CODE" = "400" || fail "body limit 400"
pass "body limit 400"

echo "All checks passed."
