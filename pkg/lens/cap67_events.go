package lens

import (
	"fmt"
	"math/big"
	"reflect"
	"strings"

	"github.com/stellar/go-stellar-sdk/amount"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// CAP-67 unified asset event kinds emitted in TransactionMetaV4 and
// OperationMetaV2 event streams. They use the same ContractEvent shape as
// Soroban events, distinguished by a well-known topic signature.
const (
	CAP67EventTransfer = "transfer"
	CAP67EventMint     = "mint"
	CAP67EventBurn     = "burn"
	CAP67EventClawback = "clawback"
	CAP67EventFee      = "fee"
)

// CAP67AssetEvent is the decoded, human-readable form of a CAP-67 unified
// asset event.
type CAP67AssetEvent struct {
	// Kind is one of transfer, mint, burn, clawback or fee.
	Kind string
	// ContractID is the SAC contract id that emitted the event, if present.
	ContractID string
	// Asset is the SEP-11 asset string from the event topics, or "native"
	// for fee events.
	Asset string
	// Amount is the formatted decimal amount, for example "10.0000000".
	Amount string
	// AmountStroops is the raw integer amount in stroops when it fits int64.
	AmountStroops int64
	// From is the source address for transfer, burn, clawback and fee events.
	From string
	// To is the destination address for transfer and mint events.
	To string
	// ToMuxedID carries the optional CAP-67 muxed id or memo from map data.
	ToMuxedID string
}

// Summary renders the event as a one-line human-readable label.
func (e *CAP67AssetEvent) Summary() string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "CAP-67 %s: amount=%s", e.Kind, e.Amount)
	if e.From != "" {
		fmt.Fprintf(&b, ", from=%s", e.From)
	}
	if e.To != "" {
		fmt.Fprintf(&b, ", to=%s", e.To)
	}
	if e.ToMuxedID != "" {
		fmt.Fprintf(&b, ", to_muxed_id=%s", e.ToMuxedID)
	}
	if e.Asset != "" {
		fmt.Fprintf(&b, ", asset=%s", e.Asset)
	}
	return b.String()
}

func init() {
	nodeHooks[reflect.TypeOf(xdr.ContractEvent{})] = decorateCAP67Event
	nodeHooks[reflect.TypeOf(xdr.TransactionEvent{})] = decorateTransactionEvent
	registerDerivedNodeFields(reflect.TypeOf(xdr.ContractEvent{}),
		"CAP67Kind", "Amount", "From", "To", "Asset")
}

// ParseCAP67Event recognises a CAP-67 unified asset event by its topic
// signature and extracts the asset, amount and participating addresses.
// It returns ok=false for any other contract event.
func ParseCAP67Event(event xdr.ContractEvent) (parsed *CAP67AssetEvent, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			rethrowFatalRuntimePanic(r)
			parsed, ok = nil, false
		}
	}()

	if event.Body.V0 == nil || len(event.Body.V0.Topics) == 0 {
		return nil, false
	}
	topics := event.Body.V0.Topics
	kindVal := topics[0]
	if kindVal.Type != xdr.ScValTypeScvSymbol || kindVal.Sym == nil {
		return nil, false
	}
	kind := string(*kindVal.Sym)

	ev := &CAP67AssetEvent{Kind: kind}
	if event.ContractId != nil {
		if id, err := strkey.Encode(strkey.VersionByteContract, event.ContractId[:]); err == nil {
			ev.ContractID = id
		}
	}

	switch kind {
	case CAP67EventTransfer:
		if len(topics) < 4 {
			return nil, false
		}
		ev.From = cap67AddressText(topics[1])
		ev.To = cap67AddressText(topics[2])
		ev.Asset = cap67StringText(topics[3])
		if ev.From == "" || ev.To == "" {
			return nil, false
		}
	case CAP67EventMint:
		if len(topics) < 3 {
			return nil, false
		}
		ev.To = cap67AddressText(topics[1])
		ev.Asset = cap67StringText(topics[2])
		if ev.To == "" {
			return nil, false
		}
	case CAP67EventBurn, CAP67EventClawback:
		if len(topics) < 3 {
			return nil, false
		}
		ev.From = cap67AddressText(topics[1])
		ev.Asset = cap67StringText(topics[2])
		if ev.From == "" {
			return nil, false
		}
	case CAP67EventFee:
		if len(topics) < 2 {
			return nil, false
		}
		ev.From = cap67AddressText(topics[1])
		if len(topics) >= 3 {
			ev.Asset = cap67StringText(topics[2])
		}
		if ev.Asset == "" {
			ev.Asset = "native"
		}
		if ev.From == "" {
			return nil, false
		}
	default:
		return nil, false
	}

	if ev.Asset == "" {
		ev.Asset = ev.ContractID
	}

	amountVal, muxedID, ok := cap67EventData(event.Body.V0.Data)
	if !ok {
		return nil, false
	}
	ev.Amount = formatCAP67Amount(amountVal)
	if amountVal.IsInt64() {
		ev.AmountStroops = amountVal.Int64()
	}
	ev.ToMuxedID = muxedID
	return ev, true
}

// cap67AddressText renders an ScAddress topic as its strkey form.
func cap67AddressText(v xdr.ScVal) string {
	if v.Type != xdr.ScValTypeScvAddress || v.Address == nil {
		return ""
	}
	s, ok := ScAddressString(*v.Address)
	if !ok {
		return ""
	}
	return s
}

// cap67StringText renders an ScString topic as text.
func cap67StringText(v xdr.ScVal) string {
	if v.Type != xdr.ScValTypeScvString || v.Str == nil {
		return ""
	}
	return string(*v.Str)
}

// cap67EventData extracts the amount from the event data, which is either an
// i128 directly or a CAP-67 map carrying amount and to_muxed_id entries.
func cap67EventData(data xdr.ScVal) (*big.Int, string, bool) {
	switch data.Type {
	case xdr.ScValTypeScvI128:
		val, ok := scValInt128(data)
		return val, "", ok
	case xdr.ScValTypeScvMap:
		if data.Map == nil || *data.Map == nil {
			return nil, "", false
		}
		var amountVal *big.Int
		var muxedID string
		for _, entry := range **data.Map {
			key := ""
			if entry.Key.Type == xdr.ScValTypeScvSymbol && entry.Key.Sym != nil {
				key = string(*entry.Key.Sym)
			}
			switch key {
			case "amount":
				if v, ok := scValInt128(entry.Val); ok {
					amountVal = v
				}
			case "to_muxed_id":
				muxedID = formatScVal(entry.Val)
			}
		}
		if amountVal == nil {
			return nil, "", false
		}
		return amountVal, muxedID, true
	default:
		return nil, "", false
	}
}

// scValInt128 converts a ScvI128 value to a big.Int.
func scValInt128(v xdr.ScVal) (*big.Int, bool) {
	if v.Type != xdr.ScValTypeScvI128 || v.I128 == nil {
		return nil, false
	}
	hi := big.NewInt(int64(v.I128.Hi))
	hi.Lsh(hi, 64)
	lo := new(big.Int).SetUint64(uint64(v.I128.Lo))
	return hi.Add(hi, lo), true
}

func formatCAP67Amount(v *big.Int) string {
	if v == nil {
		return ""
	}
	if v.IsInt64() {
		return amount.String(xdr.Int64(v.Int64()))
	}
	return v.String() + " stroops"
}

// decorateCAP67Event labels a ContractEvent node with the decoded CAP-67
// asset movement and appends human-readable field labels.
func decorateCAP67Event(n *Node, raw any) {
	event, ok := raw.(xdr.ContractEvent)
	if !ok {
		return
	}
	parsed, ok := ParseCAP67Event(event)
	if !ok {
		return
	}
	n.Note = parsed.Summary()
	add := func(name, value string) {
		if value == "" {
			return
		}
		n.Children = append(n.Children, &Node{
			Name:  name,
			Kind:  KindScalar,
			Value: value,
		})
	}
	add("CAP67Kind", parsed.Kind)
	add("Amount", parsed.Amount)
	add("From", parsed.From)
	add("To", parsed.To)
	add("Asset", parsed.Asset)
}

// decorateTransactionEvent labels a TransactionEvent with its stage.
func decorateTransactionEvent(n *Node, raw any) {
	event, ok := raw.(xdr.TransactionEvent)
	if !ok {
		return
	}
	n.Note = "stage " + event.Stage.String()
}
