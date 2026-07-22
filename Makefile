.PHONY: run build test test-unit test-integration lint vet tidy docker-up docker-down docker-logs migrate-up migrate-down

APP_NAME := task-management-api
MAIN_PATH := ./cmd/api

## run: run the API locally (requires a reachable Postgres + .env)
run:
	go run $(MAIN_PATH)

## build: compile the binary into ./bin
build:
	go build -o bin/$(APP_NAME) $(MAIN_PATH)

## test: run the full test suite with race detection and coverage
test:
	go test ./... -race -cover

## test-unit: run only unit tests (internal/... excluding tests/integration)
test-unit:
	go test ./internal/... -race -cover

## test-integration: run integration tests (requires TEST_DATABASE_URL)
test-integration:
	go test ./tests/integration/... -race -tags=integration

## vet: run go vet static analysis
vet:
	go vet ./...

## lint: check formatting (gofmt) and run go vet; fails if any file is unformatted
lint:
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "The following files are not gofmt-formatted:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi
	go vet ./...

## tidy: sync go.mod/go.sum with imports actually used
tidy:
	go mod tidy

## docker-up: build and start the API + Postgres via docker-compose
docker-up:
	docker compose up --build -d

## docker-down: stop and remove the docker-compose stack
docker-down:
	docker compose down

## docker-logs: tail the API container logs
docker-logs:
	docker compose logs -f api

## migrate-up: apply all pending SQL migrations (requires DATABASE_URL, golang-migrate installed)
migrate-up:
	migrate -path ./migrations -database "$(DATABASE_URL)" up

## migrate-down: roll back the most recent migration
migrate-down:
	migrate -path ./migrations -database "$(DATABASE_URL)" down 1
