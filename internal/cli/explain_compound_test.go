package cli_test

import (
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// TestExplainCompoundTypeWithoutResultFlag exercises the acceptance criterion
// that `lens explain $RESULT_PAIR_XDR` works without --result.
func TestExplainCompoundTypeWithoutResultFlag(t *testing.T) {
	t.Parallel()

	v, err := lens.Decode(fixture(t, "tx_success.res"))
	if err != nil {
		t.Fatalf("decoding result fixture: %v", err)
	}
	res, ok := v.Raw.(*xdr.TransactionResult)
	if !ok {
		t.Fatalf("Raw = %T, want *xdr.TransactionResult", v.Raw)
	}
	pair := xdr.TransactionResultPair{TransactionHash: xdr.Hash{9, 8, 7}, Result: *res}
	payload, err := xdr.MarshalBase64(&pair)
	if err != nil {
		t.Fatalf("MarshalBase64() error = %v", err)
	}

	stdout, _, err := run(t, "", "explain", payload)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	for _, want := range []string{"Outcome", "tx_success"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output does not contain %q:\n%s", want, stdout)
		}
	}
}
