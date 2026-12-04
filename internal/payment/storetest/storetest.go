// Package storetest is a contract test-suite every payment.Store must pass.
package storetest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/rainman456/ledgerflow/internal/payment"
)

func newPayment(id, key, hash string) payment.Payment {
	return payment.Payment{ID: id, MerchantID: "m1", IdempotencyKey: key, RequestHash: hash, AmountMinor: 500000, Currency: "NGN", Provider: "simulator"}
}

// Run executes the suite. newStore must return a fresh, empty-enough store
// (tests use unique IDs so a shared database is fine).
func Run(t *testing.T, newStore func(t *testing.T) payment.Store) {
	ctx := context.Background()

	t.Run("same idempotency key concurrently creates exactly one payment", func(t *testing.T) {
		s := newStore(t)
		key := uniq("key")
		const n = 20
		var wg sync.WaitGroup
		ids := make([]string, n)
		createdCount := 0
		var mu sync.Mutex
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				p, created, err := s.CreateOrGet(ctx, newPayment(uniq(fmt.Sprintf("pay%d", i)), key, "h1"))
				if err != nil {
					t.Errorf("CreateOrGet: %v", err)
					return
				}
				mu.Lock()
				ids[i] = p.ID
				if created {
					createdCount++
				}
				mu.Unlock()
			}(i)
		}
		wg.Wait()
		if createdCount != 1 {
			t.Fatalf("created=%d, want exactly 1", createdCount)
		}
		for _, id := range ids {
			if id != ids[0] {
				t.Fatalf("callers saw different payment IDs: %v", ids)
			}
		}
	})

	t.Run("same key with different request is rejected", func(t *testing.T) {
		s := newStore(t)
		key := uniq("key")
		if _, _, err := s.CreateOrGet(ctx, newPayment(uniq("p"), key, "h1")); err != nil {
			t.Fatal(err)
		}
		_, _, err := s.CreateOrGet(ctx, newPayment(uniq("p"), key, "DIFFERENT"))
		if !errors.Is(err, payment.ErrIdempotencyConflict) {
			t.Fatalf("err=%v, want ErrIdempotencyConflict", err)
		}
	})

	t.Run("same webhook delivered many times concurrently yields one outcome", func(t *testing.T) {
		s := newStore(t)
		p := mustCreatePending(t, s)
		evt := uniq("evt")
		const n = 25
		var wg sync.WaitGroup
		var mu sync.Mutex
		results := map[payment.WebhookResult]int{}
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, res, err := s.ApplyWebhook(ctx, "sim", evt, p.ID, payment.Succeeded, "webhook")
				if err != nil {
					t.Errorf("ApplyWebhook: %v", err)
					return
				}
				mu.Lock()
				results[res]++
				mu.Unlock()
			}()
		}
		wg.Wait()
		if results[payment.WebhookApplied] != 1 || results[payment.WebhookDuplicate] != n-1 {
			t.Fatalf("results=%v, want 1 applied and %d duplicate", results, n-1)
		}
		got, _ := s.Get(ctx, p.ID)
		if got.Status != payment.Succeeded {
			t.Fatalf("status=%s", got.Status)
		}
		if l, _ := s.LedgerEntries(ctx, p.ID); len(l) != 2 {
			t.Fatalf("ledger entries=%d, want 2 (one debit, one credit)", len(l))
		}
		// created, created->pending, pending->succeeded
		if a, _ := s.AuditLog(ctx, p.ID); len(a) != 3 {
			t.Fatalf("audit entries=%d, want 3: %+v", len(a), a)
		}
	})

	t.Run("new event id for an already-final state is a no-op, not a second posting", func(t *testing.T) {
		s := newStore(t)
		p := mustCreatePending(t, s)
		if _, res, err := s.ApplyWebhook(ctx, "sim", uniq("e"), p.ID, payment.Succeeded, "w"); err != nil || res != payment.WebhookApplied {
			t.Fatalf("first: %v %v", res, err)
		}
		_, res, err := s.ApplyWebhook(ctx, "sim", uniq("e"), p.ID, payment.Succeeded, "w")
		if err != nil || res != payment.WebhookNoop {
			t.Fatalf("second: res=%v err=%v, want noop", res, err)
		}
		if l, _ := s.LedgerEntries(ctx, p.ID); len(l) != 2 {
			t.Fatalf("ledger entries=%d, want 2", len(l))
		}
	})

	t.Run("contradicting event is rejected and not recorded", func(t *testing.T) {
		s := newStore(t)
		p := mustCreatePending(t, s)
		_, _, _ = s.ApplyWebhook(ctx, "sim", uniq("e"), p.ID, payment.Succeeded, "w")
		evt := uniq("bad")
		for i := 0; i < 2; i++ { // second attempt must hit the same error, NOT "duplicate"
			_, _, err := s.ApplyWebhook(ctx, "sim", evt, p.ID, payment.Failed, "w")
			if !errors.Is(err, payment.ErrInvalidTransition) {
				t.Fatalf("attempt %d err=%v, want ErrInvalidTransition", i, err)
			}
		}
		if got, _ := s.Get(ctx, p.ID); got.Status != payment.Succeeded {
			t.Fatalf("status changed to %s", got.Status)
		}
	})

	t.Run("unknown payment can be resolved by a late webhook", func(t *testing.T) {
		s := newStore(t)
		p := mustCreatePending(t, s)
		if _, err := s.Transition(ctx, p.ID, payment.Unknown, "provider timeout", ""); err != nil {
			t.Fatal(err)
		}
		got, res, err := s.ApplyWebhook(ctx, "sim", uniq("e"), p.ID, payment.Succeeded, "late webhook")
		if err != nil || res != payment.WebhookApplied || got.Status != payment.Succeeded {
			t.Fatalf("got=%v res=%v err=%v", got.Status, res, err)
		}
	})

	t.Run("invalid transitions are refused", func(t *testing.T) {
		s := newStore(t)
		p, _, _ := s.CreateOrGet(ctx, newPayment(uniq("p"), uniq("k"), "h"))
		if _, err := s.Transition(ctx, p.ID, payment.Succeeded, "skip pending", ""); !errors.Is(err, payment.ErrInvalidTransition) {
			t.Fatalf("created->succeeded err=%v, want ErrInvalidTransition", err)
		}
	})
}

func mustCreatePending(t *testing.T, s payment.Store) payment.Payment {
	t.Helper()
	ctx := context.Background()
	p, _, err := s.CreateOrGet(ctx, newPayment(uniq("pay"), uniq("key"), "h"))
	if err != nil {
		t.Fatal(err)
	}
	p, err = s.Transition(ctx, p.ID, payment.Pending, "charge requested", "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

var (
	seqMu sync.Mutex
	seq   int
)

func uniq(prefix string) string {
	seqMu.Lock()
	defer seqMu.Unlock()
	seq++
	return fmt.Sprintf("%s_%d_%d", prefix, seq, nowNano())
}
