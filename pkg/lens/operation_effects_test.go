package lens_test

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func effectAccountEntry(t *testing.T, id byte, balance, subEntries int64) *xdr.LedgerEntry {
	t.Helper()
	key := xdr.Uint256{}
	key[0] = id
	accountID := xdr.AccountId{Type: xdr.PublicKeyTypePublicKeyTypeEd25519, Ed25519: &key}
	return &xdr.LedgerEntry{Data: xdr.LedgerEntryData{
		Type: xdr.LedgerEntryTypeAccount,
		Account: &xdr.AccountEntry{
			AccountId:     accountID,
			Balance:       xdr.Int64(balance),
			NumSubEntries: xdr.Uint32(subEntries),
		},
	}}
}

func effectTrustlineEntry(t *testing.T, balance, limit int64) *xdr.LedgerEntry {
	t.Helper()
	accountKey := xdr.Uint256{}
	accountKey[0] = 51
	accountID := xdr.AccountId{Type: xdr.PublicKeyTypePublicKeyTypeEd25519, Ed25519: &accountKey}
	issuerKey := xdr.Uint256{}
	issuerKey[0] = 52
	issuerID := xdr.AccountId{Type: xdr.PublicKeyTypePublicKeyTypeEd25519, Ed25519: &issuerKey}
	issuer, err := issuerID.GetAddress()
	if err != nil {
		t.Fatalf("issuer GetAddress() error = %v", err)
	}
	asset, err := xdr.NewCreditAsset("USDC", issuer)
	if err != nil {
		t.Fatalf("NewCreditAsset() error = %v", err)
	}
	return &xdr.LedgerEntry{Data: xdr.LedgerEntryData{
		Type: xdr.LedgerEntryTypeTrustline,
		TrustLine: &xdr.TrustLineEntry{
			AccountId: accountID,
			Asset:     asset.ToTrustLineAsset(),
			Balance:   xdr.Int64(balance),
			Limit:     xdr.Int64(limit),
		},
	}}
}

func metaForChanges(changes xdr.LedgerEntryChanges) *xdr.TransactionMeta {
	return &xdr.TransactionMeta{V: 2, V2: &xdr.TransactionMetaV2{
		Operations: []xdr.OperationMeta{{Changes: changes}},
	}}
}

func fieldChange(t *testing.T, changes []lens.LedgerFieldChange, name string) lens.LedgerFieldChange {
	t.Helper()
	for _, change := range changes {
		if change.Field == name {
			return change
		}
	}
	t.Fatalf("field %q not found in %+v", name, changes)
	return lens.LedgerFieldChange{}
}

func TestExplainOperationEffectsAcrossVersions(t *testing.T) {
	t.Parallel()

	before := effectAccountEntry(t, 41, 5000000000, 1)
	after := effectAccountEntry(t, 41, 4000000000, 2)
	created := effectTrustlineEntry(t, 0, 10000000000)
	changes := xdr.LedgerEntryChanges{
		ledgerChange(xdr.LedgerEntryChangeTypeLedgerEntryState, before),
		ledgerChange(xdr.LedgerEntryChangeTypeLedgerEntryUpdated, after),
		ledgerChange(xdr.LedgerEntryChangeTypeLedgerEntryCreated, created),
	}

	versions := []struct {
		name string
		meta xdr.TransactionMeta
	}{
		{"v0", xdr.TransactionMeta{V: 0, Operations: &[]xdr.OperationMeta{{Changes: changes}}}},
		{"v1", xdr.TransactionMeta{V: 1, V1: &xdr.TransactionMetaV1{Operations: []xdr.OperationMeta{{Changes: changes}}}}},
		{"v2", xdr.TransactionMeta{V: 2, V2: &xdr.TransactionMetaV2{Operations: []xdr.OperationMeta{{Changes: changes}}}}},
		{"v3", xdr.TransactionMeta{V: 3, V3: &xdr.TransactionMetaV3{Operations: []xdr.OperationMeta{{Changes: changes}}}}},
		{"v4", xdr.TransactionMeta{V: 4, V4: &xdr.TransactionMetaV4{Operations: []xdr.OperationMetaV2{{Changes: changes}}}}},
	}

	for _, tc := range versions {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			effects, err := lens.ExplainOperationEffects(&tc.meta)
			if err != nil {
				t.Fatalf("ExplainOperationEffects() error = %v", err)
			}
			if len(effects) != 1 {
				t.Fatalf("len(effects) = %d, want 1", len(effects))
			}
			if effects[0].Index != 0 {
				t.Errorf("Index = %d, want 0", effects[0].Index)
			}
			if len(effects[0].Entries) != 2 {
				t.Fatalf("len(Entries) = %d, want 2", len(effects[0].Entries))
			}

			updated := effects[0].Entries[0]
			if updated.Kind != lens.EffectUpdated {
				t.Errorf("Kind = %q, want %q", updated.Kind, lens.EffectUpdated)
			}
			if updated.EntryType != "AccountEntry" {
				t.Errorf("EntryType = %q, want AccountEntry", updated.EntryType)
			}
			balance := fieldChange(t, updated.Changes, "Balance")
			if balance.Before != "500.0000000" || balance.After != "400.0000000" {
				t.Errorf("Balance = %+v, want 500.0000000 -> 400.0000000", balance)
			}
			if balance.Delta != "-100.0000000" {
				t.Errorf("Balance.Delta = %q, want -100.0000000", balance.Delta)
			}
			if balance.Unit != "XLM" {
				t.Errorf("Balance.Unit = %q, want XLM", balance.Unit)
			}
			if got := fieldChange(t, updated.Changes, "NumSubEntries"); got.Before != "1" || got.After != "2" || got.Delta != "+1" {
				t.Errorf("NumSubEntries = %+v, want 1 -> 2 (+1)", got)
			}

			added := effects[0].Entries[1]
			if added.Kind != lens.EffectCreated {
				t.Errorf("Kind = %q, want %q", added.Kind, lens.EffectCreated)
			}
			if added.EntryType != "TrustLineEntry" {
				t.Errorf("EntryType = %q, want TrustLineEntry", added.EntryType)
			}
			if !strings.Contains(added.Key, "/USDC:") {
				t.Errorf("Key = %q, want an account/asset pair", added.Key)
			}
			limit := fieldChange(t, added.Changes, "Limit")
			if limit.After != "1000.0000000" || limit.Unit != "USDC" {
				t.Errorf("Limit = %+v, want 1000.0000000 USDC", limit)
			}
			if limit.Before != "" {
				t.Errorf("Limit.Before = %q, want empty for a created entry", limit.Before)
			}
			// A trustline that opens at zero still says so.
			opening := fieldChange(t, added.Changes, "Balance")
			if opening.After != "0.0000000" || opening.Unit != "USDC" {
				t.Errorf("Balance = %+v, want 0.0000000 USDC", opening)
			}
		})
	}
}

func TestExplainOperationEffectsRemovedEntry(t *testing.T) {
	t.Parallel()

	accountID := xdr.AccountId{
		Type:    xdr.PublicKeyTypePublicKeyTypeEd25519,
		Ed25519: &xdr.Uint256{0: 61},
	}
	offer := &xdr.LedgerEntry{Data: xdr.LedgerEntryData{
		Type: xdr.LedgerEntryTypeOffer,
		Offer: &xdr.OfferEntry{
			SellerId: accountID,
			OfferId:  xdr.Int64(7),
			Selling:  xdr.MustNewNativeAsset(),
			Buying:   xdr.MustNewNativeAsset(),
		},
	}}
	key := xdr.LedgerKey{
		Type:  xdr.LedgerEntryTypeOffer,
		Offer: &xdr.LedgerKeyOffer{SellerId: accountID, OfferId: xdr.Int64(7)},
	}
	changes := xdr.LedgerEntryChanges{
		ledgerChange(xdr.LedgerEntryChangeTypeLedgerEntryState, offer),
		{Type: xdr.LedgerEntryChangeTypeLedgerEntryRemoved, Removed: &key},
	}

	effects, err := lens.ExplainOperationEffects(metaForChanges(changes))
	if err != nil {
		t.Fatalf("ExplainOperationEffects() error = %v", err)
	}
	if len(effects[0].Entries) != 1 {
		t.Fatalf("len(Entries) = %d, want 1", len(effects[0].Entries))
	}
	removed := effects[0].Entries[0]
	if removed.Kind != lens.EffectRemoved {
		t.Errorf("Kind = %q, want %q", removed.Kind, lens.EffectRemoved)
	}
	if removed.EntryType != "OfferEntry" {
		t.Errorf("EntryType = %q, want OfferEntry", removed.EntryType)
	}
	if !strings.Contains(removed.Key, "#7") {
		t.Errorf("Key = %q, want the offer id", removed.Key)
	}
	if len(removed.Changes) != 0 {
		t.Errorf("Changes = %+v, want none for a removed entry", removed.Changes)
	}
}

func TestExplainOperationEffectsChainsUpdates(t *testing.T) {
	t.Parallel()

	changes := xdr.LedgerEntryChanges{
		ledgerChange(xdr.LedgerEntryChangeTypeLedgerEntryState, effectAccountEntry(t, 71, 1000000000, 0)),
		ledgerChange(xdr.LedgerEntryChangeTypeLedgerEntryUpdated, effectAccountEntry(t, 71, 2000000000, 0)),
		ledgerChange(xdr.LedgerEntryChangeTypeLedgerEntryUpdated, effectAccountEntry(t, 71, 1500000000, 0)),
	}

	effects, err := lens.ExplainOperationEffects(metaForChanges(changes))
	if err != nil {
		t.Fatalf("ExplainOperationEffects() error = %v", err)
	}
	entries := effects[0].Entries
	if len(entries) != 2 {
		t.Fatalf("len(Entries) = %d, want 2", len(entries))
	}
	second := fieldChange(t, entries[1].Changes, "Balance")
	if second.Before != "200.0000000" || second.After != "150.0000000" || second.Delta != "-50.0000000" {
		t.Errorf("second Balance change = %+v, want 200.0000000 -> 150.0000000 (-50.0000000)", second)
	}
}

func TestExplainOperationEffectsErrors(t *testing.T) {
	t.Parallel()

	if _, err := lens.ExplainOperationEffects(nil); !errors.Is(err, lens.ErrInvalidArgument) {
		t.Errorf("nil meta error = %v, want ErrInvalidArgument", err)
	}
	unsupported := &xdr.TransactionMeta{V: 9}
	if _, err := lens.ExplainOperationEffects(unsupported); !errors.Is(err, lens.ErrUnsupportedType) {
		t.Errorf("unsupported version error = %v, want ErrUnsupportedType", err)
	}
	missingArm := &xdr.TransactionMeta{V: 3}
	if _, err := lens.ExplainOperationEffects(missingArm); !errors.Is(err, lens.ErrInvalidArgument) {
		t.Errorf("missing v3 arm error = %v, want ErrInvalidArgument", err)
	}
}

func TestAttachOperationEffectsMarksSource(t *testing.T) {
	t.Parallel()

	source := effectAccountEntry(t, 81, 5000000000, 0)
	sourceAddress, err := source.Data.Account.AccountId.GetAddress()
	if err != nil {
		t.Fatalf("GetAddress() error = %v", err)
	}
	meta := metaForChanges(xdr.LedgerEntryChanges{
		ledgerChange(xdr.LedgerEntryChangeTypeLedgerEntryState, source),
		ledgerChange(xdr.LedgerEntryChangeTypeLedgerEntryUpdated, effectAccountEntry(t, 81, 4000000000, 0)),
	})
	raw, err := meta.MarshalBinary()
	if err != nil {
		t.Fatalf("marshalling meta: %v", err)
	}
	metaValue, err := lens.DecodeAs(base64.StdEncoding.EncodeToString(raw), "TransactionMeta")
	if err != nil {
		t.Fatalf("DecodeAs() error = %v", err)
	}

	summary := &lens.Summary{
		Source:     sourceAddress,
		Operations: []lens.OpSummary{{Index: 0, Type: "payment"}},
	}
	if err := lens.AttachOperationEffects(summary, metaValue); err != nil {
		t.Fatalf("AttachOperationEffects() error = %v", err)
	}
	if len(summary.Operations[0].Effects) != 1 {
		t.Fatalf("len(Effects) = %d, want 1", len(summary.Operations[0].Effects))
	}
	if got := summary.Operations[0].Effects[0].Role; got != "source" {
		t.Errorf("Role = %q, want source", got)
	}
}

func TestAttachOperationEffectsRejectsOtherTypes(t *testing.T) {
	t.Parallel()

	summary := &lens.Summary{Operations: []lens.OpSummary{{Index: 0, Type: "payment"}}}
	envelope, err := lens.Decode(loadFixture(t, "tx_success.env"))
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if err := lens.AttachOperationEffects(summary, envelope); !errors.Is(err, lens.ErrInvalidArgument) {
		t.Errorf("AttachOperationEffects() error = %v, want ErrInvalidArgument", err)
	}
}

func TestLedgerFieldChangeString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change lens.LedgerFieldChange
		want   string
	}{
		{
			name:   "amount delta",
			change: lens.LedgerFieldChange{Field: "Balance", Before: "500.0000000", After: "400.0000000", Delta: "-100.0000000", Unit: "XLM"},
			want:   "500.0000000 → 400.0000000 XLM (-100.0000000)",
		},
		{
			name:   "created amount",
			change: lens.LedgerFieldChange{Field: "Limit", After: "1000.0000000", Unit: "USDC"},
			want:   "1000.0000000 USDC",
		},
		{
			name:   "scalar change",
			change: lens.LedgerFieldChange{Field: "Flags", Before: "0", After: "1"},
			want:   "0 → 1",
		},
	}
	for _, tc := range tests {
		if got := tc.change.String(); got != tc.want {
			t.Errorf("%s: String() = %q, want %q", tc.name, got, tc.want)
		}
	}
}
