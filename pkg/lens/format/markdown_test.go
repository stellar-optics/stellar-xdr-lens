package format_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens/format"
)

func TestMarkdownFormatterCanonicalFixtures(t *testing.T) {
	tests := []struct {
		name        string
		result      string
		wantContain []string
	}{
		{
			name:   "tx_success.env",
			result: "tx_success.res",
			wantContain: []string{
				"| Status | Succeeded |",
				"| # | Operation | Source | Status | Details |",
				"`[STATUS: SUCCEEDED]`",
				"| Succeeded |",
			},
		},
		{
			name:   "tx_failed.env",
			result: "tx_failed.res",
			wantContain: []string{
				"| Status | Failed |",
				"`[STATUS: FAILED]`",
				"<details><summary>Diagnostic Trace</summary>",
				"invoke_host_function_trapped",
				"| Failed |",
			},
		},
		{
			name:   "tx_feebump.env",
			result: "tx_failed.res",
			wantContain: []string{
				"| Fee-bump source |",
				"| Inner result |",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			envelope := decodeFixture(t, tc.name)
			result := decodeFixture(t, tc.result)
			summary, err := lens.ExplainPair(envelope, result)
			if err != nil {
				t.Fatalf("ExplainPair() error = %v", err)
			}

			var out bytes.Buffer
			if err := format.NewMarkdownFormatter().FormatSummary(&out, summary); err != nil {
				t.Fatalf("FormatSummary() error = %v", err)
			}
			got := out.String()
			for _, want := range tc.wantContain {
				if !strings.Contains(got, want) {
					t.Errorf("Markdown output does not contain %q:\n%s", want, got)
				}
			}
			// Above the diagnostic trace, every line is a badge or a table row.
			tables, trace, hasTrace := strings.Cut(got, "<details>")
			if hasTrace != (tc.name != "tx_success.env") {
				t.Errorf("diagnostic trace present = %t for %s:\n%s", hasTrace, tc.name, got)
			}
			if hasTrace && !strings.HasSuffix(trace, "</details>\n") {
				t.Errorf("diagnostic trace is not closed:\n%s", trace)
			}
			for _, line := range strings.Split(strings.TrimSuffix(tables, "\n"), "\n") {
				if line == "" {
					continue
				}
				if !strings.HasPrefix(line, "|") && !strings.HasPrefix(line, "`[") {
					t.Errorf("expected a badge or Markdown table row, got %q", line)
				}
			}
		})
	}
}

func TestMarkdownFormatterFormatValue(t *testing.T) {
	value := decodeFixture(t, "tx_success.env")

	var out bytes.Buffer
	if err := format.NewMarkdownFormatter().Format(&out, value); err != nil {
		t.Fatalf("Format() error = %v", err)
	}
	if !strings.Contains(out.String(), "| Transaction | Details |") {
		t.Errorf("Format() output is not a Markdown table:\n%s", out.String())
	}

	if err := format.NewMarkdownFormatter().Format(&out, nil); err == nil {
		t.Error("Format(nil) error = nil, want error")
	}
	if err := format.NewMarkdownFormatter().Format(&out, &lens.Value{Type: "ScVal"}); err == nil {
		t.Error("Format(value without a node) error = nil, want error")
	}
	if err := format.NewMarkdownFormatter().Format(&out, &lens.Value{
		Type: "ScVal",
		Node: &lens.Node{},
	}); err == nil {
		t.Error("Format(non-transaction) error = nil, want error")
	}
}

func TestMarkdownFormatterFormatSummaryEscapesAndHandlesOptionalFields(t *testing.T) {
	summary := &lens.Summary{
		Headline:    "failed | transaction\\path\nwith a line break",
		Source:      "source|account",
		SeqNum:      17,
		Fee:         100,
		FeeCharged:  80,
		Memo:        "first line\nsecond | line",
		SignatureCt: 1,
		Preconds:    []string{"valid | condition"},
		Operations: []lens.OpSummary{
			{
				Index:  0,
				Type:   "payment",
				Source: "op|source",
				Detail: "send | funds\nnow",
				Result: &lens.Reason{
					Code:    "payment_underfunded",
					Summary: "not enough | funds",
					Hint:    "add funds\nfirst",
				},
			},
			{
				Index:  1,
				Type:   "manage_data",
				Detail: "manage_data",
				Result: &lens.Reason{Code: "success", Success: true},
			},
			{Index: 2, Type: "unknown"},
		},
		Outcome: &lens.Outcome{
			Diagnostics: []lens.DiagnosticEventSummary{
				{Index: 0, Kind: "fn_call", Failed: true, Text: "fn_call with ``` fence"},
				{Index: 1, Kind: "log", Text: "log line"},
			},
			Success: false,
			Reason: lens.Reason{
				Code:    "tx_failed",
				Summary: "some operation failed",
			},
			InnerReason: &lens.Reason{
				Code:    "inner_failed",
				Summary: "inner result",
			},
		},
	}

	var out bytes.Buffer
	if err := format.NewMarkdownFormatter().FormatSummary(&out, summary); err != nil {
		t.Fatalf("FormatSummary() error = %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"| Summary | failed \\| transaction\\\\path<br>with a line break |",
		"| Source | source\\|account |",
		"| Fee bid (stroops) | 100 |",
		"| Fee charged (stroops) | 80 |",
		"| Memo | first line<br>second \\| line |",
		"| Precondition | valid \\| condition |",
		"`[STATUS: FAILED]` `[FEE: 80 stroops]`\n\n| Transaction | Details |",
		"| 0 | payment | op\\|source | Failed | send \\| funds<br>now<br>Result: payment_underfunded: not enough \\| funds<br>Hint: add funds<br>first |",
		"| 1 | manage_data | - | Succeeded | manage_data<br>Result: success |",
		"| 2 | unknown | - | Not reported | - |",
		"<details><summary>Diagnostic Trace</summary>\n\n````text\n",
		"transaction: tx_failed\ninner transaction: inner_failed\noperation 0 (payment): payment_underfunded\n",
		"! fn_call with ``` fence\n  log line\n````\n\n</details>\n",
		"| Inner result | inner_failed: inner result |",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Markdown output does not contain %q:\n%s", want, got)
		}
	}
}

func TestMarkdownFormatterWithoutOutcomeOrOperations(t *testing.T) {
	var out bytes.Buffer
	err := format.NewMarkdownFormatter().FormatSummary(&out, &lens.Summary{
		Headline: "Envelope only",
	})
	if err != nil {
		t.Fatalf("FormatSummary() error = %v", err)
	}
	if !strings.Contains(out.String(), "| - | No operations | - | - | - |") {
		t.Errorf("output should explicitly show the empty operation list:\n%s", out.String())
	}

	if strings.Contains(out.String(), "`[") || strings.Contains(out.String(), "<details>") {
		t.Errorf("a summary without outcome or fee must have no badges or trace:\n%s", out.String())
	}

	if err := format.NewMarkdownFormatter().FormatSummary(&out, nil); err == nil {
		t.Error("FormatSummary(nil) error = nil, want error")
	}
}

func TestMarkdownFormatterWriteError(t *testing.T) {
	wantErr := errors.New("closed writer")
	err := format.NewMarkdownFormatter().FormatSummary(errorWriter{err: wantErr}, &lens.Summary{
		Headline: "test",
	})
	if !errors.Is(err, wantErr) {
		t.Errorf("FormatSummary() error = %v, want wrapped %v", err, wantErr)
	}
}

type errorWriter struct {
	err error
}

func (w errorWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func decodeFixture(t *testing.T, name string) *lens.Value {
	t.Helper()
	path := filepath.Join("..", "..", "..", "testdata", name+".txt")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading fixture %s: %v", path, err)
	}
	value, err := lens.Decode(strings.TrimSpace(string(content)))
	if err != nil {
		t.Fatalf("decoding fixture %s: %v", name, err)
	}
	return value
}
