.PHONY: tidy test run migrate-up migrate-down compose-up compose-down docker-build

DATABASE_URL ?= postgres://postgres:1234@localhost:5432/shop?sslmode=disable

tidy:
	go mod tidy

test:
	go test ./...

run:
	DATABASE_URL=$(DATABASE_URL) go run ./cmd/api

migrate-up:
	goose -dir migrations postgres "$(DATABASE_URL)" up

migrate-down:
	goose -dir migrations postgres "$(DATABASE_URL)" down

compose-up:
	docker compose up --build -d

compose-down:
	docker compose down -v

docker-build:
	docker build -t shop-api:local .
