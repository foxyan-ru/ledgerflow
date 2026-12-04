package payment

import "context"

// Store is the persistence contract. Two implementations exist (memory and
// Postgres) and BOTH must pass storetest.Run, so behaviour cannot drift.
type Store interface {
	// CreateOrGet inserts p, or returns the existing payment for the same
	// (merchant, idempotency key). created=false means it was a replay.
	// Same key + different request hash => ErrIdempotencyConflict.
	CreateOrGet(ctx context.Context, p Payment) (out Payment, created bool, err error)

	Get(ctx context.Context, id string) (Payment, error)

	// Transition moves a payment to `to` atomically, writing an audit entry
	// (and ledger postings on success). Moving to the current status is a no-op.
	Transition(ctx context.Context, id string, to Status, reason, providerRef string) (Payment, error)

	// ApplyWebhook records the provider event ID and applies the transition in
	// ONE atomic step. If the transition is invalid, the event is NOT recorded.
	ApplyWebhook(ctx context.Context, provider, eventID, paymentID string, to Status, reason string) (Payment, WebhookResult, error)

	AuditLog(ctx context.Context, paymentID string) ([]AuditEntry, error)
	LedgerEntries(ctx context.Context, paymentID string) ([]LedgerEntry, error)
}
