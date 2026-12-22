test:
	go test -v -race ./...

lint:
	golangci-lint run

fmt:
	go fmt ./...

build:
	go build ./...

# Regenerate the constructed fixtures in testdata/ with the single generator
# (cmd/gen-fixtures) and verify the corpus stays in sync with testdata/manifest.json.
# Deterministic output means a clean tree shows no diff:
#	make fixtures && git diff --exit-code testdata
fixtures:
	go run ./cmd/gen-fixtures
	go test ./pkg/lens -run TestCorpusManifestAnchorsEveryFileToProvenance

