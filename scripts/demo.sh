#!/usr/bin/env bash
# Demo: replayed create request + the SAME webhook sent 5 times => ONE outcome.
set -euo pipefail
BASE=${BASE:-http://localhost:8080}
SECRET=${WEBHOOK_SECRET:-dev-secret-change-me}
MERCHANT=${MERCHANT:-merchant_demo}
KEY="demo-$(date +%s)"

echo "== 1. Create a payment (same Idempotency-Key sent twice)"
create() { curl -s -i -X POST "$BASE/v1/payments" -H "X-Merchant-ID: $MERCHANT" -H "Idempotency-Key: $KEY" \
  -d '{"amount_minor":500000,"currency":"NGN"}'; }
first=$(create); second=$(create)
ID=$(echo "$first" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p' | head -1)
echo "first call : $(echo "$first" | head -1 | tr -d '\r')   payment=$ID"
echo "second call: $(echo "$second" | head -1 | tr -d '\r')   $(echo "$second" | grep -i '^idempotent-replay' | tr -d '\r')"

echo; echo "== 2. Provider sends the same webhook 5 times"
BODY="{\"event_id\":\"evt_$KEY\",\"type\":\"charge.success\",\"reference\":\"$ID\"}"
for i in 1 2 3 4 5; do
  TS=$(date +%s)
  SIG=$(printf '%s.%s' "$TS" "$BODY" | openssl dgst -sha256 -hmac "$SECRET" -hex | sed 's/^.* //')
  printf 'delivery %s -> ' "$i"
  curl -s -X POST "$BASE/webhooks/simulator" -H "X-Signature: t=$TS,v1=$SIG" -d "$BODY"
done

echo; echo "== 3. Final state: one succeeded payment, exactly two ledger rows, full audit trail"
curl -s "$BASE/v1/payments/$ID" -H "X-Merchant-ID: $MERCHANT"
echo
