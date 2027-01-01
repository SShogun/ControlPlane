export TEST_DATABASE_URL ?= postgres://testuser:testpass@localhost:5433/controlplane_test?sslmode=disable
export DATABASE_URL ?= $(TEST_DATABASE_URL)

.PHONY: dev build-ui build test test-integration lint security-check seed docker-up

# Run the server with the demo switched on. Needs a seeded database.
dev: build-ui
	DEMO_MODE=true go run ./cmd/web

# Overwrites the placeholder page. Undo with: git checkout internal/webui/dist
build-ui:
	cd frontend && npm ci && npm run typecheck && npm run build

build: build-ui
	go build -trimpath -o bin/ ./cmd/web ./cmd/seed

# Needs a PostgreSQL at TEST_DATABASE_URL. The tests empty its tables.
test:
	go test -race -count=1 ./...

# Starts that PostgreSQL in Docker first.
test-integration:
	docker compose -f docker-compose.test.yml up -d --wait
	$(MAKE) test

lint:
	golangci-lint run

security-check:
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

seed:
	go run ./cmd/seed

docker-up:
	docker compose up --build
