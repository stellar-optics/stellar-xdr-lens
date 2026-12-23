package lens_test

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func computeEntry(ledgerInstructions, txInstructions, feeRate int64, memory uint32) xdr.ConfigSettingEntry {
	return xdr.ConfigSettingEntry{
		ConfigSettingId: xdr.ConfigSettingIdConfigSettingContractComputeV0,
		ContractCompute: &xdr.ConfigSettingContractComputeV0{
			LedgerMaxInstructions:           xdr.Int64(ledgerInstructions),
			TxMaxInstructions:               xdr.Int64(txInstructions),
			FeeRatePerInstructionsIncrement: xdr.Int64(feeRate),
			TxMemoryLimit:                   xdr.Uint32(memory),
		},
	}
}

func bandwidthEntry(ledgerBytes, txBytes uint32, fee int64) xdr.ConfigSettingEntry {
	return xdr.ConfigSettingEntry{
		ConfigSettingId: xdr.ConfigSettingIdConfigSettingContractBandwidthV0,
		ContractBandwidth: &xdr.ConfigSettingContractBandwidthV0{
			LedgerMaxTxsSizeBytes: xdr.Uint32(ledgerBytes),
			TxMaxSizeBytes:        xdr.Uint32(txBytes),
			FeeTxSize1Kb:          xdr.Int64(fee),
		},
	}
}

func ledgerCostEntry(readFee int64) xdr.ConfigSettingEntry {
	return xdr.ConfigSettingEntry{
		ConfigSettingId: xdr.ConfigSettingIdConfigSettingContractLedgerCostV0,
		ContractLedgerCost: &xdr.ConfigSettingContractLedgerCostV0{
			LedgerMaxDiskReadEntries:        1000,
			LedgerMaxDiskReadBytes:          200000,
			LedgerMaxWriteLedgerEntries:     1000,
			LedgerMaxWriteBytes:             132096,
			TxMaxDiskReadEntries:            200,
			TxMaxDiskReadBytes:              200000,
			TxMaxWriteLedgerEntries:         200,
			TxMaxWriteBytes:                 132096,
			FeeDiskReadLedgerEntry:          1563,
			FeeWriteLedgerEntry:             2500,
			FeeDiskRead1Kb:                  xdr.Int64(readFee),
			SorobanStateTargetSizeBytes:     3000000000,
			RentFee1KbSorobanStateSizeLow:   -17000,
			RentFee1KbSorobanStateSizeHigh:  10000,
			SorobanStateRentFeeGrowthFactor: 5000,
		},
	}
}

func TestExplainConfigUpgradeSetWithoutPrevious(t *testing.T) {
	t.Parallel()

	set := &xdr.ConfigUpgradeSet{UpdatedEntry: []xdr.ConfigSettingEntry{
		computeEntry(200_000_000, 400_000_000, 7, 80*1024*1024),
		bandwidthEntry(266240, 130000, 406),
		ledgerCostEntry(8000),
	}}
	explanation, err := lens.ExplainConfigUpgradeSet(set, nil)
	if err != nil {
		t.Fatalf("ExplainConfigUpgradeSet() error = %v", err)
	}
	if explanation.EntryCount != 3 || explanation.Compared {
		t.Fatalf("explanation = %+v, want 3 uncompared entries", explanation)
	}
	if !explanation.Entries[0].Supported {
		t.Fatal("compute entry is not supported")
	}
	for _, want := range []string{
		"CPU instructions limit: 200M CPU instructions (200000000)",
		"Memory limit: 80 MB (83886080 bytes)",
		"Transaction size limit: 126.95 KB (130000 bytes)",
		"Read fee per 1KB: 8000 stroops/1KB (7.8125 stroops/byte)",
	} {
		found := false
		for _, entry := range explanation.Entries {
			for _, field := range entry.Fields {
				if strings.Contains(field.Name+": "+field.NewValue, want) {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("explanation does not contain %q: %+v", want, explanation)
		}
	}

	text := explanation.String()
	for _, want := range []string{
		"Config Upgrade Proposal:",
		"Entries (3 changes):",
		"no previous configuration supplied",
		"i Note: Sets the Soroban CPU instruction and memory budgets",
		"ConfigSettingIdConfigSettingContractComputeV0",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text does not contain %q:\n%s", want, text)
		}
	}
}

func TestExplainConfigUpgradeSetWithPrevious(t *testing.T) {
	t.Parallel()

	previous := &xdr.ConfigUpgradeSet{UpdatedEntry: []xdr.ConfigSettingEntry{
		computeEntry(100_000_000, 200_000_000, 7, 40*1024*1024),
		bandwidthEntry(266240, 71680, 406),
		ledgerCostEntry(10000),
	}}
	current := &xdr.ConfigUpgradeSet{UpdatedEntry: []xdr.ConfigSettingEntry{
		computeEntry(200_000_000, 400_000_000, 7, 80*1024*1024),
		bandwidthEntry(266240, 130000, 406),
		ledgerCostEntry(8000),
	}}
	explanation, err := lens.ExplainConfigUpgradeSet(current, previous)
	if err != nil {
		t.Fatalf("ExplainConfigUpgradeSet() error = %v", err)
	}
	if !explanation.Compared {
		t.Fatal("Compared = false, want true")
	}

	compute := explanation.Entries[0]
	if len(compute.Warnings) == 0 || !strings.Contains(compute.Warnings[0], "CPU instruction limit increases") {
		t.Errorf("compute warnings = %v, want a CPU increase warning", compute.Warnings)
	}
	cpu := compute.Fields[0]
	if !cpu.Comparable || !cpu.Changed {
		t.Errorf("cpu field = %+v, want comparable and changed", cpu)
	}
	if cpu.PreviousValue != "100M CPU instructions (100000000)" {
		t.Errorf("previous value = %q", cpu.PreviousValue)
	}
	if cpu.PercentChange != "+100.00%" {
		t.Errorf("percent change = %q, want +100.00%%", cpu.PercentChange)
	}

	bandwidth := explanation.Entries[1]
	if got := bandwidth.Fields[1].PercentChange; got != "+81.36%" {
		t.Errorf("bandwidth percent change = %q, want +81.36%%", got)
	}

	ledgerCost := explanation.Entries[2]
	if got := ledgerCost.Fields[10].PercentChange; got != "-20.00%" {
		t.Errorf("read fee percent change = %q, want -20.00%%", got)
	}

	text := explanation.String()
	for _, want := range []string{
		"previous configuration supplied",
		"100M CPU instructions (100000000) -> 200M CPU instructions (200000000)",
		"+100.00%",
		"! WARNING:",
		"(unchanged)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text does not contain %q:\n%s", want, text)
		}
	}
}

func TestExplainConfigUpgradeSetStateArchivalAndCostParams(t *testing.T) {
	t.Parallel()

	archival := xdr.ConfigSettingEntry{
		ConfigSettingId: xdr.ConfigSettingIdConfigSettingStateArchival,
		StateArchivalSettings: &xdr.StateArchivalSettings{
			MaxEntryTtl:                            3110400,
			MinTemporaryTtl:                        17280,
			MinPersistentTtl:                       2073600,
			PersistentRentRateDenominator:          1215,
			TempRentRateDenominator:                2430,
			MaxEntriesToArchive:                    1000,
			LiveSorobanStateSizeWindowSampleSize:   30,
			LiveSorobanStateSizeWindowSamplePeriod: 64,
			EvictionScanSize:                       500000,
			StartingEvictionScanLevel:              7,
		},
	}
	costParams := xdr.ConfigSettingEntry{
		ConfigSettingId: xdr.ConfigSettingIdConfigSettingContractCostParamsCpuInstructions,
		ContractCostParamsCpuInsns: &xdr.ContractCostParams{
			{ConstTerm: 4, LinearTerm: 0},
			{ConstTerm: 434, LinearTerm: 16},
		},
	}
	set := &xdr.ConfigUpgradeSet{UpdatedEntry: []xdr.ConfigSettingEntry{archival, costParams}}
	explanation, err := lens.ExplainConfigUpgradeSet(set, nil)
	if err != nil {
		t.Fatalf("ExplainConfigUpgradeSet() error = %v", err)
	}
	text := explanation.String()
	for _, want := range []string{
		"Maximum entry TTL: 3110400 ledgers (≈180.0 days at 5s per ledger)",
		"Live state size window sample period: 64 ledgers",
		"WASM instruction execution const term: 4 CPU instructions",
		"memory allocation linear term: 16 CPU instructions",
		"Cost parameter entries: 2 entries",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text does not contain %q:\n%s", want, text)
		}
	}
}

func TestExplainConfigUpgradeSetLists(t *testing.T) {
	t.Parallel()

	key := func(address string) xdr.EncodedLedgerKey {
		ledgerKey := xdr.LedgerKey{
			Type:    xdr.LedgerEntryTypeAccount,
			Account: &xdr.LedgerKeyAccount{AccountId: xdr.MustAddress(address)},
		}
		payload, err := xdr.MarshalBase64(&ledgerKey)
		if err != nil {
			t.Fatalf("MarshalBase64() error = %v", err)
		}
		raw, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			t.Fatalf("decoding base64 error = %v", err)
		}
		return xdr.EncodedLedgerKey(raw)
	}
	frozen := xdr.ConfigSettingEntry{
		ConfigSettingId: xdr.ConfigSettingIdConfigSettingFrozenLedgerKeys,
		FrozenLedgerKeys: &xdr.FrozenLedgerKeys{Keys: []xdr.EncodedLedgerKey{
			key("GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ"),
		}},
	}
	window := xdr.ConfigSettingEntry{
		ConfigSettingId: xdr.ConfigSettingIdConfigSettingLiveSorobanStateSizeWindow,
		LiveSorobanStateSizeWindow: &[]xdr.Uint64{
			xdr.Uint64(1024),
			xdr.Uint64(2048),
		},
	}
	set := &xdr.ConfigUpgradeSet{UpdatedEntry: []xdr.ConfigSettingEntry{frozen, window}}
	explanation, err := lens.ExplainConfigUpgradeSet(set, nil)
	if err != nil {
		t.Fatalf("ExplainConfigUpgradeSet() error = %v", err)
	}
	text := explanation.String()
	for _, want := range []string{
		"Frozen ledger key 1: account key: GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ",
		"Frozen ledger key count: 1 entries",
		"Live state size sample 1: 1 KB (1024 bytes)",
		"Live state size sample 2: 2 KB (2048 bytes)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text does not contain %q:\n%s", want, text)
		}
	}
}

func TestExplainConfigUpgradeSetUnsupportedAndMalformed(t *testing.T) {
	t.Parallel()

	if _, err := lens.ExplainConfigUpgradeSet(nil, nil); !errors.Is(err, lens.ErrInvalidArgument) {
		t.Errorf("nil set error = %v, want ErrInvalidArgument", err)
	}

	set := &xdr.ConfigUpgradeSet{UpdatedEntry: []xdr.ConfigSettingEntry{
		{ConfigSettingId: xdr.ConfigSettingId(99)},
		{ConfigSettingId: xdr.ConfigSettingIdConfigSettingContractComputeV0},
	}}
	explanation, err := lens.ExplainConfigUpgradeSet(set, nil)
	if err != nil {
		t.Fatalf("ExplainConfigUpgradeSet() error = %v", err)
	}
	for _, entry := range explanation.Entries {
		if entry.Supported {
			t.Errorf("entry %+v is supported, want unsupported", entry)
		}
		if entry.UnsupportedReason == "" {
			t.Errorf("entry %+v has no unsupported reason", entry)
		}
	}
	if !strings.Contains(explanation.String(), "unsupported:") {
		t.Errorf("text does not report unsupported entries:\n%s", explanation.String())
	}
}

func TestDecodeConfigUpgradeSet(t *testing.T) {
	t.Parallel()

	set := xdr.ConfigUpgradeSet{UpdatedEntry: []xdr.ConfigSettingEntry{computeEntry(1, 2, 3, 4)}}
	payload, err := xdr.MarshalBase64(&set)
	if err != nil {
		t.Fatalf("MarshalBase64() error = %v", err)
	}
	value, err := lens.DecodeAs(payload, "ConfigUpgradeSet")
	if err != nil {
		t.Fatalf("DecodeAs() error = %v", err)
	}
	if value.Type != "ConfigUpgradeSet" {
		t.Fatalf("type = %q, want ConfigUpgradeSet", value.Type)
	}
	decoded, ok := value.Raw.(*xdr.ConfigUpgradeSet)
	if !ok || decoded == nil || len(decoded.UpdatedEntry) != 1 {
		t.Fatalf("Raw = %#v, want a one-entry ConfigUpgradeSet", value.Raw)
	}
}
