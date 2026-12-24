package lens

import (
	"reflect"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// TestEnricherKindsCoverEveryRegisteredType guards the enrich fast path: a
// type written into enricherFor without registerEnricher would leave its kind
// out of enricherKinds, and enrich would then silently skip its Enricher.
func TestEnricherKindsCoverEveryRegisteredType(t *testing.T) {
	t.Parallel()

	if len(enricherFor) == 0 {
		t.Fatal("no enrichers registered")
	}
	for typ := range enricherFor {
		if enricherKinds&(1<<typ.Kind()) == 0 {
			t.Errorf("%v (kind %v) is registered but its kind is not in enricherKinds; register it with registerEnricher", typ, typ.Kind())
		}
	}
	if got, want := enricherKinds, kindMask(enricherFor); got&want != want {
		t.Errorf("enricherKinds = %b, missing bits of %b", got, want)
	}
}

func TestEnrichFastPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		value  any
		wantOK bool
	}{
		// Kinds no Enricher is registered for are answered by the mask.
		{name: "uint32 field", value: xdr.Uint32(7), wantOK: false},
		{name: "int64 field", value: xdr.Int64(-7), wantOK: false},
		{name: "bool", value: true, wantOK: false},
		{name: "string", value: xdr.String32("memo"), wantOK: false},
		// A value of a covered kind with no Enricher of its own still misses.
		{name: "struct without enricher", value: xdr.TimeBounds{}, wantOK: false},
		// Registered types of every covered kind are still enriched.
		{name: "struct enricher", value: xdr.Asset{Type: xdr.AssetTypeAssetTypeNative}, wantOK: true},
		{name: "struct enricher from a feature file", value: xdr.Price{N: 1, D: 2}, wantOK: true},
		{name: "uint64 enricher", value: xdr.TimePoint(1700000000), wantOK: true},
		{name: "array enricher", value: xdr.Hash{1}, wantOK: true},
		{name: "int32 enricher", value: xdr.LedgerEntryChangeTypeLedgerEntryState, wantOK: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, ok := enrich(reflect.ValueOf(tc.value))
			if ok != tc.wantOK {
				t.Errorf("enrich(%T) ok = %v, want %v", tc.value, ok, tc.wantOK)
			}
		})
	}
}

var benchmarkEnrichOK bool

// BenchmarkEnrich measures one enrich call per value kind the node walker
// meets: a uint32 field (a kind no Enricher covers), a struct without an
// Enricher (a covered kind that misses), and a Hash (a hit).
func BenchmarkEnrich(b *testing.B) {
	cases := []struct {
		name  string
		value reflect.Value
	}{
		{name: "UncoveredKind", value: reflect.ValueOf(xdr.Uint32(7))},
		{name: "CoveredKindMiss", value: reflect.ValueOf(xdr.TimeBounds{})},
		{name: "Hit", value: reflect.ValueOf(xdr.Hash{1})},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_, _, benchmarkEnrichOK = enrich(tc.value)
			}
		})
	}
}
