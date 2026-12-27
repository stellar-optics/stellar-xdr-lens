package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"
)

func TestExplainSimulationFlag(t *testing.T) {
	t.Parallel()
	data := xdr.SorobanTransactionData{
		Ext: xdr.SorobanTransactionDataExt{V: 0},
		Resources: xdr.SorobanResources{
			Instructions:  777,
			DiskReadBytes: 888,
			WriteBytes:    999,
		},
		ResourceFee: 500,
	}
	payload, err := xdr.MarshalBase64(data)
	if err != nil {
		t.Fatalf("MarshalBase64() error = %v", err)
	}
	body := `{"error":"","minResourceFee":"12345","transactionData":"` + payload + `","restorePreamble":{"transactionData":"` + payload + `","minResourceFee":"600"}}`
	path := filepath.Join(t.TempDir(), "sim.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("writing simulation file: %v", err)
	}
	stdout, _, err := run(t, "", "explain", "--simulation", path)
	if err != nil {
		t.Fatalf("explain --simulation error = %v", err)
	}
	for _, want := range []string{"Simulation:", "CPU instructions: 777", "Disk read bytes: 888", "Write bytes: 999", "Refundable fee: 12345", "Restore preamble: required"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output missing %q:\n%s", want, stdout)
		}
	}
}

func TestDiffNormalizeVersionsFlag(t *testing.T) {
	t.Parallel()
	account := xdr.MustAddress("GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ")
	key := account.MustEd25519()
	v0 := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTxV0,
		V0: &xdr.TransactionV0Envelope{
			Tx: xdr.TransactionV0{
				SourceAccountEd25519: key,
				Fee:                  100,
				SeqNum:               1,
				Memo:                 xdr.Memo{Type: xdr.MemoTypeMemoNone},
				Ext:                  xdr.TransactionV0Ext{V: 0},
			},
		},
	}
	v1 := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{
			Tx: xdr.Transaction{
				SourceAccount: xdr.MuxedAccount{Type: xdr.CryptoKeyTypeKeyTypeEd25519, Ed25519: &key},
				Fee:           100,
				SeqNum:        1,
				Cond:          xdr.Preconditions{Type: xdr.PreconditionTypePrecondNone},
				Memo:          xdr.Memo{Type: xdr.MemoTypeMemoNone},
				Ext:           xdr.TransactionExt{V: 0},
			},
		},
	}
	a, err := xdr.MarshalBase64(v0)
	if err != nil {
		t.Fatalf("marshal v0: %v", err)
	}
	b, err := xdr.MarshalBase64(v1)
	if err != nil {
		t.Fatalf("marshal v1: %v", err)
	}
	stdout, _, err := run(t, "", "diff", "--normalize-versions", "V0_ENVELOPE,V1_ENVELOPE", "--type", "TransactionEnvelope", a, b)
	if err != nil {
		t.Fatalf("diff --normalize-versions error = %v", err)
	}
	if !strings.Contains(stdout, "no differences") {
		t.Errorf("output = %q, want no differences", stdout)
	}
}
