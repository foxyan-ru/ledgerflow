// Package httpapi exposes the REST + webhook endpoints.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/rainman456/ledgerflow/internal/payment"
	"github.com/rainman456/ledgerflow/internal/webhook"
)

type Server struct {
	svc       *payment.Service
	secrets   [][]byte
	tolerance time.Duration
	log       *slog.Logger
	now       func() time.Time
}

func New(svc *payment.Service, secrets [][]byte, log *slog.Logger) *Server {
	return &Server{svc: svc, secrets: secrets, tolerance: 5 * time.Minute, log: log, now: time.Now}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("POST /v1/payments", s.createPayment)
	mux.HandleFunc("GET /v1/payments/{id}", s.getPayment)
	mux.HandleFunc("POST /webhooks/{provider}", s.webhook)
	return mux
}

type createReq struct {
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
}

// merchant is a PLACEHOLDER for real authentication (Phase 4: API keys + RBAC).
func merchant(r *http.Request) string { return r.Header.Get("X-Merchant-ID") }

func (s *Server) createPayment(w http.ResponseWriter, r *http.Request) {
	m, key := merchant(r), r.Header.Get("Idempotency-Key")
	if m == "" {
		writeErr(w, 401, "missing X-Merchant-ID")
		return
	}
	if key == "" {
		writeErr(w, 400, "Idempotency-Key header is required")
		return
	}
	var req createReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, 400, "invalid JSON body")
		return
	}
	p, replayed, err := s.svc.CreatePayment(r.Context(), payment.CreateInput{MerchantID: m, IdempotencyKey: key, AmountMinor: req.AmountMinor, Currency: req.Currency})
	switch {
	case errors.Is(err, payment.ErrInvalidInput):
		writeErr(w, 400, "amount_minor must be > 0 and currency must be a 3-letter code")
	case errors.Is(err, payment.ErrIdempotencyConflict):
		writeErr(w, 422, err.Error())
	case err != nil:
		s.log.Error("create payment failed", "err", err)
		writeErr(w, 500, "internal error")
	case replayed:
		w.Header().Set("Idempotent-Replay", "true")
		writeJSON(w, 200, p)
	default:
		writeJSON(w, 201, p)
	}
}

type paymentView struct {
	payment.Payment
	Ledger []payment.LedgerEntry `json:"ledger_entries"`
	Audit  []payment.AuditEntry  `json:"audit_log"`
}

func (s *Server) getPayment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, err := s.svc.Get(r.Context(), id)
	// Wrong merchant gets the same 404 as a missing ID: no ID enumeration.
	if errors.Is(err, payment.ErrNotFound) || (err == nil && p.MerchantID != merchant(r)) {
		writeErr(w, 404, "payment not found")
		return
	}
	if err != nil {
		writeErr(w, 500, "internal error")
		return
	}
	ledger, _ := s.svc.LedgerEntries(r.Context(), id)
	audit, _ := s.svc.AuditLog(r.Context(), id)
	writeJSON(w, 200, paymentView{Payment: p, Ledger: ledger, Audit: audit})
}

type webhookEvent struct {
	ID        string `json:"event_id"`
	Type      string `json:"type"`
	Reference string `json:"reference"` // our payment ID
}

func (s *Server) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeErr(w, 400, "unreadable body")
		return
	}
	// 1. Authenticate BEFORE touching any state.
	if err := webhook.Verify(s.secrets, r.Header.Get(webhook.HeaderName), body, s.now(), s.tolerance); err != nil {
		s.log.Warn("webhook rejected", "reason", err.Error(), "remote", r.RemoteAddr) // Phase 4: structured security event
		writeErr(w, 401, "invalid signature")
		return
	}
	var ev webhookEvent
	if err := json.Unmarshal(body, &ev); err != nil || ev.ID == "" || ev.Reference == "" {
		writeErr(w, 400, "malformed event")
		return
	}
	var to payment.Status
	switch ev.Type {
	case "charge.success":
		to = payment.Succeeded
	case "charge.failed":
		to = payment.Failed
	default:
		writeJSON(w, 200, map[string]string{"result": "ignored"}) // unknown types are acknowledged, not retried forever
		return
	}
	p, res, err := s.svc.ApplyProviderEvent(r.Context(), r.PathValue("provider"), ev.ID, ev.Reference, to, "webhook "+ev.Type)
	switch {
	case errors.Is(err, payment.ErrNotFound):
		writeErr(w, 404, "unknown payment reference")
	case errors.Is(err, payment.ErrInvalidTransition):
		s.log.Warn("conflicting webhook", "event_id", ev.ID, "payment_id", ev.Reference, "err", err)
		writeErr(w, 409, err.Error())
	case err != nil:
		s.log.Error("apply webhook failed", "err", err)
		writeErr(w, 500, "internal error") // 5xx makes the provider retry, which is safe
	default:
		writeJSON(w, 200, map[string]string{"result": string(res), "payment_status": string(p.Status)})
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
