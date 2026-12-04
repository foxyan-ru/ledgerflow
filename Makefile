.PHONY: up down run test test-integration vet fmt demo
DB_URL ?= postgres://ledgerflow:ledgerflow@localhost:5432/ledgerflow?sslmode=disable

up:            ## start Postgres + API with Docker
	docker compose up --build -d
down:
	docker compose down -v
run:           ## run API locally (in-memory store unless DATABASE_URL is set)
	go run ./cmd/api
test:          ## unit + HTTP tests (no database needed)
	go test -race -count=1 ./...
test-integration: ## also run the contract suite against real PostgreSQL
	docker compose up -d postgres
	TEST_DATABASE_URL="$(DB_URL)" go test -race -count=1 ./...
vet:
	go vet ./...
fmt:
	gofmt -l -w .
demo:          ## create a payment, replay it, send the same webhook 5 times
	./scripts/demo.sh
