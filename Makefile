MODULE := github.com/stellar-optics/stellar-xdr-lens

# Build metadata stamped into the binary. Each value falls back to a literal so
# the build still works outside a git checkout.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell git log -1 --format=%cI 2>/dev/null || echo unknown)

LDFLAGS := -X $(MODULE)/internal/cli.Version=$(VERSION) \
           -X $(MODULE)/internal/cli.Commit=$(COMMIT) \
           -X $(MODULE)/internal/cli.Date=$(DATE)

test:
	go test -v -race ./...

lint:
	golangci-lint run

fmt:
	go fmt ./...

build:
	go build -ldflags "$(LDFLAGS)" ./...

# Regenerate the constructed fixtures in testdata/ with the single generator
# (cmd/gen-fixtures) and verify the corpus stays in sync with testdata/manifest.json.
# Deterministic output means a clean tree shows no diff:
#	make fixtures && git diff --exit-code testdata
fixtures:
	go run ./cmd/gen-fixtures
	go test ./pkg/lens -run TestCorpusManifestAnchorsEveryFileToProvenance

