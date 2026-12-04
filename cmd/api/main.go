package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/rainman456/ledgerflow/internal/db"
	"github.com/rainman456/ledgerflow/internal/httpapi"
	"github.com/rainman456/ledgerflow/internal/payment"
	"github.com/rainman456/ledgerflow/internal/provider"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var store payment.Store
	if url := os.Getenv("DATABASE_URL"); url != "" {
		d, err := db.Open(ctx, url)
		if err != nil {
			log.Error("database", "err", err)
			os.Exit(1)
		}
		defer d.Close()
		if err := db.Migrate(ctx, d); err != nil {
			log.Error("migrate", "err", err)
			os.Exit(1)
		}
		store = payment.NewPGStore(d)
		log.Info("using PostgreSQL store")
	} else {
		store = payment.NewMemoryStore()
		log.Warn("DATABASE_URL not set: using in-memory store (data lost on exit)")
	}

	sim := provider.NewSimulator(provider.SimConfig{
		Latency:         time.Duration(envInt("PROVIDER_LATENCY_MS", 50)) * time.Millisecond,
		TimeoutRate:     envFloat("PROVIDER_TIMEOUT_RATE", 0),
		ServerErrorRate: envFloat("PROVIDER_5XX_RATE", 0),
		RejectRate:      envFloat("PROVIDER_REJECT_RATE", 0),
	})
	svc := payment.NewService(store, sim, time.Duration(envInt("CHARGE_TIMEOUT_MS", 2000))*time.Millisecond, log)

	var secrets [][]byte // comma-separated so keys can be rotated without downtime
	for _, s := range strings.Split(env("WEBHOOK_SECRETS", "dev-secret-change-me"), ",") {
		secrets = append(secrets, []byte(strings.TrimSpace(s)))
	}

	srv := &http.Server{
		Addr:              env("LISTEN_ADDR", ":8080"),
		Handler:           httpapi.New(svc, secrets, log).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
	}
	go func() {
		log.Info("listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	log.Info("shutting down: draining in-flight requests")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("shutdown", "err", err)
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return def
}
func envFloat(k string, def float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(k), 64); err == nil {
		return v
	}
	return def
}
