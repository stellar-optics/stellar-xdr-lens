# Contributing

Thanks for considering a contribution. This project is small and deliberately
easy to extend — the three most common contributions each touch a single file.

## Quick start

```sh
git clone https://github.com/stellar-optics/stellar-xdr-lens
cd stellar-xdr-lens
go build ./...
go test ./...
```

You need **Go 1.25 or later**, which is the floor required by
`github.com/stellar/go-stellar-sdk`.

There are no other dependencies to install and no code generation step. The
test suite makes no network calls, so it works offline and gives the same result
every run.

## Running the checks CI runs

The fastest way to reproduce local CI is:

```sh
make ci
```

`make ci` runs the module tidy check, the `gofmt` check, `go vet`, the
linter, and the test suite (with `-race` on Linux and macOS, without it on
Windows). It only runs on the current operating system; the full matrix of
Linux, macOS and Windows is validated by GitHub Actions.

You can also run each target separately:

```sh
make tidy        # go mod tidy; leaves go.mod/go.sum tidy
make tidy-check  # go mod tidy then git diff --exit-code -- go.mod go.sum
make fmt-check   # gofmt -l . must print nothing
make vet         # go vet ./...
make test        # go test -v -race ./...
make test-ci     # go test -race ./... (no -race on Windows)
make cover       # race coverage profile in coverage.out
make fuzz        # short fuzz smoke runs used by CI
```

### Local lint setup

The linter is pinned to the version CI uses (`GOLANGCI_LINT_VERSION` in the
Makefile and `.github/workflows/ci.yml`). You do not need a global
`golangci-lint` binary:

```sh
make lint
# equivalent to:
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.12.2 run ./...
```

`go run` downloads the pinned linter on first use and caches it. That version
is the newest release that supports the project's Go 1.25 floor.

### Go version

Use **Go 1.25 or later**. This is the minimum required by
`github.com/stellar/go-stellar-sdk`, and it is the version CI configures.

### Cross-platform expectations

CI runs the tests on Linux, macOS and Windows, with the race detector on Linux
and macOS only. It also runs PowerShell-based CLI smoke tests on Windows. Avoid
Bash-only assumptions in scripts and use `filepath` (not hard-coded `/`) for
paths. Keep stdin, CRLF input files, batch globs and `--output` working on
Windows.

The E2E suite builds the `lens` binary once in `TestMain` and reuses it for all
tests. Set `LENS_E2E_BINARY` to an existing executable to skip that build (for
example when smoke-testing a downloaded release binary):

```sh
LENS_E2E_BINARY=/path/to/lens go test ./cmd/lens
```

### Platform-specific troubleshooting

- **Windows: `make` not found.** Run the underlying `go` commands directly
  (`go vet ./...`, `go test ./...`) or run Make from Git Bash. The race
detector is not used for the Windows test job.
- **Windows: glob pattern matches no files.** Use forward or back slashes in
  `--batch`; the CLI normalises forward slashes before `filepath.Glob`.
- **Windows: stdin looks empty.** PowerShell text pipes add newlines; pass
  `-Raw` (`Get-Content -Raw file | lens decode -`) to pipe the exact payload.
- **macOS/Linux: `-race` build fails.** The race detector needs CGO and a C
  compiler; the CI runners provide one. Without it, run `go test ./...`.
- **Lint version mismatch.** Run `make lint` instead of a globally installed
  `golangci-lint`; the target uses the pinned version. If `go run` switches Go
  toolchains, check that you are on Go 1.25 or later.
## Good first contributions

These are designed to be one-file changes. See
[docs/architecture.md](docs/architecture.md) and the step-by-step
[Authoring Enrichers & Formatters Guide](docs/contributing/authoring_enrichers.md) for details.

### Add an XDR type

One line in `registry` in `pkg/lens/decode.go`. Detection, `--type`,
`lens types`, every output format and the differ pick it up automatically.

### Improve how a type renders

Add an `Enricher` in `pkg/lens/enrich.go` so a type displays the way developers
recognise it, the way `AccountId` already renders as a strkey address.
For a complete tutorial on writing and registering enrichers, see
[docs/contributing/authoring_enrichers.md](docs/contributing/authoring_enrichers.md).

### Add or extend an output format

Implement the `Formatter` interface in `pkg/lens/format/` to render the neutral
`Node` tree in a new format. See the tutorial in
[docs/contributing/authoring_enrichers.md](docs/contributing/authoring_enrichers.md#the-formatter-interface).

### Explain a result code better

`pkg/lens/reason.go` maps all 208 protocol result codes to plain English. If an
explanation is vague, wrong, or missing the advice you needed when you hit it,
improving it is a genuinely valuable change. 

Two rules, both enforced by tests:

- Do not restate the constant. "tx_bad_seq" is not an explanation.
- Every code must have an entry. `TestEveryResultCodeIsExplained` will tell you
  if a new protocol version has added one.

## Project conventions

### Go only

The entire project is Go — library, CLI, tests and tooling. Please do not
introduce another language or a JS build step. Shell is fine for trivial CI
glue.

Beyond that, ordinary idiomatic Go: small interfaces, errors wrapped with `%w`,
`context.Context` where it belongs, no reflection-heavy magic, no DI framework.

Reflection is confined to `pkg/lens/node.go` by design. If you find yourself
needing `reflect` elsewhere, that is a strong signal the change belongs in the
node walker or an enricher instead. 

### Tests

New behaviour needs a test. Table-driven is the house style:

```go
tests := []struct {
	name string
	// inputs and expectations
}{
	{name: "...", /* ... */},
}

for _, tc := range tests {
	t.Run(tc.name, func(t *testing.T) {
		t.Parallel()
		// ...
	})
}
```

Assert on behaviour that would break the tool, not on line coverage. Prefer
real captured XDR in `testdata/` where you can; where you cannot, build values
with the SDK encoder and round-trip them through the real decode path rather
than reaching into internals.

If you add a fixture, record its provenance in `testdata/manifest.json` so it
can be traced back to a ledger.

**Never add a test that makes a network call.** Offline and deterministic is a
property worth protecting.

### Commit messages

[Conventional Commits](https://www.conventionalcommits.org/):

```
<type>(<scope>): <short summary in the imperative mood>

<body explaining why, not what — the diff already says what>
```

Types in use: `feat`, `fix`, `docs`, `test`, `refactor`, `perf`, `chore`, `ci`.
Scopes in use: `lens`, `format`, `cli`, `fixtures`, `docs`.

Examples:

```
feat(lens): add ClaimableBalanceEntry to the type registry
fix(format): stop emitting escape codes when stdout is a pipe
docs(architecture): explain how enrichers are registered
```

Commit granularly. One logical change per commit is much easier to review and
to revert than a single large drop.

### Branch naming

```
<type>/<short-description>
```

For example `feat/ledger-entry-types`, `fix/nil-memo-panic`,
`docs/roadmap-update`.

## Pull requests

Before you open one:

- [ ] `go build ./...` passes
- [ ] `go test -race ./...` passes
- [ ] `golangci-lint run ./...` reports no issues
- [ ] `gofmt -l .` prints nothing
- [ ] New behaviour has tests
- [ ] Public API changes have doc comments
- [ ] Commits follow Conventional Commits

In the PR description, include the linked issue, what changed and why, and
**evidence it works** — the actual command output, not a claim that you ran it.
The template will prompt you for these.

PR descriptions, lint output and coverage reports belong in the pull request
(or CI artefacts), not in the repository tree. Do not commit `pr*.md`,
`*.out` or `coverage.out`; they are gitignored for exactly this reason.

Please open an issue before starting anything large, so we can agree on the
approach before you spend the time.

## Reporting bugs

Open an issue with the XDR that reproduces it. Because everything runs offline
and deterministically, a base64 payload plus the command you ran is almost
always enough to reproduce a bug exactly.

Do not paste XDR containing secrets. Envelopes are not secret, but if a payload
came from a private system, check before sharing it.

## Security

Do not report security issues in a public issue. See [SECURITY.md](SECURITY.md).

## Code of conduct

This project follows the [Contributor Covenant](CODE_OF_CONDUCT.md).

## Licence

By contributing, you agree that your contributions are licensed under
Apache-2.0, the same licence as the project.
