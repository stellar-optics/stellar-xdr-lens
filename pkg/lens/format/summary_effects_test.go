package format_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens/format"
)

func TestSummaryFormatterRendersOperationEffects(t *testing.T) {
	t.Parallel()

	summary := &lens.Summary{
		Headline: "Transaction succeeded",
		Source:   "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
		Operations: []lens.OpSummary{{
			Index:  0,
			Type:   "payment",
			Detail: "payment 100.0000000 XLM",
			Effects: []lens.LedgerEntryEffect{
				{
					Kind:      lens.EffectUpdated,
					EntryType: "AccountEntry",
					Key:       "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
					Role:      "source",
					Changes: []lens.LedgerFieldChange{{
						Field:  "Balance",
						Before: "500.0000000",
						After:  "400.0000000",
						Delta:  "-100.0000000",
						Unit:   "XLM",
					}},
				},
				{
					Kind:      lens.EffectCreated,
					EntryType: "TrustLineEntry",
					Key:       "GBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB/USDC:GISSUER",
					Changes: []lens.LedgerFieldChange{
						{Field: "Balance", After: "0.0000000", Unit: "USDC"},
						{Field: "Limit", After: "1000.0000000", Unit: "USDC"},
					},
				},
			},
		}},
	}

	var buf bytes.Buffer
	if err := format.NewSummaryFormatter().Format(&buf, summary); err != nil {
		t.Fatalf("Format() error = %v", err)
	}
	out := buf.String()

	for _, want := range []string{
		"effects:",
		"UPDATED AccountEntry GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF (source)",
		"Balance: 500.0000000 → 400.0000000 XLM (-100.0000000)",
		"CREATED TrustLineEntry GBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB/USDC:GISSUER",
		"Limit: 1000.0000000 USDC",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestSummaryFormatterOmitsEffectsWhenAbsent(t *testing.T) {
	t.Parallel()

	summary := &lens.Summary{
		Headline:   "Transaction succeeded",
		Operations: []lens.OpSummary{{Index: 0, Type: "payment"}},
	}

	var buf bytes.Buffer
	if err := format.NewSummaryFormatter().Format(&buf, summary); err != nil {
		t.Fatalf("Format() error = %v", err)
	}
	if strings.Contains(buf.String(), "effects:") {
		t.Errorf("output contains an effects block without effects:\n%s", buf.String())
	}
}
