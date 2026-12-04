-- Money is stored as integer minor units (kobo), never floats.
CREATE TABLE payments (
    id              TEXT PRIMARY KEY,
    merchant_id     TEXT        NOT NULL,
    idempotency_key TEXT        NOT NULL,
    request_hash    TEXT        NOT NULL,
    amount_minor    BIGINT      NOT NULL CHECK (amount_minor > 0),
    currency        CHAR(3)     NOT NULL,
    status          TEXT        NOT NULL CHECK (status IN ('created','pending','unknown','succeeded','failed')),
    provider        TEXT        NOT NULL,
    provider_ref    TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- The idempotency guarantee lives HERE, enforced by the database.
    UNIQUE (merchant_id, idempotency_key)
);

-- Append-only: one row per state change.
CREATE TABLE payment_audit (
    id          BIGSERIAL PRIMARY KEY,
    payment_id  TEXT        NOT NULL REFERENCES payments(id),
    from_status TEXT        NOT NULL,
    to_status   TEXT        NOT NULL,
    reason      TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX payment_audit_payment_idx ON payment_audit (payment_id, id);

-- Every provider event we have processed. The primary key makes duplicates harmless.
CREATE TABLE webhook_events (
    provider    TEXT        NOT NULL,
    event_id    TEXT        NOT NULL,
    payment_id  TEXT        NOT NULL REFERENCES payments(id),
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, event_id)
);

-- Double-entry postings, written only when a payment succeeds.
CREATE TABLE ledger_entries (
    id           BIGSERIAL PRIMARY KEY,
    payment_id   TEXT        NOT NULL REFERENCES payments(id),
    account      TEXT        NOT NULL,
    direction    TEXT        NOT NULL CHECK (direction IN ('debit','credit')),
    amount_minor BIGINT      NOT NULL CHECK (amount_minor > 0),
    currency     CHAR(3)     NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (payment_id, direction)
);
