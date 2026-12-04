// Package webhook verifies signed provider callbacks.
//
// Header format:  X-Signature: t=<unix seconds>,v1=<hex hmac-sha256 of "t.body">
// The timestamp is part of the signed data and must be recent, which blocks
// replay of captured requests. Multiple secrets are accepted so you can rotate
// keys without downtime (old + new valid together, then drop the old one).
package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

const HeaderName = "X-Signature"

var (
	ErrMalformed = errors.New("malformed signature header")
	ErrExpired   = errors.New("signature timestamp outside tolerance")
	ErrMismatch  = errors.New("signature mismatch")
)

func Sign(secret []byte, ts time.Time, body []byte) string {
	t := strconv.FormatInt(ts.Unix(), 10)
	return "t=" + t + ",v1=" + hex.EncodeToString(mac(secret, t, body))
}

func Verify(secrets [][]byte, header string, body []byte, now time.Time, tolerance time.Duration) error {
	var t, v1 string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			return ErrMalformed
		}
		switch k {
		case "t":
			t = v
		case "v1":
			v1 = v
		}
	}
	if t == "" || v1 == "" {
		return ErrMalformed
	}
	sec, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return ErrMalformed
	}
	got, err := hex.DecodeString(v1)
	if err != nil {
		return ErrMalformed
	}
	age := now.Sub(time.Unix(sec, 0))
	if age > tolerance || age < -tolerance {
		return ErrExpired
	}
	for _, s := range secrets {
		if hmac.Equal(got, mac(s, t, body)) { // constant-time compare
			return nil
		}
	}
	return ErrMismatch
}

func mac(secret []byte, t string, body []byte) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(t))
	h.Write([]byte("."))
	h.Write(body)
	return h.Sum(nil)
}
