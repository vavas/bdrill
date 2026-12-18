.PHONY: tidy test run run-auth run-gateway migrate-up migrate-down migrate-auth-up compose-up compose-down docker-build

DATABASE_URL ?= postgres://postgres:1234@localhost:5432/shop?sslmode=disable
JWT_SECRET ?= dev-only-change-me-32chars-min!!

tidy:
	go mod tidy

test:
	go test ./...

run:
	DATABASE_URL=$(DATABASE_URL) go run ./cmd/api

run-auth:
	DATABASE_URL=$(DATABASE_URL) JWT_SECRET=$(JWT_SECRET) go run ./cmd/auth

run-gateway:
	JWT_SECRET=$(JWT_SECRET) \
	SHOP_API_URL=http://127.0.0.1:8081 \
	AUTH_URL=http://127.0.0.1:8082 \
	TENANT_HOST_MAP=shop1.bdrill.local=shop1 \
	TENANT_BASE_DOMAIN=bdrill.local \
	HTTP_ADDR=:8080 \
	go run ./cmd/gateway

migrate-up:
	goose -dir migrations postgres "$(DATABASE_URL)" up

migrate-auth-up:
	goose -dir migrations/auth postgres "$(DATABASE_URL)" up

migrate-down:
	goose -dir migrations postgres "$(DATABASE_URL)" down

compose-up:
	docker compose up --build -d

compose-down:
	docker compose down -v

docker-build:
	docker build -t shop-api:local .
	docker build -f Dockerfile.auth -t auth-service:local .
	docker build -f Dockerfile.gateway -t gateway:local .
