package lens_test

import (
	"testing"

	"github.com/stellar/go-stellar-sdk/network"
	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func TestTransactionHashMatchesSDK(t *testing.T) {
	for _, name := range []string{"tx_success.env", "tx_feebump.env"} {
		payload, err := readFixture(name)
		if err != nil {
			t.Fatal(err)
		}
		var env xdr.TransactionEnvelope
		if err := xdr.SafeUnmarshalBase64(payload, &env); err != nil {
			t.Fatal(err)
		}
		got, err := lens.TransactionHash(&env, network.TestNetworkPassphrase)
		if err != nil {
			t.Fatal(err)
		}
		want, err := network.HashTransactionInEnvelope(env, network.TestNetworkPassphrase)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: hash = %x, want %x", name, got, want)
		}
		if env.IsFeeBump() {
			inner, err := lens.InnerTransactionHash(&env, network.TestNetworkPassphrase)
			if err != nil {
				t.Fatal(err)
			}
			want, err := network.HashTransaction(env.FeeBump.Tx.InnerTx.V1.Tx, network.TestNetworkPassphrase)
			if err != nil {
				t.Fatal(err)
			}
			if inner != want {
				t.Errorf("inner hash = %x, want %x", inner, want)
			}
		}
	}
}

func TestLedgerHeaderHashMatchesHistoryEntry(t *testing.T) {
	payload, err := readFixture("ledger_header_history")
	if err != nil {
		t.Fatal(err)
	}
	var entry xdr.LedgerHeaderHistoryEntry
	if err := xdr.SafeUnmarshalBase64(payload, &entry); err != nil {
		t.Fatal(err)
	}
	got, err := lens.LedgerHeaderHash(&entry.Header)
	if err != nil {
		t.Fatal(err)
	}
	if xdr.Hash(got) != entry.Hash {
		t.Errorf("hash = %x, want %x", got, entry.Hash)
	}
}

func TestInspectXDRBatchYieldsOneLinePerLedger(t *testing.T) {
	batch := xdr.LedgerCloseMetaBatch{LedgerCloseMetas: []xdr.LedgerCloseMeta{
		{V0: &xdr.LedgerCloseMetaV0{}},
		{V0: &xdr.LedgerCloseMetaV0{}},
	}}
	raw, err := batch.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	stats, err := lens.InspectXDR(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 2 || stats[0].Type != "LedgerCloseMeta" {
		t.Errorf("stats = %+v, want two LedgerCloseMeta entries", stats)
	}
}
