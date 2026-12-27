package lens_test

import (
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// BenchmarkDecodeLargeTransactionMeta decodes V3 metadata carrying 256 ledger
// entry changes. Building its tree visits thousands of fields, which is where
// per-node costs such as the enricher lookup add up. The Decode case also pays
// for auto-detection, which tries every registered type.
func BenchmarkDecodeLargeTransactionMeta(b *testing.B) {
	payload, err := xdr.MarshalBase64(benchTransactionMeta(largeMetaOps, 0))
	if err != nil {
		b.Fatal(err)
	}

	b.Run("DecodeAs", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(payload)))
		for i := 0; i < b.N; i++ {
			value, err := lens.DecodeAs(payload, "TransactionMeta")
			if err != nil {
				b.Fatal(err)
			}
			benchmarkDecodedValue = value
		}
	})
	b.Run("Decode", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(payload)))
		for i := 0; i < b.N; i++ {
			value, err := lens.Decode(payload)
			if err != nil {
				b.Fatal(err)
			}
			if value.Type != "TransactionMeta" {
				b.Fatalf("Decode() type = %q, want TransactionMeta", value.Type)
			}
			benchmarkDecodedValue = value
		}
	})
}

// ambiguousDecodeFixtures are payloads that more than one registered type
// decodes, so Decode has to rank candidates. The count is how many types
// decode each one.
var ambiguousDecodeFixtures = []struct{ name, fixture, typeName string }{
	{name: "Price8B_9Types", fixture: "price_zero", typeName: "BucketMetadata"},
	{name: "Asset4B_5Types", fixture: "asset_native", typeName: "Memo"},
	{name: "BucketEntry108B_3Types", fixture: "bucket_entry_live", typeName: "BucketEntry"},
	{name: "DiagnosticEvent276B_2Types", fixture: "diagnostic_event", typeName: "DiagnosticEvent"},
}

// BenchmarkDecodeAmbiguousPayloads measures auto-detection where several
// candidate types decode the payload and only the winner is kept.
func BenchmarkDecodeAmbiguousPayloads(b *testing.B) {
	for _, fx := range ambiguousDecodeFixtures {
		payload, err := readFixture(fx.fixture)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(fx.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				value, err := lens.Decode(payload)
				if err != nil {
					b.Fatal(err)
				}
				if value.Type != fx.typeName {
					b.Fatalf("Decode() type = %q, want %q", value.Type, fx.typeName)
				}
				benchmarkDecodedValue = value
			}
		})
	}
}

func TestAmbiguousDecodeFixturesAreAmbiguous(t *testing.T) {
	t.Parallel()

	for _, fx := range ambiguousDecodeFixtures {
		cands, err := lens.Detect(loadFixture(t, fx.fixture))
		if err != nil {
			t.Fatalf("%s: Detect() error = %v", fx.fixture, err)
		}
		if len(cands) < 2 {
			t.Errorf("%s decodes as %d type(s); the benchmark needs an ambiguous payload", fx.fixture, len(cands))
		}
		if cands[0].Type != fx.typeName {
			t.Errorf("%s: Detect() ranks %s first, want %s", fx.fixture, cands[0].Type, fx.typeName)
		}
	}
}
