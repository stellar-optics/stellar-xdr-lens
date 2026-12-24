package lens

import (
	"os"
	"strings"
	"testing"
)

func TestLowerCaseComparisonsMatchToLower(t *testing.T) {
	t.Parallel()

	words := []string{"", "Fee", "fee", "FeeCharged", "feecharged", "F", "Émile", "émile", "FeeÉ", "feeé", "\u212a", "K", "k", "ſ", "s", "Z[", "z{", "İ"}
	for _, name := range words {
		for _, other := range words {
			lower := strings.ToLower(other)
			if got, want := equalsLower(name, lower), strings.ToLower(name) == lower; got != want {
				t.Errorf("equalsLower(%q, %q) = %t, want %t", name, lower, got, want)
			}
			if got, want := hasLowerPrefix(name, lower), strings.HasPrefix(strings.ToLower(name), lower); got != want {
				t.Errorf("hasLowerPrefix(%q, %q) = %t, want %t", name, lower, got, want)
			}
		}
	}
}

// BenchmarkNodeLookup looks up the last field of LedgerHeader, the widest
// struct in the fixtures.
func BenchmarkNodeLookup(b *testing.B) {
	data, err := os.ReadFile("../../testdata/ledger_header.txt")
	if err != nil {
		b.Fatal(err)
	}
	value, err := DecodeAs(strings.TrimSpace(string(data)), "LedgerHeader")
	if err != nil {
		b.Fatal(err)
	}
	name := value.Node.Children[len(value.Node.Children)-1].Name

	b.Run("QueryPath", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if value.Node.QueryPath(name) == nil {
				b.Fatal("not found")
			}
		}
	})
	b.Run("Find", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if value.Node.Find(name) == nil {
				b.Fatal("not found")
			}
		}
	})
}
