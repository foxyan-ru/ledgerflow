# Failure scenarios

Fill each row from a real test run. Leave "not tested" until you have evidence.

| # | Scenario | What failed | What the system did | Transaction correct? | Data lost? | How an operator detects it | Status |
|---|---|---|---|---|---|---|---|
| 1 | Provider accepts payment but our service times out | | Expected: payment `unknown`, later resolved by webhook/reconciler | | | | Partly covered by `TestCreatePaymentOutcomes` |
| 2 | Webhook arrives before the API response | | Expected: payment already `pending` (write-ahead), webhook applies | | | | not tested |
| 3 | Webhook arrives multiple times | | Duplicates ignored via `webhook_events` | yes | none | | Covered by contract suite (memory + PostgreSQL) |
| 4 | PostgreSQL temporarily unavailable | | | | | | not tested |
| 5 | Worker crashes halfway through processing | | | | | | needs Phase 2 workers |
| 6 | Redis unavailable | | | | | | needs Phase 2 Redis |
| 7 | Provider returns delayed success after several retries | | | | | | needs Phase 2 retries |

Inject provider failures locally with `PROVIDER_TIMEOUT_RATE`, `PROVIDER_5XX_RATE` and `PROVIDER_REJECT_RATE`.
