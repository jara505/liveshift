.PHONY: up down reset seed load test lint demo

up:
	@docker compose -f deploy/docker-compose.yml up -d

down:
	@docker compose -f deploy/docker-compose.yml down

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
	@DATABASE_URL=postgres://liveshift:liveshift@localhost:5433/liveshift?sslmode=disable go run ./cmd/demo
