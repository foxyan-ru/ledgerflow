// Package provider defines the adapter boundary to payment providers
// (Paystack, Flutterwave, ...). Core code never imports a vendor SDK.
package provider

import (
	"context"
	"errors"
)

var (
	// ErrTimeout means we do not know whether the provider processed the charge.
	ErrTimeout = errors.New("provider timeout: outcome unknown")
	// ErrUnavailable is a 5xx. Treated as ambiguous too: the provider may have processed it.
	ErrUnavailable = errors.New("provider unavailable: outcome unknown")
	// ErrRejected is a definite "no" (e.g. invalid request). Safe to mark failed.
	ErrRejected = errors.New("provider rejected the charge")
)

type ChargeRequest struct {
	// Reference is OUR payment ID. Providers dedupe on it, so retrying the same
	// reference can never create a second charge.
	Reference   string
	AmountMinor int64
	Currency    string
}

type ChargeResponse struct{ ProviderRef string }

type Provider interface {
	Name() string
	Charge(ctx context.Context, req ChargeRequest) (ChargeResponse, error)
}
