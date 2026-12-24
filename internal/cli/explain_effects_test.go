package cli_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// sourceAccountMeta builds a TransactionMeta v2 whose single operation updates
// the account's balance from before to after.
func sourceAccountMeta(t *testing.T, source string, before, after int64) string {
	t.Helper()
	accountID, err := xdr.AddressToAccountId(source)
	if err != nil {
		t.Fatalf("AddressToAccountId(%q) error = %v", source, err)
	}
	entry := func(balance int64) *xdr.LedgerEntry {
		return &xdr.LedgerEntry{Data: xdr.LedgerEntryData{
			Type: xdr.LedgerEntryTypeAccount,
			Account: &xdr.AccountEntry{
				AccountId: accountID,
				Balance:   xdr.Int64(balance),
			},
		}}
	}
	meta := xdr.TransactionMeta{V: 2, V2: &xdr.TransactionMetaV2{
		Operations: []xdr.OperationMeta{{Changes: xdr.LedgerEntryChanges{
			{Type: xdr.LedgerEntryChangeTypeLedgerEntryState, State: entry(before)},
			{Type: xdr.LedgerEntryChangeTypeLedgerEntryUpdated, Updated: entry(after)},
		}}},
	}}
	raw, err := meta.MarshalBinary()
	if err != nil {
		t.Fatalf("marshalling meta: %v", err)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func explainSource(t *testing.T, envelope string) string {
	t.Helper()
	value, err := lens.Decode(envelope)
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	summary, err := lens.Explain(value)
	if err != nil {
		t.Fatalf("Explain() error = %v", err)
	}
	return summary.Source
}

func TestExplainMetaShowsOperationEffects(t *testing.T) {
	t.Parallel()

	envelope := fixture(t, "tx_success.env")
	source := explainSource(t, envelope)
	meta := sourceAccountMeta(t, source, 5000000000, 4000000000)

	stdout, stderr, err := run(t, "", "explain", "--envelope", envelope, "--meta", meta)
	if err != nil {
		t.Fatalf("explain --envelope --meta: %v (stderr %q)", err, stderr)
	}
	for _, want := range []string{
		"effects:",
		"UPDATED AccountEntry " + source + " (source)",
		"Balance: 500.0000000 → 400.0000000 XLM (-100.0000000)",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output missing %q:\n%s", want, stdout)
		}
	}
}

func TestExplainMetaFileShowsOperationEffects(t *testing.T) {
	t.Parallel()

	envelope := fixture(t, "tx_success.env")
	source := explainSource(t, envelope)
	path := writeTemp(t, "meta.xdr.txt", []byte(sourceAccountMeta(t, source, 5000000000, 4000000000)))

	stdout, stderr, err := run(t, "", "explain", "--envelope-file", fixturePath("tx_success.env"), "--meta-file", path)
	if err != nil {
		t.Fatalf("explain --envelope-file --meta-file: %v (stderr %q)", err, stderr)
	}
	if !strings.Contains(stdout, "UPDATED AccountEntry "+source) {
		t.Errorf("output missing the account effect:\n%s", stdout)
	}
}

func TestExplainMetaEffectsInJSON(t *testing.T) {
	t.Parallel()

	envelope := fixture(t, "tx_success.env")
	source := explainSource(t, envelope)
	meta := sourceAccountMeta(t, source, 5000000000, 4000000000)

	stdout, stderr, err := run(t, "", "explain", "--envelope", envelope, "--meta", meta, "--json")
	if err != nil {
		t.Fatalf("explain --json: %v (stderr %q)", err, stderr)
	}
	var summary struct {
		Operations []struct {
			Effects []struct {
				Kind      string `json:"kind"`
				EntryType string `json:"entryType"`
				Role      string `json:"role"`
				Changes   []struct {
					Field  string `json:"field"`
					Before string `json:"before"`
					After  string `json:"after"`
					Delta  string `json:"delta"`
					Unit   string `json:"unit"`
				} `json:"changes"`
			} `json:"effects"`
		} `json:"operations"`
	}
	if err := json.Unmarshal([]byte(stdout), &summary); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, stdout)
	}
	if len(summary.Operations) != 1 || len(summary.Operations[0].Effects) != 1 {
		t.Fatalf("effects not attached: %s", stdout)
	}
	effect := summary.Operations[0].Effects[0]
	if effect.Kind != "UPDATED" || effect.EntryType != "AccountEntry" || effect.Role != "source" {
		t.Errorf("effect = %+v, want an UPDATED AccountEntry for the source", effect)
	}
	if len(effect.Changes) != 1 {
		t.Fatalf("len(Changes) = %d, want 1", len(effect.Changes))
	}
	change := effect.Changes[0]
	if change.Field != "Balance" || change.Before != "500.0000000" || change.After != "400.0000000" || change.Delta != "-100.0000000" || change.Unit != "XLM" {
		t.Errorf("change = %+v, want the balance delta", change)
	}
}

func TestExplainEnvelopeFlagConflicts(t *testing.T) {
	t.Parallel()

	envelope := fixture(t, "tx_success.env")

	if _, _, err := run(t, "", "explain", envelope, "--envelope", envelope); err == nil {
		t.Error("explain with both a payload argument and --envelope error = nil, want a conflict")
	}
	if _, _, err := run(t, "", "explain", "--envelope", envelope, "--envelope-file", fixturePath("tx_success.env")); err == nil {
		t.Error("explain with --envelope and --envelope-file error = nil, want a conflict")
	}
}

func TestExplainMetaWithoutEnvelopeEffectsIsIgnoredForOtherTypes(t *testing.T) {
	t.Parallel()

	envelope := fixture(t, "tx_success.env")

	// A result is not metadata, so --meta must say so instead of guessing.
	_, _, err := run(t, "", "explain", "--envelope", envelope, "--meta", fixture(t, "tx_success.res"))
	if err == nil {
		t.Fatal("explain --meta with a result error = nil, want a type error")
	}
	if !strings.Contains(err.Error(), "TransactionMeta") {
		t.Errorf("error %q does not name TransactionMeta", err)
	}
}
