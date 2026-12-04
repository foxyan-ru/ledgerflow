# Phase 1 design: transaction correctness

## Why idempotency is necessary
Networks fail after the work is done. A client that times out cannot tell "never processed" from "processed, reply lost", so it retries. Providers also deliver webhooks at-least-once. Without idempotency, each retry or redelivery can create a second charge or a second ledger posting.

## How keys are generated and stored
- Clients choose the `Idempotency-Key` (any unique string per logical operation, e.g. a UUID per checkout attempt).
- Stored in `payments(merchant_id, idempotency_key)` with a UNIQUE constraint, plus a hash of the request body.
- Same key + same body: return the original payment. Same key + different body: `422`.
- Webhooks are deduplicated by the provider's `event_id` in `webhook_events` (PRIMARY KEY).
- TODO: decide key retention/expiry (currently kept forever).

## What happens when the provider times out
The payment becomes `unknown`, not `failed`. We do not retry blindly, because the provider may have processed the charge. Resolution paths: a late webhook (works today) or a reconciliation worker that queries the provider (Phase 2). The provider call uses our payment ID as its `reference`, so a safe retry cannot create a second charge.

## How invalid transitions are prevented
`allowed` map in `internal/payment/state.go` is the only rulebook. The store checks it while holding a row lock (`SELECT ... FOR UPDATE`). A rejected webhook is *not* recorded, so a corrected retry can still be processed.

## Guaranteed
- One payment per (merchant, idempotency key), even under concurrent requests.
- One state outcome and one pair of ledger rows per payment, even under concurrent duplicate webhooks.
- Every state change has an audit row, written in the same transaction.

## Not guaranteed (yet)
- Recovery if the process crashes between marking `pending` and calling the provider (needs the Phase 2 reconciler).
- Ordering of out-of-order events beyond what the state machine allows.
- Real authentication; `X-Merchant-ID` is a placeholder.
- Behaviour under PostgreSQL or Redis outage (Phase 2 scenarios).
