package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rainman456/ledgerflow/internal/payment"
	"github.com/rainman456/ledgerflow/internal/provider"
	"github.com/rainman456/ledgerflow/internal/webhook"
)

var secret = []byte("test-secret")

func newTestServer() *httptest.Server {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := payment.NewService(payment.NewMemoryStore(), provider.NewSimulator(provider.SimConfig{}), time.Second, log)
	return httptest.NewServer(New(svc, [][]byte{secret}, log).Handler())
}

func post(t *testing.T, url string, hdr map[string]string, body string) (*http.Response, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func signedWebhook(t *testing.T, base, ref, eventID string, ts time.Time) (*http.Response, map[string]any) {
	body := fmt.Sprintf(`{"event_id":%q,"type":"charge.success","reference":%q}`, eventID, ref)
	return post(t, base+"/webhooks/simulator", map[string]string{webhook.HeaderName: webhook.Sign(secret, ts, []byte(body))}, body)
}

func createPayment(t *testing.T, base, merchant, key string) (*http.Response, map[string]any) {
	return post(t, base+"/v1/payments", map[string]string{"X-Merchant-ID": merchant, "Idempotency-Key": key}, `{"amount_minor":500000,"currency":"NGN"}`)
}

func TestEndToEndDuplicateHandling(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	// Same create request 5 times => one payment.
	var id string
	for i := 0; i < 5; i++ {
		resp, body := createPayment(t, srv.URL, "m1", "key-1")
		wantCode := 200
		if i == 0 {
			wantCode = 201
			id = body["id"].(string)
		}
		if resp.StatusCode != wantCode || body["id"] != id {
			t.Fatalf("create #%d: code=%d id=%v (want %d, %s)", i, resp.StatusCode, body["id"], wantCode, id)
		}
	}

	// Same webhook 5 times, concurrently => one applied, four duplicates.
	var wg sync.WaitGroup
	var mu sync.Mutex
	results := map[string]int{}
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, body := signedWebhook(t, srv.URL, id, "evt_1", time.Now())
			if resp.StatusCode != 200 {
				t.Errorf("webhook code=%d body=%v", resp.StatusCode, body)
				return
			}
			mu.Lock()
			results[body["result"].(string)]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if results["applied"] != 1 || results["duplicate"] != 4 {
		t.Fatalf("results=%v", results)
	}

	req, _ := http.NewRequest("GET", srv.URL+"/v1/payments/"+id, nil)
	req.Header.Set("X-Merchant-ID", "m1")
	resp, _ := http.DefaultClient.Do(req)
	var view map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&view)
	if view["status"] != "succeeded" || len(view["ledger_entries"].([]any)) != 2 {
		t.Fatalf("final view: %v", view)
	}
}

func TestWebhookSecurity(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()
	_, p := createPayment(t, srv.URL, "m1", "k")
	id := p["id"].(string)

	if resp, _ := post(t, srv.URL+"/webhooks/simulator", map[string]string{webhook.HeaderName: "t=1,v1=00"}, `{"event_id":"x","type":"charge.success","reference":"`+id+`"}`); resp.StatusCode != 401 {
		t.Fatalf("forged webhook code=%d, want 401", resp.StatusCode)
	}
	if resp, _ := signedWebhook(t, srv.URL, id, "old", time.Now().Add(-time.Hour)); resp.StatusCode != 401 {
		t.Fatalf("replayed (stale) webhook code=%d, want 401", resp.StatusCode)
	}
	if resp, _ := signedWebhook(t, srv.URL, "pay_doesnotexist", "e2", time.Now()); resp.StatusCode != 404 {
		t.Fatalf("unknown reference code=%d, want 404", resp.StatusCode)
	}
}

func TestAccessControlAndValidation(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()
	_, p := createPayment(t, srv.URL, "m1", "k")

	req, _ := http.NewRequest("GET", srv.URL+"/v1/payments/"+p["id"].(string), nil)
	req.Header.Set("X-Merchant-ID", "attacker")
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != 404 {
		t.Fatalf("other merchant code=%d, want 404 (no ID enumeration)", resp.StatusCode)
	}
	if resp, _ := post(t, srv.URL+"/v1/payments", map[string]string{"X-Merchant-ID": "m1"}, `{"amount_minor":1,"currency":"NGN"}`); resp.StatusCode != 400 {
		t.Fatalf("missing Idempotency-Key code=%d, want 400", resp.StatusCode)
	}
	if resp, _ := post(t, srv.URL+"/v1/payments", map[string]string{"X-Merchant-ID": "m1", "Idempotency-Key": "k"}, `{"amount_minor":999,"currency":"NGN"}`); resp.StatusCode != 422 {
		t.Fatalf("same key different body code=%d, want 422", resp.StatusCode)
	}
}
