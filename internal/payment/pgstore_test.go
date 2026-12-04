package payment_test

import (
	"context"
	"os"
	"testing"

	"github.com/rainman456/ledgerflow/internal/db"
	"github.com/rainman456/ledgerflow/internal/payment"
	"github.com/rainman456/ledgerflow/internal/payment/storetest"
)

// Runs only when TEST_DATABASE_URL is set (make test-integration, or CI).
func TestPGStoreContract(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping PostgreSQL integration tests")
	}
	ctx := context.Background()
	d, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := db.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	storetest.Run(t, func(*testing.T) payment.Store { return payment.NewPGStore(d) })
}
