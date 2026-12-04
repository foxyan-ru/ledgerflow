// Package payment holds the core domain: payment records, the state machine,
// the Store contract and the orchestration Service.
package payment

import (
	"errors"
	"time"
)

type Status string

const (
	Created   Status = "created"   // row exists, provider not contacted yet
	Pending   Status = "pending"   // we are (or were) talking to the provider
	Unknown   Status = "unknown"   // provider outcome ambiguous (timeout / 5xx)
	Succeeded Status = "succeeded" // terminal
	Failed    Status = "failed"    // terminal
)

type Payment struct {
	ID             string    `json:"id"`
	MerchantID     string    `json:"merchant_id"`
	IdempotencyKey string    `json:"-"`
	RequestHash    string    `json:"-"`
	AmountMinor    int64     `json:"amount_minor"` // kobo for NGN: never use floats for money
	Currency       string    `json:"currency"`
	Status         Status    `json:"status"`
	Provider       string    `json:"provider"`
	ProviderRef    string    `json:"provider_ref,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// AuditEntry records every state change, including who/what caused it.
type AuditEntry struct {
	PaymentID string    `json:"payment_id"`
	From      Status    `json:"from"`
	To        Status    `json:"to"`
	Reason    string    `json:"reason"`
	At        time.Time `json:"at"`
}

// LedgerEntry is one side of a double-entry posting.
type LedgerEntry struct {
	PaymentID   string `json:"payment_id"`
	Account     string `json:"account"`
	Direction   string `json:"direction"` // "debit" | "credit"
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
}

type WebhookResult string

const (
	WebhookApplied   WebhookResult = "applied"   // first delivery, state changed
	WebhookDuplicate WebhookResult = "duplicate" // event ID already processed
	WebhookNoop      WebhookResult = "noop"      // new event ID, but payment already in that state
)

var (
	ErrNotFound            = errors.New("payment not found")
	ErrIdempotencyConflict = errors.New("idempotency key reused with a different request")
	ErrInvalidTransition   = errors.New("invalid state transition")
)

// LedgerFor returns the double-entry postings for a succeeded payment.
func LedgerFor(p Payment) []LedgerEntry {
	return []LedgerEntry{
		{PaymentID: p.ID, Account: "provider_clearing", Direction: "debit", AmountMinor: p.AmountMinor, Currency: p.Currency},
		{PaymentID: p.ID, Account: "merchant_receivable:" + p.MerchantID, Direction: "credit", AmountMinor: p.AmountMinor, Currency: p.Currency},
	}
}
