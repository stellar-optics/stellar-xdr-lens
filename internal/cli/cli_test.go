package cli_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/network"
	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/internal/cli"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens/format"
)

const fixtureDir = "../../testdata"

func fixturePath(name string) string {
	return filepath.Join(fixtureDir, name+".txt")
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(fixturePath(name))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	return strings.TrimSpace(string(b))
}

// run executes the CLI exactly as main does, returning what the user would
// see. Driving the real entry point keeps these tests honest about flag
// wiring, which is where CLI bugs actually live.
func run(t *testing.T, stdin string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errBuf bytes.Buffer
	err = cli.Execute(args, &out, &errBuf, strings.NewReader(stdin))
	return out.String(), errBuf.String(), err
}

func TestDecodeCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		args        []string
		stdin       string
		wantContain []string
	}{
		{
			name:        "from argument",
			args:        []string{"decode", fixture(t, "tx_success.env")},
			wantContain: []string{"TransactionEnvelope", "SourceAccount"},
		},
		{
			name:        "from file flag",
			args:        []string{"decode", "--file", fixturePath("tx_success.env")},
			wantContain: []string{"TransactionEnvelope", "SourceAccount"},
		},
		{
			name:        "from stdin",
			args:        []string{"decode", "-"},
			stdin:       fixture(t, "tx_success.env"),
			wantContain: []string{"TransactionEnvelope"},
		},
		{
			name:        "explicit type",
			args:        []string{"decode", "--type", "TransactionResult", fixture(t, "tx_failed.res")},
			wantContain: []string{"TransactionResult", "TransactionResultCode"},
		},
		{
			name:        "contract data instance storage",
			args:        []string{"decode", "--type", "ContractDataEntry", fixture(t, "contract_data_instance")},
			wantContain: []string{"ContractDataEntry", "instance storage key", "Durability: persistent", "Contract: CDFP5OV6AAAQEAYEAUDAOCAJBIFQYDIOB4IBCEQTCQKRMFYYDENBWGZ3"},
		},
		{
			name:        "contract data temporary storage",
			args:        []string{"decode", "--type", "ContractDataEntry", fixture(t, "contract_data_temporary")},
			wantContain: []string{"Durability: temporary", "Sym: SEEN"},
		},
		{
			name:        "ledger header",
			args:        []string{"decode", "--type", "LedgerHeader", fixture(t, "ledger_header")},
			wantContain: []string{"LedgerHeader", "protocol 22", "104591297310.9999952", "0.5000000 (stroops: 5000000)"},
		},
		{
			name:        "ledger header history entry",
			args:        []string{"decode", "--type", "LedgerHeaderHistoryEntry", fixture(t, "ledger_header_history")},
			wantContain: []string{"LedgerHeaderHistoryEntry", "Header", "protocol 22"},
		},
		{
			name:        "bucket entry tombstone",
			args:        []string{"decode", "--type", "BucketEntry", fixture(t, "bucket_entry_dead")},
			wantContain: []string{"BucketEntry", "dead entry (tombstone)", "LedgerEntryTypeTtl"},
		},
		{
			name:        "bucket metadata hot archive",
			args:        []string{"decode", "--type", "BucketMetadata", fixture(t, "bucket_metadata")},
			wantContain: []string{"BucketMetadata", "protocol 22", "BucketListType"},
		},
		{
			name:        "scp envelope",
			args:        []string{"decode", "--type", "ScpEnvelope", fixture(t, "scp_envelope")},
			wantContain: []string{"ScpEnvelope", "externalize", "GBIFCUSTKRKVMV2YLFNFWXC5LZPWAYLCMNSGKZTHNBUWU23MNVXG6NJZ"},
		},
		{
			name:        "scp quorum set",
			args:        []string{"decode", "--type", "ScpQuorumSet", fixture(t, "scp_quorum_set")},
			wantContain: []string{"ScpQuorumSet", "InnerSets", "GBYHC4TTOR2XM53YPF5HW7D5PZ7YBAMCQOCILBUHRCEYVC4MRWHI66TB"},
		},
		{
			name:        "ttl entry",
			args:        []string{"decode", "--type", "TtlEntry", fixture(t, "ttl_entry")},
			wantContain: []string{"TtlEntry", "live through ledger 55281000"},
		},
		{
			name:        "eviction iterator",
			args:        []string{"decode", "--type", "EvictionIterator", fixture(t, "eviction_iterator")},
			wantContain: []string{"EvictionIterator", "BucketFileOffset", "IsCurrBucket"},
		},
		{
			name:        "depth limit",
			args:        []string{"decode", "--depth", "2", fixture(t, "tx_success.env")},
			wantContain: []string{"hidden"},
		},
		{
			name:        "candidates for ambiguous input",
			args:        []string{"decode", "--candidates", "AAAAAA=="},
			wantContain: []string{"Memo", "Asset", "types matched"},
		},
		{
			name:        "offer entry ledger type",
			args:        []string{"decode", "--type", "OfferEntry", fixture(t, "offer_entry")},
			wantContain: []string{"OfferEntry", "OfferId", "7/3 (= 2.3333333)", "GAISEM2EKVTHPCEZVK54ZXPO74ABCIRTIRKWM54ITGVLXTG5537QAQZ5"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stdout, _, err := run(t, tc.stdin, tc.args...)
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			for _, want := range tc.wantContain {
				if !strings.Contains(stdout, want) {
					t.Errorf("output does not contain %q\n%s", want, stdout)
				}
			}
		})
	}
}

func TestDecodeJSONIsPipeable(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "decode", "--json", fixture(t, "tx_success.env"))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	var doc struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("--json output is not valid JSON: %v\n%s", err, stdout)
	}
	if doc.Type != "TransactionEnvelope" {
		t.Errorf("type = %q, want TransactionEnvelope", doc.Type)
	}
	if len(doc.Value) == 0 {
		t.Error("value is empty")
	}
}

func TestDecodeUsesEnvironmentTheme(t *testing.T) {
	t.Setenv("LENS_THEME", "light")
	t.Setenv("LENS_THEME_LIGHT_KEY", "38;5;39")

	stdout, _, err := run(t, "", "decode", "--color", "always", fixture(t, "tx_success.env"))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !strings.Contains(stdout, "\x1b[38;5;39m") {
		t.Error("decode output did not use the environment-configured theme")
	}
}

func TestDecodeReportsInvalidEnvironmentTheme(t *testing.T) {
	t.Setenv("LENS_THEME", "unknown")

	_, _, err := run(t, "", "decode", fixture(t, "tx_success.env"))
	if err == nil || !strings.Contains(err.Error(), "LENS_THEME") {
		t.Fatalf("Execute() error = %v, want invalid LENS_THEME error", err)
	}
}

func TestExplainCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		args        []string
		wantContain []string
	}{
		{
			name: "envelope alone",
			args: []string{"explain", fixture(t, "tx_soroban.env")},
			wantContain: []string{
				"Transaction from", "Operations", "invoke_host_function",
			},
		},
		{
			name: "result alone",
			args: []string{"explain", fixture(t, "tx_failed.res")},
			wantContain: []string{
				"Outcome", "tx_fee_bump_inner_failed",
			},
		},
		{
			name: "paired envelope and result",
			args: []string{
				"explain", fixture(t, "tx_failed.env"),
				"--result", fixture(t, "tx_failed.res"),
			},
			wantContain: []string{
				"failed at operation 0",
				"invoke_host_function",
				"trapped",
				"Outcome",
			},
		},
		{
			name: "paired markdown report",
			args: []string{
				"explain", fixture(t, "tx_failed.env"),
				"--result", fixture(t, "tx_failed.res"), "--markdown",
			},
			wantContain: []string{
				"[STATUS: FAILED]",
				"| Transaction | Details |",
				"| Status | Failed |",
				"| # | Operation | Source | Description | Result | Status | Hint |",
				"invoke_host_function_trapped",
			},
		},
		{
			name: "paired via files",
			args: []string{
				"explain", "--file", fixturePath("tx_failed.env"),
				"--result-file", fixturePath("tx_failed.res"),
			},
			wantContain: []string{"failed at operation 0"},
		},
		{
			name: "verbose shows constants",
			args: []string{
				"explain", fixture(t, "tx_failed.res"), "--verbose",
			},
			wantContain: []string{"TransactionResultCode"},
		},
		{
			name: "isolate flag pinpoints failing op",
			args: []string{
				"explain", fixture(t, "tx_failed.env"),
				"--result", fixture(t, "tx_failed.res"),
				"--isolate",
			},
			wantContain: []string{
				"Failure Isolation Report",
				"Failing Op Index:  0",
				"Execution Failure: true",
				"invoke_host_function_trapped",
			},
		},
		{
			name: "check-expiry flag evaluates preconditions",
			args: []string{
				"explain", fixture(t, "tx_success.env"),
				"--check-expiry",
				"--reference-time", "2026-10-21T12:00:00Z",
			},
			wantContain: []string{"Preconditions"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stdout, _, err := run(t, "", tc.args...)
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			for _, want := range tc.wantContain {
				if !strings.Contains(stdout, want) {
					t.Errorf("output does not contain %q\n%s", want, stdout)
				}
			}
		})
	}
}

func TestExplainMarkdownRendersDiagnosticTrace(t *testing.T) {
	t.Parallel()

	panicTopic := xdr.ScSymbol("panic")
	panicMessage := xdr.ScString("assertion failed: balance >= amount")
	meta := xdr.TransactionMeta{
		V: 3,
		V3: &xdr.TransactionMetaV3{
			SorobanMeta: &xdr.SorobanTransactionMeta{
				ReturnValue: xdr.ScVal{Type: xdr.ScValTypeScvVoid},
				DiagnosticEvents: []xdr.DiagnosticEvent{{
					InSuccessfulContractCall: false,
					Event: xdr.ContractEvent{
						Type: xdr.ContractEventTypeDiagnostic,
						Body: xdr.ContractEventBody{
							V: 0,
							V0: &xdr.ContractEventV0{
								Topics: []xdr.ScVal{{
									Type: xdr.ScValTypeScvSymbol,
									Sym:  &panicTopic,
								}},
								Data: xdr.ScVal{
									Type: xdr.ScValTypeScvString,
									Str:  &panicMessage,
								},
							},
						},
					},
				}},
			},
		},
	}
	metaPayload, err := lens.SafeMarshalBase64(&meta)
	if err != nil {
		t.Fatalf("marshalling diagnostic metadata: %v", err)
	}

	stdout, _, err := run(t, "", "explain", fixture(t, "tx_failed.env"),
		"--result", fixture(t, "tx_failed.res"), "--meta", metaPayload, "--markdown")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	for _, want := range []string{
		"<details>\n<summary>Diagnostic Trace</summary>",
		"[failed] diagnostic event topics=[panic] data=\"assertion failed: balance >= amount\"",
		"</details>",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("Markdown output does not contain %q:\n%s", want, stdout)
		}
	}
}

func TestExplainJSON(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "explain", "--json",
		fixture(t, "tx_failed.env"), "--result", fixture(t, "tx_failed.res"))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	var doc struct {
		Kind       string `json:"kind"`
		Headline   string `json:"headline"`
		Operations []struct {
			Type   string `json:"type"`
			Result *struct {
				Code    string `json:"code"`
				Success bool   `json:"success"`
			} `json:"result"`
		} `json:"operations"`
		Outcome *struct {
			Success bool `json:"success"`
		} `json:"outcome"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("--json output is not valid JSON: %v\n%s", err, stdout)
	}
	if doc.Outcome == nil || doc.Outcome.Success {
		t.Error("Outcome.Success should be false for the failed fixture")
	}
	if len(doc.Operations) == 0 || doc.Operations[0].Result == nil {
		t.Fatal("operations carry no result")
	}
	if doc.Operations[0].Result.Code != "invoke_host_function_trapped" {
		t.Errorf("operation code = %q, want invoke_host_function_trapped",
			doc.Operations[0].Result.Code)
	}
}

// TestExplainFailOnErrorExitCode covers the CI-gate behaviour.
func TestExplainFailOnErrorExitCode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		env, res string
		wantCode int
	}{
		{"failed transaction exits 2", "tx_failed.env", "tx_failed.res", 2},
		{"successful transaction exits 0", "tx_soroban.env", "tx_soroban.res", 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := run(t, "", "explain", fixture(t, tc.env),
				"--result", fixture(t, tc.res), "--fail-on-error")
			gotCode, printable := cli.ExitCode(err)
			if gotCode != tc.wantCode {
				t.Errorf("exit code = %d, want %d (err=%v)", gotCode, tc.wantCode, err)
			}
			if tc.wantCode != 0 && printable {
				t.Error("a --fail-on-error exit should not print as an error message")
			}
		})
	}
}

func TestDiffCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		args        []string
		wantContain []string
	}{
		{
			name:        "differing files",
			args:        []string{"diff", fixturePath("tx_soroban.res"), fixturePath("tx_failed.res")},
			wantContain: []string{"Result.Code", "changed"},
		},
		{
			name:        "identical files",
			args:        []string{"diff", fixturePath("tx_failed.res"), fixturePath("tx_failed.res")},
			wantContain: []string{"no differences"},
		},
		{
			name: "inline base64 operands",
			args: []string{"diff", fixture(t, "tx_soroban.res"), fixture(t, "tx_failed.res")},
			wantContain: []string{
				"Result.Code",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stdout, _, err := run(t, "", tc.args...)
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			for _, want := range tc.wantContain {
				if !strings.Contains(stdout, want) {
					t.Errorf("output does not contain %q\n%s", want, stdout)
				}
			}
		})
	}
}

func TestDiffExitCode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		left, right string
		wantCode    int
	}{
		// ExitDiffFound (2): completed, but the checked condition is false.
		{"differing values exit 2", "tx_soroban.res", "tx_failed.res", 2},
		{"identical values exit 0", "tx_failed.res", "tx_failed.res", 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := run(t, "", "diff", "--exit-code",
				fixturePath(tc.left), fixturePath(tc.right))
			gotCode, _ := cli.ExitCode(err)
			if gotCode != tc.wantCode {
				t.Errorf("exit code = %d, want %d (err=%v)", gotCode, tc.wantCode, err)
			}
		})
	}
}

func TestDiffQuietPrintsNothing(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "diff", "--quiet",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
	if stdout != "" {
		t.Errorf("--quiet printed output:\n%s", stdout)
	}
	if code, _ := cli.ExitCode(err); code != cli.ExitDiffFound {
		t.Errorf("exit code = %d, want %d", code, cli.ExitDiffFound)
	}
}

func TestDiffJSON(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "diff", "--json",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	var doc struct {
		LeftType  string `json:"left_type"`
		RightType string `json:"right_type"`
		Equal     bool   `json:"equal"`
		Changes   []struct {
			Path string `json:"path"`
			Op   string `json:"op"`
		} `json:"changes"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("--json output is not valid JSON: %v\n%s", err, stdout)
	}
	if doc.Equal {
		t.Error("equal = true for differing values")
	}
	if len(doc.Changes) == 0 {
		t.Fatal("no changes reported")
	}
	for _, c := range doc.Changes {
		if c.Path == "" || c.Op == "" {
			t.Errorf("change has empty path or op: %+v", c)
		}
	}
}

func TestDiffSemanticFlag(t *testing.T) {
	t.Parallel()

	leftRaw := xdr.ScVal{Type: xdr.ScValTypeScvI128, I128: &xdr.Int128Parts{Hi: 1, Lo: 5}}
	rightRaw := xdr.ScVal{Type: xdr.ScValTypeScvI128, I128: &xdr.Int128Parts{Hi: 1, Lo: 6}}
	left, err := xdr.MarshalBase64(leftRaw)
	if err != nil {
		t.Fatalf("MarshalBase64(left) error = %v", err)
	}
	right, err := xdr.MarshalBase64(rightRaw)
	if err != nil {
		t.Fatalf("MarshalBase64(right) error = %v", err)
	}
	stdout, _, err := run(t, "", "diff", "--type", "ScVal", "--semantic", left, right)
	if err != nil {
		t.Fatalf("diff --semantic error = %v", err)
	}
	for _, want := range []string{"18446744073709551621", "18446744073709551622"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("semantic diff output does not contain %q:\n%s", want, stdout)
		}
	}
}

func TestMetaDiffCommand(t *testing.T) {
	t.Parallel()

	meta := xdr.TransactionMeta{V: 0, Operations: &[]xdr.OperationMeta{}}
	payload, err := xdr.MarshalBase64(meta)
	if err != nil {
		t.Fatalf("MarshalBase64() error = %v", err)
	}

	stdout, _, err := run(t, "", "meta-diff", payload)
	if err != nil {
		t.Fatalf("meta-diff error = %v", err)
	}
	if !strings.Contains(stdout, "no balance changes") {
		t.Errorf("meta-diff output = %q, want empty-delta message", stdout)
	}

	stdout, _, err = run(t, payload, "meta-diff", "--json", "-")
	if err != nil {
		t.Fatalf("meta-diff --json from stdin error = %v", err)
	}
	var result struct {
		Changes []json.RawMessage `json:"changes"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("meta-diff JSON is invalid: %v\n%s", err, stdout)
	}
	if len(result.Changes) != 0 {
		t.Errorf("meta-diff JSON has %d changes, want 0", len(result.Changes))
	}

	metaPath := filepath.Join(t.TempDir(), "transaction-meta.xdr")
	if err := os.WriteFile(metaPath, []byte(payload), 0o600); err != nil {
		t.Fatalf("WriteFile(metadata fixture) error = %v", err)
	}
	stdout, _, err = run(t, "", "meta-diff", "--file", metaPath)
	if err != nil {
		t.Fatalf("meta-diff --file error = %v", err)
	}
	if !strings.Contains(stdout, "no balance changes") {
		t.Errorf("meta-diff --file output = %q, want empty-delta message", stdout)
	}
}

func TestTypesCommand(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "types")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	for _, want := range []string{"TransactionEnvelope", "TransactionResult", "ScVal"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("types output does not list %q", want)
		}
	}
}

func TestVersionCommand(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "version")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	for _, want := range []string{"lens ", "commit: ", "built: ", "go: go"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("version output missing %q:\n%s", want, stdout)
		}
	}
}

func TestVersionJSON(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "version", "--json")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	var got struct {
		Version    string `json:"version"`
		Commit     string `json:"commit"`
		Dirty      bool   `json:"dirty"`
		Date       string `json:"date"`
		GoVersion  string `json:"goVersion"`
		SDKVersion string `json:"sdkVersion"`
		XDRVersion string `json:"xdrVersion"`
		LegacyGo   string `json:"go_version"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("version --json is not valid JSON: %v\n%s", err, stdout)
	}
	if got.Version == "" || got.Commit == "" || got.Date == "" || !strings.HasPrefix(got.GoVersion, "go") {
		t.Errorf("version --json has incomplete build information: %+v", got)
	}
	if got.SDKVersion != "" && got.SDKVersion != "v0.7.3" {
		t.Errorf("version --json sdkVersion = %q, want v0.7.3", got.SDKVersion)
	}
	if got.SDKVersion == "" {
		t.Log("sdkVersion empty (expected in go test; covered by TestBuildInfoFromInjectedBuildInfo)")
	}
	if got.LegacyGo != got.GoVersion {
		t.Errorf("version --json go_version = %q, want %q", got.LegacyGo, got.GoVersion)
	}
}

// TestErrorsAreReported covers the paths a user hits by mistake.
func TestErrorsAreReported(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
	}{
		{"invalid base64", []string{"decode", "!!!not base64!!!"}},
		{"unknown type", []string{"decode", "--type", "NoSuchType", "AAAAAA=="}},
		{"missing file", []string{"decode", "--file", "/nonexistent/path.xdr"}},
		{"explain unsupported type", []string{"explain", "AAAAAA=="}},
		{"diff needs two operands", []string{"diff", "AAAAAA=="}},
		{"explain bad result", []string{"explain", fixture(t, "tx_failed.env"), "--result", "!!!"}},
		{"asset invalid base64", []string{"asset", "!!!not base64!!!"}},
		{"asset non-asset payload", []string{"asset", fixture(t, "overlay_hello")}},
		{"asset empty network", []string{"asset", "--network", "", fixture(t, "asset_native")}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := run(t, "", tc.args...)
			if err == nil {
				t.Fatal("Execute() error = nil, want an error")
			}
			code, printable := cli.ExitCode(err)
			if code == 0 {
				t.Error("exit code = 0 for an error")
			}
			if !printable {
				t.Error("a genuine error should be printable")
			}
		})
	}
}

// TestNoInputIsAnError guards against the CLI hanging or silently succeeding
// when given nothing to do.
func TestNoInputIsAnError(t *testing.T) {
	t.Parallel()

	_, _, err := run(t, "", "decode", "-")
	if err == nil {
		t.Error("decode with empty stdin error = nil, want an error")
	}
}

func TestBareInvocationPrintsHelp(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	for _, want := range []string{"decode", "explain", "diff", "asset", "Usage"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("bare invocation help does not mention %q", want)
		}
	}
}

func TestColorFlagIsHonoured(t *testing.T) {
	t.Parallel()

	always, _, err := run(t, "", "decode", "--color", "always", fixture(t, "tx_success.env"))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	never, _, err := run(t, "", "decode", "--color", "never", fixture(t, "tx_success.env"))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if !strings.Contains(always, "\x1b[") {
		t.Error("--color always produced no escape sequences")
	}
	if strings.Contains(never, "\x1b[") {
		t.Error("--color never produced escape sequences")
	}
}

// TestExplorerHyperlinks covers the CLI side of the OSC 8 contract: --network
// selects the Stellar Expert base, and the palette policy behind --color
// decides whether the escapes are emitted at all.
func TestExplorerHyperlinks(t *testing.T) {
	t.Parallel()

	env := fixture(t, "tx_failed.env")
	source := "GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ"

	t.Run("coloured explain links the source", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "explain", env, "--color", "always", "--network", "testnet")
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		want := format.FormatHyperlink(source, "https://stellar.expert/explorer/testnet/account/"+source)
		if !strings.Contains(stdout, want) {
			t.Errorf("explain output does not contain the OSC 8 link %q:\n%s", want, stdout)
		}
	})

	t.Run("explain defaults to mainnet", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "explain", env, "--color", "always")
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		want := format.FormatHyperlink(source, "https://stellar.expert/explorer/public/account/"+source)
		if !strings.Contains(stdout, want) {
			t.Errorf("explain output does not contain the mainnet link %q:\n%s", want, stdout)
		}
	})

	t.Run("--color never suppresses links", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "explain", env, "--color", "never", "--network", "testnet")
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if strings.Contains(stdout, "\x1b") {
			t.Errorf("--color never output contains escape sequences:\n%s", stdout)
		}
		if !strings.Contains(stdout, source) {
			t.Errorf("--color never output lost the plain address:\n%s", stdout)
		}
	})

	t.Run("piped output stays clean", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "explain", env)
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if strings.Contains(stdout, "\x1b]8;;") {
			t.Errorf("piped explain output contains a hyperlink escape:\n%s", stdout)
		}
	})

	t.Run("decode links contracts", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "decode", "--color", "always", "--network", "testnet", fixture(t, "tx_soroban.env"))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		contract := "CBGSBKYMYO6OMGHQXXNOBRGVUDFUDVC2XLC3SXON5R2SNXILR7XCKKY3"
		want := format.FormatHyperlink(contract, "https://stellar.expert/explorer/testnet/contract/"+contract)
		if !strings.Contains(stdout, want) {
			t.Errorf("decode output does not contain the contract link %q:\n%s", want, stdout)
		}
	})

	t.Run("decode without --network leaves addresses plain", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "decode", "--color", "always", fixture(t, "tx_soroban.env"))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if strings.Contains(stdout, "\x1b]8;;") {
			t.Errorf("decode output without --network contains a hyperlink escape:\n%s", stdout)
		}
	})
}

// TestExplainJSONShapeIsCamelCase pins the documented JSON contract for
// `explain --json`.
//
// The field names are part of the public interface: scripts and sibling tools
// address them with jq, so a rename is a breaking change and belongs in a
// release note rather than in a refactor. camelCase matches Horizon and
// Soroban RPC, which is what users already have in their fingers.
func TestExplainJSONShapeIsCamelCase(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "explain", "--json",
		fixture(t, "tx_failed.env"), "--result", fixture(t, "tx_failed.res"))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("--json output is not valid JSON: %v\n%s", err, stdout)
	}

	for _, want := range []string{"kind", "headline", "fee", "feeCharged", "operations", "outcome"} {
		if _, ok := doc[want]; !ok {
			t.Errorf("top-level JSON has no %q field; keys were %v", want, mapKeys(doc))
		}
	}
	// Go field names must not leak through.
	for _, unwanted := range []string{"Kind", "Headline", "Operations", "Outcome", "FeeCharged"} {
		if _, ok := doc[unwanted]; ok {
			t.Errorf("JSON leaked the Go field name %q", unwanted)
		}
	}

	outcome, ok := doc["outcome"].(map[string]any)
	if !ok {
		t.Fatalf("outcome is %T, want an object", doc["outcome"])
	}
	for _, want := range []string{"success", "reason", "innerReason", "failedOperations"} {
		if _, ok := outcome[want]; !ok {
			t.Errorf("outcome has no %q field; keys were %v", want, mapKeys(outcome))
		}
	}

	reason, ok := outcome["reason"].(map[string]any)
	if !ok {
		t.Fatalf("outcome.reason is %T, want an object", outcome["reason"])
	}
	for _, want := range []string{"code", "constant", "summary", "success"} {
		if _, ok := reason[want]; !ok {
			t.Errorf("reason has no %q field; keys were %v", want, mapKeys(reason))
		}
	}

	ops, ok := doc["operations"].([]any)
	if !ok || len(ops) == 0 {
		t.Fatalf("operations is %T, want a non-empty array", doc["operations"])
	}
	op, ok := ops[0].(map[string]any)
	if !ok {
		t.Fatalf("operations[0] is %T, want an object", ops[0])
	}
	for _, want := range []string{"index", "type", "result"} {
		if _, ok := op[want]; !ok {
			t.Errorf("operations[0] has no %q field; keys were %v", want, mapKeys(op))
		}
	}
}

func TestAssetCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		args        []string
		stdin       string
		wantContain []string
	}{
		{
			name:        "native asset on mainnet",
			args:        []string{"asset", fixture(t, "asset_native")},
			wantContain: []string{"native", "CAS3J7GYLGXMF6TDJBBYYSE3HQ6BBSMLNUQ34T6TZMYMW2EVH34XOWMA"},
		},
		{
			name:        "credit asset on mainnet",
			args:        []string{"asset", fixture(t, "asset_usdc")},
			wantContain: []string{"USDC", "credit_alphanum4", "CCW67TSZV3SSS2HXMBQ5JFGCKJNXKZM7UQUWUZPUTHXSTZLEO7SJMI75"},
		},
		{
			name:        "native asset on testnet",
			args:        []string{"asset", "--network", "testnet", fixture(t, "asset_native")},
			wantContain: []string{"testnet", "CDLZFC3SYJYDZT7K67VZ75HPJVIEUVNIXF47ZG2FB2RMQQVU2HHGCYSC"},
		},
		{
			name:        "custom passphrase",
			args:        []string{"asset", "--network", "Integration Test Network", fixture(t, "asset_native")},
			wantContain: []string{"Integration Test Network"},
		},
		{
			name:        "from stdin",
			args:        []string{"asset", "-"},
			stdin:       fixture(t, "asset_native"),
			wantContain: []string{"CAS3J7GYLGXMF6TDJBBYYSE3HQ6BBSMLNUQ34T6TZMYMW2EVH34XOWMA"},
		},
		{
			name:        "from file flag",
			args:        []string{"asset", "--file", fixturePath("asset_usdc")},
			wantContain: []string{"USDC:GA5ZSEJYB37JRC5AVCIA5MOP4RHTM335X2KGX3IHOJAPP5RE34K4KZVN"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stdout, _, err := run(t, tc.stdin, tc.args...)
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			for _, want := range tc.wantContain {
				if !strings.Contains(stdout, want) {
					t.Errorf("output does not contain %q\n%s", want, stdout)
				}
			}
		})
	}
}

func TestAssetCommandJSON(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "asset", "--json", fixture(t, "asset_usdc"))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	var doc struct {
		Type       string `json:"type"`
		Code       string `json:"code"`
		Issuer     string `json:"issuer"`
		Canonical  string `json:"canonical"`
		Native     bool   `json:"native"`
		ContractID string `json:"contractId"`
		Network    string `json:"network"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("--json output is not valid JSON: %v\n%s", err, stdout)
	}
	if doc.Type != "credit_alphanum4" || doc.Code != "USDC" || doc.Native {
		t.Errorf("asset = %+v, want a non-native USDC asset", doc)
	}
	if doc.ContractID != "CCW67TSZV3SSS2HXMBQ5JFGCKJNXKZM7UQUWUZPUTHXSTZLEO7SJMI75" {
		t.Errorf("contractId = %q, want the mainnet USDC contract", doc.ContractID)
	}
	if doc.Network != network.PublicNetworkPassphrase {
		t.Errorf("network = %q, want the mainnet passphrase", doc.Network)
	}
}

func TestTypesJSONCommand(t *testing.T) {
	t.Parallel()

	plain, _, err := run(t, "", "types")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	plainCount := len(strings.Fields(plain))

	stdout, _, err := run(t, "", "types", "--json")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	var envelope struct {
		SchemaVersion int `json:"schemaVersion"`
		Types         []struct {
			Name        string `json:"name"`
			Category    string `json:"category"`
			Description string `json:"description"`
			Priority    int    `json:"priority"`
			MinWireSize int    `json:"minWireSize"`
		} `json:"types"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("types --json output is not valid JSON: %v\n%s", err, stdout)
	}
	if envelope.SchemaVersion != 1 {
		t.Errorf("types --json schemaVersion = %d, want 1", envelope.SchemaVersion)
	}
	doc := envelope.Types
	if len(doc) != plainCount {
		t.Errorf("types --json lists %d types, plain output lists %d", len(doc), plainCount)
	}

	var hello *struct {
		Name        string `json:"name"`
		Category    string `json:"category"`
		Description string `json:"description"`
		Priority    int    `json:"priority"`
		MinWireSize int    `json:"minWireSize"`
	}
	for i := range doc {
		if doc[i].Name == "Hello" {
			hello = &doc[i]
		}
	}
	if hello == nil {
		t.Fatal("types --json does not include Hello")
	}
	if hello.Category != "overlay" || hello.Priority != 35 || hello.MinWireSize != 164 {
		t.Errorf("Hello entry = %+v, want overlay/35/164", hello)
	}
}

func mapKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestDecodeNewFormatsAndCommands(t *testing.T) {
	t.Parallel()

	fixturePayload := fixture(t, "tx_success.env")

	t.Run("decode --summary", func(t *testing.T) {
		stdout, _, err := run(t, "", "decode", "--summary", fixturePayload)
		if err != nil {
			t.Fatalf("decode --summary: %v", err)
		}
		if !strings.Contains(stdout, "TransactionEnvelope") || !strings.Contains(stdout, "type=v1") {
			t.Errorf("unexpected summary output: %s", stdout)
		}
	})

	t.Run("decode --format summary", func(t *testing.T) {
		stdout, _, err := run(t, "", "decode", "--format", "summary", fixturePayload)
		if err != nil {
			t.Fatalf("decode --format summary: %v", err)
		}
		if !strings.Contains(stdout, "TransactionEnvelope") {
			t.Errorf("unexpected summary output: %s", stdout)
		}
	})

	t.Run("decode --txrep", func(t *testing.T) {
		stdout, _, err := run(t, "", "decode", "--txrep", fixturePayload)
		if err != nil {
			t.Fatalf("decode --txrep: %v", err)
		}
		if !strings.Contains(stdout, "type: ENVELOPE_TYPE_TX") {
			t.Errorf("unexpected txrep output: %s", stdout)
		}
	})

	t.Run("decode --format txrep", func(t *testing.T) {
		stdout, _, err := run(t, "", "decode", "--format", "txrep", fixturePayload)
		if err != nil {
			t.Fatalf("decode --format txrep: %v", err)
		}
		if !strings.Contains(stdout, "type: ENVELOPE_TYPE_TX") {
			t.Errorf("unexpected txrep output: %s", stdout)
		}
	})

	t.Run("decode --csv", func(t *testing.T) {
		stdout, _, err := run(t, "", "decode", "--csv", fixturePayload)
		if err != nil {
			t.Fatalf("decode --csv: %v", err)
		}
		lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
		if len(lines) != 2 {
			t.Fatalf("decode --csv should emit a header and one row, got %d lines: %s", len(lines), stdout)
		}
		if !strings.HasPrefix(lines[0], "type,variant,source,fee_bump_source,") ||
			!strings.HasSuffix(lines[0], ",detail") {
			t.Errorf("unexpected csv header: %s", lines[0])
		}
		if !strings.HasPrefix(lines[1], "TransactionEnvelope,v1,") {
			t.Errorf("unexpected csv row: %s", lines[1])
		}
	})

	t.Run("decode --format csv", func(t *testing.T) {
		stdout, _, err := run(t, "", "decode", "--format", "csv", fixturePayload)
		if err != nil {
			t.Fatalf("decode --format csv: %v", err)
		}
		if !strings.Contains(stdout, "TransactionEnvelope") {
			t.Errorf("unexpected csv output: %s", stdout)
		}
	})

	t.Run("decode --format html", func(t *testing.T) {
		stdout, _, err := run(t, "", "decode", "--format", "html", fixturePayload)
		if err != nil {
			t.Fatalf("decode --format html: %v", err)
		}
		if !strings.Contains(stdout, "<!DOCTYPE html>") {
			t.Errorf("unexpected html output: %s", stdout)
		}
	})

	t.Run("decode --format mermaid", func(t *testing.T) {
		stdout, _, err := run(t, "", "decode", "--format", "mermaid", fixturePayload)
		if err != nil {
			t.Fatalf("decode --format mermaid: %v", err)
		}
		// fixturePayload is an invoke-host-function envelope, which renders
		// as a sequence diagram; flowcharts are covered for non-Soroban XDR.
		if !strings.HasPrefix(stdout, "sequenceDiagram") {
			t.Errorf("unexpected mermaid output: %s", stdout)
		}
	})

	t.Run("decode --format latex", func(t *testing.T) {
		stdout, _, err := run(t, "", "decode", "--format", "latex", fixturePayload)
		if err != nil {
			t.Fatalf("decode --format latex: %v", err)
		}
		if !strings.Contains(stdout, `\begin{table}`) || !strings.Contains(stdout, `\toprule`) {
			t.Errorf("unexpected latex output: %s", stdout)
		}
	})

	t.Run("decode --format dot", func(t *testing.T) {
		stdout, _, err := run(t, "", "decode", "--format", "dot", fixturePayload)
		if err != nil {
			t.Fatalf("decode --format dot: %v", err)
		}
		if !strings.HasPrefix(stdout, "digraph ") {
			t.Errorf("unexpected dot output: %s", stdout)
		}
	})

	t.Run("explain --format sarif", func(t *testing.T) {
		stdout, _, err := run(t, "", "explain", fixture(t, "tx_failed.env"),
			"--result", fixture(t, "tx_failed.res"), "--format", "sarif")
		if err != nil {
			t.Fatalf("explain --format sarif: %v", err)
		}
		if !strings.Contains(stdout, `"version": "2.1.0"`) ||
			!strings.Contains(stdout, "invoke_host_function_trapped") {
			t.Errorf("unexpected sarif output: %s", stdout)
		}
	})

	t.Run("decode --format junit", func(t *testing.T) {
		stdout, _, err := run(t, "", "decode", "--format", "junit", fixture(t, "tx_success.res"))
		if err != nil {
			t.Fatalf("decode --format junit: %v", err)
		}
		if !strings.Contains(stdout, `<?xml version="1.0" encoding="UTF-8"?>`) {
			t.Errorf("junit output is missing the XML declaration: %s", stdout)
		}
		if !strings.Contains(stdout, `<testsuite name="stellar-xdr-lens" tests="1" failures="0"`) {
			t.Errorf("unexpected junit output: %s", stdout)
		}
	})

	t.Run("explore command", func(t *testing.T) {
		stdout, _, err := run(t, "q\n", "explore", fixturePayload)
		if err != nil {
			t.Fatalf("explore: %v", err)
		}
		if !strings.Contains(stdout, "=== TransactionEnvelope Explorer ===") {
			t.Errorf("unexpected explore output: %s", stdout)
		}
	})

	t.Run("decode -i interactive", func(t *testing.T) {
		stdout, _, err := run(t, "q\n", "decode", "-i", fixturePayload)
		if err != nil {
			t.Fatalf("decode -i: %v", err)
		}
		if !strings.Contains(stdout, "Explorer") {
			t.Errorf("unexpected interactive output: %s", stdout)
		}
	})
}

func TestDecodeStreamAndCanonical(t *testing.T) {
	t.Parallel()

	rawFixture := fixture(t, "tx_success.env")

	// 1. Decode with --canonical flag
	stdout, stderr, err := run(t, "", "decode", "--canonical", rawFixture)
	if err != nil {
		t.Fatalf("expected --canonical to succeed on real fixture: %v, stderr: %s", err, stderr)
	}
	if !strings.Contains(stdout, "TransactionEnvelope") {
		t.Errorf("stdout missing TransactionEnvelope: %s", stdout)
	}

	// 2. Decode with --canonical failure
	badCanonical := rawFixture + "===" // corrupt padding
	_, _, err = run(t, "", "decode", "--canonical", badCanonical)
	if err == nil {
		t.Errorf("expected error on non-canonical input")
	}

	// 3. Decode with --stream base64 lines
	streamInput := rawFixture + "\n" + rawFixture + "\n"
	stdoutStream, stderrStream, err := run(t, streamInput, "decode", "--stream", "--json", "-")
	if err != nil {
		t.Fatalf("expected --stream to succeed: %v, stderr: %s", err, stderrStream)
	}
	if strings.Count(stdoutStream, "TransactionEnvelope") < 2 {
		t.Errorf("expected at least 2 occurrences in stream output, got: %s", stdoutStream)
	}
}

func TestEncodeCommand(t *testing.T) {
	t.Parallel()

	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	txJSON := `{
		"source_account": "` + validAccount + `",
		"fee": 100,
		"sequence": 12345,
		"operations": [
			{
				"type": "payment",
				"destination": "` + validAccount + `",
				"amount": 1000
			}
		]
	}`

	t.Run("encode_transaction_envelope", func(t *testing.T) {
		stdout, _, err := run(t, "", "encode", txJSON)
		if err != nil {
			t.Fatalf("encode failed: %v", err)
		}
		b64 := strings.TrimSpace(stdout)
		if len(b64) == 0 {
			t.Fatalf("expected base64 output")
		}
		// verify decoding back
		val, err := lens.Decode(b64)
		if err != nil || val.Type != "TransactionEnvelope" {
			t.Fatalf("failed decoding built transaction: %v", err)
		}
	})

	t.Run("encode_transaction_strict", func(t *testing.T) {
		stdout, _, err := run(t, "", "encode", "--strict", txJSON)
		if err != nil {
			t.Fatalf("strict encode failed: %v", err)
		}
		if len(strings.TrimSpace(stdout)) == 0 {
			t.Fatalf("expected base64 output")
		}
	})

	t.Run("encode_scval", func(t *testing.T) {
		stdout, _, err := run(t, "", "encode", "--scval", `{"symbol": "hello"}`)
		if err != nil {
			t.Fatalf("encode scval failed: %v", err)
		}
		b64 := strings.TrimSpace(stdout)
		val, err := lens.Decode(b64)
		if err != nil || val.Type != "ScVal" {
			t.Fatalf("failed decoding scval: %v", err)
		}
	})

	t.Run("encode_from_stdin", func(t *testing.T) {
		stdout, _, err := run(t, txJSON, "encode", "-")
		if err != nil {
			t.Fatalf("encode from stdin failed: %v", err)
		}
		if len(strings.TrimSpace(stdout)) == 0 {
			t.Fatalf("expected output from stdin")
		}
	})

	t.Run("encode_strict_error", func(t *testing.T) {
		badJSON := `{"source_account": "` + validAccount + `", "unknown_field": 123}`
		_, _, err := run(t, "", "encode", "--strict", badJSON)
		if err == nil {
			t.Fatalf("expected strict validation error")
		}
	})

	t.Run("encode_decode_document", func(t *testing.T) {
		// The document decode emits must encode back to the canonical XDR.
		document := `{"type":"Price","value":"7/3 (= 2.3333333)"}`
		stdout, _, err := run(t, "", "encode", document)
		if err != nil {
			t.Fatalf("encode document failed: %v", err)
		}
		if got, want := strings.TrimSpace(stdout), fixture(t, "price"); got != want {
			t.Errorf("encode document = %s, want %s", got, want)
		}
	})

	t.Run("encode_structural_value", func(t *testing.T) {
		// A malformed price has no enriched rendering, so decode emits the
		// struct fields; the encoder must reproduce them.
		document := `{"type":"Price","value":{"N":1,"D":0}}`
		stdout, _, err := run(t, "", "encode", document)
		if err != nil {
			t.Fatalf("encode structural value failed: %v", err)
		}
		if got, want := strings.TrimSpace(stdout), fixture(t, "price_zero"); got != want {
			t.Errorf("encode structural value = %s, want %s", got, want)
		}
	})

	t.Run("encode_explicit_type", func(t *testing.T) {
		document := `{"type":"Price","value":"7/3 (= 2.3333333)"}`
		stdout, _, err := run(t, "", "encode", "--type", "Price", document)
		if err != nil {
			t.Fatalf("encode --type failed: %v", err)
		}
		if got, want := strings.TrimSpace(stdout), fixture(t, "price"); got != want {
			t.Errorf("encode --type = %s, want %s", got, want)
		}
	})

	t.Run("encode_unknown_type", func(t *testing.T) {
		_, _, err := run(t, "", "encode", "--type", "NotAType", `{}`)
		if err == nil {
			t.Fatal("expected an unknown-type error")
		}
		if !errors.Is(err, lens.ErrUnknownType) {
			t.Errorf("error = %v, want ErrUnknownType", err)
		}
	})

	t.Run("encode_decode_pipeline", func(t *testing.T) {
		decoded, _, err := run(t, "", "decode", "--json", fixture(t, "ledger_header"))
		if err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		encoded, _, err := run(t, decoded, "encode", "-")
		if err != nil {
			t.Fatalf("encode failed: %v", err)
		}
		if got, want := strings.TrimSpace(encoded), fixture(t, "ledger_header"); got != want {
			t.Errorf("decode|encode pipeline = %s, want %s", got, want)
		}
	})
}

func TestDecodeSelectFlag(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		args           []string
		wantContain    []string
		wantNotContain []string
		wantError      bool
	}{
		{
			name:           "select fee field",
			args:           []string{"decode", "--file", fixturePath("tx_success.env"), "--select", "V1.Tx.Fee"},
			wantContain:    []string{"58002"},
			wantNotContain: []string{"TransactionEnvelope"},
		},
		{
			name:        "select fee field with json",
			args:        []string{"decode", "--file", fixturePath("tx_success.env"), "--select", "V1.Tx.Fee", "--json"},
			wantContain: []string{"58002"},
		},
		{
			name:           "select signatures with raw hex",
			args:           []string{"decode", "--file", fixturePath("tx_success.env"), "--select", "V1.Signatures[0].Signature", "--raw", "--raw-format", "hex"},
			wantContain:    []string{"9e9dfcffc2a451db2125c09ea8fa17e88af14fd044dee19f0453106ee5aab2df171177bf45c959ddc2c293a6bed1941d86d0b8a7ff93679931186800a0916703"},
			wantNotContain: []string{"TransactionEnvelope"},
		},
		{
			name:           "select signatures with raw base64",
			args:           []string{"decode", "--file", fixturePath("tx_success.env"), "--select", "V1.Signatures[0].Signature", "--raw", "--raw-format", "base64"},
			wantContain:    []string{"np38/8KkUdshJcCeqPoX6IrxT9BE3uGfBFMQbuWqst8XEXe/RclZ3cLCk6a+0ZQdhtC4p/+TZ5kxGGgAoJFnAw=="},
			wantNotContain: []string{"TransactionEnvelope"},
		},
		{
			name:        "query alias for select",
			args:        []string{"decode", "--file", fixturePath("tx_success.env"), "--query", "V1.Tx.Fee"},
			wantContain: []string{"58002"},
		},
		{
			name:      "select invalid path fails",
			args:      []string{"decode", "--file", fixturePath("tx_success.env"), "--select", "V1.Tx.NonExistent"},
			wantError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stdout, stderr, err := run(t, "", tc.args...)
			if tc.wantError {
				if err == nil {
					t.Fatalf("expected error for invalid path, got stdout: %s, stderr: %s", stdout, stderr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Execute() error = %v, stderr=%s", err, stderr)
			}
			for _, want := range tc.wantContain {
				if !strings.Contains(stdout, want) {
					t.Errorf("output does not contain %q\nstdout: %s\nstderr: %s", want, stdout, stderr)
				}
			}
			for _, notWant := range tc.wantNotContain {
				if strings.Contains(stdout, notWant) {
					t.Errorf("output should not contain %q\nstdout: %s", notWant, stdout)
				}
			}
		})
	}
}

func TestDecodeAccountFilter(t *testing.T) {
	t.Parallel()

	account := "GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6"

	stdout, _, err := run(t, "", "decode", "--file", fixturePath("tx_success.env"), "--account", account)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !strings.Contains(stdout, account) {
		t.Errorf("output does not contain account %q\n%s", account, stdout)
	}
	if !strings.Contains(stdout, "SourceAccount") {
		t.Errorf("output does not contain SourceAccount\n%s", stdout)
	}
	// Should not contain unrelated fields
	if strings.Contains(stdout, "Fee") || strings.Contains(stdout, "SeqNum") {
		t.Errorf("output should only contain account-related nodes\n%s", stdout)
	}
}

func TestDecodeOpTypeFilter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		opType         string
		wantContain    []string
		wantNotContain []string
	}{
		{
			name:        "filter invoke_host_function",
			opType:      "invoke_host_function",
			wantContain: []string{"Operations", "InvokeHostFunction", "ContractAddress"},
			// The filter keeps the path to the operation, so parent fields are still present
		},
		{
			name:           "filter payment (case insensitive)",
			opType:         "PAYMENT",
			wantContain:    []string{},
			wantNotContain: []string{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			args := []string{"decode", "--file", fixturePath("tx_success.env"), "--op-type", tc.opType}
			stdout, _, err := run(t, "", args...)
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			for _, want := range tc.wantContain {
				if !strings.Contains(stdout, want) {
					t.Errorf("output does not contain %q\n%s", want, stdout)
				}
			}
			for _, notWant := range tc.wantNotContain {
				if strings.Contains(stdout, notWant) {
					t.Errorf("output should not contain %q\n%s", notWant, stdout)
				}
			}
		})
	}
}

// contractSpecJSON is the output of
//
//	stellar contract info interface --wasm contract.wasm --output json
//
// (stellar-cli 27.1.0) for the module embedded in testdata/contract_code.txt.
const contractSpecJSON = `[{"function_v0":{"doc":"Adds one to the counter","name":"increment","inputs":[{"doc":"account paying for the call","name":"caller","type_":"address"}],"outputs":["u32"]}},{"udt_struct_v0":{"doc":"A 2-D point","lib":"","name":"Point","fields":[{"doc":"","name":"x","type_":"u32"},{"doc":"","name":"y","type_":"u32"}]}},{"udt_union_v0":{"doc":"Maybe a counter","lib":"","name":"MaybeCounter","cases":[{"void_v0":{"doc":"","name":"None"}},{"tuple_v0":{"doc":"","name":"Some","type_":["u32"]}}]}},{"udt_enum_v0":{"doc":"Traffic light states","lib":"","name":"Color","cases":[{"doc":"","name":"Red","value":0},{"doc":"","name":"Green","value":1}]}},{"udt_error_enum_v0":{"doc":"Errors the contract can raise","lib":"","name":"Error","cases":[{"doc":"","name":"NotInitialized","value":1}]}},{"event_v0":{"doc":"Emitted on every increment","lib":"","name":"increment","prefix_topics":["counter"],"params":[{"doc":"","name":"value","type_":"u32","location":"data"}],"data_format":"single_value"}}]`

// writeSpecFiles writes the contract_code fixture's WASM module and its JSON
// spec export to a temporary directory and returns both paths.
func writeSpecFiles(t *testing.T) (wasmPath, jsonPath string) {
	t.Helper()
	v, err := lens.DecodeAs(fixture(t, "contract_code"), "ContractCodeEntry")
	if err != nil {
		t.Fatalf("decoding contract_code fixture: %v", err)
	}
	entry, ok := v.Raw.(*xdr.ContractCodeEntry)
	if !ok {
		t.Fatalf("Raw = %T, want *xdr.ContractCodeEntry", v.Raw)
	}
	dir := t.TempDir()
	wasmPath = filepath.Join(dir, "contract.wasm")
	jsonPath = filepath.Join(dir, "contract.json")
	if err := os.WriteFile(wasmPath, entry.Code, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jsonPath, []byte(contractSpecJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	return wasmPath, jsonPath
}

func TestDecodeSpecFlag(t *testing.T) {
	t.Parallel()

	wasmPath, jsonPath := writeSpecFiles(t)
	sym := func(s string) xdr.ScVal {
		v := xdr.ScSymbol(s)
		return xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &v}
	}
	u32 := func(n uint32) xdr.ScVal {
		v := xdr.Uint32(n)
		return xdr.ScVal{Type: xdr.ScValTypeScvU32, U32: &v}
	}
	scMap := func(entries ...xdr.ScMapEntry) string {
		m := xdr.ScMap(entries)
		p := &m
		b64, err := xdr.MarshalBase64(xdr.ScVal{Type: xdr.ScValTypeScvMap, Map: &p})
		if err != nil {
			t.Fatal(err)
		}
		return b64
	}
	point := scMap(
		xdr.ScMapEntry{Key: sym("x"), Val: u32(3)},
		xdr.ScMapEntry{Key: sym("y"), Val: u32(4)},
	)
	notPoint := scMap(
		xdr.ScMapEntry{Key: sym("x"), Val: u32(3)},
		xdr.ScMapEntry{Key: sym("z"), Val: u32(4)},
	)

	tests := []struct {
		name        string
		spec        string
		payload     string
		wantContain []string
	}{
		{name: "wasm spec", spec: wasmPath, payload: point,
			wantContain: []string{"Type: ScValTypeScvMap  Point", "├─ x\n", "└─ y\n"}},
		{name: "json spec", spec: jsonPath, payload: point,
			wantContain: []string{"Type: ScValTypeScvMap  Point", "├─ x\n", "└─ y\n"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, _, err := run(t, "", "decode", "--color", "never", "--type", "ScVal", "--spec", tc.spec, tc.payload)
			if err != nil {
				t.Fatalf("decode --spec error = %v", err)
			}
			for _, want := range tc.wantContain {
				if !strings.Contains(out, want) {
					t.Errorf("output missing %q:\n%s", want, out)
				}
			}
		})
	}

	t.Run("falls back to the wire shape", func(t *testing.T) {
		t.Parallel()
		withSpec, _, err := run(t, "", "decode", "--color", "never", "--type", "ScVal", "--spec", jsonPath, notPoint)
		if err != nil {
			t.Fatalf("decode --spec error = %v", err)
		}
		plain, _, err := run(t, "", "decode", "--color", "never", "--type", "ScVal", notPoint)
		if err != nil {
			t.Fatalf("decode error = %v", err)
		}
		if withSpec != plain {
			t.Errorf("unmatched value changed with --spec:\n%s\nwant:\n%s", withSpec, plain)
		}
	})

	t.Run("invalid spec file", func(t *testing.T) {
		t.Parallel()
		bad := filepath.Join(t.TempDir(), "bad.json")
		if err := os.WriteFile(bad, []byte(`[{"nope":{}}]`), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := run(t, "", "decode", "--type", "ScVal", "--spec", bad, point)
		if !errors.Is(err, lens.ErrInvalidContractSpec) {
			t.Errorf("error = %v, want ErrInvalidContractSpec", err)
		}
	})
}

func TestDecodeAndExplainMultiSpecFlags(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	specAPath := filepath.Join(dir, "a.json")
	specBPath := filepath.Join(dir, "b.json")
	specA := `[{"udt_struct_v0":{"doc":"","lib":"","name":"OrderA","fields":[{"doc":"","name":"price","type_":"u32"},{"doc":"","name":"qty","type_":"u32"}]}},{"udt_enum_v0":{"doc":"","lib":"","name":"Side","cases":[{"doc":"","name":"Buy","value":0},{"doc":"","name":"Sell","value":1}]}},{"function_v0":{"doc":"","name":"place","inputs":[{"doc":"","name":"order","type_":{"udt":{"name":"OrderA"}}},{"doc":"","name":"side","type_":{"udt":{"name":"Side"}}}],"outputs":[]}}]`
	specB := `[{"udt_struct_v0":{"doc":"","lib":"","name":"PointB","fields":[{"doc":"","name":"x","type_":"u32"},{"doc":"","name":"y","type_":"u32"}]}}]`
	if err := os.WriteFile(specAPath, []byte(specA), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(specBPath, []byte(specB), 0o600); err != nil {
		t.Fatal(err)
	}

	var idABytes, idBBytes xdr.ContractId
	idABytes[0] = 0xAA
	idBBytes[0] = 0xBB
	idA, err := (xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeContract, ContractId: &idABytes}).String()
	if err != nil {
		t.Fatal(err)
	}
	idB, err := (xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeContract, ContractId: &idBBytes}).String()
	if err != nil {
		t.Fatal(err)
	}

	sym := func(s string) xdr.ScVal {
		v := xdr.ScSymbol(s)
		return xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &v}
	}
	u32 := func(n uint32) xdr.ScVal {
		v := xdr.Uint32(n)
		return xdr.ScVal{Type: xdr.ScValTypeScvU32, U32: &v}
	}
	scMap := func(entries ...xdr.ScMapEntry) xdr.ScVal {
		m := xdr.ScMap(entries)
		p := &m
		return xdr.ScVal{Type: xdr.ScValTypeScvMap, Map: &p}
	}

	orderMap := scMap(
		xdr.ScMapEntry{Key: sym("price"), Val: u32(42)},
		xdr.ScMapEntry{Key: sym("qty"), Val: u32(5)},
	)
	pointMap := scMap(
		xdr.ScMapEntry{Key: sym("x"), Val: u32(3)},
		xdr.ScMapEntry{Key: sym("y"), Val: u32(4)},
	)

	opMeta := xdr.OperationMetaV2{Events: []xdr.ContractEvent{
		{ContractId: &idABytes, Type: xdr.ContractEventTypeContract, Body: xdr.ContractEventBody{V: 0, V0: &xdr.ContractEventV0{Topics: []xdr.ScVal{sym("ev_a")}, Data: orderMap}}},
		{ContractId: &idBBytes, Type: xdr.ContractEventTypeContract, Body: xdr.ContractEventBody{V: 0, V0: &xdr.ContractEventV0{Topics: []xdr.ScVal{sym("ev_b")}, Data: pointMap}}},
	}}
	metaB64, err := xdr.MarshalBase64(opMeta)
	if err != nil {
		t.Fatal(err)
	}

	out, _, err := run(t, "", "decode", "--color", "never", "--type", "OperationMetaV2",
		"--spec", idA+":"+specAPath, "--spec", idB+":"+specBPath, metaB64)
	if err != nil {
		t.Fatalf("decode multi-spec error = %v", err)
	}
	for _, want := range []string{"OrderA", "price", "qty", "PointB"} {
		if !strings.Contains(out, want) {
			t.Errorf("decode output missing %q:\n%s", want, out)
		}
	}

	source := xdr.MustMuxedAddress("GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6")
	env := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{Tx: xdr.Transaction{
			SourceAccount: source,
			Fee:           100,
			SeqNum:        1,
			Operations: []xdr.Operation{{Body: xdr.OperationBody{
				Type: xdr.OperationTypeInvokeHostFunction,
				InvokeHostFunctionOp: &xdr.InvokeHostFunctionOp{HostFunction: xdr.HostFunction{
					Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
					InvokeContract: &xdr.InvokeContractArgs{
						ContractAddress: xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeContract, ContractId: &idABytes},
						FunctionName:    "place",
						Args:            []xdr.ScVal{orderMap, u32(1)},
					},
				}},
			}}},
		}},
	}
	envB64, err := xdr.MarshalBase64(env)
	if err != nil {
		t.Fatal(err)
	}

	expOut, _, err := run(t, "", "explain", "--color", "never", "--spec", idA+":"+specAPath, envB64)
	if err != nil {
		t.Fatalf("explain --spec error = %v", err)
	}
	wantExp := "order: OrderA{price: 42, qty: 5}, side: Side::Sell"
	if !strings.Contains(expOut, wantExp) {
		t.Errorf("explain output missing %q:\n%s", wantExp, expOut)
	}

	// Verify multi-contract diagnostic events in explain --meta --spec.
	res := xdr.TransactionResult{
		FeeCharged: 100,
		Result: xdr.TransactionResultResult{
			Code: xdr.TransactionResultCodeTxFailed,
			Results: &[]xdr.OperationResult{{
				Code: xdr.OperationResultCodeOpInner,
				Tr: &xdr.OperationResultTr{
					Type: xdr.OperationTypeInvokeHostFunction,
					InvokeHostFunctionResult: &xdr.InvokeHostFunctionResult{
						Code: xdr.InvokeHostFunctionResultCodeInvokeHostFunctionTrapped,
					},
				},
			}},
		},
	}
	resB64, err := xdr.MarshalBase64(res)
	if err != nil {
		t.Fatal(err)
	}
	meta := xdr.TransactionMeta{
		V: 3,
		V3: &xdr.TransactionMetaV3{
			SorobanMeta: &xdr.SorobanTransactionMeta{
				ReturnValue: xdr.ScVal{Type: xdr.ScValTypeScvVoid},
				DiagnosticEvents: []xdr.DiagnosticEvent{
					{
						InSuccessfulContractCall: false,
						Event: xdr.ContractEvent{
							ContractId: &idABytes,
							Type:       xdr.ContractEventTypeContract,
							Body:       xdr.ContractEventBody{V: 0, V0: &xdr.ContractEventV0{Topics: []xdr.ScVal{sym("ev_a")}, Data: orderMap}},
						},
					},
					{
						InSuccessfulContractCall: false,
						Event: xdr.ContractEvent{
							ContractId: &idBBytes,
							Type:       xdr.ContractEventTypeContract,
							Body:       xdr.ContractEventBody{V: 0, V0: &xdr.ContractEventV0{Topics: []xdr.ScVal{sym("ev_b")}, Data: pointMap}},
						},
					},
				},
			},
		},
	}
	txMetaB64, err := xdr.MarshalBase64(meta)
	if err != nil {
		t.Fatal(err)
	}
	expMetaOut, _, err := run(t, "", "explain", "--color", "never", "--json",
		"--result", resB64, "--meta", txMetaB64,
		"--spec", idA+":"+specAPath, "--spec", idB+":"+specBPath, envB64)
	if err != nil {
		t.Fatalf("explain --meta --spec error = %v", err)
	}
	for _, want := range []string{"OrderA{price: 42, qty: 5}", "PointB{x: 3, y: 4}"} {
		if !strings.Contains(expMetaOut, want) {
			t.Errorf("explain --meta --spec output missing %q:\n%s", want, expMetaOut)
		}
	}
}

func TestExplainMetaIncludesDiagnosticTrace(t *testing.T) {
	t.Parallel()

	fn := xdr.ScSymbol("fn_call")
	errSym := xdr.ScSymbol("error")
	harvest := xdr.ScSymbol("harvest")
	callee := xdr.ScBytes(make([]byte, 32))
	missing := xdr.ScErrorCodeScecMissingValue
	msg := xdr.ScString("trying to invoke non-existent contract function")
	meta := xdr.TransactionMeta{V: 4, V4: &xdr.TransactionMetaV4{DiagnosticEvents: []xdr.DiagnosticEvent{
		{Event: xdr.ContractEvent{Type: xdr.ContractEventTypeDiagnostic, Body: xdr.ContractEventBody{V0: &xdr.ContractEventV0{
			Topics: []xdr.ScVal{
				{Type: xdr.ScValTypeScvSymbol, Sym: &fn},
				{Type: xdr.ScValTypeScvBytes, Bytes: &callee},
				{Type: xdr.ScValTypeScvSymbol, Sym: &harvest},
			},
			Data: xdr.ScVal{Type: xdr.ScValTypeScvVoid},
		}}}},
		{Event: xdr.ContractEvent{Type: xdr.ContractEventTypeDiagnostic, Body: xdr.ContractEventBody{V0: &xdr.ContractEventV0{
			Topics: []xdr.ScVal{
				{Type: xdr.ScValTypeScvSymbol, Sym: &errSym},
				{Type: xdr.ScValTypeScvError, Error: &xdr.ScError{Type: xdr.ScErrorTypeSceWasmVm, Code: &missing}},
			},
			Data: xdr.ScVal{Type: xdr.ScValTypeScvString, Str: &msg},
		}}}},
	}}}
	metaB64, err := xdr.MarshalBase64(meta)
	if err != nil {
		t.Fatal(err)
	}

	out, _, err := run(t, "", "explain", "--color", "never",
		"--file", fixturePath("tx_failed.env"), "--result-file", fixturePath("tx_failed.res"), "--meta", metaB64)
	if err != nil {
		t.Fatalf("explain --meta error = %v", err)
	}
	for _, want := range []string{
		"Diagnostic events (2)",
		"✗ [0] [failed] fn_call",
		"✗ [1] [failed] error Error(WasmVm, MissingValue)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("explain output missing %q:\n%s", want, out)
		}
	}

	jsonOut, _, err := run(t, "", "explain", "--json",
		"--file", fixturePath("tx_failed.env"), "--result-file", fixturePath("tx_failed.res"), "--meta", metaB64)
	if err != nil {
		t.Fatalf("explain --json --meta error = %v", err)
	}
	var doc struct {
		Outcome struct {
			Diagnostics []lens.DiagnosticEventSummary `json:"diagnostics"`
		} `json:"outcome"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &doc); err != nil {
		t.Fatalf("explain --json output is not JSON: %v", err)
	}
	if got := len(doc.Outcome.Diagnostics); got != 2 {
		t.Fatalf("JSON outcome has %d diagnostics, want 2", got)
	}
	if got := doc.Outcome.Diagnostics[1].Error; got != "Error(WasmVm, MissingValue)" {
		t.Errorf("diagnostics[1].error = %q, want Error(WasmVm, MissingValue)", got)
	}
}

// outputDirFiles lists the file names in dir, sorted.
func outputDirFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading output directory: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func TestDecodeOutputDirBatch(t *testing.T) {
	t.Parallel()

	in := t.TempDir()
	for name, content := range map[string]string{
		"a.txt": fixture(t, "tx_success.env"),
		"b.txt": fixture(t, "tx_failed.env"),
	} {
		if err := os.WriteFile(filepath.Join(in, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "nested", "out")

	stdout, _, err := run(t, "", "decode", "--batch", in, "--type", "TransactionEnvelope", "--json", "--output-dir", out)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	want := []string{"0_TransactionEnvelope.json", "1_TransactionEnvelope.json"}
	if got := outputDirFiles(t, out); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("files = %v, want %v", got, want)
	}
	if strings.Contains(stdout, "SourceAccount") {
		t.Errorf("decoded content leaked to stdout:\n%s", stdout)
	}
	for _, name := range want {
		data, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if !json.Valid(data) {
			t.Errorf("%s is not valid JSON", name)
		}
		if !strings.Contains(string(data), "TransactionEnvelope") {
			t.Errorf("%s does not mention TransactionEnvelope", name)
		}
		if !strings.Contains(stdout, filepath.Join(out, name)) {
			t.Errorf("stdout does not report %s:\n%s", name, stdout)
		}
	}
}

func TestDecodeOutputDirBatchKeepsGoodFilesOnFailure(t *testing.T) {
	t.Parallel()

	in := t.TempDir()
	if err := os.WriteFile(filepath.Join(in, "a.txt"), []byte(fixture(t, "tx_success.env")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(in, "b.txt"), []byte("not xdr"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()

	_, _, err := run(t, "", "decode", "--batch", in, "--type", "TransactionEnvelope", "--output-dir", out)
	if err == nil {
		t.Fatal("Execute() error = nil, want a batch failure")
	}
	if got := outputDirFiles(t, out); len(got) != 1 || got[0] != "0_TransactionEnvelope.txt" {
		t.Errorf("files = %v, want only 0_TransactionEnvelope.txt", got)
	}
}

func TestDecodeOutputDirMulti(t *testing.T) {
	t.Parallel()

	out := t.TempDir()
	stdin := fixture(t, "tx_success.env") + "\n" + fixture(t, "tx_failed.env") + "\n"
	if _, _, err := run(t, stdin, "decode", "--multi", "--type", "TransactionEnvelope", "--yaml", "--output-dir", out); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	want := []string{"0_TransactionEnvelope.yaml", "1_TransactionEnvelope.yaml"}
	if got := outputDirFiles(t, out); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("files = %v, want %v", got, want)
	}
	data, err := os.ReadFile(filepath.Join(out, want[0]))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "TransactionEnvelope") {
		t.Errorf("%s does not describe a TransactionEnvelope:\n%s", want[0], data)
	}
}

func TestDecodeOutputDirStream(t *testing.T) {
	t.Parallel()

	var framed bytes.Buffer
	for _, name := range []string{"tx_success.env", "tx_failed.env", "tx_feebump.env"} {
		raw, err := base64.StdEncoding.DecodeString(fixture(t, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := lens.WriteRecordMarking(&framed, raw, 0); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(t.TempDir(), "records.xdr")
	if err := os.WriteFile(file, framed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()

	if _, _, err := run(t, "", "decode", "--stream", "--file", file, "--type", "TransactionEnvelope", "--json", "--output-dir", out); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	want := []string{"0_TransactionEnvelope.json", "1_TransactionEnvelope.json", "2_TransactionEnvelope.json"}
	if got := outputDirFiles(t, out); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("files = %v, want %v", got, want)
	}
}

func TestDecodeOutputDirSinglePayloadUsesDetectedType(t *testing.T) {
	t.Parallel()

	out := t.TempDir()
	if _, _, err := run(t, "", "decode", "--output-dir", out, fixture(t, "tx_success.env")); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got := outputDirFiles(t, out); len(got) != 1 || got[0] != "0_TransactionEnvelope.txt" {
		t.Errorf("files = %v, want [0_TransactionEnvelope.txt]", got)
	}
}

func TestDecodeOutputDirRejectsConflictingFlags(t *testing.T) {
	t.Parallel()

	out := t.TempDir()
	tests := [][]string{
		{"decode", "--output-dir", out, "--output", filepath.Join(out, "x.txt"), "AAAA"},
		{"decode", "--output-dir", out, "--interactive", "AAAA"},
	}
	for _, args := range tests {
		_, _, err := run(t, "", args...)
		if !errors.Is(err, lens.ErrInvalidArgument) {
			t.Errorf("Execute(%v) error = %v, want ErrInvalidArgument", args, err)
		}
	}
}

func TestDecodeOutputDir(t *testing.T) {
	t.Parallel()

	envXDR := fixture(t, "tx_success.env")
	resXDR := fixture(t, "tx_failed.res")

	t.Run("batch_creates_dir_and_writes_individual_json_files", func(t *testing.T) {
		t.Parallel()

		inDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(inDir, "01_env.txt"), []byte(envXDR+"\n"), 0o644); err != nil {
			t.Fatalf("writing fixture 1: %v", err)
		}
		if err := os.WriteFile(filepath.Join(inDir, "02_res.txt"), []byte(resXDR+"\n"), 0o644); err != nil {
			t.Fatalf("writing fixture 2: %v", err)
		}

		outDir := filepath.Join(t.TempDir(), "nested", "out")
		stdout, _, err := run(t, "", "decode", "--batch", inDir, "--json", "--output-dir", outDir)
		if err != nil {
			t.Fatalf("decode --batch --output-dir error = %v", err)
		}
		if !strings.Contains(stdout, "Batch summary: 2 file(s) processed, all succeeded") {
			t.Errorf("unexpected stdout:\n%s", stdout)
		}

		wantFiles := []struct {
			name     string
			wantType string
		}{
			{name: "0_TransactionEnvelope.json", wantType: "TransactionEnvelope"},
			{name: "1_TransactionResult.json", wantType: "TransactionResult"},
		}
		for _, wf := range wantFiles {
			data, readErr := os.ReadFile(filepath.Join(outDir, wf.name))
			if readErr != nil {
				t.Fatalf("expected file %s: %v", wf.name, readErr)
			}
			var doc struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(data, &doc); err != nil {
				t.Fatalf("file %s is not valid JSON: %v\n%s", wf.name, err, string(data))
			}
			if doc.Type != wf.wantType {
				t.Errorf("file %s type = %q, want %q", wf.name, doc.Type, wf.wantType)
			}
		}
	})

	t.Run("multi_stream_writes_separate_files", func(t *testing.T) {
		t.Parallel()

		outDir := filepath.Join(t.TempDir(), "multi_out")
		input := envXDR + "\n" + resXDR + "\n"
		_, _, err := run(t, input, "decode", "--multi", "--json", "--output-dir", outDir)
		if err != nil {
			t.Fatalf("decode --multi --output-dir error = %v", err)
		}

		for _, name := range []string{"0_TransactionEnvelope.json", "1_TransactionResult.json"} {
			data, readErr := os.ReadFile(filepath.Join(outDir, name))
			if readErr != nil {
				t.Fatalf("expected file %s: %v", name, readErr)
			}
			if !json.Valid(data) {
				t.Errorf("file %s does not contain valid JSON", name)
			}
		}
	})

	t.Run("stream_writes_separate_files", func(t *testing.T) {
		t.Parallel()

		outDir := filepath.Join(t.TempDir(), "stream_out")
		input := envXDR + "\n" + resXDR + "\n"
		_, _, err := run(t, input, "decode", "--stream", "--output-dir", outDir)
		if err != nil {
			t.Fatalf("decode --stream --output-dir error = %v", err)
		}

		first, err := os.ReadFile(filepath.Join(outDir, "0_TransactionEnvelope.txt"))
		if err != nil {
			t.Fatalf("expected 0_TransactionEnvelope.txt: %v", err)
		}
		if !strings.Contains(string(first), "TransactionEnvelope") {
			t.Errorf("0_TransactionEnvelope.txt missing type header:\n%s", string(first))
		}

		second, err := os.ReadFile(filepath.Join(outDir, "1_TransactionResult.txt"))
		if err != nil {
			t.Fatalf("expected 1_TransactionResult.txt: %v", err)
		}
		if !strings.Contains(string(second), "TransactionResult") {
			t.Errorf("1_TransactionResult.txt missing type header:\n%s", string(second))
		}
	})

	t.Run("rejects_combining_output_and_output_dir", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		_, _, err := run(t, "", "decode", "--output", filepath.Join(dir, "out.txt"), "--output-dir", filepath.Join(dir, "dir"), envXDR)
		if err == nil {
			t.Fatal("expected error when combining --output and --output-dir")
		}
		if !errors.Is(err, lens.ErrInvalidArgument) {
			t.Errorf("error = %v, want ErrInvalidArgument", err)
		}
	})
}
