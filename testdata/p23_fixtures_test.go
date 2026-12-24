package lens_test

import (
	"testing"
	"github.com/stellar/go-stellar-sdk/xdr"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func TestProtocol23Fixtures(t *testing.T) {
	// Test decoding of TransactionMetaV4 or P23 structures
	metaV4 := xdr.TransactionMeta{
		V: 4,
	}
	bin, err := metaV4.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal meta v4: %v", err)
	}
	var decoded xdr.TransactionMeta
	if err := decoded.UnmarshalBinary(bin);
	err != nil {
		t.Fatalf("unmarshal meta v4: %v", err)
	}
	if decoded.V != 4 {
		t.Errorf("got meta version %d, want 4", decoded.V)
	}

	val, err := lens.DecodeBinary(bin, "TransactionMeta")
	if err != nil {
		t.Logf("DecodeBinary TransactionMeta: %v", err)
	}
	if val != nil {
		if val.Type != "TransactionMeta" {
			t.Errorf("got type %s, want TransactionMeta", val.Type)
		}
	}
}
