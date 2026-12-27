package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/internal/cli"
)

func TestDecodeLedgerCloseMsFlag(t *testing.T) {
	t.Parallel()

	fixturePath := filepath.Join("..", "..", "testdata", "config_setting_10.txt")
	if _, err := os.Stat(fixturePath); err != nil {
		t.Fatalf("fixture missing: %v", err)
	}

	// Default (5000 ms): 180.0 days
	var defOut, defErr bytes.Buffer
	if err := cli.Execute([]string{"decode", "--type", "ConfigSettingEntry", "--file", fixturePath}, &defOut, &defErr, strings.NewReader("")); err != nil {
		t.Fatalf("default decode failed: %v (stderr: %s)", err, defErr.String())
	}
	if !strings.Contains(defOut.String(), "180.0 days") {
		t.Errorf("default decode output missing 180.0 days:\n%s", defOut.String())
	}

	// --ledger-close-ms 2500: halves day counts to 90.0 days / 60.0 days
	var fastOut, fastErr bytes.Buffer
	if err := cli.Execute([]string{"decode", "--type", "ConfigSettingEntry", "--ledger-close-ms", "2500", "--file", fixturePath}, &fastOut, &fastErr, strings.NewReader("")); err != nil {
		t.Fatalf("decode --ledger-close-ms 2500 failed: %v (stderr: %s)", err, fastErr.String())
	}
	for _, want := range []string{"90.0 days", "60.0 days", "2.5s per ledger"} {
		if !strings.Contains(fastOut.String(), want) {
			t.Errorf("decode --ledger-close-ms 2500 output missing %q:\n%s", want, fastOut.String())
		}
	}

	// Negative value rejected
	var badOut, badErr bytes.Buffer
	if err := cli.Execute([]string{"decode", "--ledger-close-ms", "-1", "--file", fixturePath}, &badOut, &badErr, strings.NewReader("")); err == nil {
		t.Error("expected error for negative --ledger-close-ms on decode, got nil")
	}
}

func TestExplainLedgerCloseMsFlag(t *testing.T) {
	t.Parallel()

	envPath := filepath.Join("..", "..", "testdata", "tx_success.env.txt")

	var out, errBuf bytes.Buffer
	if err := cli.Execute([]string{"explain", "--ledger-close-ms", "2500", "--file", envPath}, &out, &errBuf, strings.NewReader("")); err != nil {
		t.Fatalf("explain --ledger-close-ms 2500 failed: %v (stderr: %s)", err, errBuf.String())
	}
	if out.Len() == 0 {
		t.Error("expected non-empty explain output")
	}

	// Negative value rejected
	var badOut, badErr bytes.Buffer
	if err := cli.Execute([]string{"explain", "--ledger-close-ms", "-5", "--file", envPath}, &badOut, &badErr, strings.NewReader("")); err == nil {
		t.Error("expected error for negative --ledger-close-ms on explain, got nil")
	}
}
