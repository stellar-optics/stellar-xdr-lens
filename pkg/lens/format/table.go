package format

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// TableFormatter renders one or more decoded XDR values as an aligned
// terminal-friendly table with one row per value. Columns can be explicitly
// chosen via WithTableColumns or auto-detected from the decoded Node trees.
type TableFormatter struct {
	columns  []string
	header   bool
	missing  string
	truncate bool
}

// TableOption configures a TableFormatter.
type TableOption func(*TableFormatter)

// WithTableColumns sets the ordered list of columns to render.
func WithTableColumns(cols []string) TableOption {
	return func(t *TableFormatter) {
		out := make([]string, 0, len(cols))
		for _, c := range cols {
			if trimmed := strings.TrimSpace(c); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		t.columns = out
	}
}

// WithTableColumnsExpr parses a comma-separated column list (e.g.
// "type,source,fee,ops,memo").
func WithTableColumnsExpr(expr string) TableOption {
	return WithTableColumns(strings.Split(expr, ","))
}

// WithTableHeader controls whether the column header row is emitted.
// Defaults to true.
func WithTableHeader(on bool) TableOption {
	return func(t *TableFormatter) { t.header = on }
}

// WithTableMissing sets the placeholder emitted for absent or inapplicable
// cells. Defaults to "—".
func WithTableMissing(placeholder string) TableOption {
	return func(t *TableFormatter) { t.missing = placeholder }
}

// WithTableTruncate controls whether long Stellar strkey addresses are
// abbreviated (e.g. "GA..ab") for compact scanning. Defaults to true.
func WithTableTruncate(on bool) TableOption {
	return func(t *TableFormatter) { t.truncate = on }
}

// NewTableFormatter returns a TableFormatter with sensible defaults.
func NewTableFormatter(opts ...TableOption) *TableFormatter {
	t := &TableFormatter{
		header:   true,
		missing:  "—",
		truncate: true,
	}
	for _, o := range opts {
		o(t)
	}
	return t
}

// Format implements Formatter, rendering a single decoded value as a one-row
// table.
func (t *TableFormatter) Format(w io.Writer, v *lens.Value) error {
	if v == nil || v.Node == nil {
		return fmt.Errorf("format: nil value")
	}
	return t.FormatAll(w, []*lens.Value{v})
}

// FormatAll renders a batch of decoded values as an aligned table with one row
// per value.
func (t *TableFormatter) FormatAll(w io.Writer, values []*lens.Value) error {
	for i, v := range values {
		if v == nil || v.Node == nil {
			return fmt.Errorf("format: value %d: nil value", i)
		}
	}

	cols := t.columns
	if len(cols) == 0 {
		cols = autoDetectTableColumns(values)
	}
	if len(cols) == 0 {
		return nil
	}

	rows := make([][]string, len(values))
	for i, v := range values {
		rows[i] = t.extractRow(v, cols)
	}

	headers := make([]string, len(cols))
	widths := make([]int, len(cols))
	for j, c := range cols {
		headers[j] = strings.ToUpper(c)
		if t.header {
			widths[j] = utf8.RuneCountInString(headers[j])
		}
	}
	for _, row := range rows {
		for j, cell := range row {
			if n := utf8.RuneCountInString(cell); n > widths[j] {
				widths[j] = n
			}
		}
	}

	var b strings.Builder
	if t.header {
		writeTableRow(&b, headers, widths)
	}
	for _, row := range rows {
		writeTableRow(&b, row, widths)
	}

	_, err := io.WriteString(w, b.String())
	return err
}

func writeTableRow(b *strings.Builder, cells []string, widths []int) {
	for i, cell := range cells {
		if i > 0 {
			b.WriteString("  ")
		}
		b.WriteString(cell)
		if i < len(cells)-1 {
			pad := widths[i] - utf8.RuneCountInString(cell)
			for range pad {
				b.WriteByte(' ')
			}
		}
	}
	b.WriteByte('\n')
}

// autoDetectTableColumns chooses sensible columns from the decoded values.
// Transaction batches use the canonical transaction overview columns; other
// XDR types derive columns from top-level Node fields.
func autoDetectTableColumns(values []*lens.Value) []string {
	hasTx := false
	hasOutcome := false
	for _, v := range values {
		if isTransactionType(v.Type) {
			hasTx = true
			if s, err := lens.Explain(v); err == nil && s.Outcome != nil {
				hasOutcome = true
			}
		}
	}
	if hasTx {
		cols := []string{"type", "source", "fee", "ops", "memo"}
		if hasOutcome {
			cols = append(cols, "result")
		}
		return cols
	}

	const maxAutoCols = 8
	cols := []string{"type"}
	seen := map[string]bool{"type": true}
	for _, v := range values {
		if v.Node == nil || v.Node.Kind != lens.KindStruct {
			continue
		}
		for _, child := range v.Node.Children {
			if child.Name == "" || seen[strings.ToLower(child.Name)] {
				continue
			}
			seen[strings.ToLower(child.Name)] = true
			cols = append(cols, child.Name)
			if len(cols) >= maxAutoCols {
				return cols
			}
		}
	}
	return cols
}

func (t *TableFormatter) extractRow(v *lens.Value, cols []string) []string {
	var summary *lens.Summary
	if s, err := lens.Explain(v); err == nil {
		summary = s
	}

	row := make([]string, len(cols))
	for i, col := range cols {
		val := t.extractCell(v, summary, col)
		if val == "" {
			val = t.missing
		}
		row[i] = val
	}
	return row
}

func (t *TableFormatter) extractCell(v *lens.Value, s *lens.Summary, col string) string {
	switch strings.ToLower(col) {
	case "type":
		return v.Type
	case "variant":
		return envelopeVariant(v.Node)
	case "source", "source_account":
		if s != nil && s.Source != "" {
			return t.formatAddress(s.Source)
		}
	case "fee_bump_source":
		if s != nil && s.FeeBumpSource != "" {
			return t.formatAddress(s.FeeBumpSource)
		}
	case "fee":
		if s != nil && s.Kind != "transaction_result" {
			return strconv.FormatInt(s.Fee, 10)
		}
	case "fee_charged":
		if s != nil && s.Outcome != nil {
			return strconv.FormatInt(s.FeeCharged, 10)
		}
	case "seq", "seq_num", "seqnum":
		if s != nil && s.Kind != "transaction_result" {
			return strconv.FormatInt(s.SeqNum, 10)
		}
	case "ops", "op_count", "operation_count":
		if s != nil {
			return strconv.Itoa(len(s.Operations))
		}
	case "op_types", "operation_types":
		if s != nil {
			return joinOperationTypes(s.Operations)
		}
	case "memo":
		if s != nil && s.Kind != "transaction_result" {
			if s.Memo == "" {
				return "none"
			}
			return compactMemo(s.Memo)
		}
	case "signatures", "sigs":
		if s != nil && s.Kind != "transaction_result" {
			return strconv.Itoa(s.SignatureCt)
		}
	case "success":
		if s != nil && s.Outcome != nil {
			return strconv.FormatBool(s.Outcome.Success)
		}
	case "result", "result_code":
		if s != nil && s.Outcome != nil {
			return s.Outcome.Reason.Code
		}
	case "inner_result_code":
		if s != nil && s.Outcome != nil && s.Outcome.InnerReason != nil {
			return s.Outcome.InnerReason.Code
		}
	}

	// Dynamic lookup in the Node tree for any custom column path or field name.
	if node := lookupTableNode(v.Node, col); node != nil {
		return t.formatNodeCell(node)
	}
	return ""
}

func (t *TableFormatter) formatAddress(addr string) string {
	if !t.truncate || len(addr) <= 12 {
		return addr
	}
	return addr[:2] + ".." + addr[len(addr)-2:]
}

func compactMemo(m string) string {
	// Normalize "id: 12345" -> "id:12345" for compact single-token scanning.
	for _, prefix := range []string{"id: ", "text: ", "hash: ", "return: "} {
		if strings.HasPrefix(m, prefix) {
			return strings.TrimSuffix(prefix, " ") + strings.TrimPrefix(m, prefix)
		}
	}
	return m
}

func (t *TableFormatter) formatNodeCell(n *lens.Node) string {
	if n == nil {
		return ""
	}
	switch n.Kind {
	case lens.KindScalar:
		if n.Note != "" {
			if isStrkeyLike(n.Note) {
				return t.formatAddress(n.Note)
			}
			return n.Note
		}
		if n.Value == nil {
			return ""
		}
		s := fmt.Sprintf("%v", n.Value)
		if isStrkeyLike(s) {
			return t.formatAddress(s)
		}
		return s
	case lens.KindList:
		return strconv.Itoa(len(n.Children))
	default:
		if n.TypeName != "" {
			return n.TypeName
		}
		return fmt.Sprintf("{%d}", len(n.Children))
	}
}

func isStrkeyLike(s string) bool {
	if len(s) < 56 {
		return false
	}
	switch s[0] {
	case 'G', 'M', 'C', 'S', 'B', 'L':
		return true
	default:
		return false
	}
}

// lookupTableNode resolves a column name or dotted path against root,
// supporting exact paths, case-insensitive direct children, and one-level
// union-arm descent.
func lookupTableNode(root *lens.Node, col string) *lens.Node {
	if root == nil || col == "" {
		return nil
	}
	if n := root.Find(col); n != nil {
		return n
	}
	if segs, err := parseFieldPath(col); err == nil {
		if n := resolveNode(root, segs); n != nil {
			return n
		}
	}
	lower := strings.ToLower(col)
	for _, c := range root.Children {
		if strings.ToLower(c.Name) == lower {
			return c
		}
	}
	for _, c := range root.Children {
		if c.Kind == lens.KindStruct {
			for _, gc := range c.Children {
				if strings.ToLower(gc.Name) == lower {
					return gc
				}
			}
		}
	}
	return nil
}
