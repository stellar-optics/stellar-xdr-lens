package lens

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// SorobanFootprintEntry describes one ledger key declared in a Soroban
// transaction footprint.
type SorobanFootprintEntry struct {
	// Label is the compact key rendering, e.g.
	// ContractData(CABC...1234, Symbol("balance")).
	Label string `json:"label"`
	// Kind is the ledger entry kind (ContractData, ContractCode, TTL, ...).
	Kind string `json:"kind"`
	// Durability is persistent, temporary, instance or other.
	Durability string `json:"durability"`
}

// SorobanTransactionDataExplanation is the human-readable budget and
// footprint analysis of one SorobanTransactionData value.
type SorobanTransactionDataExplanation struct {
	// CPUInstructions and CPULimit are the declared and per-transaction
	// instruction budgets.
	CPUInstructions int64   `json:"cpuInstructions"`
	CPULimit        int64   `json:"cpuLimit"`
	CPUPercent      float64 `json:"cpuPercent"`
	// DiskReadBytes, WriteBytes and their limits are the declared I/O
	// budgets.
	DiskReadBytes int64 `json:"diskReadBytes"`
	DiskReadLimit int64 `json:"diskReadLimit"`
	WriteBytes    int64 `json:"writeBytes"`
	WriteLimit    int64 `json:"writeLimit"`
	// ResourceFee is the refundable/resource fee declared by the value.
	ResourceFee int64 `json:"resourceFee"`
	// ReadOnly and ReadWrite list the declared footprint keys.
	ReadOnly  []SorobanFootprintEntry `json:"readOnly"`
	ReadWrite []SorobanFootprintEntry `json:"readWrite"`
	// Warnings lists budget and footprint concerns.
	Warnings []string `json:"warnings,omitempty"`
}

// ExplainSorobanTransactionData analyses the resource declarations and
// footprint of a SorobanTransactionData value. A zero limits is replaced with
// DefaultResourceLimits.
func ExplainSorobanTransactionData(data *xdr.SorobanTransactionData, limits ResourceLimits) (*SorobanTransactionDataExplanation, error) {
	if data == nil {
		return nil, fmt.Errorf("%w: nil SorobanTransactionData", ErrInvalidArgument)
	}
	if limits == (ResourceLimits{}) {
		limits = DefaultResourceLimits()
	}
	explanation := &SorobanTransactionDataExplanation{
		CPUInstructions: int64(data.Resources.Instructions),
		CPULimit:        limits.Instructions,
		DiskReadBytes:   int64(data.Resources.DiskReadBytes),
		DiskReadLimit:   limits.DiskReadBytes,
		WriteBytes:      int64(data.Resources.WriteBytes),
		WriteLimit:      limits.WriteBytes,
		ResourceFee:     int64(data.ResourceFee),
	}
	if limits.Instructions > 0 {
		explanation.CPUPercent = float64(explanation.CPUInstructions) / float64(limits.Instructions) * 100
	}

	for _, key := range data.Resources.Footprint.ReadOnly {
		explanation.ReadOnly = append(explanation.ReadOnly, describeSorobanFootprintEntry(key))
	}
	for _, key := range data.Resources.Footprint.ReadWrite {
		explanation.ReadWrite = append(explanation.ReadWrite, describeSorobanFootprintEntry(key))
	}

	if explanation.CPULimit > 0 {
		switch {
		case explanation.CPUInstructions > explanation.CPULimit:
			explanation.Warnings = append(explanation.Warnings, fmt.Sprintf(
				"CPU budget %s exceeds the per-transaction limit of %s",
				formatResourceNumber(explanation.CPUInstructions), formatResourceNumber(explanation.CPULimit)))
		case explanation.CPUPercent > 0 && explanation.CPUPercent < 10:
			explanation.Warnings = append(explanation.Warnings, fmt.Sprintf(
				"CPU budget is %s%% of limit; consider whether simulation returned a tight estimate",
				formatPercentCompact(explanation.CPUPercent)))
		}
	}
	if limits.DiskReadBytes > 0 && explanation.DiskReadBytes > limits.DiskReadBytes {
		explanation.Warnings = append(explanation.Warnings, fmt.Sprintf(
			"disk read budget %s bytes exceeds the per-transaction limit of %s bytes",
			formatResourceNumber(explanation.DiskReadBytes), formatResourceNumber(limits.DiskReadBytes)))
	}
	if limits.WriteBytes > 0 && explanation.WriteBytes > limits.WriteBytes {
		explanation.Warnings = append(explanation.Warnings, fmt.Sprintf(
			"write budget %s bytes exceeds the per-transaction limit of %s bytes",
			formatResourceNumber(explanation.WriteBytes), formatResourceNumber(limits.WriteBytes)))
	}
	if limits.DiskReadEntries > 0 && int64(len(explanation.ReadOnly)) > limits.DiskReadEntries {
		explanation.Warnings = append(explanation.Warnings, fmt.Sprintf(
			"read-only footprint has %d entries, above the per-transaction limit of %s",
			len(explanation.ReadOnly), formatResourceNumber(limits.DiskReadEntries)))
	}
	if limits.WriteEntries > 0 && int64(len(explanation.ReadWrite)) > limits.WriteEntries {
		explanation.Warnings = append(explanation.Warnings, fmt.Sprintf(
			"read-write footprint has %d entries, above the per-transaction limit of %s",
			len(explanation.ReadWrite), formatResourceNumber(limits.WriteEntries)))
	}
	return explanation, nil
}

// String renders the explanation in the human-readable budget/footprint form.
func (e *SorobanTransactionDataExplanation) String() string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("Resource Budget:\n")
	if e.CPULimit > 0 {
		fmt.Fprintf(&b, "  CPU Instructions: %s / %s (%s%% of per-tx limit)\n",
			formatResourceNumber(e.CPUInstructions), formatResourceNumber(e.CPULimit),
			formatPercentCompact(e.CPUPercent))
	} else {
		fmt.Fprintf(&b, "  CPU Instructions: %s\n", formatResourceNumber(e.CPUInstructions))
	}
	if e.DiskReadLimit > 0 {
		fmt.Fprintf(&b, "  Disk Read:        %s bytes / %s bytes\n",
			formatResourceNumber(e.DiskReadBytes), formatResourceNumber(e.DiskReadLimit))
	} else {
		fmt.Fprintf(&b, "  Disk Read:        %s bytes\n", formatResourceNumber(e.DiskReadBytes))
	}
	if e.WriteLimit > 0 {
		fmt.Fprintf(&b, "  Write:            %s bytes / %s bytes\n",
			formatResourceNumber(e.WriteBytes), formatResourceNumber(e.WriteLimit))
	} else {
		fmt.Fprintf(&b, "  Write:            %s bytes\n", formatResourceNumber(e.WriteBytes))
	}
	fmt.Fprintf(&b, "  Refundable Fee:   %s stroops\n", formatResourceNumber(e.ResourceFee))

	b.WriteString("\nFootprint:\n")
	writeFootprintSection := func(title string, entries []SorobanFootprintEntry) {
		noun := "entries"
		if len(entries) == 1 {
			noun = "entry"
		}
		fmt.Fprintf(&b, "  %s (%d %s):\n", title, len(entries), noun)
		for _, entry := range entries {
			fmt.Fprintf(&b, "    - %s  [%s]\n", entry.Label, entry.Durability)
		}
	}
	writeFootprintSection("Read-Only", e.ReadOnly)
	writeFootprintSection("Read-Write", e.ReadWrite)

	if len(e.Warnings) > 0 {
		b.WriteString("\nWarnings:\n")
		for _, warning := range e.Warnings {
			fmt.Fprintf(&b, "  - %s\n", warning)
		}
	}
	return b.String()
}

func formatPercentCompact(p float64) string {
	if p == float64(int64(p)) {
		return fmt.Sprintf("%d", int64(p))
	}
	return fmt.Sprintf("%.1f", p)
}

func describeSorobanFootprintEntry(key xdr.LedgerKey) SorobanFootprintEntry {
	kind := strings.TrimPrefix(key.Type.String(), "LedgerEntryType")
	if kind == "" {
		kind = "Unknown"
	}
	entry := SorobanFootprintEntry{
		Kind:       kind,
		Label:      sorobanFootprintKeyLabel(key),
		Durability: sorobanFootprintDurability(key),
	}
	return entry
}

func sorobanFootprintDurability(key xdr.LedgerKey) string {
	switch key.Type {
	case xdr.LedgerEntryTypeContractData:
		level := footprintStorageLevel(key)
		if level == footprintOther {
			return "other"
		}
		return level
	case xdr.LedgerEntryTypeContractCode:
		return footprintPersistent
	case xdr.LedgerEntryTypeTtl:
		return footprintTemporary
	default:
		return footprintOther
	}
}

func sorobanFootprintKeyLabel(key xdr.LedgerKey) string {
	switch key.Type {
	case xdr.LedgerEntryTypeContractData:
		if key.ContractData == nil {
			return "ContractData(<malformed>)"
		}
		contract := shortContractLabel(key.ContractData.Contract)
		scKey := scValFootprintLabel(key.ContractData.Key)
		return fmt.Sprintf("ContractData(%s, %s)", contract, scKey)
	case xdr.LedgerEntryTypeContractCode:
		if key.ContractCode == nil {
			return "ContractCode(<malformed>)"
		}
		return fmt.Sprintf("ContractCode(%s)", shortHexLabel(key.ContractCode.Hash[:]))
	case xdr.LedgerEntryTypeTtl:
		if key.Ttl == nil {
			return "TTL(<malformed>)"
		}
		return fmt.Sprintf("TTL(%s)", shortHexLabel(key.Ttl.KeyHash[:]))
	case xdr.LedgerEntryTypeAccount:
		if key.Account != nil {
			if addr, err := key.Account.AccountId.GetAddress(); err == nil && addr != "" {
				return fmt.Sprintf("Account(%s)", addr)
			}
		}
		return "Account(<malformed>)"
	case xdr.LedgerEntryTypeTrustline:
		if key.TrustLine != nil {
			if addr, err := key.TrustLine.AccountId.GetAddress(); err == nil && addr != "" {
				return fmt.Sprintf("TrustLine(%s)", addr)
			}
		}
		return "TrustLine(<malformed>)"
	case xdr.LedgerEntryTypeOffer:
		if key.Offer != nil {
			if addr, err := key.Offer.SellerId.GetAddress(); err == nil && addr != "" {
				return fmt.Sprintf("Offer(%s, %d)", addr, key.Offer.OfferId)
			}
		}
		return "Offer(<malformed>)"
	case xdr.LedgerEntryTypeData:
		if key.Data != nil {
			if addr, err := key.Data.AccountId.GetAddress(); err == nil && addr != "" {
				return fmt.Sprintf("Data(%s, %q)", addr, key.Data.DataName)
			}
		}
		return "Data(<malformed>)"
	default:
		if summary, ok := ledgerKeySummary(key); ok && summary != "" {
			return summary
		}
		return footprintKeyNote(key)
	}
}

func shortContractLabel(addr xdr.ScAddress) string {
	if addr.Type != xdr.ScAddressTypeScAddressTypeContract || addr.ContractId == nil {
		if s, err := addr.String(); err == nil && s != "" {
			return s
		}
		return "<unknown>"
	}
	s, err := addr.String()
	if err != nil || s == "" {
		s = hex.EncodeToString(addr.ContractId[:])
	}
	if len(s) > 12 {
		return s[:4] + "..." + s[len(s)-4:]
	}
	return s
}

func shortHexLabel(b []byte) string {
	s := hex.EncodeToString(b)
	if len(s) > 12 {
		return s[:12] + "..."
	}
	return s
}

func scValFootprintLabel(v xdr.ScVal) string {
	switch v.Type {
	case xdr.ScValTypeScvSymbol:
		if v.Sym != nil {
			return fmt.Sprintf("Symbol(%q)", string(*v.Sym))
		}
	case xdr.ScValTypeScvString:
		if v.Str != nil {
			return fmt.Sprintf("String(%q)", string(*v.Str))
		}
	case xdr.ScValTypeScvBytes:
		if v.Bytes != nil {
			return fmt.Sprintf("Bytes(%s)", shortHexLabel(*v.Bytes))
		}
	case xdr.ScValTypeScvLedgerKeyContractInstance:
		return "ContractInstance"
	case xdr.ScValTypeScvAddress:
		if v.Address != nil {
			if s, err := v.Address.String(); err == nil && s != "" {
				return "Address(" + s + ")"
			}
		}
	case xdr.ScValTypeScvU32:
		if v.U32 != nil {
			return fmt.Sprintf("U32(%d)", uint32(*v.U32))
		}
	case xdr.ScValTypeScvI32:
		if v.I32 != nil {
			return fmt.Sprintf("I32(%d)", int32(*v.I32))
		}
	case xdr.ScValTypeScvU64:
		if v.U64 != nil {
			return fmt.Sprintf("U64(%d)", uint64(*v.U64))
		}
	case xdr.ScValTypeScvI64:
		if v.I64 != nil {
			return fmt.Sprintf("I64(%d)", int64(*v.I64))
		}
	case xdr.ScValTypeScvBool:
		if v.B != nil {
			return fmt.Sprintf("Bool(%t)", bool(*v.B))
		}
	}
	return fmt.Sprintf("%s", strings.TrimPrefix(v.Type.String(), "ScValTypeScv"))
}
