package lens

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/stellar/go-stellar-sdk/amount"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// LedgerHeaderExplanation is the human-readable view of a LedgerHeader with
// protocol-version context.
type LedgerHeaderExplanation struct {
	LedgerSeq       uint32 `json:"ledgerSeq"`
	ProtocolVersion uint32 `json:"protocolVersion"`
	ProtocolContext string `json:"protocolContext,omitempty"`
	BaseFee         uint32 `json:"baseFee"`
	MaxTxSetSize    uint32 `json:"maxTxSetSize"`
	TotalCoins      int64  `json:"totalCoins"`
	FeePool         int64  `json:"feePool"`
	InflationSeq    uint32 `json:"inflationSeq"`
	BaseReserve     uint32 `json:"baseReserve"`
	BucketListHash  string `json:"bucketListHash"`
	CloseTime       int64  `json:"closeTime"`
	CloseTimeISO    string `json:"closeTimeISO,omitempty"`
}

// ExplainLedgerHeader builds a protocol-aware explanation of a ledger header.
func ExplainLedgerHeader(header *xdr.LedgerHeader) (*LedgerHeaderExplanation, error) {
	if header == nil {
		return nil, fmt.Errorf("%w: nil LedgerHeader", ErrInvalidArgument)
	}
	version := uint32(header.LedgerVersion)
	e := &LedgerHeaderExplanation{
		LedgerSeq:       uint32(header.LedgerSeq),
		ProtocolVersion: version,
		ProtocolContext: protocolContext(version),
		BaseFee:         uint32(header.BaseFee),
		MaxTxSetSize:    uint32(header.MaxTxSetSize),
		TotalCoins:      int64(header.TotalCoins),
		FeePool:         int64(header.FeePool),
		InflationSeq:    uint32(header.InflationSeq),
		BaseReserve:     uint32(header.BaseReserve),
		BucketListHash:  hex.EncodeToString(header.BucketListHash[:]),
		CloseTime:       int64(header.ScpValue.CloseTime),
	}
	if e.CloseTime != 0 {
		e.CloseTimeISO = time.Unix(e.CloseTime, 0).UTC().Format(time.RFC3339)
	}
	return e, nil
}

func protocolContext(version uint32) string {
	switch {
	case version >= 20:
		return "Soroban-enabled"
	case version == 19:
		return "Pre-Soroban"
	case version >= 12:
		return "Inflation removed"
	default:
		return ""
	}
}

// Headline is the single-line title of the explanation.
func (e *LedgerHeaderExplanation) Headline() string {
	if e == nil {
		return "Ledger Header"
	}
	return fmt.Sprintf("Ledger Header (ledger %d)", e.LedgerSeq)
}

// String renders the header as a readable field list.
func (e *LedgerHeaderExplanation) String() string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Ledger Header (ledger %d):\n", e.LedgerSeq)
	if e.ProtocolContext != "" {
		fmt.Fprintf(&b, "  Protocol Version: %d (%s)\n", e.ProtocolVersion, e.ProtocolContext)
	} else {
		fmt.Fprintf(&b, "  Protocol Version: %d\n", e.ProtocolVersion)
	}
	fmt.Fprintf(&b, "  Base Fee: %s stroops (%s XLM)\n", groupDigits(fmt.Sprintf("%d", e.BaseFee)), xlmString(int64(e.BaseFee)))
	fmt.Fprintf(&b, "  Max Tx Set Size: %s operations\n", groupDigits(fmt.Sprintf("%d", e.MaxTxSetSize)))
	fmt.Fprintf(&b, "  Total Coins: %s XLM\n", xlmGroupedString(e.TotalCoins))
	fmt.Fprintf(&b, "  Fee Pool: %s XLM\n", xlmGroupedString(e.FeePool))
	fmt.Fprintf(&b, "  Inflation Seq: %d (%s)\n", e.InflationSeq, inflationContext(e.ProtocolVersion, e.InflationSeq))
	fmt.Fprintf(&b, "  Base Reserve: %s stroops (%s XLM)\n", groupDigits(fmt.Sprintf("%d", e.BaseReserve)), xlmString(int64(e.BaseReserve)))
	fmt.Fprintf(&b, "  Bucket List Hash: %s\n", shortHash(e.BucketListHash))
	if e.CloseTimeISO != "" {
		fmt.Fprintf(&b, "  SCP Value: close time %s\n", e.CloseTimeISO)
	} else if e.CloseTime != 0 {
		fmt.Fprintf(&b, "  SCP Value: close time %d\n", e.CloseTime)
	} else {
		b.WriteString("  SCP Value: close time 0\n")
	}
	return b.String()
}

func inflationContext(version, seq uint32) string {
	if version >= 12 {
		return "inflation disabled since protocol 12"
	}
	if seq == 0 {
		return "no inflation has run"
	}
	return "inflation sequence"
}

func shortHash(hexStr string) string {
	if len(hexStr) > 12 {
		return hexStr[:12] + "..."
	}
	return hexStr
}

// xlmString renders stroops as XLM with trailing fractional zeros removed.
func xlmString(stroops int64) string {
	s := amount.String(xdr.Int64(stroops))
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	if s == "" || s == "-" {
		s = "0"
	}
	return s
}

// xlmGroupedString renders stroops as XLM with comma thousands separators.
func xlmGroupedString(stroops int64) string {
	s := xlmString(stroops)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign = "-"
		s = s[1:]
	}
	intPart, fracPart, hasFrac := strings.Cut(s, ".")
	grouped := groupDigits(intPart)
	if !hasFrac {
		return sign + grouped
	}
	return sign + grouped + "." + fracPart
}

func groupDigits(digits string) string {
	if len(digits) <= 3 {
		return digits
	}
	var b strings.Builder
	first := len(digits) % 3
	if first == 0 {
		first = 3
	}
	b.WriteString(digits[:first])
	for i := first; i < len(digits); i += 3 {
		b.WriteByte(',')
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}
