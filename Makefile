MODULE := github.com/stellar-optics/stellar-xdr-lens
GO ?= go

# Pinned linter version so local runs match CI without a global install.
GOLANGCI_LINT_VERSION ?= v2.12.2
GOLANGCI_LINT := $(GO) run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

# The race detector is supported on Linux and macOS. On Windows the test suite
# runs without it, matching the CI matrix.
GO_TEST_RACE ?= -race
ifeq ($(OS),Windows_NT)
GO_TEST_RACE :=
endif

# Build metadata stamped into the binary. Each value falls back to a literal so
# the build still works outside a git checkout.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell git log -1 --format=%cI 2>/dev/null || echo unknown)

LDFLAGS := -X $(MODULE)/internal/cli.Version=$(VERSION) \
           -X $(MODULE)/internal/cli.Commit=$(COMMIT) \
           -X $(MODULE)/internal/cli.Date=$(DATE)

.PHONY: test test-ci lint vet cover fuzz tidy tidy-check fmt fmt-check build fixtures ci

test:
	$(GO) test -v $(GO_TEST_RACE) ./...

test-ci:
	$(GO) test $(GO_TEST_RACE) ./...

# Runs the same checks local CI can run on the current OS. Platform-specific CI
# jobs (for example macOS or Windows) are still validated on GitHub Actions.
ci:
	$(MAKE) tidy-check
	$(MAKE) fmt-check
	$(MAKE) vet
	$(MAKE) lint
	$(MAKE) test-ci

lint:
	$(GOLANGCI_LINT) run ./...

vet:
	$(GO) vet ./...

cover:
	$(GO) test $(GO_TEST_RACE) -covermode=atomic -coverprofile=coverage.out \
		-coverpkg=./pkg/...,./internal/... ./...

fuzz:
	$(GO) test ./pkg/lens -run '^$$' -fuzz '^FuzzStreamParser$$' -fuzztime 10s
	$(GO) test ./pkg/lens -run '^$$' -fuzz '^FuzzHexInput$$' -fuzztime 10s

tidy:
	$(GO) mod tidy

tidy-check:
	$(GO) mod tidy
	git diff --exit-code -- go.mod go.sum

fmt:
	$(GO) fmt ./...

fmt-check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "These files are not gofmt'd:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

build:
	$(GO) build -ldflags "$(LDFLAGS)" ./...

# Regenerate the constructed fixtures in testdata/ with the single generator
# (cmd/gen-fixtures) and verify the corpus stays in sync with testdata/manifest.json.
# Deterministic output means a clean tree shows no diff:
#	make fixtures && git diff --exit-code testdata
fixtures:
	$(GO) run ./cmd/gen-fixtures
	$(GO) test ./pkg/lens -run TestCorpusManifestAnchorsEveryFileToProvenance
