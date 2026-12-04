package payment_test

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rainman456/ledgerflow/internal/payment"
	"github.com/rainman456/ledgerflow/internal/provider"
)

type fakeProvider struct {
	calls atomic.Int32
	err   error
}

func (f *fakeProvider) Name() string { return "fake" }
func (f *fakeProvider) Charge(_ context.Context, r provider.ChargeRequest) (provider.ChargeResponse, error) {
	f.calls.Add(1)
	if f.err != nil {
		return provider.ChargeResponse{}, f.err
	}
	return provider.ChargeResponse{ProviderRef: "ref_" + r.Reference}, nil
}

func newSvc(p provider.Provider) *payment.Service {
	return payment.NewService(payment.NewMemoryStore(), p, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

var in = payment.CreateInput{MerchantID: "m1", IdempotencyKey: "k1", AmountMinor: 100000, Currency: "NGN"}

func TestCreatePaymentOutcomes(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want payment.Status
	}{
		{"accepted stays pending until webhook", nil, payment.Pending},
		{"rejected is failed", provider.ErrRejected, payment.Failed},
		{"timeout is unknown, never guessed", provider.ErrTimeout, payment.Unknown},
		{"5xx is unknown, never guessed", provider.ErrUnavailable, payment.Unknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, replayed, err := newSvc(&fakeProvider{err: c.err}).CreatePayment(context.Background(), in)
			if err != nil || replayed || p.Status != c.want {
				t.Fatalf("status=%s replayed=%v err=%v, want %s", p.Status, replayed, err, c.want)
			}
		})
	}
}

func TestReplayNeverChargesTwice(t *testing.T) {
	fp := &fakeProvider{}
	svc := newSvc(fp)
	first, _, _ := svc.CreatePayment(context.Background(), in)
	for i := 0; i < 5; i++ {
		again, replayed, err := svc.CreatePayment(context.Background(), in)
		if err != nil || !replayed || again.ID != first.ID {
			t.Fatalf("replay %d: id=%s replayed=%v err=%v", i, again.ID, replayed, err)
		}
	}
	if n := fp.calls.Load(); n != 1 {
		t.Fatalf("provider charged %d times, want 1", n)
	}
}

func TestInputValidation(t *testing.T) {
	bad := in
	bad.AmountMinor = 0
	if _, _, err := newSvc(&fakeProvider{}).CreatePayment(context.Background(), bad); err != payment.ErrInvalidInput {
		t.Fatalf("err=%v, want ErrInvalidInput", err)
	}
}
