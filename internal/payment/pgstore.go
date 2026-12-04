package payment

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// PGStore is the PostgreSQL implementation. Correctness rests on database
// constraints (UNIQUE keys) and row locks, not on application-level checks.
type PGStore struct{ db *sql.DB }

func NewPGStore(db *sql.DB) *PGStore { return &PGStore{db: db} }

const paymentCols = `id, merchant_id, idempotency_key, request_hash, amount_minor, currency, status, provider, COALESCE(provider_ref,''), created_at, updated_at`

type rowScanner interface{ Scan(dest ...any) error }

func scanPayment(r rowScanner) (Payment, error) {
	var p Payment
	var st string
	err := r.Scan(&p.ID, &p.MerchantID, &p.IdempotencyKey, &p.RequestHash, &p.AmountMinor, &p.Currency, &st, &p.Provider, &p.ProviderRef, &p.CreatedAt, &p.UpdatedAt)
	p.Status = Status(st)
	return p, err
}

func (s *PGStore) CreateOrGet(ctx context.Context, p Payment) (Payment, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Payment{}, false, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `
		INSERT INTO payments (id, merchant_id, idempotency_key, request_hash, amount_minor, currency, status, provider)
		VALUES ($1,$2,$3,$4,$5,$6,'created',$7)
		ON CONFLICT (merchant_id, idempotency_key) DO NOTHING`,
		p.ID, p.MerchantID, p.IdempotencyKey, p.RequestHash, p.AmountMinor, p.Currency, p.Provider)
	if err != nil {
		return Payment{}, false, err
	}
	n, _ := res.RowsAffected()
	if n == 1 {
		if _, err = tx.ExecContext(ctx, `INSERT INTO payment_audit (payment_id, from_status, to_status, reason) VALUES ($1,'','created','payment created')`, p.ID); err != nil {
			return Payment{}, false, err
		}
		out, err := scanPayment(tx.QueryRowContext(ctx, `SELECT `+paymentCols+` FROM payments WHERE id=$1`, p.ID))
		if err != nil {
			return Payment{}, false, err
		}
		return out, true, tx.Commit()
	}
	existing, err := scanPayment(tx.QueryRowContext(ctx, `SELECT `+paymentCols+` FROM payments WHERE merchant_id=$1 AND idempotency_key=$2`, p.MerchantID, p.IdempotencyKey))
	if err != nil {
		return Payment{}, false, err
	}
	if existing.RequestHash != p.RequestHash {
		return Payment{}, false, ErrIdempotencyConflict
	}
	return existing, false, tx.Commit()
}

func (s *PGStore) Get(ctx context.Context, id string) (Payment, error) {
	p, err := scanPayment(s.db.QueryRowContext(ctx, `SELECT `+paymentCols+` FROM payments WHERE id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Payment{}, ErrNotFound
	}
	return p, err
}

func (s *PGStore) Transition(ctx context.Context, id string, to Status, reason, ref string) (Payment, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Payment{}, err
	}
	defer tx.Rollback()
	p, _, err := s.transitionTx(ctx, tx, id, to, reason, ref)
	if err != nil {
		return Payment{}, err
	}
	return p, tx.Commit()
}

func (s *PGStore) ApplyWebhook(ctx context.Context, provider, eventID, paymentID string, to Status, reason string) (Payment, WebhookResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Payment{}, "", err
	}
	defer tx.Rollback()

	// The PRIMARY KEY (provider, event_id) is what makes duplicates harmless:
	// concurrent copies queue on this insert; only one gets rows_affected = 1.
	res, err := tx.ExecContext(ctx, `
		INSERT INTO webhook_events (provider, event_id, payment_id) VALUES ($1,$2,$3)
		ON CONFLICT (provider, event_id) DO NOTHING`, provider, eventID, paymentID)
	if err != nil {
		return Payment{}, "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		_ = tx.Rollback()
		p, err := s.Get(ctx, paymentID)
		return p, WebhookDuplicate, err
	}
	p, changed, err := s.transitionTx(ctx, tx, paymentID, to, reason, "")
	if err != nil {
		return Payment{}, "", err // tx rolls back: the event row vanishes, so a retry can succeed later
	}
	if err = tx.Commit(); err != nil {
		return Payment{}, "", err
	}
	if changed {
		return p, WebhookApplied, nil
	}
	return p, WebhookNoop, nil
}

// transitionTx locks the payment row, validates the move, then writes the new
// status + audit row + (on success) ledger postings, all inside the caller's tx.
func (s *PGStore) transitionTx(ctx context.Context, tx *sql.Tx, id string, to Status, reason, ref string) (Payment, bool, error) {
	p, err := scanPayment(tx.QueryRowContext(ctx, `SELECT `+paymentCols+` FROM payments WHERE id=$1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Payment{}, false, ErrNotFound
	}
	if err != nil {
		return Payment{}, false, err
	}
	if p.Status == to {
		if ref != "" && p.ProviderRef == "" {
			if _, err = tx.ExecContext(ctx, `UPDATE payments SET provider_ref=$2, updated_at=now() WHERE id=$1`, id, ref); err != nil {
				return Payment{}, false, err
			}
			p.ProviderRef = ref
		}
		return p, false, nil
	}
	if !CanTransition(p.Status, to) {
		return Payment{}, false, fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, p.Status, to)
	}
	from := p.Status
	if _, err = tx.ExecContext(ctx, `
		UPDATE payments SET status=$2, provider_ref=COALESCE(NULLIF($3,''), provider_ref), updated_at=now() WHERE id=$1`, id, string(to), ref); err != nil {
		return Payment{}, false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO payment_audit (payment_id, from_status, to_status, reason) VALUES ($1,$2,$3,$4)`, id, string(from), string(to), reason); err != nil {
		return Payment{}, false, err
	}
	p.Status, p.UpdatedAt = to, time.Now().UTC()
	if ref != "" {
		p.ProviderRef = ref
	}
	if to == Succeeded {
		for _, e := range LedgerFor(p) {
			// UNIQUE (payment_id, direction) guarantees at most one posting per side.
			if _, err = tx.ExecContext(ctx, `
				INSERT INTO ledger_entries (payment_id, account, direction, amount_minor, currency)
				VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, e.PaymentID, e.Account, e.Direction, e.AmountMinor, e.Currency); err != nil {
				return Payment{}, false, err
			}
		}
	}
	return p, true, nil
}

func (s *PGStore) AuditLog(ctx context.Context, id string) ([]AuditEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT payment_id, from_status, to_status, reason, created_at FROM payment_audit WHERE payment_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var f, t string
		if err := rows.Scan(&e.PaymentID, &f, &t, &e.Reason, &e.At); err != nil {
			return nil, err
		}
		e.From, e.To = Status(f), Status(t)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *PGStore) LedgerEntries(ctx context.Context, id string) ([]LedgerEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT payment_id, account, direction, amount_minor, currency FROM ledger_entries WHERE payment_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LedgerEntry
	for rows.Next() {
		var e LedgerEntry
		if err := rows.Scan(&e.PaymentID, &e.Account, &e.Direction, &e.AmountMinor, &e.Currency); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
