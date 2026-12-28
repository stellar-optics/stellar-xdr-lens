package format_test

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens/format"
)

var updateGolden = flag.Bool("update", false, "rewrite golden files")

func knownMarkdownDiff() *lens.DiffResult {
	return &lens.DiffResult{
		LeftType:  "TransactionEnvelope",
		RightType: "TransactionEnvelope",
		Changes: []lens.Change{
			{
				Path:       "V1.Tx.Fee",
				Op:         lens.ChangeModified,
				Before:     100,
				After:      200,
				BeforeNote: "100.0000000",
				AfterNote:  "200.0000000",
			},
			{
				Path:  "V1.Tx.Operations[0].Body.PaymentOp.Destination",
				Op:    lens.ChangeAdded,
				After: "GAAA",
			},
			{
				Path:   "V1.Tx.Memo.Text",
				Op:     lens.ChangeRemoved,
				Before: "a|b\nc",
			},
		},
		Warnings: []string{"threshold below medium"},
	}
}

func TestDiffMarkdownGolden(t *testing.T) {
	t.Parallel()

	var b strings.Builder
	if err := format.NewDiffMarkdownFormatter().Format(&b, knownMarkdownDiff()); err != nil {
		t.Fatalf("Format() error = %v", err)
	}

	path := filepath.Join("testdata", "diff_markdown.golden")
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatalf("creating testdata: %v", err)
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatalf("writing golden file: %v", err)
		}
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading golden file (run with -update to create it): %v", err)
	}
	got := b.String()
	wantStr := strings.ReplaceAll(string(want), "\r\n", "\n")
	if got != wantStr {
		t.Errorf("markdown diff mismatch\ngot:\n%s\nwant:\n%s", got, wantStr)
	}
}

func TestDiffMarkdownTruncatesLargeDiffs(t *testing.T) {
	t.Parallel()

	d := knownMarkdownDiff()
	var b strings.Builder
	if err := format.NewDiffMarkdownFormatter(format.WithDiffMarkdownMaxChanges(2)).Format(&b, d); err != nil {
		t.Fatalf("Format() error = %v", err)
	}
	if !strings.Contains(b.String(), "_1 more change(s) omitted._") {
		t.Errorf("expected truncation notice, got:\n%s", b.String())
	}
	if strings.Contains(b.String(), "V1.Tx.Memo.Text") {
		t.Errorf("expected the third change to be omitted, got:\n%s", b.String())
	}
}

func TestDiffMarkdownEmpty(t *testing.T) {
	t.Parallel()

	d := &lens.DiffResult{LeftType: "TransactionEnvelope", RightType: "TransactionEnvelope"}
	var b strings.Builder
	if err := format.NewDiffMarkdownFormatter().Format(&b, d); err != nil {
		t.Fatalf("Format() error = %v", err)
	}
	for _, want := range []string{"<details>", "<summary>no differences</summary>", "No differences.", "</details>"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("output missing %q:\n%s", want, b.String())
		}
	}
}

func TestDiffMarkdownNil(t *testing.T) {
	t.Parallel()

	if err := format.NewDiffMarkdownFormatter().Format(&strings.Builder{}, nil); err == nil {
		t.Fatal("Format(nil) error = nil, want error")
	}
}
