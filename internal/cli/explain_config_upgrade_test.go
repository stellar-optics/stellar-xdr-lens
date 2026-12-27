package cli_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"
)

func configUpgradePayload(t *testing.T, entries ...xdr.ConfigSettingEntry) string {
	t.Helper()
	payload, err := xdr.MarshalBase64(&xdr.ConfigUpgradeSet{UpdatedEntry: entries})
	if err != nil {
		t.Fatalf("MarshalBase64() error = %v", err)
	}
	return payload
}

func configUpgradeComputeEntry(ledgerInstructions, txInstructions int64, memory uint32) xdr.ConfigSettingEntry {
	return xdr.ConfigSettingEntry{
		ConfigSettingId: xdr.ConfigSettingIdConfigSettingContractComputeV0,
		ContractCompute: &xdr.ConfigSettingContractComputeV0{
			LedgerMaxInstructions:           xdr.Int64(ledgerInstructions),
			TxMaxInstructions:               xdr.Int64(txInstructions),
			FeeRatePerInstructionsIncrement: 7,
			TxMemoryLimit:                   xdr.Uint32(memory),
		},
	}
}

func TestExplainConfigUpgradeSetCommand(t *testing.T) {
	t.Parallel()

	current := configUpgradePayload(t,
		configUpgradeComputeEntry(200_000_000, 400_000_000, 80*1024*1024),
		xdr.ConfigSettingEntry{
			ConfigSettingId: xdr.ConfigSettingIdConfigSettingContractBandwidthV0,
			ContractBandwidth: &xdr.ConfigSettingContractBandwidthV0{
				LedgerMaxTxsSizeBytes: 266240,
				TxMaxSizeBytes:        130000,
				FeeTxSize1Kb:          406,
			},
		},
	)
	previous := configUpgradePayload(t,
		configUpgradeComputeEntry(100_000_000, 200_000_000, 40*1024*1024),
		xdr.ConfigSettingEntry{
			ConfigSettingId: xdr.ConfigSettingIdConfigSettingContractBandwidthV0,
			ContractBandwidth: &xdr.ConfigSettingContractBandwidthV0{
				LedgerMaxTxsSizeBytes: 266240,
				TxMaxSizeBytes:        71680,
				FeeTxSize1Kb:          406,
			},
		},
	)

	t.Run("text", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "explain", "--type", "ConfigUpgradeSet", current)
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		for _, want := range []string{
			"Config Upgrade Proposal:",
			"Entries (2 changes):",
			"no previous configuration supplied",
			"CPU instructions limit: 200M CPU instructions (200000000)",
			"Transaction size limit: 126.95 KB (130000 bytes)",
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("output does not contain %q:\n%s", want, stdout)
			}
		}
	})

	t.Run("previous", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "explain", "--type", "ConfigUpgradeSet", current, "--previous", previous)
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		for _, want := range []string{
			"previous configuration supplied",
			"100M CPU instructions (100000000) -> 200M CPU instructions (200000000)",
			"+100.00%",
			"! WARNING:",
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("output does not contain %q:\n%s", want, stdout)
			}
		}
	})

	t.Run("json", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "explain", "--type", "ConfigUpgradeSet", "--json", current)
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		var doc struct {
			EntryCount int  `json:"entryCount"`
			Compared   bool `json:"compared"`
			Entries    []struct {
				SettingID string `json:"settingId"`
			} `json:"entries"`
		}
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
			t.Fatalf("output is not valid JSON: %v\n%s", err, stdout)
		}
		if doc.EntryCount != 2 || doc.Compared || len(doc.Entries) != 2 {
			t.Errorf("decoded document = %+v", doc)
		}
	})

	t.Run("markdown", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "explain", "--type", "ConfigUpgradeSet", "--markdown", current)
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if !strings.Contains(stdout, "## Config Upgrade Proposal") {
			t.Errorf("markdown output missing heading:\n%s", stdout)
		}
	})

	t.Run("malformed", func(t *testing.T) {
		t.Parallel()

		if _, _, err := run(t, "", "explain", "--type", "ConfigUpgradeSet", "AAAA"); err == nil {
			t.Fatal("explain accepted malformed ConfigUpgradeSet input")
		}
	})

	t.Run("previous requires ConfigUpgradeSet", func(t *testing.T) {
		t.Parallel()

		if _, _, err := run(t, "", "explain", "--type", "ConfigUpgradeSet", current, "--previous", "AAAA"); err == nil {
			t.Fatal("explain accepted a malformed --previous value")
		}
	})
}
