.PHONY: up down reset seed load test lint

up:
	@docker compose up -d

down:
	@docker compose down

reset: down up

seed:
	@go run ./cmd/seed

load:
	@go run ./cmd/loadgen

test:
	@go test ./...

lint:
	@go vet ./...