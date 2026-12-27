package lens_test

import (
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

const (
	cap67Src = "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	cap67Dst = "GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6"
)

func cap67Sym(s string) xdr.ScVal {
	v := xdr.ScSymbol(s)
	return xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &v}
}

func cap67Str(s string) xdr.ScVal {
	v := xdr.ScString(s)
	return xdr.ScVal{Type: xdr.ScValTypeScvString, Str: &v}
}

func cap67Addr(a string) xdr.ScVal {
	acc := xdr.MustAddress(a)
	sa := xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeAccount, AccountId: &acc}
	return xdr.ScVal{Type: xdr.ScValTypeScvAddress, Address: &sa}
}

func cap67I128(n int64) xdr.ScVal {
	return xdr.ScVal{
		Type: xdr.ScValTypeScvI128,
		I128: &xdr.Int128Parts{Hi: 0, Lo: xdr.Uint64(uint64(n))},
	}
}

func cap67Event(topics []xdr.ScVal, data xdr.ScVal) xdr.ContractEvent {
	var id xdr.ContractId
	for i := range id {
		id[i] = 0xcd
	}
	return xdr.ContractEvent{
		Ext:        xdr.ExtensionPoint{V: 0},
		ContractId: &id,
		Type:       xdr.ContractEventTypeContract,
		Body: xdr.ContractEventBody{
			V:  0,
			V0: &xdr.ContractEventV0{Topics: topics, Data: data},
		},
	}
}

func TestParseCAP67EventKinds(t *testing.T) {
	t.Parallel()

	asset := "USD:" + cap67Src
	cases := []struct {
		name     string
		event    xdr.ContractEvent
		wantFrom string
		wantTo   string
		wantAsst string
	}{
		{
			name: "transfer",
			event: cap67Event([]xdr.ScVal{
				cap67Sym("transfer"), cap67Addr(cap67Src), cap67Addr(cap67Dst), cap67Str(asset),
			}, cap67I128(105000000)),
			wantFrom: cap67Src, wantTo: cap67Dst, wantAsst: asset,
		},
		{
			name: "mint",
			event: cap67Event([]xdr.ScVal{
				cap67Sym("mint"), cap67Addr(cap67Dst), cap67Str(asset),
			}, cap67I128(50000000)),
			wantTo: cap67Dst, wantAsst: asset,
		},
		{
			name: "burn",
			event: cap67Event([]xdr.ScVal{
				cap67Sym("burn"), cap67Addr(cap67Src), cap67Str(asset),
			}, cap67I128(25000000)),
			wantFrom: cap67Src, wantAsst: asset,
		},
		{
			name: "clawback",
			event: cap67Event([]xdr.ScVal{
				cap67Sym("clawback"), cap67Addr(cap67Src), cap67Str(asset),
			}, cap67I128(10000000)),
			wantFrom: cap67Src, wantAsst: asset,
		},
		{
			name: "fee",
			event: cap67Event([]xdr.ScVal{
				cap67Sym("fee"), cap67Addr(cap67Src),
			}, cap67I128(100)),
			wantFrom: cap67Src, wantAsst: "native",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed, ok := lens.ParseCAP67Event(tc.event)
			if !ok {
				t.Fatalf("ParseCAP67Event did not recognise %s", tc.name)
			}
			if parsed.Kind != tc.name {
				t.Errorf("Kind = %q, want %q", parsed.Kind, tc.name)
			}
			if parsed.From != tc.wantFrom || parsed.To != tc.wantTo {
				t.Errorf("From/To = %q/%q, want %q/%q", parsed.From, parsed.To, tc.wantFrom, tc.wantTo)
			}
			if parsed.Asset != tc.wantAsst {
				t.Errorf("Asset = %q, want %q", parsed.Asset, tc.wantAsst)
			}
			if parsed.Amount == "" {
				t.Error("Amount is empty")
			}
			summary := parsed.Summary()
			for _, want := range []string{"amount=", "asset="} {
				if !strings.Contains(summary, want) {
					t.Errorf("Summary %q missing %q", summary, want)
				}
			}
		})
	}

	// Non-asset events are ignored.
	other := cap67Event([]xdr.ScVal{cap67Sym("hello")}, cap67I128(1))
	if _, ok := lens.ParseCAP67Event(other); ok {
		t.Fatal("unexpectedly recognised a non-CAP-67 event")
	}
}

func TestParseCAP67EventMapData(t *testing.T) {
	t.Parallel()

	muxed := xdr.Uint64(42)
	mapped := xdr.ScMap{
		{Key: cap67Sym("amount"), Val: cap67I128(10000000)},
		{Key: cap67Sym("to_muxed_id"), Val: xdr.ScVal{Type: xdr.ScValTypeScvU64, U64: &muxed}},
	}
	mapPtr := &mapped
	event := cap67Event([]xdr.ScVal{
		cap67Sym("transfer"), cap67Addr(cap67Src), cap67Addr(cap67Dst), cap67Str("native"),
	}, xdr.ScVal{Type: xdr.ScValTypeScvMap, Map: &mapPtr})

	parsed, ok := lens.ParseCAP67Event(event)
	if !ok {
		t.Fatal("expected map-carrying transfer event to parse")
	}
	if parsed.AmountStroops != 10000000 || parsed.ToMuxedID != "42" {
		t.Fatalf("unexpected parsed event: %+v", parsed)
	}
}

func findNodeByType(n *lens.Node, typeName string) *lens.Node {
	if n == nil {
		return nil
	}
	if n.TypeName == typeName {
		return n
	}
	for _, c := range n.Children {
		if found := findNodeByType(c, typeName); found != nil {
			return found
		}
	}
	return nil
}

func TestDecodeTransactionMetaV4LabelsCAP67Transfer(t *testing.T) {
	t.Parallel()

	v, err := lens.DecodeAs(loadFixture(t, "transaction_meta_v4"), "TransactionMetaV4")
	if err != nil {
		t.Fatalf("DecodeAs(TransactionMetaV4) error = %v", err)
	}
	if v.Type != "TransactionMetaV4" {
		t.Fatalf("Type = %q, want TransactionMetaV4", v.Type)
	}

	eventNode := findNodeByType(v.Node, "ContractEvent")
	if eventNode == nil {
		t.Fatal("no ContractEvent node found in TransactionMetaV4 tree")
	}
	for _, want := range []string{
		"transfer", "amount=10.5000000",
		"from=" + cap67Src, "to=" + cap67Dst,
		"asset=USD:" + cap67Src,
	} {
		if !strings.Contains(eventNode.Note, want) {
			t.Errorf("transfer event note %q missing %q", eventNode.Note, want)
		}
	}
	for _, field := range []string{"Amount", "From", "To", "Asset"} {
		if eventNode.Child(field) == nil {
			t.Errorf("transfer event node missing %q label", field)
		}
	}
}

func TestDecodeTransactionMetaV4LabelsFeeEvent(t *testing.T) {
	t.Parallel()

	v, err := lens.DecodeAs(loadFixture(t, "transaction_meta_v4"), "TransactionMetaV4")
	if err != nil {
		t.Fatalf("DecodeAs(TransactionMetaV4) error = %v", err)
	}
	found := false
	var walk func(*lens.Node)
	walk = func(n *lens.Node) {
		if n == nil {
			return
		}
		if n.TypeName == "ContractEvent" && strings.Contains(n.Note, "CAP-67 fee") {
			found = true
			if !strings.Contains(n.Note, "asset=native") {
				t.Errorf("fee note %q missing native asset", n.Note)
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(v.Node)
	if !found {
		t.Fatal("fee event was not labelled in TransactionMetaV4 tree")
	}
}
