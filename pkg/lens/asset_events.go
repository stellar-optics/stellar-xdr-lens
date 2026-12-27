package lens

import (
	"fmt"
	"strings"

	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// AssetEvent is one decoded CAP-67 unified asset event. Events outside the
// CAP-67 vocabulary are returned with Unknown set and their topics/data kept,
// so consumers never silently lose an event.
type AssetEvent struct {
	// Kind is transfer, mint, burn, clawback, set_authorized, fee, or
	// "unknown" for an event outside CAP-67.
	Kind string `json:"kind"`
	// ContractID is the SAC contract id that emitted the event, if present.
	ContractID string `json:"contractId,omitempty"`
	// Asset is the SEP-11 asset string from the topics, or "native" for fee
	// events.
	Asset string `json:"asset,omitempty"`
	// Amount is the formatted decimal amount, for example "10.0000000".
	Amount string `json:"amount,omitempty"`
	// AmountStroops is the raw integer amount in stroops when it fits int64.
	AmountStroops int64 `json:"amountStroops,omitempty"`
	// From is the source address for transfer, burn, clawback and fee events.
	From string `json:"from,omitempty"`
	// To is the destination address for transfer and mint events.
	To string `json:"to,omitempty"`
	// ToMuxedID carries the optional CAP-67 muxed id or memo from map data.
	ToMuxedID string `json:"toMuxedId,omitempty"`
	// Authorized is the trustline authorization flag for set_authorized.
	Authorized *bool `json:"authorized,omitempty"`
	// Stage is the TransactionEventStage label for transaction-level events.
	Stage string `json:"stage,omitempty"`
	// OperationIndex is the zero-based operation index for per-operation
	// events, or -1 for transaction-level events.
	OperationIndex int `json:"operationIndex"`
	// Refund reports a fee event at AFTER_ALL_TXS (or with a negative amount).
	Refund bool `json:"refund,omitempty"`
	// Unknown marks an event whose shape is not part of the CAP-67 set.
	Unknown bool `json:"unknown,omitempty"`
	// Topics and Data preserve the raw human-readable event payload.
	Topics []string `json:"topics,omitempty"`
	Data   string   `json:"data,omitempty"`
	// Raw is the original contract event for callers that need the wire shape.
	Raw *xdr.ContractEvent `json:"-"`
}

// CAP67AssetEvent is kept as an alias for callers written before the type was
// renamed to AssetEvent.
type CAP67AssetEvent = AssetEvent

// Summary renders the event as a one-line human-readable label.
func (e *AssetEvent) Summary() string {
	if e == nil {
		return ""
	}
	kind := e.Kind
	if e.Refund {
		kind = "fee refund"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "CAP-67 %s", kind)
	if e.Amount != "" {
		fmt.Fprintf(&b, ": amount=%s", e.Amount)
	}
	if e.From != "" {
		fmt.Fprintf(&b, ", from=%s", e.From)
	}
	if e.To != "" {
		fmt.Fprintf(&b, ", to=%s", e.To)
	}
	if e.ToMuxedID != "" {
		fmt.Fprintf(&b, ", to_muxed_id=%s", e.ToMuxedID)
	}
	if e.Authorized != nil {
		fmt.Fprintf(&b, ", authorized=%t", *e.Authorized)
	}
	if e.Asset != "" {
		fmt.Fprintf(&b, ", asset=%s", e.Asset)
	}
	if e.Stage != "" {
		fmt.Fprintf(&b, ", stage=%s", e.Stage)
	}
	if e.Unknown {
		b.WriteString(" (unknown event shape)")
	}
	return b.String()
}

// DecodeAssetEvents extracts CAP-67 unified asset events from a TransactionMeta.
//
// TransactionMetaV4 contributes per-operation events (OperationMetaV2.Events)
// and transaction-level events (TransactionMetaV4.Events). V3 has only
// Soroban contract events in SorobanMeta.Events, which are decoded on a best
// effort basis. Unknown event shapes are passed through with Unknown set.
func DecodeAssetEvents(meta *xdr.TransactionMeta) []AssetEvent {
	if meta == nil {
		return nil
	}
	var events []AssetEvent
	switch meta.V {
	case 4:
		if meta.V4 == nil {
			return nil
		}
		for opIndex := range meta.V4.Operations {
			for _, ev := range meta.V4.Operations[opIndex].Events {
				cp := ev
				events = append(events, decodeAssetEvent(cp, opIndex, ""))
			}
		}
		for _, te := range meta.V4.Events {
			stage := te.Stage.String()
			ev := decodeAssetEvent(te.Event, -1, stage)
			if ev.Kind == CAP67EventFee && (te.Stage == xdr.TransactionEventStageTransactionEventStageAfterAllTxs || ev.hasNegativeAmount()) {
				ev.Refund = true
			}
			events = append(events, ev)
		}
	case 3:
		if meta.V3 == nil || meta.V3.SorobanMeta == nil {
			return nil
		}
		for _, ev := range meta.V3.SorobanMeta.Events {
			cp := ev
			events = append(events, decodeAssetEvent(cp, -1, "soroban"))
		}
	}
	return events
}

// AssetEventsFromValue returns decoded asset events for a decoded
// TransactionMeta Value, or nil for any other value.
func AssetEventsFromValue(v *Value) []AssetEvent {
	if v == nil {
		return nil
	}
	meta, ok := v.Raw.(*xdr.TransactionMeta)
	if !ok {
		return nil
	}
	return DecodeAssetEvents(meta)
}

// AttachAssetEvents attaches decoded events to a Summary. Operation events go
// to the matching OpSummary, and transaction-level events (including fee
// charges and refunds) go to Summary.Events.
func AttachAssetEvents(s *Summary, events []AssetEvent) {
	if s == nil {
		return
	}
	for _, ev := range events {
		if ev.OperationIndex >= 0 && ev.OperationIndex < len(s.Operations) {
			s.Operations[ev.OperationIndex].Events = append(s.Operations[ev.OperationIndex].Events, ev)
			continue
		}
		s.Events = append(s.Events, ev)
	}
}

func (e *AssetEvent) hasNegativeAmount() bool {
	return strings.HasPrefix(e.Amount, "-")
}

func decodeAssetEvent(event xdr.ContractEvent, opIndex int, stage string) (out AssetEvent) {
	raw := event
	if parsed, ok := ParseCAP67Event(event); ok {
		out = *parsed
		out.OperationIndex = opIndex
		out.Stage = stage
		out.Raw = &raw
		return out
	}
	// Preserve unknown event shapes rather than dropping them.
	out = AssetEvent{
		Kind:           "unknown",
		OperationIndex: opIndex,
		Stage:          stage,
		Unknown:        true,
		Raw:            &raw,
	}
	if event.ContractId != nil {
		if id, err := strkey.Encode(strkey.VersionByteContract, event.ContractId[:]); err == nil {
			out.ContractID = id
		}
	}
	if event.Body.V0 != nil {
		if len(event.Body.V0.Topics) > 0 {
			if t := event.Body.V0.Topics[0]; t.Type == xdr.ScValTypeScvSymbol && t.Sym != nil {
				out.Kind = string(*t.Sym)
			}
		}
		for _, topic := range event.Body.V0.Topics {
			out.Topics = append(out.Topics, formatScVal(topic))
		}
		out.Data = formatScVal(event.Body.V0.Data)
	}
	return out
}
