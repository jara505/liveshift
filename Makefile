.PHONY: up down reset seed load test lint demo status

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

demo:
	@go run ./cmd/demo

status:
	@go run ./cmd/status --watch
