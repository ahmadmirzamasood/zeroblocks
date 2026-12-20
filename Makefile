BINARY     := zeroblocks
PKG_CONFIG := github.com/ahmadmirzamasood/zeroblocks/internal/config
VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT     ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_DATE ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ" 2>/dev/null || echo unknown)
LDFLAGS    := -s -w -X $(PKG_CONFIG).Version=$(VERSION) -X $(PKG_CONFIG).Commit=$(COMMIT) -X $(PKG_CONFIG).BuildDate=$(BUILD_DATE)

.PHONY: dev build build-frontend build-backend test test-go test-frontend lint lint-go lint-frontend clean

dev:
	@echo "Starting ZeroBlocks Go server (:8080) and Vite dev server (:5173)..."
	@(go run ./cmd/zeroblocks serve & \
	  npm --prefix web/admin run dev & \
	  wait)

build-frontend:
	npm --prefix web/admin run build

build-backend:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/zeroblocks

build: build-frontend build-backend

test-go:
	go test -race -count=1 ./cmd/... ./internal/... ./themes/... ./web/admin

test-frontend:
	npm --prefix web/admin run typecheck
	npm --prefix web/admin run lint
	npm --prefix web/admin run build

test: test-go test-frontend

lint-go:
	golangci-lint run ./cmd/... ./internal/... ./themes/... ./web/admin

lint-frontend:
	npm --prefix web/admin run typecheck
	npm --prefix web/admin run lint

lint: lint-go lint-frontend

clean:
	rm -f $(BINARY) $(BINARY).exe
	find web/admin/dist -mindepth 1 ! -name '.gitkeep' -delete 2>/dev/null || true
