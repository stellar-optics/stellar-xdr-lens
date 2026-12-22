package lens

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// TimeSeriesPoint is one observation of a field at one position in a
// time-series diff.
type TimeSeriesPoint struct {
	// Index is the zero-based position of the input value.
	Index int `json:"index"`
	// Ledger is the ledger sequence carried by the value, when one can be
	// found. Zero means the value carried no ledger sequence.
	Ledger uint32 `json:"ledger,omitempty"`
	// Label is the human-readable position label, such as "Ledger 100" or
	// "Entry 0".
	Label string `json:"label"`
	// Present reports whether the field exists in this input value.
	Present bool `json:"present"`
	// Value is the scalar field value, when present.
	Value any `json:"value,omitempty"`
	// Note is the human-readable rendering supplied by the decoder.
	Note string `json:"note,omitempty"`
	// Change describes how this point differs from the previous one:
	// "added", "removed", "modified" or "unchanged". The first point has no
	// change marker.
	Change string `json:"change,omitempty"`
	// Delta is the signed numeric change from the previous point.
	Delta string `json:"delta,omitempty"`
	// Percent is the relative change from the previous point as a
	// percentage. It is nil when a percentage is not meaningful.
	Percent *float64 `json:"percent,omitempty"`
	// Display is the rendered value with change annotation.
	Display string `json:"display,omitempty"`
}

// TimeSeriesField is the timeline of one field across all input values.
type TimeSeriesField struct {
	// Path is the dot-separated field path, e.g. "V1.Tx.Fee".
	Path string `json:"path"`
	// Points holds one observation per input value.
	Points []TimeSeriesPoint `json:"points"`
	// Timeline is an alias for Points, matching the terminology of the
	// feature request.
	Timeline []TimeSeriesPoint `json:"-"`
	// Changed reports whether the field changed at least once.
	Changed bool `json:"changed"`
	// ChangeCount is the number of changed transitions.
	ChangeCount int `json:"changeCount"`
}

// TimeSeriesDiffResult is the per-field evolution across a sequence of values.
type TimeSeriesDiffResult struct {
	// LeftType and RightType are the types of the first and last values.
	LeftType  string `json:"leftType,omitempty"`
	RightType string `json:"rightType,omitempty"`
	// EntryCount is the number of input values.
	EntryCount int `json:"entryCount"`
	// Fields lists each field that changed, in first-seen document order.
	Fields []TimeSeriesField `json:"fields"`
}

// Equal reports whether no field changed across the sequence.
func (r *TimeSeriesDiffResult) Equal() bool {
	if r == nil {
		return true
	}
	for _, f := range r.Fields {
		if f.Changed {
			return false
		}
	}
	return true
}

// String renders the time-series diff in the human-readable timeline form.
func (r *TimeSeriesDiffResult) String() string {
	if r == nil {
		return ""
	}
	var b strings.Builder
	if !r.Equal() {
		for _, field := range r.Fields {
			if !field.Changed {
				continue
			}
			fmt.Fprintf(&b, "Field: %s\n", field.Path)
			for _, p := range field.Timeline {
				fmt.Fprintf(&b, "  %s: %s\n", p.Label, p.Display)
			}
		}
		return b.String()
	}
	fmt.Fprintf(&b, "Time-series diff: no changes across %d entries\n", r.EntryCount)
	return b.String()
}

// DiffTimeSeries compares a sequence of decoded values and reports, for every
// field that changes, its value at each position and the change from the
// previous position. Fields that are identical at every position are omitted.
//
// The options are applied to each adjacent comparison, so masking, filtering,
// redaction, threshold and list-alignment behave the same way as in Diff.
func DiffTimeSeries(values []*Value, options DiffOptions) (*TimeSeriesDiffResult, error) {
	return DiffTimeSeriesContext(context.Background(), values, options)
}

// DiffTimeSeriesContext is DiffTimeSeries bounded by ctx.
func DiffTimeSeriesContext(ctx context.Context, values []*Value, options DiffOptions) (*TimeSeriesDiffResult, error) {
	if len(values) == 0 {
		return nil, fmt.Errorf("%w: time-series diff requires at least one value", ErrInvalidArgument)
	}
	for i, v := range values {
		if v == nil || v.Node == nil {
			return nil, fmt.Errorf("%w: time-series value %d is nil or has no tree", ErrInvalidArgument, i)
		}
	}
	result := &TimeSeriesDiffResult{
		LeftType:   values[0].Type,
		RightType:  values[len(values)-1].Type,
		EntryCount: len(values),
	}
	if len(values) == 1 {
		return result, nil
	}

	// Find every path that changes between adjacent values. Adjacent
	// comparisons cover all transitions in the sequence.
	var order []string
	seen := map[string]bool{}
	for i := 1; i < len(values); i++ {
		if err := interrupted(ctx, "time-series diff"); err != nil {
			return nil, err
		}
		change, err := DiffWithOptionsContext(ctx, values[i-1], values[i], options)
		if err != nil {
			return nil, fmt.Errorf("comparing entries %d and %d: %w", i-1, i, err)
		}
		for _, c := range change.Changes {
			if c.Path == "" {
				continue
			}
			if !seen[c.Path] {
				seen[c.Path] = true
				order = append(order, c.Path)
			}
		}
	}
	if len(order) == 0 {
		return result, nil
	}

	labels, ledgers := timeSeriesLabels(values)
	// Keep document order from the first value, then paths that only newly
	// appear, in the order the diff first saw them.
	sort.SliceStable(order, func(i, j int) bool {
		pi, pj := timeSeriesPathRank(values[0].Node, order[i]), timeSeriesPathRank(values[0].Node, order[j])
		if pi == pj {
			return false
		}
		if pi < 0 {
			return false
		}
		if pj < 0 {
			return true
		}
		return pi < pj
	})

	for _, path := range order {
		field := TimeSeriesField{Path: path}
		var prev *Node
		for i, v := range values {
			node := v.Node.Find(path)
			point := TimeSeriesPoint{
				Index:   i,
				Ledger:  ledgers[i],
				Label:   labels[i],
				Present: node != nil,
			}
			if node != nil {
				point.Value = leafValue(node)
				point.Note = node.Note
			}
			if i > 0 {
				point.Change, point.Delta, point.Percent = classifyTimeSeriesPoint(prev, node)
				if point.Change != "unchanged" {
					field.ChangeCount++
				}
			}
			point.Display = renderTimeSeriesPoint(point, node)
			field.Points = append(field.Points, point)
			prev = node
		}
		field.Timeline = field.Points
		field.Changed = field.ChangeCount > 0
		result.Fields = append(result.Fields, field)
	}
	return result, nil
}

// timeSeriesLabels picks a ledger sequence for each value when one is present,
// falling back to an explicit entry position.
func timeSeriesLabels(values []*Value) ([]string, []uint32) {
	labels := make([]string, len(values))
	ledgers := make([]uint32, len(values))
	for i, v := range values {
		var seq uint32
		var ok bool
		switch raw := v.Raw.(type) {
		case *xdr.LedgerHeader:
			if raw != nil {
				seq, ok = uint32(raw.LedgerSeq), true
			}
		case *xdr.LedgerHeaderHistoryEntry:
			if raw != nil {
				seq, ok = uint32(raw.Header.LedgerSeq), true
			}
		}
		if !ok {
			seq, ok = findLedgerSequence(v.Node)
		}
		if ok && seq > 0 {
			ledgers[i] = seq
			labels[i] = fmt.Sprintf("Ledger %d", seq)
		} else if ok {
			labels[i] = fmt.Sprintf("Ledger %d", seq)
		} else {
			labels[i] = fmt.Sprintf("Entry %d", i)
		}
	}
	return labels, ledgers
}

func findLedgerSequence(n *Node) (uint32, bool) {
	if n == nil {
		return 0, false
	}
	for _, name := range []string{"LedgerSeq", "LedgerSequence", "SlotIndex"} {
		if child := n.Find(name); child != nil {
			if v, ok := nodeUint64(child); ok {
				return uint32(v), true
			}
		}
	}
	for _, child := range n.Children {
		if v, ok := findLedgerSequence(child); ok {
			return v, true
		}
	}
	return 0, false
}

func nodeUint64(n *Node) (uint64, bool) {
	if n == nil || n.Value == nil {
		return 0, false
	}
	switch v := n.Value.(type) {
	case uint64:
		return v, true
	case int64:
		if v >= 0 {
			return uint64(v), true
		}
	case int:
		if v >= 0 {
			return uint64(v), true
		}
	case float64:
		if v >= 0 {
			return uint64(v), true
		}
	case string:
		if parsed, err := strconv.ParseUint(v, 10, 64); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

func nodeFloat64(n *Node) (float64, bool) {
	if n == nil || n.Value == nil {
		return 0, false
	}
	switch v := n.Value.(type) {
	case int64:
		return float64(v), true
	case uint64:
		return float64(v), true
	case int:
		return float64(v), true
	case float64:
		return v, true
	}
	return 0, false
}

func classifyTimeSeriesPoint(prev, cur *Node) (change, delta string, percent *float64) {
	switch {
	case prev == nil && cur == nil:
		return "unchanged", "", nil
	case prev == nil:
		return "added", "", nil
	case cur == nil:
		return "removed", "", nil
	}
	if sameNodePlain(prev, cur) {
		return "unchanged", "", nil
	}
	if pv, ok := nodeFloat64(prev); ok {
		if cv, ok := nodeFloat64(cur); ok {
			diff := cv - pv
			delta = formatSignedSeriesNumber(diff)
			if pv != 0 {
				pct := (cv - pv) / pv * 100
				percent = &pct
			}
			return "modified", delta, percent
		}
	}
	return "modified", "", nil
}

func sameNodePlain(a, b *Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind || a.TypeName != b.TypeName || a.Note != b.Note {
		return false
	}
	if fmt.Sprintf("%T:%v", a.Value, a.Value) != fmt.Sprintf("%T:%v", b.Value, b.Value) {
		return false
	}
	if len(a.Children) != len(b.Children) {
		return false
	}
	for i := range a.Children {
		if !sameNodePlain(a.Children[i], b.Children[i]) {
			return false
		}
	}
	return true
}

func formatSignedSeriesNumber(v float64) string {
	if v == float64(int64(v)) {
		if v >= 0 {
			return fmt.Sprintf("+%d", int64(v))
		}
		return fmt.Sprintf("%d", int64(v))
	}
	if v >= 0 {
		return fmt.Sprintf("+%g", v)
	}
	return fmt.Sprintf("%g", v)
}

func formatSeriesPercent(p float64) string {
	if p == float64(int64(p)) {
		if p > 0 {
			return fmt.Sprintf("+%d%%", int64(p))
		}
		return fmt.Sprintf("%d%%", int64(p))
	}
	return fmt.Sprintf("%+.1f%%", p)
}

func renderTimeSeriesPoint(p TimeSeriesPoint, node *Node) string {
	if node == nil {
		return "(absent)"
	}
	base := ""
	if node.Note != "" {
		base = node.Note
	} else if p.Value != nil {
		base = fmt.Sprintf("%v", p.Value)
	}
	if base == "" {
		base = "(empty)"
	}
	if p.Index == 0 {
		return base
	}
	switch p.Change {
	case "unchanged":
		return base + " (unchanged)"
	case "added":
		return base + " (added)"
	case "removed":
		return "(removed)"
	case "modified":
		switch {
		case p.Percent != nil:
			return base + " (" + formatSeriesPercent(*p.Percent) + ")"
		case p.Delta != "":
			return base + " (" + p.Delta + ")"
		default:
			return base
		}
	}
	return base
}

// timeSeriesPathRank returns the document-order position of path within n, or
// -1 when the path does not resolve.
func timeSeriesPathRank(n *Node, path string) int {
	var order int
	var find func(cur *Node, curPath string) (int, bool)
	find = func(cur *Node, curPath string) (int, bool) {
		if cur == nil {
			return 0, false
		}
		if curPath == path {
			return order, true
		}
		order++
		if cur.Kind == KindList {
			for i, child := range cur.Children {
				if idx, ok := find(child, curPath+"["+strconv.Itoa(i)+"]"); ok {
					return idx, true
				}
			}
			return 0, false
		}
		for _, child := range cur.Children {
			if idx, ok := find(child, join(curPath, child.Name)); ok {
				return idx, true
			}
		}
		return 0, false
	}
	idx, ok := find(n, "")
	if !ok {
		return -1
	}
	return idx
}

// DiffTimeSeriesBase64 decodes payloads and runs DiffTimeSeries. When typeName
// is empty each payload is auto-detected.
func DiffTimeSeriesBase64(payloads []string, typeName string, options DiffOptions) (*TimeSeriesDiffResult, error) {
	if len(payloads) == 0 {
		return nil, fmt.Errorf("%w: time-series diff requires at least one value", ErrInvalidArgument)
	}
	values := make([]*Value, 0, len(payloads))
	for i, payload := range payloads {
		var (
			v   *Value
			err error
		)
		if typeName != "" {
			v, err = DecodeAs(payload, typeName)
		} else {
			v, err = Decode(payload)
		}
		if err != nil {
			return nil, fmt.Errorf("decoding value %d: %w", i, err)
		}
		values = append(values, v)
	}
	return DiffTimeSeries(values, options)
}
