package provider

import (
	"context"
	"math/rand"
	"sync"
	"time"
)

// SimConfig lets you inject the failures Phase 2 is about.
type SimConfig struct {
	Latency         time.Duration
	TimeoutRate     float64 // 0..1: provider "processes" it but we see a timeout
	ServerErrorRate float64 // 0..1: 5xx
	RejectRate      float64 // 0..1: definite rejection
	Seed            int64
}

// Simulator is an in-process fake provider. It is idempotent on Reference,
// like real providers, so a retried charge returns the same ProviderRef.
type Simulator struct {
	cfg  SimConfig
	mu   sync.Mutex
	rng  *rand.Rand
	seen map[string]ChargeResponse
}

func NewSimulator(cfg SimConfig) *Simulator {
	seed := cfg.Seed
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	return &Simulator{cfg: cfg, rng: rand.New(rand.NewSource(seed)), seen: map[string]ChargeResponse{}}
}

func (s *Simulator) Name() string { return "simulator" }

func (s *Simulator) Charge(ctx context.Context, req ChargeRequest) (ChargeResponse, error) {
	if s.cfg.Latency > 0 {
		select {
		case <-time.After(s.cfg.Latency):
		case <-ctx.Done():
			return ChargeResponse{}, ErrTimeout
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	roll := s.rng.Float64()
	switch {
	case roll < s.cfg.RejectRate:
		return ChargeResponse{}, ErrRejected
	case roll < s.cfg.RejectRate+s.cfg.ServerErrorRate:
		return ChargeResponse{}, ErrUnavailable
	}
	// Provider accepts and records the charge...
	resp, ok := s.seen[req.Reference]
	if !ok {
		resp = ChargeResponse{ProviderRef: "sim_" + req.Reference}
		s.seen[req.Reference] = resp
	}
	// ...but the response may never reach us (the nasty case).
	if roll < s.cfg.RejectRate+s.cfg.ServerErrorRate+s.cfg.TimeoutRate {
		return ChargeResponse{}, ErrTimeout
	}
	return resp, nil
}
