.DEFAULT_GOAL := help
.PHONY: help env check up down migrate worker api build fmt format-check lint vet test verify

LINT_VERSION := v2.16.0
LINT := backend/bin/golangci-lint-$(LINT_VERSION)
WITH_ENV := ../scripts/with-env.sh

help:
	@echo "make env       create .env, or add missing settings to it"
	@echo "make up        start Postgres and Redis and wait until they are healthy"
	@echo "make down      stop Postgres and Redis, keeping the data"
	@echo "make migrate   apply database migrations and create the market data"
	@echo "make worker    run the market engine"
	@echo "make api       run the API"
	@echo "make build     compile the backend into backend/bin"
	@echo "make fmt       format the backend"
	@echo "make lint      lint the backend"
	@echo "make test      run the backend tests, needs make up"
	@echo "make verify    run every check at once, needs make up"
	@echo "make check     verify the repository layout and ignore rules"

env:
	@./scripts/create-env.sh

check:
	@./scripts/check-structure.sh

up:
	docker compose up --detach --wait

down:
	docker compose down

migrate:
	cd backend && $(WITH_ENV) go run ./cmd/migrate

worker:
	cd backend && $(WITH_ENV) go run ./cmd/worker

api:
	cd backend && $(WITH_ENV) go run ./cmd/api

build:
	cd backend && go build -o bin/ ./cmd/...

fmt: $(LINT)
	cd backend && ../$(LINT) fmt

format-check: $(LINT)
	cd backend && ../$(LINT) fmt --diff && go mod tidy -diff

vet:
	cd backend && go vet ./...

verify: $(LINT)
	@./scripts/verify.sh

lint: $(LINT)
	cd backend && ../$(LINT) run ./...

test:
	cd backend && $(WITH_ENV) go test -race -count=1 ./...

$(LINT):
	cd backend && GOBIN=$(CURDIR)/backend/bin go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(LINT_VERSION)
	mv backend/bin/golangci-lint $@
