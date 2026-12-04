# LedgerFlow

An idempotent payment orchestration and transaction ledger service in Go.
It sits between an application and a payment provider (Paystack, Flutterwave, ...) and
guarantees that **the same request or webhook, delivered five times, produces one correct outcome.**

> Test mode / simulator only. No real customer funds are handled. This project is the *reliability layer*, not a consumer fintech app.

## Architecture

```mermaid
flowchart LR
    App[Your app] -->|POST /v1/payments<br/>Idempotency-Key| API[LedgerFlow API]
    API -->|Charge reference = payment ID| Prov[Provider adapter<br/>simulator or Paystack]
    Prov -.->|signed webhook| API
    API --> PG[(PostgreSQL<br/>payments, ledger, audit,<br/>webhook_events)]
    API -.->|Phase 2+| Bus[[Event bus]] -.-> Workers[Workers<br/>retry, reconcile, DLQ]
    API -.->|Phase 2+| Redis[(Redis)]
```

Solid lines exist today. Dotted lines are planned (see status).

## Quick start

```bash
make test                  # unit + HTTP tests, no database needed
make up                    # Postgres + API via Docker Compose
make demo                  # replay a request, send one webhook 5 times
make test-integration      # contract suite against real PostgreSQL
make run                   # API on :8080 with in-memory store (no Docker)
```

## API

| Method | Path | Notes |
|---|---|---|
| POST | `/v1/payments` | Headers: `X-Merchant-ID`, `Idempotency-Key` (required). Body: `{"amount_minor":500000,"currency":"NGN"}`. `201` new, `200` + `Idempotent-Replay: true` on replay, `422` if the key is reused with a different body |
| GET | `/v1/payments/{id}` | Returns the payment with `ledger_entries` and `audit_log`. Other merchants get `404` |
| POST | `/webhooks/{provider}` | Requires `X-Signature: t=<unix>,v1=<hmac>`. Returns `applied`, `duplicate` or `noop` |
| GET | `/healthz` | Liveness |

`X-Merchant-ID` is a placeholder for real authentication (Phase 4).

## How correctness is achieved

- **Idempotent create:** `UNIQUE (merchant_id, idempotency_key)`; a replay returns the original payment and never calls the provider again. The provider is also given our payment ID as its `reference`, so even a retried charge cannot double-charge.
- **Idempotent webhooks:** `PRIMARY KEY (provider, event_id)` in `webhook_events`, inserted in the same transaction as the state change.
- **State machine:** `created -> pending -> succeeded | failed | unknown`; `unknown -> succeeded | failed`. Terminal states never change. Invalid moves are rejected and not recorded.
- **Ambiguity is explicit:** a provider timeout or 5xx becomes `unknown`, never a guessed `failed`.
- **Write-ahead intent:** the payment is marked `pending` *before* the provider is called, so a crash leaves evidence for a reconciler to find.
- **Ledger:** two double-entry rows per succeeded payment, protected by `UNIQUE (payment_id, direction)`. Money is stored as integer minor units.

## Status (honest)

| Phase | Scope | Status |
|---|---|---|
| 1 | Idempotency, state machine, signed webhooks, audit log, Postgres schema | Implemented and tested |
| 2 | Retries with backoff, outbox, DLQ, reconciler, circuit breaker, rate limiter | Not started (provider simulator exists in-process) |
| 3 | Benchmarks, pprof, load tests | Not started |
| 4 | RBAC, real auth, threat model hardening, scanning | Partial: HMAC + replay window + key rotation + no ID enumeration |
| 5 | Event pipeline and analytics | Not started |
| 6 | Public release assets | Docs skeletons in `docs/` |

## Measurements

Not measured yet. Run the load tests, then publish real numbers in `docs/benchmarks.md`. Never invent values.

## Docs

- [Phase 1 design](docs/design-phase1.md)
- [Failure scenarios](docs/failure-scenarios.md)
- [Threat model](docs/threat-model.md)
- [Benchmarks](docs/benchmarks.md)

## Layout

```
cmd/api/                 entrypoint, config, graceful shutdown
internal/payment/        domain, state machine, Store interface, memory + Postgres stores, service
internal/payment/storetest/  contract tests every store must pass
internal/provider/       adapter interface + failure-injecting simulator
internal/webhook/        HMAC signature sign/verify
internal/httpapi/        handlers
internal/db/             connection + embedded migrations
migrations/              SQL schema
```
