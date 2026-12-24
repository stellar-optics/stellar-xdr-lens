package lens

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// ConfigUpgradeSetExplanation is a human-readable account of a network upgrade
// proposal. A ConfigUpgradeSet carries only the proposed values, so a
// comparison against a previous set is optional: when one is supplied the
// explanation shows old-to-new changes, and when it is absent the explanation
// says so instead of inventing a baseline.
type ConfigUpgradeSetExplanation struct {
	// EntryCount is the number of updated configuration entries.
	EntryCount int `json:"entryCount"`
	// Compared reports whether a previous ConfigUpgradeSet was supplied.
	Compared bool `json:"compared"`
	// Entries describes each updated configuration setting.
	Entries []ConfigUpgradeEntryExplanation `json:"entries"`
}

// ConfigUpgradeEntryExplanation describes one ConfigSettingEntry in a
// ConfigUpgradeSet.
type ConfigUpgradeEntryExplanation struct {
	// Index is the zero-based position in the proposal.
	Index int `json:"index"`
	// SettingID is the ConfigSettingId constant name.
	SettingID string `json:"settingId"`
	// SettingIDValue is the numeric ConfigSettingId value.
	SettingIDValue int32 `json:"settingIdValue"`
	// SettingName is a short human-readable setting name.
	SettingName string `json:"settingName"`
	// Supported reports whether lens knows how to describe the setting.
	Supported bool `json:"supported"`
	// Fields lists the proposed values, with previous values when available.
	Fields []ConfigUpgradeField `json:"fields,omitempty"`
	// Notes describe what the setting controls and any technically justified
	// protocol effect of the proposed values.
	Notes []string `json:"notes,omitempty"`
	// Warnings flag changes that raise operational requirements or tighten
	// protocol limits. They are emitted only when the change itself justifies
	// them.
	Warnings []string `json:"warnings,omitempty"`
	// UnsupportedReason explains why no field details are available.
	UnsupportedReason string `json:"unsupportedReason,omitempty"`
}

// ConfigUpgradeField is one proposed configuration value.
type ConfigUpgradeField struct {
	// Name is the human-readable field name.
	Name string `json:"name"`
	// NewValue is the proposed value, rendered with its unit.
	NewValue string `json:"newValue"`
	// PreviousValue is the prior value when a previous set was supplied.
	PreviousValue string `json:"previousValue,omitempty"`
	// Unit is the canonical unit for the value.
	Unit string `json:"unit,omitempty"`
	// AbsoluteChange is the signed difference, when comparison is possible.
	AbsoluteChange string `json:"absoluteChange,omitempty"`
	// PercentChange is the signed percentage difference, present only when the
	// previous value is positive and a percentage is meaningful.
	PercentChange string `json:"percentChange,omitempty"`
	// Comparable reports whether a previous value was available.
	Comparable bool `json:"comparable"`
	// Changed reports whether the proposed value differs from the previous one.
	Changed bool `json:"changed"`
}

// ExplainConfigUpgradeSet describes a network upgrade proposal. previous may be
// nil; in that case the explanation lists the proposed values and explicitly
// reports that no baseline was supplied. An entry whose setting lens does not
// recognise is still listed, with Supported set to false, so a proposal is
// never silently truncated.
func ExplainConfigUpgradeSet(set, previous *xdr.ConfigUpgradeSet) (*ConfigUpgradeSetExplanation, error) {
	if set == nil {
		return nil, fmt.Errorf("%w: nil ConfigUpgradeSet", ErrInvalidArgument)
	}
	previousByID := map[xdr.ConfigSettingId]*xdr.ConfigSettingEntry{}
	if previous != nil {
		for i := range previous.UpdatedEntry {
			entry := &previous.UpdatedEntry[i]
			previousByID[entry.ConfigSettingId] = entry
		}
	}

	explanation := &ConfigUpgradeSetExplanation{
		EntryCount: len(set.UpdatedEntry),
		Compared:   previous != nil,
		Entries:    make([]ConfigUpgradeEntryExplanation, 0, len(set.UpdatedEntry)),
	}
	for i := range set.UpdatedEntry {
		entry := &set.UpdatedEntry[i]
		var prior *xdr.ConfigSettingEntry
		if previous != nil {
			prior = previousByID[entry.ConfigSettingId]
		}
		explanation.Entries = append(explanation.Entries, explainConfigUpgradeEntry(i, entry, prior, previous != nil))
	}
	return explanation, nil
}

// String renders the explanation in the CLI's plain-text style.
func (e *ConfigUpgradeSetExplanation) String() string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("Config Upgrade Proposal:\n")
	fmt.Fprintf(&b, "  Entries (%d changes):\n", e.EntryCount)
	if e.Compared {
		b.WriteString("  Comparison: previous configuration supplied; changes show old -> new.\n")
	} else {
		b.WriteString("  Comparison: no previous configuration supplied; showing proposed values only.\n")
	}
	if e.EntryCount == 0 {
		b.WriteString("\n  (no configuration entries)\n")
		return strings.TrimRight(b.String(), "\n")
	}

	for _, entry := range e.Entries {
		fmt.Fprintf(&b, "\n  %d. %s (%s):\n", entry.Index+1, entry.SettingID, entry.SettingName)
		if !entry.Supported {
			reason := entry.UnsupportedReason
			if reason == "" {
				reason = "lens has no field description for this setting"
			}
			fmt.Fprintf(&b, "     - unsupported: %s\n", reason)
			continue
		}
		for _, field := range entry.Fields {
			line := formatConfigUpgradeField(field)
			if e.Compared && !field.Comparable {
				line += " [no previous value]"
			}
			fmt.Fprintf(&b, "     - %s: %s\n", field.Name, line)
		}
		for _, warning := range entry.Warnings {
			fmt.Fprintf(&b, "     ! WARNING: %s\n", warning)
		}
		for _, note := range entry.Notes {
			fmt.Fprintf(&b, "     i Note: %s\n", note)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func formatConfigUpgradeField(field ConfigUpgradeField) string {
	switch {
	case !field.Comparable:
		return field.NewValue
	case !field.Changed:
		return field.NewValue + " (unchanged)"
	default:
		change := field.AbsoluteChange
		if field.PercentChange != "" {
			if change != "" {
				change += ", "
			}
			change += field.PercentChange
		}
		if change == "" {
			return field.PreviousValue + " -> " + field.NewValue
		}
		return field.PreviousValue + " -> " + field.NewValue + " (" + change + ")"
	}
}

func explainConfigUpgradeEntry(index int, entry, previous *xdr.ConfigSettingEntry, compared bool) ConfigUpgradeEntryExplanation {
	out := ConfigUpgradeEntryExplanation{
		Index:          index,
		SettingID:      entry.ConfigSettingId.String(),
		SettingIDValue: int32(entry.ConfigSettingId),
		SettingName:    configSettingShortName(entry.ConfigSettingId),
	}
	if note := configUpgradeSettingNote(entry.ConfigSettingId); note != "" {
		out.Notes = append(out.Notes, note)
	}
	if !configSettingEntryHasValue(entry) {
		out.Supported = false
		out.UnsupportedReason = "the entry carries no value for its ConfigSettingId"
		return out
	}

	specs, ok := configUpgradeFieldSpecs(entry.ConfigSettingId)
	if !ok {
		out.Supported = false
		out.UnsupportedReason = "lens has no field description for this ConfigSettingId"
		return out
	}
	out.Supported = true
	out.Fields = append(out.Fields, configUpgradeNumericFields(entry, previous, specs)...)
	out.Fields = append(out.Fields, configUpgradeListFields(entry, previous)...)
	out.Fields = append(out.Fields, configUpgradeCostParamFields(entry, previous)...)
	out.Warnings = append(out.Warnings, configUpgradeWarnings(entry, previous)...)
	if compared && (entry.ConfigSettingId == xdr.ConfigSettingIdConfigSettingFrozenLedgerKeysDelta ||
		entry.ConfigSettingId == xdr.ConfigSettingIdConfigSettingFreezeBypassTxsDelta) {
		out.Notes = append(out.Notes, "This is a delta setting; a previous proposal is not a baseline for its list values.")
	}
	if compared && previous == nil {
		out.Notes = append(out.Notes, "No previous value for this setting; showing proposed values only.")
	}
	if compared && previous != nil && !configSettingEntryHasValue(previous) {
		out.Notes = append(out.Notes, "The previous entry for this setting is malformed; showing proposed values only.")
	}
	return out
}

// configSettingEntryHasValue reports whether the union arm selected by the
// ConfigSettingId is populated.
func configSettingEntryHasValue(entry *xdr.ConfigSettingEntry) bool {
	if entry == nil {
		return false
	}
	switch entry.ConfigSettingId {
	case xdr.ConfigSettingIdConfigSettingContractMaxSizeBytes:
		return entry.ContractMaxSizeBytes != nil
	case xdr.ConfigSettingIdConfigSettingContractComputeV0:
		return entry.ContractCompute != nil
	case xdr.ConfigSettingIdConfigSettingContractLedgerCostV0:
		return entry.ContractLedgerCost != nil
	case xdr.ConfigSettingIdConfigSettingContractHistoricalDataV0:
		return entry.ContractHistoricalData != nil
	case xdr.ConfigSettingIdConfigSettingContractEventsV0:
		return entry.ContractEvents != nil
	case xdr.ConfigSettingIdConfigSettingContractBandwidthV0:
		return entry.ContractBandwidth != nil
	case xdr.ConfigSettingIdConfigSettingContractCostParamsCpuInstructions:
		return entry.ContractCostParamsCpuInsns != nil
	case xdr.ConfigSettingIdConfigSettingContractCostParamsMemoryBytes:
		return entry.ContractCostParamsMemBytes != nil
	case xdr.ConfigSettingIdConfigSettingContractDataKeySizeBytes:
		return entry.ContractDataKeySizeBytes != nil
	case xdr.ConfigSettingIdConfigSettingContractDataEntrySizeBytes:
		return entry.ContractDataEntrySizeBytes != nil
	case xdr.ConfigSettingIdConfigSettingStateArchival:
		return entry.StateArchivalSettings != nil
	case xdr.ConfigSettingIdConfigSettingContractExecutionLanes:
		return entry.ContractExecutionLanes != nil
	case xdr.ConfigSettingIdConfigSettingLiveSorobanStateSizeWindow:
		return entry.LiveSorobanStateSizeWindow != nil
	case xdr.ConfigSettingIdConfigSettingEvictionIterator:
		return entry.EvictionIterator != nil
	case xdr.ConfigSettingIdConfigSettingContractParallelComputeV0:
		return entry.ContractParallelCompute != nil
	case xdr.ConfigSettingIdConfigSettingContractLedgerCostExtV0:
		return entry.ContractLedgerCostExt != nil
	case xdr.ConfigSettingIdConfigSettingScpTiming:
		return entry.ContractScpTiming != nil
	case xdr.ConfigSettingIdConfigSettingFrozenLedgerKeys:
		return entry.FrozenLedgerKeys != nil
	case xdr.ConfigSettingIdConfigSettingFrozenLedgerKeysDelta:
		return entry.FrozenLedgerKeysDelta != nil
	case xdr.ConfigSettingIdConfigSettingFreezeBypassTxs:
		return entry.FreezeBypassTxs != nil
	case xdr.ConfigSettingIdConfigSettingFreezeBypassTxsDelta:
		return entry.FreezeBypassTxsDelta != nil
	default:
		return false
	}
}

// configValueKind selects the unit-aware renderer for a numeric field.
type configValueKind int

const (
	configScalar configValueKind = iota
	configBytes
	configCPUInstructions
	configStroops
	configStroopsPerKB
	configStroopsPerEntry
	configLedgers
	configMilliseconds
	configLanes
	configCount
	configBoolean
)

type configFieldSpec struct {
	name string
	unit string
	kind configValueKind
	get  func(*xdr.ConfigSettingEntry) (int64, bool)
}

func configUpgradeFieldSpecs(id xdr.ConfigSettingId) ([]configFieldSpec, bool) {
	switch id {
	case xdr.ConfigSettingIdConfigSettingContractMaxSizeBytes:
		return []configFieldSpec{{
			name: "Contract size limit", unit: "bytes", kind: configBytes,
			get: func(e *xdr.ConfigSettingEntry) (int64, bool) { return uint32Value(e.ContractMaxSizeBytes) },
		}}, true

	case xdr.ConfigSettingIdConfigSettingContractComputeV0:
		return []configFieldSpec{
			{name: "CPU instructions limit", unit: "CPU instructions", kind: configCPUInstructions,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return computeValue(e, func(c *xdr.ConfigSettingContractComputeV0) int64 { return int64(c.LedgerMaxInstructions) })
				}},
			{name: "Transaction CPU instructions limit", unit: "CPU instructions", kind: configCPUInstructions,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return computeValue(e, func(c *xdr.ConfigSettingContractComputeV0) int64 { return int64(c.TxMaxInstructions) })
				}},
			{name: "Instruction fee rate", unit: "stroops per instruction increment", kind: configScalar,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return computeValue(e, func(c *xdr.ConfigSettingContractComputeV0) int64 { return int64(c.FeeRatePerInstructionsIncrement) })
				}},
			{name: "Memory limit", unit: "bytes", kind: configBytes,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return computeValue(e, func(c *xdr.ConfigSettingContractComputeV0) int64 { return int64(c.TxMemoryLimit) })
				}},
		}, true

	case xdr.ConfigSettingIdConfigSettingContractLedgerCostV0:
		return []configFieldSpec{
			{name: "Ledger disk read entry limit", unit: "entries", kind: configCount,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.LedgerMaxDiskReadEntries) })
				}},
			{name: "Ledger disk read byte limit", unit: "bytes", kind: configBytes,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.LedgerMaxDiskReadBytes) })
				}},
			{name: "Ledger write entry limit", unit: "entries", kind: configCount,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.LedgerMaxWriteLedgerEntries) })
				}},
			{name: "Ledger write byte limit", unit: "bytes", kind: configBytes,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.LedgerMaxWriteBytes) })
				}},
			{name: "Transaction disk read entry limit", unit: "entries", kind: configCount,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.TxMaxDiskReadEntries) })
				}},
			{name: "Transaction disk read byte limit", unit: "bytes", kind: configBytes,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.TxMaxDiskReadBytes) })
				}},
			{name: "Transaction write entry limit", unit: "entries", kind: configCount,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.TxMaxWriteLedgerEntries) })
				}},
			{name: "Transaction write byte limit", unit: "bytes", kind: configBytes,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.TxMaxWriteBytes) })
				}},
			{name: "Disk read ledger entry fee", unit: "stroops/ledger entry", kind: configStroopsPerEntry,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.FeeDiskReadLedgerEntry) })
				}},
			{name: "Write ledger entry fee", unit: "stroops/ledger entry", kind: configStroopsPerEntry,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.FeeWriteLedgerEntry) })
				}},
			{name: "Read fee per 1KB", unit: "stroops/1KB", kind: configStroopsPerKB,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.FeeDiskRead1Kb) })
				}},
			{name: "Soroban state target size", unit: "bytes", kind: configBytes,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.SorobanStateTargetSizeBytes) })
				}},
			{name: "Write fee per 1KB (low)", unit: "stroops/1KB", kind: configStroopsPerKB,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.RentFee1KbSorobanStateSizeLow) })
				}},
			{name: "Write fee per 1KB (high)", unit: "stroops/1KB", kind: configStroopsPerKB,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.RentFee1KbSorobanStateSizeHigh) })
				}},
			{name: "State rent fee growth factor", unit: "", kind: configScalar,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return ledgerCostValue(e, func(c *xdr.ConfigSettingContractLedgerCostV0) int64 { return int64(c.SorobanStateRentFeeGrowthFactor) })
				}},
		}, true

	case xdr.ConfigSettingIdConfigSettingContractHistoricalDataV0:
		return []configFieldSpec{{
			name: "Historical data fee per 1KB", unit: "stroops/1KB", kind: configStroopsPerKB,
			get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
				if e.ContractHistoricalData == nil {
					return 0, false
				}
				return int64(e.ContractHistoricalData.FeeHistorical1Kb), true
			},
		}}, true

	case xdr.ConfigSettingIdConfigSettingContractEventsV0:
		return []configFieldSpec{
			{name: "Transaction contract events size limit", unit: "bytes", kind: configBytes,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					if e.ContractEvents == nil {
						return 0, false
					}
					return int64(e.ContractEvents.TxMaxContractEventsSizeBytes), true
				}},
			{name: "Contract events fee per 1KB", unit: "stroops/1KB", kind: configStroopsPerKB,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					if e.ContractEvents == nil {
						return 0, false
					}
					return int64(e.ContractEvents.FeeContractEvents1Kb), true
				}},
		}, true

	case xdr.ConfigSettingIdConfigSettingContractBandwidthV0:
		return []configFieldSpec{
			{name: "Ledger transaction size limit", unit: "bytes", kind: configBytes,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return bandwidthValue(e, func(c *xdr.ConfigSettingContractBandwidthV0) int64 { return int64(c.LedgerMaxTxsSizeBytes) })
				}},
			{name: "Transaction size limit", unit: "bytes", kind: configBytes,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return bandwidthValue(e, func(c *xdr.ConfigSettingContractBandwidthV0) int64 { return int64(c.TxMaxSizeBytes) })
				}},
			{name: "Transaction size fee per 1KB", unit: "stroops/1KB", kind: configStroopsPerKB,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return bandwidthValue(e, func(c *xdr.ConfigSettingContractBandwidthV0) int64 { return int64(c.FeeTxSize1Kb) })
				}},
		}, true

	case xdr.ConfigSettingIdConfigSettingContractDataKeySizeBytes:
		return []configFieldSpec{{
			name: "Contract data key size limit", unit: "bytes", kind: configBytes,
			get: func(e *xdr.ConfigSettingEntry) (int64, bool) { return uint32Value(e.ContractDataKeySizeBytes) },
		}}, true

	case xdr.ConfigSettingIdConfigSettingContractDataEntrySizeBytes:
		return []configFieldSpec{{
			name: "Contract data entry size limit", unit: "bytes", kind: configBytes,
			get: func(e *xdr.ConfigSettingEntry) (int64, bool) { return uint32Value(e.ContractDataEntrySizeBytes) },
		}}, true

	case xdr.ConfigSettingIdConfigSettingStateArchival:
		return []configFieldSpec{
			{name: "Maximum entry TTL", unit: "ledgers", kind: configLedgers,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return archivalValue(e, func(s *xdr.StateArchivalSettings) int64 { return int64(s.MaxEntryTtl) })
				}},
			{name: "Minimum temporary entry TTL", unit: "ledgers", kind: configLedgers,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return archivalValue(e, func(s *xdr.StateArchivalSettings) int64 { return int64(s.MinTemporaryTtl) })
				}},
			{name: "Minimum persistent entry TTL", unit: "ledgers", kind: configLedgers,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return archivalValue(e, func(s *xdr.StateArchivalSettings) int64 { return int64(s.MinPersistentTtl) })
				}},
			{name: "Persistent rent rate denominator", unit: "", kind: configScalar,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return archivalValue(e, func(s *xdr.StateArchivalSettings) int64 { return int64(s.PersistentRentRateDenominator) })
				}},
			{name: "Temporary rent rate denominator", unit: "", kind: configScalar,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return archivalValue(e, func(s *xdr.StateArchivalSettings) int64 { return int64(s.TempRentRateDenominator) })
				}},
			{name: "Maximum entries to archive", unit: "entries", kind: configCount,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return archivalValue(e, func(s *xdr.StateArchivalSettings) int64 { return int64(s.MaxEntriesToArchive) })
				}},
			{name: "Live state size window sample size", unit: "samples", kind: configCount,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return archivalValue(e, func(s *xdr.StateArchivalSettings) int64 { return int64(s.LiveSorobanStateSizeWindowSampleSize) })
				}},
			{name: "Live state size window sample period", unit: "ledgers", kind: configLedgers,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return archivalValue(e, func(s *xdr.StateArchivalSettings) int64 { return int64(s.LiveSorobanStateSizeWindowSamplePeriod) })
				}},
			{name: "Eviction scan size", unit: "entries", kind: configCount,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return archivalValue(e, func(s *xdr.StateArchivalSettings) int64 { return int64(s.EvictionScanSize) })
				}},
			{name: "Starting eviction scan level", unit: "bucket level", kind: configCount,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return archivalValue(e, func(s *xdr.StateArchivalSettings) int64 { return int64(s.StartingEvictionScanLevel) })
				}},
		}, true

	case xdr.ConfigSettingIdConfigSettingContractExecutionLanes:
		return []configFieldSpec{{
			name: "Concurrent execution lanes", unit: "lanes", kind: configLanes,
			get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
				if e.ContractExecutionLanes == nil {
					return 0, false
				}
				return int64(e.ContractExecutionLanes.LedgerMaxTxCount), true
			},
		}}, true

	case xdr.ConfigSettingIdConfigSettingContractParallelComputeV0:
		return []configFieldSpec{{
			name: "Dependent transaction clusters", unit: "clusters", kind: configCount,
			get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
				if e.ContractParallelCompute == nil {
					return 0, false
				}
				return int64(e.ContractParallelCompute.LedgerMaxDependentTxClusters), true
			},
		}}, true

	case xdr.ConfigSettingIdConfigSettingContractLedgerCostExtV0:
		return []configFieldSpec{
			{name: "Transaction footprint entry limit", unit: "entries", kind: configCount,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					if e.ContractLedgerCostExt == nil {
						return 0, false
					}
					return int64(e.ContractLedgerCostExt.TxMaxFootprintEntries), true
				}},
			{name: "Write fee per 1KB", unit: "stroops/1KB", kind: configStroopsPerKB,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					if e.ContractLedgerCostExt == nil {
						return 0, false
					}
					return int64(e.ContractLedgerCostExt.FeeWrite1Kb), true
				}},
		}, true

	case xdr.ConfigSettingIdConfigSettingScpTiming:
		return []configFieldSpec{
			{name: "Ledger target close time", unit: "milliseconds", kind: configMilliseconds,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return scpTimingValue(e, func(s *xdr.ConfigSettingScpTiming) int64 { return int64(s.LedgerTargetCloseTimeMilliseconds) })
				}},
			{name: "Nomination timeout (initial)", unit: "milliseconds", kind: configMilliseconds,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return scpTimingValue(e, func(s *xdr.ConfigSettingScpTiming) int64 { return int64(s.NominationTimeoutInitialMilliseconds) })
				}},
			{name: "Nomination timeout increment", unit: "milliseconds", kind: configMilliseconds,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return scpTimingValue(e, func(s *xdr.ConfigSettingScpTiming) int64 { return int64(s.NominationTimeoutIncrementMilliseconds) })
				}},
			{name: "Ballot timeout (initial)", unit: "milliseconds", kind: configMilliseconds,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return scpTimingValue(e, func(s *xdr.ConfigSettingScpTiming) int64 { return int64(s.BallotTimeoutInitialMilliseconds) })
				}},
			{name: "Ballot timeout increment", unit: "milliseconds", kind: configMilliseconds,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					return scpTimingValue(e, func(s *xdr.ConfigSettingScpTiming) int64 { return int64(s.BallotTimeoutIncrementMilliseconds) })
				}},
		}, true

	case xdr.ConfigSettingIdConfigSettingEvictionIterator:
		return []configFieldSpec{
			{name: "Bucket list level", unit: "bucket level", kind: configCount,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					if e.EvictionIterator == nil {
						return 0, false
					}
					return int64(e.EvictionIterator.BucketListLevel), true
				}},
			{name: "Current bucket", unit: "", kind: configBoolean,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					if e.EvictionIterator == nil {
						return 0, false
					}
					if e.EvictionIterator.IsCurrBucket {
						return 1, true
					}
					return 0, true
				}},
			{name: "Bucket file offset", unit: "bytes", kind: configBytes,
				get: func(e *xdr.ConfigSettingEntry) (int64, bool) {
					if e.EvictionIterator == nil {
						return 0, false
					}
					return int64(e.EvictionIterator.BucketFileOffset), true
				}},
		}, true

	case xdr.ConfigSettingIdConfigSettingContractCostParamsCpuInstructions,
		xdr.ConfigSettingIdConfigSettingContractCostParamsMemoryBytes,
		xdr.ConfigSettingIdConfigSettingLiveSorobanStateSizeWindow,
		xdr.ConfigSettingIdConfigSettingFrozenLedgerKeys,
		xdr.ConfigSettingIdConfigSettingFrozenLedgerKeysDelta,
		xdr.ConfigSettingIdConfigSettingFreezeBypassTxs,
		xdr.ConfigSettingIdConfigSettingFreezeBypassTxsDelta:
		// These settings are rendered by the list and cost-parameter helpers.
		return nil, true

	default:
		return nil, false
	}
}

func uint32Value(v *xdr.Uint32) (int64, bool) {
	if v == nil {
		return 0, false
	}
	return int64(*v), true
}

func computeValue(e *xdr.ConfigSettingEntry, pick func(*xdr.ConfigSettingContractComputeV0) int64) (int64, bool) {
	if e == nil || e.ContractCompute == nil {
		return 0, false
	}
	return pick(e.ContractCompute), true
}

func ledgerCostValue(e *xdr.ConfigSettingEntry, pick func(*xdr.ConfigSettingContractLedgerCostV0) int64) (int64, bool) {
	if e == nil || e.ContractLedgerCost == nil {
		return 0, false
	}
	return pick(e.ContractLedgerCost), true
}

func bandwidthValue(e *xdr.ConfigSettingEntry, pick func(*xdr.ConfigSettingContractBandwidthV0) int64) (int64, bool) {
	if e == nil || e.ContractBandwidth == nil {
		return 0, false
	}
	return pick(e.ContractBandwidth), true
}

func archivalValue(e *xdr.ConfigSettingEntry, pick func(*xdr.StateArchivalSettings) int64) (int64, bool) {
	if e == nil || e.StateArchivalSettings == nil {
		return 0, false
	}
	return pick(e.StateArchivalSettings), true
}

func scpTimingValue(e *xdr.ConfigSettingEntry, pick func(*xdr.ConfigSettingScpTiming) int64) (int64, bool) {
	if e == nil || e.ContractScpTiming == nil {
		return 0, false
	}
	return pick(e.ContractScpTiming), true
}

func configUpgradeNumericFields(entry, previous *xdr.ConfigSettingEntry, specs []configFieldSpec) []ConfigUpgradeField {
	fields := make([]ConfigUpgradeField, 0, len(specs))
	for _, spec := range specs {
		newValue, ok := spec.get(entry)
		if !ok {
			continue
		}
		field := ConfigUpgradeField{
			Name:     spec.name,
			Unit:     spec.unit,
			NewValue: formatConfigValue(newValue, spec.kind, spec.unit),
		}
		if previous != nil {
			if oldValue, ok := spec.get(previous); ok {
				field.Comparable = true
				field.PreviousValue = formatConfigValue(oldValue, spec.kind, spec.unit)
				field.Changed = newValue != oldValue
				if field.Changed {
					field.AbsoluteChange = formatConfigDelta(newValue-oldValue, spec.kind, spec.unit)
					field.PercentChange = formatPercentChange(oldValue, newValue)
				}
			}
		}
		fields = append(fields, field)
	}
	return fields
}

// configUpgradeListFields renders the variable-length settings: cost parameter
// lists, the live state window, the eviction cursor's sibling lists, and the
// freeze settings. Entries are compared positionally, which is how the protocol
// indexes cost parameters.
func configUpgradeListFields(entry, previous *xdr.ConfigSettingEntry) []ConfigUpgradeField {
	switch entry.ConfigSettingId {
	case xdr.ConfigSettingIdConfigSettingLiveSorobanStateSizeWindow:
		if entry.LiveSorobanStateSizeWindow == nil {
			return nil
		}
		var prior []xdr.Uint64
		if previous != nil && previous.LiveSorobanStateSizeWindow != nil {
			prior = *previous.LiveSorobanStateSizeWindow
		}
		return configUpgradeUint64ListFields("Live state size sample", "bytes", *entry.LiveSorobanStateSizeWindow, prior)

	case xdr.ConfigSettingIdConfigSettingFrozenLedgerKeys:
		if entry.FrozenLedgerKeys == nil {
			return nil
		}
		var prior []xdr.EncodedLedgerKey
		if previous != nil && previous.FrozenLedgerKeys != nil {
			prior = previous.FrozenLedgerKeys.Keys
		}
		return configUpgradeLedgerKeyListFields("Frozen ledger key", entry.FrozenLedgerKeys.Keys, prior)

	case xdr.ConfigSettingIdConfigSettingFrozenLedgerKeysDelta:
		if entry.FrozenLedgerKeysDelta == nil {
			return nil
		}
		// A delta list describes an incremental change, so a previous proposal
		// is not a baseline for its values. The lists are shown uncompared.
		fields := configUpgradeLedgerKeyListFields("Key to freeze", entry.FrozenLedgerKeysDelta.KeysToFreeze, nil)
		fields = append(fields, configUpgradeLedgerKeyListFields("Key to unfreeze", entry.FrozenLedgerKeysDelta.KeysToUnfreeze, nil)...)
		return fields

	case xdr.ConfigSettingIdConfigSettingFreezeBypassTxs:
		if entry.FreezeBypassTxs == nil {
			return nil
		}
		var prior []xdr.Hash
		if previous != nil && previous.FreezeBypassTxs != nil {
			prior = previous.FreezeBypassTxs.TxHashes
		}
		return configUpgradeHashListFields("Freeze-bypass transaction", entry.FreezeBypassTxs.TxHashes, prior)

	case xdr.ConfigSettingIdConfigSettingFreezeBypassTxsDelta:
		if entry.FreezeBypassTxsDelta == nil {
			return nil
		}
		fields := configUpgradeHashListFields("Transaction to add", entry.FreezeBypassTxsDelta.AddTxs, nil)
		fields = append(fields, configUpgradeHashListFields("Transaction to remove", entry.FreezeBypassTxsDelta.RemoveTxs, nil)...)
		return fields
	}
	return nil
}

func configUpgradeLedgerKeyListFields(label string, values, previous []xdr.EncodedLedgerKey) []ConfigUpgradeField {
	fields := make([]ConfigUpgradeField, 0, len(values)+1)
	fields = append(fields, configUpgradeCountField(label+" count", len(values), len(previous), previous != nil))
	for i, value := range values {
		newValue := encodedLedgerKeyLabel(value)
		field := ConfigUpgradeField{Name: fmt.Sprintf("%s %d", label, i+1), NewValue: newValue}
		if i < len(previous) {
			field.Comparable = true
			field.PreviousValue = encodedLedgerKeyLabel(previous[i])
			field.Changed = newValue != field.PreviousValue
		}
		fields = append(fields, field)
	}
	return fields
}

func configUpgradeHashListFields(label string, values, previous []xdr.Hash) []ConfigUpgradeField {
	fields := make([]ConfigUpgradeField, 0, len(values)+1)
	fields = append(fields, configUpgradeCountField(label+" count", len(values), len(previous), previous != nil))
	for i, value := range values {
		newValue := value.HexString()
		field := ConfigUpgradeField{Name: fmt.Sprintf("%s %d", label, i+1), NewValue: newValue}
		if i < len(previous) {
			field.Comparable = true
			field.PreviousValue = previous[i].HexString()
			field.Changed = newValue != field.PreviousValue
		}
		fields = append(fields, field)
	}
	return fields
}

func configUpgradeUint64ListFields(label, unit string, values, previous []xdr.Uint64) []ConfigUpgradeField {
	fields := make([]ConfigUpgradeField, 0, len(values)+1)
	fields = append(fields, configUpgradeCountField(label+" count", len(values), len(previous), previous != nil))
	for i, value := range values {
		newValue := formatConfigValue(int64(value), configBytes, unit)
		field := ConfigUpgradeField{Name: fmt.Sprintf("%s %d", label, i+1), NewValue: newValue}
		if i < len(previous) {
			field.Comparable = true
			field.PreviousValue = formatConfigValue(int64(previous[i]), configBytes, unit)
			field.Changed = newValue != field.PreviousValue
			if field.Changed {
				field.AbsoluteChange = formatConfigDelta(int64(value)-int64(previous[i]), configBytes, unit)
				field.PercentChange = formatPercentChange(int64(previous[i]), int64(value))
			}
		}
		fields = append(fields, field)
	}
	return fields
}

func configUpgradeCountField(name string, current, previous int, compared bool) ConfigUpgradeField {
	field := ConfigUpgradeField{Name: name, NewValue: formatConfigValue(int64(current), configCount, "entries")}
	if compared {
		field.Comparable = true
		field.PreviousValue = formatConfigValue(int64(previous), configCount, "entries")
		field.Changed = current != previous
		if field.Changed {
			field.AbsoluteChange = formatConfigDelta(int64(current-previous), configCount, "entries")
			field.PercentChange = formatPercentChange(int64(previous), int64(current))
		}
	}
	return field
}

func encodedLedgerKeyLabel(key xdr.EncodedLedgerKey) string {
	if len(key) == 0 {
		return "empty encoded ledger key"
	}
	var ledgerKey xdr.LedgerKey
	if err := xdr.SafeUnmarshal(key, &ledgerKey); err == nil {
		if summary, ok := ledgerKeySummary(ledgerKey); ok {
			return summary
		}
	}
	return hex.EncodeToString(key)
}

// configUpgradeCostParamFields renders the two cost-parameter settings. Each
// parameter list is indexed by ContractCostType, so entries are compared by
// position and named with their cost type.
func configUpgradeCostParamFields(entry, previous *xdr.ConfigSettingEntry) []ConfigUpgradeField {
	var (
		current *xdr.ContractCostParams
		prior   *xdr.ContractCostParams
		kind    configValueKind
		unit    string
	)
	switch entry.ConfigSettingId {
	case xdr.ConfigSettingIdConfigSettingContractCostParamsCpuInstructions:
		current = entry.ContractCostParamsCpuInsns
		kind, unit = configCPUInstructions, "CPU instructions"
		if previous != nil {
			prior = previous.ContractCostParamsCpuInsns
		}
	case xdr.ConfigSettingIdConfigSettingContractCostParamsMemoryBytes:
		current = entry.ContractCostParamsMemBytes
		kind, unit = configBytes, "bytes"
		if previous != nil {
			prior = previous.ContractCostParamsMemBytes
		}
	default:
		return nil
	}
	if current == nil {
		return nil
	}

	priorEntries := []xdr.ContractCostParamEntry(nil)
	if prior != nil {
		priorEntries = *prior
	}
	fields := []ConfigUpgradeField{configUpgradeCountField("Cost parameter entries", len(*current), len(priorEntries), previous != nil)}
	for i, param := range *current {
		name := contractCostTypeName(xdr.ContractCostType(i))
		if name == "" {
			name = fmt.Sprintf("cost type %d", i)
		}
		fields = append(fields,
			configUpgradeCostTermField(name+" const term", int64(param.ConstTerm), i, priorEntries, previous != nil, func(p xdr.ContractCostParamEntry) int64 { return int64(p.ConstTerm) }, kind, unit),
			configUpgradeCostTermField(name+" linear term", int64(param.LinearTerm), i, priorEntries, previous != nil, func(p xdr.ContractCostParamEntry) int64 { return int64(p.LinearTerm) }, kind, unit),
		)
	}
	return fields
}

func configUpgradeCostTermField(name string, value int64, index int, previous []xdr.ContractCostParamEntry, compared bool, pick func(xdr.ContractCostParamEntry) int64, kind configValueKind, unit string) ConfigUpgradeField {
	field := ConfigUpgradeField{Name: name, Unit: unit, NewValue: formatConfigValue(value, kind, unit)}
	if compared && index < len(previous) {
		oldValue := pick(previous[index])
		field.Comparable = true
		field.PreviousValue = formatConfigValue(oldValue, kind, unit)
		field.Changed = value != oldValue
		if field.Changed {
			field.AbsoluteChange = formatConfigDelta(value-oldValue, kind, unit)
			field.PercentChange = formatPercentChange(oldValue, value)
		}
	}
	return field
}

func configUpgradeWarnings(entry, previous *xdr.ConfigSettingEntry) []string {
	if previous == nil {
		return nil
	}
	var warnings []string
	switch entry.ConfigSettingId {
	case xdr.ConfigSettingIdConfigSettingContractComputeV0:
		if entry.ContractCompute == nil || previous.ContractCompute == nil {
			return nil
		}
		if entry.ContractCompute.LedgerMaxInstructions > previous.ContractCompute.LedgerMaxInstructions {
			warnings = append(warnings, "The per-ledger CPU instruction limit increases; validators must execute up to the new ceiling.")
		}
		if entry.ContractCompute.TxMemoryLimit > previous.ContractCompute.TxMemoryLimit {
			warnings = append(warnings, "The per-transaction memory limit increases; validators must provide enough memory to execute up to the new limit.")
		}
	case xdr.ConfigSettingIdConfigSettingContractBandwidthV0:
		if entry.ContractBandwidth == nil || previous.ContractBandwidth == nil {
			return nil
		}
		if entry.ContractBandwidth.TxMaxSizeBytes > previous.ContractBandwidth.TxMaxSizeBytes {
			warnings = append(warnings, "The transaction size limit increases; transactions up to the new limit may be submitted.")
		}
	case xdr.ConfigSettingIdConfigSettingStateArchival:
		if entry.StateArchivalSettings == nil || previous.StateArchivalSettings == nil {
			return nil
		}
		switch {
		case entry.StateArchivalSettings.MaxEntryTtl > previous.StateArchivalSettings.MaxEntryTtl:
			warnings = append(warnings, "The maximum entry TTL increases; entries may stay live longer before eviction.")
		case entry.StateArchivalSettings.MaxEntryTtl < previous.StateArchivalSettings.MaxEntryTtl:
			warnings = append(warnings, "The maximum entry TTL decreases; entries expire sooner.")
		}
	case xdr.ConfigSettingIdConfigSettingContractExecutionLanes:
		if entry.ContractExecutionLanes == nil || previous.ContractExecutionLanes == nil {
			return nil
		}
		if entry.ContractExecutionLanes.LedgerMaxTxCount > previous.ContractExecutionLanes.LedgerMaxTxCount {
			warnings = append(warnings, "More Soroban transactions may execute concurrently per ledger.")
		}
	}
	return warnings
}

func configUpgradeSettingNote(id xdr.ConfigSettingId) string {
	switch id {
	case xdr.ConfigSettingIdConfigSettingContractMaxSizeBytes:
		return "Sets the maximum size of a Soroban contract's WASM code."
	case xdr.ConfigSettingIdConfigSettingContractComputeV0:
		return "Sets the Soroban CPU instruction and memory budgets per ledger and per transaction."
	case xdr.ConfigSettingIdConfigSettingContractLedgerCostV0:
		return "Sets Soroban disk read/write limits, entry fees and state rent fees."
	case xdr.ConfigSettingIdConfigSettingContractHistoricalDataV0:
		return "Sets the fee for historical ledger data."
	case xdr.ConfigSettingIdConfigSettingContractEventsV0:
		return "Sets the maximum Soroban contract event size and the event fee."
	case xdr.ConfigSettingIdConfigSettingContractBandwidthV0:
		return "Sets Soroban transaction size limits and the per-1KB size fee."
	case xdr.ConfigSettingIdConfigSettingContractCostParamsCpuInstructions:
		return "Prices individual Soroban host operations in CPU instructions."
	case xdr.ConfigSettingIdConfigSettingContractCostParamsMemoryBytes:
		return "Prices individual Soroban host operations in memory bytes."
	case xdr.ConfigSettingIdConfigSettingContractDataKeySizeBytes:
		return "Sets the maximum size of a Soroban contract data key."
	case xdr.ConfigSettingIdConfigSettingContractDataEntrySizeBytes:
		return "Sets the maximum size of a Soroban contract data entry."
	case xdr.ConfigSettingIdConfigSettingStateArchival:
		return "Sets Soroban state archival TTLs, rent rates and eviction parameters."
	case xdr.ConfigSettingIdConfigSettingContractExecutionLanes:
		return "Sets how many Soroban transactions can execute concurrently per ledger."
	case xdr.ConfigSettingIdConfigSettingLiveSorobanStateSizeWindow:
		return "Records recent live Soroban state size samples used to calibrate rent."
	case xdr.ConfigSettingIdConfigSettingEvictionIterator:
		return "Records the cursor used to scan for evictable Soroban entries."
	case xdr.ConfigSettingIdConfigSettingContractParallelComputeV0:
		return "Sets how many dependent transaction clusters can execute in parallel."
	case xdr.ConfigSettingIdConfigSettingContractLedgerCostExtV0:
		return "Sets the per-transaction footprint entry cap and the per-1KB write fee."
	case xdr.ConfigSettingIdConfigSettingScpTiming:
		return "Sets SCP consensus timing parameters."
	case xdr.ConfigSettingIdConfigSettingFrozenLedgerKeys:
		return "Frozen ledger keys cannot be modified while they remain in this list."
	case xdr.ConfigSettingIdConfigSettingFrozenLedgerKeysDelta:
		return "Applies incremental additions and removals to the frozen ledger key list."
	case xdr.ConfigSettingIdConfigSettingFreezeBypassTxs:
		return "Lists transactions that may modify frozen ledger keys."
	case xdr.ConfigSettingIdConfigSettingFreezeBypassTxsDelta:
		return "Applies incremental additions and removals to the freeze-bypass transaction list."
	}
	return ""
}

func formatConfigValue(value int64, kind configValueKind, unit string) string {
	switch kind {
	case configBytes:
		if value < 0 {
			return fmt.Sprintf("%d bytes", value)
		}
		return formatByteSize(uint64(value))
	case configCPUInstructions:
		if value < 0 {
			return fmt.Sprintf("%d CPU instructions", value)
		}
		return formatCPUInstructions(uint64(value))
	case configStroops:
		return fmt.Sprintf("%d stroops", value)
	case configStroopsPerKB:
		return fmt.Sprintf("%d stroops/1KB (%.4f stroops/byte)", value, float64(value)/1024.0)
	case configStroopsPerEntry:
		return fmt.Sprintf("%d stroops/ledger entry", value)
	case configLedgers:
		return formatLedgerCount(value)
	case configMilliseconds:
		return fmt.Sprintf("%d ms (%.1f s)", value, float64(value)/1000.0)
	case configLanes:
		return fmt.Sprintf("%d lanes", value)
	case configCount:
		if unit != "" {
			return fmt.Sprintf("%d %s", value, unit)
		}
		return fmt.Sprintf("%d", value)
	case configBoolean:
		if value != 0 {
			return "true"
		}
		return "false"
	default:
		if unit != "" {
			return fmt.Sprintf("%d %s", value, unit)
		}
		return fmt.Sprintf("%d", value)
	}
}

func formatConfigDelta(delta int64, kind configValueKind, unit string) string {
	sign := "+"
	if delta < 0 {
		sign = "-"
		delta = -delta
	}
	return sign + formatConfigValue(delta, kind, unit)
}

func formatPercentChange(previous, current int64) string {
	if previous <= 0 {
		return ""
	}
	change := (float64(current-previous) / float64(previous)) * 100
	return fmt.Sprintf("%+.2f%%", change)
}

func formatLedgerCount(ledgers int64) string {
	if ledgers < 0 {
		return fmt.Sprintf("%d ledgers", ledgers)
	}
	duration := time.Duration(ledgers) * LedgerCloseInterval
	if duration >= 24*time.Hour {
		return fmt.Sprintf("%d ledgers (≈%.1f days at 5s per ledger)", ledgers, duration.Hours()/24)
	}
	return fmt.Sprintf("%d ledgers (≈%s at 5s per ledger)", ledgers, formatLedgerDuration(duration))
}
