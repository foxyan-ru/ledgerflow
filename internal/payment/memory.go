package payment

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// MemoryStore is for tests and zero-dependency local runs. Data is lost on exit.
type MemoryStore struct {
	mu       sync.Mutex
	payments map[string]*Payment
	byKey    map[string]string
	webhooks map[string]struct{}
	audit    map[string][]AuditEntry
	ledger   map[string][]LedgerEntry
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		payments: map[string]*Payment{},
		byKey:    map[string]string{},
		webhooks: map[string]struct{}{},
		audit:    map[string][]AuditEntry{},
		ledger:   map[string][]LedgerEntry{},
	}
}

func (m *MemoryStore) CreateOrGet(_ context.Context, p Payment) (Payment, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := p.MerchantID + "|" + p.IdempotencyKey
	if id, ok := m.byKey[key]; ok {
		existing := m.payments[id]
		if existing.RequestHash != p.RequestHash {
			return Payment{}, false, ErrIdempotencyConflict
		}
		return *existing, false, nil
	}
	now := time.Now().UTC()
	p.Status, p.CreatedAt, p.UpdatedAt = Created, now, now
	cp := p
	m.payments[p.ID] = &cp
	m.byKey[key] = p.ID
	m.audit[p.ID] = append(m.audit[p.ID], AuditEntry{PaymentID: p.ID, To: Created, Reason: "payment created", At: now})
	return cp, true, nil
}

func (m *MemoryStore) Get(_ context.Context, id string) (Payment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.payments[id]
	if !ok {
		return Payment{}, ErrNotFound
	}
	return *p, nil
}

func (m *MemoryStore) Transition(_ context.Context, id string, to Status, reason, ref string) (Payment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.payments[id]
	if !ok {
		return Payment{}, ErrNotFound
	}
	if _, err := m.transitionLocked(p, to, reason, ref); err != nil {
		return Payment{}, err
	}
	return *p, nil
}

func (m *MemoryStore) ApplyWebhook(_ context.Context, provider, eventID, paymentID string, to Status, reason string) (Payment, WebhookResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.payments[paymentID]
	if !ok {
		return Payment{}, "", ErrNotFound
	}
	evKey := provider + "|" + eventID
	if _, seen := m.webhooks[evKey]; seen {
		return *p, WebhookDuplicate, nil
	}
	changed, err := m.transitionLocked(p, to, reason, "")
	if err != nil {
		return Payment{}, "", err // event NOT recorded, so a corrected retry can still be processed
	}
	m.webhooks[evKey] = struct{}{}
	if changed {
		return *p, WebhookApplied, nil
	}
	return *p, WebhookNoop, nil
}

func (m *MemoryStore) transitionLocked(p *Payment, to Status, reason, ref string) (bool, error) {
	if p.Status == to {
		if ref != "" && p.ProviderRef == "" {
			p.ProviderRef = ref
		}
		return false, nil
	}
	if !CanTransition(p.Status, to) {
		return false, fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, p.Status, to)
	}
	from, now := p.Status, time.Now().UTC()
	p.Status, p.UpdatedAt = to, now
	if ref != "" {
		p.ProviderRef = ref
	}
	m.audit[p.ID] = append(m.audit[p.ID], AuditEntry{PaymentID: p.ID, From: from, To: to, Reason: reason, At: now})
	if to == Succeeded {
		m.ledger[p.ID] = LedgerFor(*p)
	}
	return true, nil
}

func (m *MemoryStore) AuditLog(_ context.Context, id string) ([]AuditEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]AuditEntry(nil), m.audit[id]...), nil
}

func (m *MemoryStore) LedgerEntries(_ context.Context, id string) ([]LedgerEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]LedgerEntry(nil), m.ledger[id]...), nil
}
