package cli_test

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"
)

func TestDecodeDetectAllFlag(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "decode", "--detect-all", "AAAAAA==")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	for _, want := range []string{"Candidates (", "1. Memo", "score=", "priority=", "nodes="} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output missing %q:\n%s", want, stdout)
		}
	}
}

func TestDecodeMultiRawFramesCLI(t *testing.T) {
	t.Parallel()

	raw, err := base64.StdEncoding.DecodeString(fixture(t, "tx_success.env"))
	if err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}
	stream := string(raw) + string(raw)

	stdout, _, err := run(t, stream, "decode", "--multi", "--type", "TransactionEnvelope", "-")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !strings.Contains(stdout, "Record 0") || !strings.Contains(stdout, "Record 1") {
		t.Errorf("output missing both records:\n%s", stdout)
	}
}

func dontHavePayload(t *testing.T, marker byte) string {
	t.Helper()
	var hash xdr.Uint256
	hash[0] = marker
	raw, err := (&xdr.DontHave{Type: xdr.MessageTypeDontHave, ReqHash: hash}).MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary: %v", err)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func TestDiffThreeWayFlag(t *testing.T) {
	t.Parallel()

	base := dontHavePayload(t, 1)
	left := dontHavePayload(t, 2)
	right := dontHavePayload(t, 3)

	stdout, _, err := run(t, "", "diff", "--type", "DontHave", "--base", base, left, right)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	for _, want := range []string{"Three-way diff", "[conflict] ReqHash", "Summary:", "1 conflict(s)"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output missing %q:\n%s", want, stdout)
		}
	}

	stdout, _, err = run(t, "", "diff", "--type", "DontHave", "--base", base, left, right, "--json")
	if err != nil {
		t.Fatalf("Execute(--json) error = %v", err)
	}
	if !strings.Contains(stdout, `"kind": "conflict"`) || !strings.Contains(stdout, `"path": "ReqHash"`) {
		t.Errorf("JSON output missing conflict:\n%s", stdout)
	}

	if _, _, err := run(t, "", "diff", "--base", base, left); err == nil {
		t.Error("Execute(--base with one operand) error = nil, want an error")
	}
}
