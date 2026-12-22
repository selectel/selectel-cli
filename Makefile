PKG := github.com/selectel/selectel-cli/internal/build

# Same format as release builds: no leading "v" (v0.1.0 -> 0.1.0).
VERSION ?= $(patsubst v%,%,$(shell git describe --tags --always --dirty 2>/dev/null || echo dev))
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

# Branding defaults baked into the binary. Empty means "must be configured".
DEFAULT_AUTH_URL ?=
DEFAULT_AUTH_REGION ?=
CRAAS_API_URL ?=
CLIENT_NAME ?=

GOLANGCI_VERSION = v2.12.2

LDFLAGS := -s -w \
	-X $(PKG).Version=$(VERSION) \
	-X $(PKG).Commit=$(COMMIT) \
	-X $(PKG).Date=$(DATE) \
	-X '$(PKG).DefaultAuthURL=$(DEFAULT_AUTH_URL)' \
	-X '$(PKG).DefaultAuthRegion=$(DEFAULT_AUTH_REGION)' \
	-X '$(PKG).CRaaSAPIURL=$(CRAAS_API_URL)' \
	-X '$(PKG).ClientName=$(CLIENT_NAME)'

default: build

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/selectel ./cmd/selectel

install:
	CGO_ENABLED=0 go install -trimpath -ldflags "$(LDFLAGS)" ./cmd/selectel

test:
	go test -race -timeout=120s ./...

# Runs against the real API with the credentials of the environment or of the
# active profile. Creates temporary objects and deletes them.
test-live:
	SELECTEL_LIVE_TESTS=1 go test -count=1 -timeout=300s -v -run '^TestLive' ./internal/cli

fmt:
	gofmt -s -w .

golangci-lint:
	docker run --rm -v ${PWD}:/app:ro -w /app golangci/golangci-lint:$(GOLANGCI_VERSION) golangci-lint run

go-fix:
	go fix ./...

# GoReleaser is installed into ./bin and run as a separate process: under
# `go run` it would inherit the Go toolchain it was compiled with and build
# the CLI with that instead of the version required by go.mod.
GORELEASER = bin/goreleaser

$(GORELEASER):
	GOBIN=$(CURDIR)/bin go install github.com/goreleaser/goreleaser/v2@latest

# Validate the GoReleaser configuration.
release-check: $(GORELEASER)
	$(GORELEASER) check

# Build all release artifacts locally into ./dist without publishing.
release-snapshot: $(GORELEASER)
	$(GORELEASER) release --snapshot --clean --skip=sign

pin-sha-tags:
	docker run --rm \
		-v ${PWD}/.github/workflows:/workflows \
		mheap/pin-github-action@sha256:1a336147444c5be62b5bade8a7b82d971d138aac3c799f9ad72d0598331210aa .

.PHONY: default build install test test-live fmt golangci-lint go-fix release-check release-snapshot pin-sha-tags
