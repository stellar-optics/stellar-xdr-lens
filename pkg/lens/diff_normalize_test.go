package lens_test

import (
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func normalizeTestEnvelopes(t *testing.T) (v0, v1 *lens.Value) {
	t.Helper()
	account := xdr.MustAddress("GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ")
	tb := &xdr.TimeBounds{MinTime: 10, MaxTime: 20}
	sig := xdr.DecoratedSignature{Hint: xdr.SignatureHint{1, 2, 3, 4}, Signature: []byte{9, 8, 7}}
	v0Env := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTxV0,
		V0: &xdr.TransactionV0Envelope{
			Tx: xdr.TransactionV0{
				SourceAccountEd25519: account.MustEd25519(),
				Fee:                  100,
				SeqNum:               7,
				TimeBounds:           tb,
				Memo:                 xdr.Memo{Type: xdr.MemoTypeMemoNone},
				Ext:                  xdr.TransactionV0Ext{V: 0},
			},
			Signatures: []xdr.DecoratedSignature{sig},
		},
	}
	key := account.MustEd25519()
	v1Env := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{
			Tx: xdr.Transaction{
				SourceAccount: xdr.MuxedAccount{Type: xdr.CryptoKeyTypeKeyTypeEd25519, Ed25519: &key},
				Fee:           100,
				SeqNum:        7,
				Cond:          xdr.Preconditions{Type: xdr.PreconditionTypePrecondTime, TimeBounds: tb},
				Memo:          xdr.Memo{Type: xdr.MemoTypeMemoNone},
				Ext:           xdr.TransactionExt{V: 0},
			},
			Signatures: []xdr.DecoratedSignature{sig},
		},
	}
	v0 = mustDecodeForExplain(t, mustMarshal(t, v0Env), "TransactionEnvelope")
	v1 = mustDecodeForExplain(t, mustMarshal(t, v1Env), "TransactionEnvelope")
	return v0, v1
}

func TestDiffNormalizeTransactionVersions(t *testing.T) {
	t.Parallel()
	v0, v1 := normalizeTestEnvelopes(t)
	raw, err := lens.DiffWithOptions(v0, v1, lens.DiffOptions{})
	if err != nil {
		t.Fatalf("DiffWithOptions() error = %v", err)
	}
	if raw.Equal() {
		t.Fatal("diff without normalization reported equal, want structural differences")
	}
	norm, err := lens.DiffWithOptions(v0, v1, lens.DiffOptions{NormalizeVersions: true})
	if err != nil {
		t.Fatalf("DiffWithOptions(normalize) error = %v", err)
	}
	if !norm.Equal() {
		t.Errorf("normalized diff reported %d change(s): %v", len(norm.Changes), norm.Changes)
	}
}
