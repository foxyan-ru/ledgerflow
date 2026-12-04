package payment_test

import (
	"testing"

	"github.com/rainman456/ledgerflow/internal/payment"
	"github.com/rainman456/ledgerflow/internal/payment/storetest"
)

func TestMemoryStoreContract(t *testing.T) {
	storetest.Run(t, func(*testing.T) payment.Store { return payment.NewMemoryStore() })
}
