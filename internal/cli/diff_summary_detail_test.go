package cli_test

import (
	"encoding/json"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func TestDiffSummaryDetailFlag(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "diff", "--summary-detail",
		fixture(t, "tx_success.env"), fixture(t, "tx_failed.env"))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	var got lens.DiffDetailedSummary
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("--summary-detail output is not JSON: %v\n%s", err, stdout)
	}
	if got.TotalChanges == 0 {
		t.Fatalf("TotalChanges = 0, want changes between fixtures; output:\n%s", stdout)
	}
	if len(got.ByOp) == 0 || len(got.ByDepth) == 0 || len(got.BySection) == 0 {
		t.Errorf("detailed summary is missing breakdown maps: %+v", got)
	}
}
