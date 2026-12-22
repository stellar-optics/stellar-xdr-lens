package lens_test

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens/format"
)

func TestEnrichOptionsHalvesStateArchivalDurations(t *testing.T) {
	t.Parallel()

	payload := loadFixture(t, "config_setting_10")

	// Default (5s): 180.0 days, 1.0 days, 120.0 days.
	defVal, err := lens.DecodeAs(payload, "ConfigSettingEntry")
	if err != nil {
		t.Fatalf("DecodeAs default error = %v", err)
	}
	var defTree strings.Builder
	if err := format.NewTreeFormatter().Format(&defTree, defVal); err != nil {
		t.Fatalf("Format default error = %v", err)
	}
	if !strings.Contains(defVal.Node.Note, "TTL: min 1.0 days (17280 ledgers), max 180.0 days (3110400 ledgers)") {
		t.Errorf("default ConfigSettingEntry.Note = %q", defVal.Node.Note)
	}
	for _, want := range []string{
		"≈180.0 days (at 5s per ledger)",
		"≈1.0 days (at 5s per ledger)",
		"≈120.0 days (at 5s per ledger)",
	} {
		if !strings.Contains(defTree.String(), want) {
			t.Errorf("default output missing %q:\n%s", want, defTree.String())
		}
	}

	// Custom 2500ms interval: halves every day count.
	ctx := lens.WithEnrichOptions(context.Background(), lens.EnrichOptions{
		LedgerCloseInterval: 2500 * time.Millisecond,
	})
	fastVal, err := lens.DecodeAsContext(ctx, payload, "ConfigSettingEntry")
	if err != nil {
		t.Fatalf("DecodeAsContext(2500ms) error = %v", err)
	}
	if !strings.Contains(fastVal.Node.Note, "TTL: min 0.5 days (17280 ledgers), max 90.0 days (3110400 ledgers)") {
		t.Errorf("2500ms ConfigSettingEntry.Note = %q", fastVal.Node.Note)
	}
	var fastTree strings.Builder
	if err := format.NewTreeFormatter().Format(&fastTree, fastVal); err != nil {
		t.Fatalf("Format 2500ms error = %v", err)
	}
	for _, want := range []string{
		"≈90.0 days (at 2.5s per ledger)",
		"≈12h0m0s (at 2.5s per ledger)",
		"≈60.0 days (at 2.5s per ledger)",
	} {
		if !strings.Contains(fastTree.String(), want) {
			t.Errorf("2500ms output missing %q:\n%s", want, fastTree.String())
		}
	}
}

func TestConfigSettingScpTimingRendersTargetCloseTime(t *testing.T) {
	t.Parallel()

	payload := loadFixture(t, "config_setting_16")
	v, err := lens.DecodeAs(payload, "ConfigSettingEntry")
	if err != nil {
		t.Fatalf("DecodeAs(config_setting_16) error = %v", err)
	}
	if !strings.Contains(v.Node.Note, "5s (5000 ms)") {
		t.Errorf("ConfigSettingEntry.Note = %q, want target close time 5s (5000 ms)", v.Node.Note)
	}
	target := v.Node.Find("ContractScpTiming.LedgerTargetCloseTimeMilliseconds")
	if target == nil || !strings.Contains(target.Note, "5s") {
		t.Errorf("LedgerTargetCloseTimeMilliseconds = %v, want note containing 5s", target)
	}
}

func TestSiblingScpTimingDerivesDurationForArchivalAndTTL(t *testing.T) {
	t.Parallel()

	// Build a LedgerCloseMetaV1 containing both an SCP timing config setting
	// (2500 ms target close time) and a StateArchival config setting in
	// UpgradesProcessing. Without any explicit EnrichOptions, the archival
	// durations must automatically derive from the sibling SCP timing.
	scpEntry := xdr.ConfigSettingEntry{
		ConfigSettingId: xdr.ConfigSettingIdConfigSettingScpTiming,
		ContractScpTiming: &xdr.ConfigSettingScpTiming{
			LedgerTargetCloseTimeMilliseconds:      2500,
			NominationTimeoutInitialMilliseconds:   500,
			NominationTimeoutIncrementMilliseconds: 500,
			BallotTimeoutInitialMilliseconds:       500,
			BallotTimeoutIncrementMilliseconds:     500,
		},
	}
	archivalEntry := xdr.ConfigSettingEntry{
		ConfigSettingId: xdr.ConfigSettingIdConfigSettingStateArchival,
		StateArchivalSettings: &xdr.StateArchivalSettings{
			MaxEntryTtl:      3110400, // 180 days at 5s -> 90 days at 2.5s
			MinTemporaryTtl:  17280,   // 1 day at 5s -> 0.5 days at 2.5s
			MinPersistentTtl: 2073600, // 120 days at 5s -> 60 days at 2.5s
		},
	}

	lcm := xdr.LedgerCloseMeta{
		V: 1,
		V1: &xdr.LedgerCloseMetaV1{
			TxSet: xdr.GeneralizedTransactionSet{
				V:       1,
				V1TxSet: &xdr.TransactionSetV1{},
			},
			UpgradesProcessing: []xdr.UpgradeEntryMeta{
				{
					Upgrade: xdr.LedgerUpgrade{
						Type:      xdr.LedgerUpgradeTypeLedgerUpgradeConfig,
						NewConfig: &xdr.ConfigUpgradeSetKey{},
					},
					Changes: xdr.LedgerEntryChanges{
						{
							Type: xdr.LedgerEntryChangeTypeLedgerEntryUpdated,
							Updated: &xdr.LedgerEntry{
								Data: xdr.LedgerEntryData{
									Type:          xdr.LedgerEntryTypeConfigSetting,
									ConfigSetting: &scpEntry,
								},
							},
						},
						{
							Type: xdr.LedgerEntryChangeTypeLedgerEntryUpdated,
							Updated: &xdr.LedgerEntry{
								Data: xdr.LedgerEntryData{
									Type:          xdr.LedgerEntryTypeConfigSetting,
									ConfigSetting: &archivalEntry,
								},
							},
						},
					},
				},
			},
		},
	}

	b64, err := xdr.MarshalBase64(lcm)
	if err != nil {
		t.Fatalf("MarshalBase64: %v", err)
	}

	v, err := lens.DecodeAs(b64, "LedgerCloseMeta")
	if err != nil {
		t.Fatalf("DecodeAs(LedgerCloseMeta) error = %v", err)
	}

	var sb strings.Builder
	if err := format.NewTreeFormatter().Format(&sb, v); err != nil {
		t.Fatalf("Format: %v", err)
	}
	out := sb.String()
	for _, want := range []string{
		"2.5s target close time",
		"≈90.0 days (at 2.5s per ledger)",
		"≈60.0 days (at 2.5s per ledger)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("sibling SCP timing output missing %q:\n%s", want, out)
		}
	}
	archivalNode := v.Node.Find("V1.UpgradesProcessing[0].Changes[1].Updated.Data.ConfigSetting")
	if archivalNode == nil || !strings.Contains(archivalNode.Note, "TTL: min 0.5 days (17280 ledgers), max 90.0 days (3110400 ledgers)") {
		t.Errorf("sibling archival ConfigSettingEntry.Note = %v", archivalNode)
	}

	// Explicit EnrichOptions override takes precedence over embedded SCP timing.
	ctx := lens.WithEnrichOptions(context.Background(), lens.EnrichOptions{
		LedgerCloseInterval: 10 * time.Second,
	})
	vOverride, err := lens.DecodeAsContext(ctx, b64, "LedgerCloseMeta")
	if err != nil {
		t.Fatalf("DecodeAsContext(10s) error = %v", err)
	}
	var sbOverride strings.Builder
	if err := format.NewTreeFormatter().Format(&sbOverride, vOverride); err != nil {
		t.Fatalf("Format override: %v", err)
	}
	if !strings.Contains(sbOverride.String(), "≈360.0 days (at 10s per ledger)") {
		t.Errorf("explicit override did not win:\n%s", sbOverride.String())
	}
}

func TestMaxUint32TTLDoesNotOverflow(t *testing.T) {
	t.Parallel()

	entry := xdr.ConfigSettingEntry{
		ConfigSettingId: xdr.ConfigSettingIdConfigSettingStateArchival,
		StateArchivalSettings: &xdr.StateArchivalSettings{
			MaxEntryTtl:      xdr.Uint32(math.MaxUint32),
			MinTemporaryTtl:  xdr.Uint32(math.MaxUint32),
			MinPersistentTtl: xdr.Uint32(math.MaxUint32),
		},
	}
	b64, err := xdr.MarshalBase64(entry)
	if err != nil {
		t.Fatalf("MarshalBase64: %v", err)
	}

	v, err := lens.DecodeAs(b64, "ConfigSettingEntry")
	if err != nil {
		t.Fatalf("DecodeAs: %v", err)
	}

	// math.MaxUint32 * 5 / 86400 = 248551.348... -> 248551.3 days.
	if !strings.Contains(v.Node.Note, "248551.3 days") {
		t.Errorf("ConfigSettingEntry.Note = %q, want 248551.3 days (no uint32 overflow)", v.Node.Note)
	}
	maxNode := v.Node.Find("StateArchivalSettings.MaxEntryTtl")
	if maxNode == nil || !strings.Contains(maxNode.Note, "≈248551.3 days (at 5s per ledger)") {
		t.Errorf("MaxEntryTtl = %v, want ≈248551.3 days (no int64 Duration overflow)", maxNode)
	}

	// FormatTtlRemainingWithInterval with MaxUint32 delta must not overflow or go negative.
	rem := lens.FormatTtlRemainingWithInterval(math.MaxUint32, 1, 5*time.Second)
	if strings.Contains(rem, "-") || !strings.Contains(rem, "days remaining") {
		t.Errorf("FormatTtlRemainingWithInterval(MaxUint32, 1, 5s) = %q, want positive days remaining", rem)
	}

	// TTLExpiryAtWithInterval with MaxUint32 must return a future year without overflow.
	ref := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	exp, ok := lens.TTLExpiryAtWithInterval(1, math.MaxUint32, ref, 5*time.Second)
	if !ok || !exp.After(ref) {
		t.Errorf("TTLExpiryAtWithInterval(1, MaxUint32, ref, 5s) = (%v, %v), want future time", exp, ok)
	}

	// LedgerToDurationWithInterval clamps cleanly rather than wrapping negative.
	if d := lens.LedgerToDurationWithInterval(math.MaxUint32, 5*time.Second); d <= 0 {
		t.Errorf("LedgerToDurationWithInterval(MaxUint32, 5s) = %v, want > 0", d)
	}
}
