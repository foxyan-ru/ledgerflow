package webhook

import (
	"errors"
	"testing"
	"time"
)

func TestVerify(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	body := []byte(`{"event_id":"e1"}`)
	secret := []byte("s3cret")
	good := Sign(secret, now, body)

	cases := []struct {
		name    string
		secrets [][]byte
		header  string
		body    []byte
		now     time.Time
		want    error
	}{
		{"valid", [][]byte{secret}, good, body, now, nil},
		{"valid during key rotation (old+new secrets)", [][]byte{[]byte("new"), secret}, good, body, now, nil},
		{"tampered body", [][]byte{secret}, good, []byte(`{"event_id":"e2"}`), now, ErrMismatch},
		{"wrong secret", [][]byte{[]byte("other")}, good, body, now, ErrMismatch},
		{"replayed after tolerance", [][]byte{secret}, good, body, now.Add(10 * time.Minute), ErrExpired},
		{"timestamp from the future", [][]byte{secret}, good, body, now.Add(-10 * time.Minute), ErrExpired},
		{"garbage header", [][]byte{secret}, "nonsense", body, now, ErrMalformed},
		{"empty header", [][]byte{secret}, "", body, now, ErrMalformed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := Verify(c.secrets, c.header, c.body, c.now, 5*time.Minute); !errors.Is(err, c.want) {
				t.Fatalf("err=%v, want %v", err, c.want)
			}
		})
	}
}
