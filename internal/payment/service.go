package payment

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/rainman456/ledgerflow/internal/provider"
)

type Service struct {
	store         Store
	provider      provider.Provider
	chargeTimeout time.Duration
	log           *slog.Logger
}

func NewService(store Store, p provider.Provider, chargeTimeout time.Duration, log *slog.Logger) *Service {
	return &Service{store: store, provider: p, chargeTimeout: chargeTimeout, log: log}
}

type CreateInput struct {
	MerchantID     string
	IdempotencyKey string
	AmountMinor    int64
	Currency       string
}

var ErrInvalidInput = errors.New("invalid input")

// CreatePayment is safe to call any number of times with the same
// (merchant, idempotency key): exactly one payment and one provider charge result.
func (s *Service) CreatePayment(ctx context.Context, in CreateInput) (p Payment, replayed bool, err error) {
	if in.MerchantID == "" || in.IdempotencyKey == "" || in.AmountMinor <= 0 || len(in.Currency) != 3 {
		return Payment{}, false, ErrInvalidInput
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s", in.MerchantID, in.AmountMinor, in.Currency)))
	id, err := newID("pay_")
	if err != nil {
		return Payment{}, false, err
	}
	p, created, err := s.store.CreateOrGet(ctx, Payment{
		ID: id, MerchantID: in.MerchantID, IdempotencyKey: in.IdempotencyKey,
		RequestHash: hex.EncodeToString(sum[:]), AmountMinor: in.AmountMinor,
		Currency: in.Currency, Provider: s.provider.Name(),
	})
	if err != nil {
		return Payment{}, false, err
	}
	if !created {
		return p, true, nil // replay: return the original result, never charge again
	}

	// Write-ahead: record the INTENT to call the provider before calling it.
	// If we crash after this line, a reconciler (Phase 2) finds the stuck pending row.
	if _, err = s.store.Transition(ctx, p.ID, Pending, "charge requested", ""); err != nil {
		return Payment{}, false, err
	}

	cctx, cancel := context.WithTimeout(ctx, s.chargeTimeout)
	defer cancel()
	resp, cerr := s.provider.Charge(cctx, provider.ChargeRequest{Reference: p.ID, AmountMinor: p.AmountMinor, Currency: p.Currency})

	// Use a fresh context so a cancelled client request can't stop us from recording the outcome.
	wctx, wcancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer wcancel()
	switch {
	case cerr == nil:
		p, err = s.store.Transition(wctx, p.ID, Pending, "provider accepted charge", resp.ProviderRef)
	case errors.Is(cerr, provider.ErrRejected):
		p, err = s.store.Transition(wctx, p.ID, Failed, "provider rejected charge", "")
	default: // timeout, 5xx, anything ambiguous: we do NOT guess
		s.log.Warn("provider outcome ambiguous", "payment_id", p.ID, "err", cerr)
		p, err = s.store.Transition(wctx, p.ID, Unknown, "provider outcome unknown: "+cerr.Error(), "")
	}
	return p, false, err
}

func (s *Service) Get(ctx context.Context, id string) (Payment, error) { return s.store.Get(ctx, id) }

func (s *Service) ApplyProviderEvent(ctx context.Context, providerName, eventID, paymentID string, to Status, reason string) (Payment, WebhookResult, error) {
	return s.store.ApplyWebhook(ctx, providerName, eventID, paymentID, to, reason)
}

func (s *Service) AuditLog(ctx context.Context, id string) ([]AuditEntry, error) {
	return s.store.AuditLog(ctx, id)
}

func (s *Service) LedgerEntries(ctx context.Context, id string) ([]LedgerEntry, error) {
	return s.store.LedgerEntries(ctx, id)
}

func newID(prefix string) (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}
