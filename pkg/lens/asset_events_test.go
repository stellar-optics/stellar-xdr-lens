package lens_test

import (
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func cap67Bool(b bool) xdr.ScVal {
	return xdr.ScVal{Type: xdr.ScValTypeScvBool, B: &b}
}

func metaV4Fixture(t *testing.T) *xdr.TransactionMeta {
	t.Helper()
	v, err := lens.DecodeAs(loadFixture(t, "transaction_meta_v4"), "TransactionMetaV4")
	if err != nil {
		t.Fatalf("DecodeAs(TransactionMetaV4) error = %v", err)
	}
	meta := &xdr.TransactionMeta{V: 4, V4: v.Raw.(*xdr.TransactionMetaV4)}
	return meta
}

func TestDecodeAssetEventsFromProtocol23Fixture(t *testing.T) {
	t.Parallel()

	events := lens.DecodeAssetEvents(metaV4Fixture(t))
	var transfers []lens.AssetEvent
	for _, ev := range events {
		if ev.Kind == lens.CAP67EventTransfer {
			transfers = append(transfers, ev)
		}
	}
	if len(transfers) != 1 {
		t.Fatalf("transfer events = %d, want 1 (events: %+v)", len(transfers), events)
	}
	tr := transfers[0]
	if tr.Amount != "10.5000000" {
		t.Errorf("Amount = %q, want 10.5000000", tr.Amount)
	}
	if tr.Asset != "USD:"+cap67Src {
		t.Errorf("Asset = %q, want USD:%s", tr.Asset, cap67Src)
	}
	if tr.From != cap67Src || tr.To != cap67Dst {
		t.Errorf("From/To = %q/%q, want %q/%q", tr.From, tr.To, cap67Src, cap67Dst)
	}
	if tr.OperationIndex != 0 {
		t.Errorf("OperationIndex = %d, want 0", tr.OperationIndex)
	}
}

func TestDecodeAssetEventsFeeRefundStage(t *testing.T) {
	t.Parallel()

	meta := &xdr.TransactionMeta{V: 4, V4: &xdr.TransactionMetaV4{
		Events: []xdr.TransactionEvent{
			{
				Stage: xdr.TransactionEventStageTransactionEventStageBeforeAllTxs,
				Event: cap67Event([]xdr.ScVal{cap67Sym("fee"), cap67Addr(cap67Src)}, cap67I128(100)),
			},
			{
				Stage: xdr.TransactionEventStageTransactionEventStageAfterAllTxs,
				Event: cap67Event([]xdr.ScVal{cap67Sym("fee"), cap67Addr(cap67Src)}, cap67I128(-50)),
			},
		},
	}}
	events := lens.DecodeAssetEvents(meta)
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2", len(events))
	}
	if events[0].Kind != lens.CAP67EventFee || events[0].Refund {
		t.Errorf("charge event = %+v, want non-refund fee", events[0])
	}
	if events[1].Kind != lens.CAP67EventFee || !events[1].Refund {
		t.Errorf("after-all-txs fee event = %+v, want refund", events[1])
	}
	if events[1].Asset != "native" {
		t.Errorf("fee asset = %q, want native", events[1].Asset)
	}
	if !strings.Contains(events[1].Summary(), "refund") {
		t.Errorf("refund summary = %q, want mention of refund", events[1].Summary())
	}
}

func TestParseCAP67SetAuthorized(t *testing.T) {
	t.Parallel()

	event := cap67Event([]xdr.ScVal{
		cap67Sym("set_authorized"), cap67Addr(cap67Dst), cap67Str("USD:" + cap67Src),
	}, cap67Bool(true))
	ev, ok := lens.ParseCAP67Event(event)
	if !ok {
		t.Fatal("set_authorized event was not recognised")
	}
	if ev.Kind != "set_authorized" || ev.Authorized == nil || !*ev.Authorized {
		t.Fatalf("parsed = %+v, want set_authorized authorized=true", ev)
	}
	if ev.Asset != "USD:"+cap67Src {
		t.Errorf("Asset = %q, want USD:%s", ev.Asset, cap67Src)
	}
}

func TestDecodeAssetEventsUnknownPassThrough(t *testing.T) {
	t.Parallel()

	meta := &xdr.TransactionMeta{V: 4, V4: &xdr.TransactionMetaV4{
		Operations: []xdr.OperationMetaV2{{Events: []xdr.ContractEvent{
			cap67Event([]xdr.ScVal{cap67Sym("custom_event"), cap67Addr(cap67Src)}, cap67I128(7)),
		}}},
	}}
	events := lens.DecodeAssetEvents(meta)
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1 (unknown events must not be dropped)", len(events))
	}
	if !events[0].Unknown || events[0].Kind != "custom_event" {
		t.Errorf("event = %+v, want unknown custom_event", events[0])
	}
	if len(events[0].Topics) == 0 || events[0].Data == "" {
		t.Errorf("unknown event lost its raw payload: %+v", events[0])
	}
}

func TestDecodeAssetEventsV3SorobanEvents(t *testing.T) {
	t.Parallel()

	meta := &xdr.TransactionMeta{V: 3, V3: &xdr.TransactionMetaV3{
		SorobanMeta: &xdr.SorobanTransactionMeta{
			Events: []xdr.ContractEvent{
				cap67Event([]xdr.ScVal{
					cap67Sym("transfer"), cap67Addr(cap67Src), cap67Addr(cap67Dst), cap67Str("native"),
				}, cap67I128(10000000)),
			},
		},
	}}
	events := lens.DecodeAssetEvents(meta)
	if len(events) != 1 {
		t.Fatalf("V3 events = %d, want 1", len(events))
	}
	if events[0].Kind != lens.CAP67EventTransfer || events[0].Amount != "1.0000000" {
		t.Errorf("V3 event = %+v, want 1 XLM transfer", events[0])
	}
	// Empty or missing V3 metadata must be handled without panicking.
	if got := lens.DecodeAssetEvents(&xdr.TransactionMeta{V: 3}); got != nil {
		t.Errorf("empty V3 meta returned %v, want nil", got)
	}
}

func TestDecodeAssetEventsAllAddressKinds(t *testing.T) {
	t.Parallel()

	acc := xdr.MustAddress(cap67Src)
	var key xdr.Uint256
	copy(key[:], acc.Ed25519[:])
	muxedAddr := xdr.ScAddress{
		Type: xdr.ScAddressTypeScAddressTypeMuxedAccount,
		MuxedAccount: &xdr.MuxedEd25519Account{
			Id:      42,
			Ed25519: key,
		},
	}
	var hash xdr.Hash
	hash[0] = 9
	cbAddr := xdr.ScAddress{
		Type:               xdr.ScAddressTypeScAddressTypeClaimableBalance,
		ClaimableBalanceId: &xdr.ClaimableBalanceId{Type: xdr.ClaimableBalanceIdTypeClaimableBalanceIdTypeV0, V0: &hash},
	}
	toVal := func(a xdr.ScAddress) xdr.ScVal {
		return xdr.ScVal{Type: xdr.ScValTypeScvAddress, Address: &a}
	}
	cases := []struct {
		name   string
		addr   xdr.ScVal
		prefix string
	}{
		{"muxed", toVal(muxedAddr), "M"},
		{"claimable", toVal(cbAddr), "B"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			event := cap67Event([]xdr.ScVal{
				cap67Sym("transfer"), cap67Addr(cap67Src), tc.addr, cap67Str("native"),
			}, cap67I128(1))
			ev, ok := lens.ParseCAP67Event(event)
			if !ok {
				t.Fatalf("transfer with %s address was not parsed", tc.name)
			}
			if !strings.HasPrefix(ev.To, tc.prefix) {
				t.Errorf("To = %q, want prefix %s", ev.To, tc.prefix)
			}
		})
	}
}

func TestAttachAssetEventsToSummary(t *testing.T) {
	t.Parallel()

	summary := &lens.Summary{SchemaVersion: 1, Operations: []lens.OpSummary{{Index: 0, Type: "payment"}}}
	events := lens.DecodeAssetEvents(metaV4Fixture(t))
	lens.AttachAssetEvents(summary, events)
	if len(summary.Operations[0].Events) == 0 {
		t.Fatal("no per-operation events attached to OpSummary")
	}
	if len(summary.Events) == 0 {
		t.Fatal("no transaction-level fee events attached to Summary")
	}
}
