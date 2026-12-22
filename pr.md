## Summary

This PR fixes four issues across XDR validation, output redaction, and transaction encoding:

- `Validate` now follows the same auto-detection rules as `Decode`.
- Address redaction now covers every Stellar strkey kind and validates checksums.
- Soroban data encoding now preserves footprint keys, instructions, and archived entries.
- Transaction JSON building now preserves large integer precision and consistent amount units.

Close #407
Close #408
Close #409
Close #410

## Changes

### #410 — Align untyped `Validate` with `Decode`

`pkg/lens/decode.go`
- Untyped `Validate` now skips types in `detectExcluded`, so `--validate-only` never reports excluded types such as `TimeBounds` or `LedgerBounds`.
- Candidates are tried in descending `priority` order. The first successful match is the reported type.
- Added `ValidationResult.Ambiguous`, set when more than one auto-detectable type validates. The reported type remains the highest-priority match.
- Documented the remaining difference from `Detect`: `Detect` adds a structural node count to the score, which can break ties for large ambiguous payloads.

`pkg/lens/decode_test.go`
- Added a property test over every `.txt` fixture in `testdata/`: `Validate(p, "").Type` must equal `Decode(p).Type`, and must not return a detection-excluded type.
- Added an ambiguity check for `AAAAAA==`.

### #409 — Fix strkey leaks in `--redact-addresses`

`pkg/lens/diff_redact.go`
- Added the `P` prefix for SEP-23 signed-payload strkeys to the candidate pattern.
- Replaced length-only matching with `strkey.DecodeAny`, which validates the version byte, checksum, and payload length. This fixes the `B` claimable-balance length and supports variable-length `P` keys.
- Invalid base32 strings with a bad checksum are left unchanged.

`pkg/lens/diff_redact_test.go`
- Added table tests that generate every strkey kind (`G`, `M`, `C`, `S`, `T`, `X`, `L`, `B`, `P`) with `strkey.Encode` and assert masking.
- Added a test that a 58-character uppercase non-strkey string with a bad checksum is not masked.
- Updated the existing muxed-address test to use a valid generated `M...` strkey.

### #408 — Populate Soroban footprint and resources

`pkg/lens/tx_builder.go`
- `SorobanDataSpec` now supports `instructions` and `archived_entries`.
- `read_only` and `read_write` entries are parsed as `LedgerKey` values from base64 XDR or the structured JSON form accepted by `lens encode --type LedgerKey`.
- Custom `UnmarshalJSON` normalises structured footprint entries to base64 while keeping `json.Number` for numeric fields.
- `buildTransactionExt` now populates `Resources.Footprint.ReadOnly`, `Resources.Footprint.ReadWrite`, `Resources.Instructions`, and, when `archived_entries` is present, `SorobanTransactionDataExt` V1 with `ArchivedSorobanEntries`.

`pkg/lens/validate.go`
- Updated `StrictTxSpecSchema` for `soroban_data` with `DisallowUnknown: true` and explicit field rules. Typos such as `readonly` now fail with a field-path error.

`docs/encode/schema_reference.md`
- Documented all `soroban_data` fields, footprint entry formats, archived entries, and strict-mode unknown-key rejection.

`pkg/lens/tx_builder_test.go`
- Added tests for footprint keys, instructions, archived entries, structured JSON entries, and strict rejection of unknown keys.

### #407 — Preserve integer precision in transaction specs

`pkg/lens/tx_builder.go`
- Replaced the plain `json.Unmarshal` round trips in `unmarshalTxSpecFromMap` and the default operation-map branch with a decoder that calls `UseNumber()`.
- Large sequence numbers and integer amounts now stay as `json.Number` instead of becoming `float64`.

`pkg/lens/tx_builder_test.go`
- Added regression tests with sequence `9007199254740993` and a bare integer payment amount `100` through both `BuildTransactionEnvelopeFromJSON` and `BuildTransactionEnvelopeFromJSONStrict`.
- Verified the amount encodes as 100 stroops, not 100 XLM.

## Tests

- `go test ./pkg/lens`
- `go test ./internal/cli ./cmd/lens`
