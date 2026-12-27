package format

import (
	"fmt"
	"html"
	"io"
	"strings"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// HTMLFormatter renders decoded XDR values as a standalone, styled HTML document.
//
// Output is self-contained with embedded inline CSS and SVG icons: zero external scripts,
// fonts or stylesheets are referenced, maintaining strict offline-first guarantees.
type HTMLFormatter struct {
	title       string
	interactive bool
}

// HTMLOption configures an HTMLFormatter.
type HTMLOption func(*HTMLFormatter)

// WithHTMLTitle sets the document title and top-level header.
func WithHTMLTitle(title string) HTMLOption {
	return func(h *HTMLFormatter) {
		h.title = title
	}
}

// WithHTMLInteractive enables interactive tree exploration with collapsible
// nodes, client-side search highlighting, breadcrumb navigation, clipboard
// copy buttons, keyboard shortcuts (j/k/Enter), and a dark/light theme toggle.
func WithHTMLInteractive(on bool) HTMLOption {
	return func(h *HTMLFormatter) {
		h.interactive = on
	}
}

// NewHTMLFormatter returns an HTMLFormatter with sensible defaults.
func NewHTMLFormatter(opts ...HTMLOption) *HTMLFormatter {
	h := &HTMLFormatter{
		title: "Stellar XDR Lens Report",
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// NewInteractiveHTMLFormatter returns an HTMLFormatter configured for
// interactive single-file HTML output.
func NewInteractiveHTMLFormatter(opts ...HTMLOption) *HTMLFormatter {
	all := make([]HTMLOption, 0, len(opts)+1)
	all = append(all, WithHTMLInteractive(true))
	all = append(all, opts...)
	return NewHTMLFormatter(all...)
}

// Format renders v as a standalone HTML page written to w.
func (f *HTMLFormatter) Format(w io.Writer, v *lens.Value) error {
	if v == nil || v.Node == nil {
		return fmt.Errorf("format: nil value")
	}

	if f.interactive {
		return f.formatInteractive(w, v)
	}

	var summary *lens.Summary
	if s, err := lens.Explain(v); err == nil {
		summary = s
	}

	b := &strings.Builder{}
	f.renderHead(b, v.Type)
	f.renderHeader(b, v.Type)

	b.WriteString("<main>\n")
	if summary != nil {
		f.renderSummary(b, summary)
	}

	b.WriteString("<section class=\"tree-section\">\n")
	b.WriteString("<h2>Decoded Node Tree</h2>\n")
	b.WriteString("<div class=\"tree-container\">\n")
	f.renderNode(b, v.Node, 0)
	b.WriteString("</div>\n</section>\n")

	b.WriteString("</main>\n")
	f.renderFooter(b)

	_, err := io.WriteString(w, b.String())
	return err
}

// FormatAll renders multiple values into a single standalone HTML report.
func (f *HTMLFormatter) FormatAll(w io.Writer, values []*lens.Value) error {
	if len(values) == 0 {
		return fmt.Errorf("format: no values provided")
	}
	for i, v := range values {
		if v == nil || v.Node == nil {
			return fmt.Errorf("format: nil value at index %d", i)
		}
	}

	b := &strings.Builder{}
	typeDesc := fmt.Sprintf("%d Values", len(values))
	if len(values) == 1 {
		typeDesc = values[0].Type
	}

	f.renderHead(b, typeDesc)
	f.renderHeader(b, typeDesc)

	b.WriteString("<main>\n")
	for i, v := range values {
		fmt.Fprintf(b, "<div class=\"multi-value-header\"><h3>Value %d: <code>%s</code></h3></div>\n", i+1, html.EscapeString(v.Type))
		if s, err := lens.Explain(v); err == nil && s != nil {
			f.renderSummary(b, s)
		}
		b.WriteString("<section class=\"tree-section\">\n")
		b.WriteString("<h2>Decoded Node Tree</h2>\n")
		b.WriteString("<div class=\"tree-container\">\n")
		f.renderNode(b, v.Node, 0)
		b.WriteString("</div>\n</section>\n")
	}

	b.WriteString("</main>\n")
	f.renderFooter(b)

	_, err := io.WriteString(w, b.String())
	return err
}

// FormatSummary writes an HTML report from a precomputed lens.Summary.
func (f *HTMLFormatter) FormatSummary(w io.Writer, s *lens.Summary) error {
	if s == nil {
		return fmt.Errorf("format: nil summary")
	}

	b := &strings.Builder{}
	f.renderHead(b, s.Kind)
	f.renderHeader(b, s.Kind)

	b.WriteString("<main>\n")
	f.renderSummary(b, s)
	b.WriteString("</main>\n")
	f.renderFooter(b)

	_, err := io.WriteString(w, b.String())
	return err
}

func (f *HTMLFormatter) renderHead(b *strings.Builder, subtitle string) {
	b.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n")
	b.WriteString("<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; img-src data:; style-src 'unsafe-inline'; script-src 'sha256-HKOVfWNTQ4YV7TBvRW9S7a6vpWyOcPjiSCGmkbQV1X0='; object-src 'none'; base-uri 'none'; form-action 'none'\">\n")
	fmt.Fprintf(b, "<title>%s - %s</title>\n", html.EscapeString(f.title), html.EscapeString(subtitle))
	b.WriteString("<style>\n")
	b.WriteString(htmlStyles)
	b.WriteString("</style>\n</head>\n<body>\n")
}

func (f *HTMLFormatter) renderHeader(b *strings.Builder, badgeText string) {
	b.WriteString("<header class=\"report-header\">\n")
	b.WriteString("<div class=\"header-title\">\n")
	fmt.Fprintf(b, "<h1>%s</h1>\n", html.EscapeString(f.title))
	b.WriteString("</div>\n")
	b.WriteString("<div class=\"header-controls\">\n")
	fmt.Fprintf(b, "<span class=\"badge-type\">%s</span>\n", html.EscapeString(badgeText))
	b.WriteString("<label class=\"theme-switch\" title=\"Toggle Dark/Light Mode\">\n")
	b.WriteString("<input type=\"checkbox\" id=\"theme-toggle\" aria-label=\"Toggle dark mode\">\n")
	b.WriteString("<span class=\"theme-slider\">\n")
	fmt.Fprintf(b, "<span class=\"theme-icon icon-sun\">%s</span>\n", svgSunIcon)
	fmt.Fprintf(b, "<span class=\"theme-icon icon-moon\">%s</span>\n", svgMoonIcon)
	b.WriteString("</span>\n</label>\n")
	b.WriteString("</div>\n")
	b.WriteString("</header>\n\n")
}

func (f *HTMLFormatter) renderFooter(b *strings.Builder) {
	b.WriteString("<footer>\n<p>Generated offline by <code>stellar-xdr-lens</code></p>\n</footer>\n")
	b.WriteString(htmlThemeScript)
	b.WriteString("\n</body>\n</html>\n")
}

func (f *HTMLFormatter) renderSummary(b *strings.Builder, s *lens.Summary) {
	b.WriteString("<section class=\"summary-section\">\n")
	b.WriteString("<h2>Transaction Overview</h2>\n")

	if s.Headline != "" {
		b.WriteString("<div class=\"headline-card\">\n")
		fmt.Fprintf(b, "<p class=\"headline\">%s</p>\n", html.EscapeString(s.Headline))
		b.WriteString("</div>\n")
	}

	b.WriteString("<div class=\"grid-details\">\n")
	if s.Outcome != nil {
		statusClass := "status-failed"
		statusText := "Failed"
		icon := svgCrossCircleIcon
		if s.Outcome.Success {
			statusClass = "status-success"
			statusText = "Succeeded"
			icon = svgCheckCircleIcon
		}
		b.WriteString("<div class=\"detail-card\">\n")
		b.WriteString("<span class=\"label\">Outcome</span>\n")
		fmt.Fprintf(b, "<span class=\"badge %s\">%s %s</span>\n", statusClass, icon, statusText)
		b.WriteString("</div>\n")

		b.WriteString("<div class=\"detail-card full-width\">\n")
		b.WriteString("<span class=\"label\">Result Reason</span>\n")
		fmt.Fprintf(b, "<span class=\"value\"><code>%s</code>: %s</span>\n",
			html.EscapeString(s.Outcome.Reason.Code),
			html.EscapeString(s.Outcome.Reason.Summary),
		)
		b.WriteString("</div>\n")
	}

	if s.Source != "" {
		b.WriteString("<div class=\"detail-card full-width\">\n")
		b.WriteString("<span class=\"label\">Source Account</span>\n")
		fmt.Fprintf(b, "<span class=\"value monospace syn-addr\">%s</span>\n", html.EscapeString(s.Source))
		b.WriteString("</div>\n")
	}

	if s.FeeBumpSource != "" {
		b.WriteString("<div class=\"detail-card full-width\">\n")
		b.WriteString("<span class=\"label\">Fee Bump Source</span>\n")
		fmt.Fprintf(b, "<span class=\"value monospace syn-addr\">%s</span>\n", html.EscapeString(s.FeeBumpSource))
		b.WriteString("</div>\n")
	}

	if s.Fee != 0 {
		b.WriteString("<div class=\"detail-card\">\n")
		b.WriteString("<span class=\"label\">Fee Bid</span>\n")
		fmt.Fprintf(b, "<span class=\"value syn-number\">%d stroops</span>\n", s.Fee)
		b.WriteString("</div>\n")
	}

	if s.FeeCharged != 0 {
		b.WriteString("<div class=\"detail-card\">\n")
		b.WriteString("<span class=\"label\">Fee Charged</span>\n")
		fmt.Fprintf(b, "<span class=\"value syn-number\">%d stroops</span>\n", s.FeeCharged)
		b.WriteString("</div>\n")
	}

	if s.SeqNum != 0 {
		b.WriteString("<div class=\"detail-card\">\n")
		b.WriteString("<span class=\"label\">Sequence Number</span>\n")
		fmt.Fprintf(b, "<span class=\"value syn-number\">%d</span>\n", s.SeqNum)
		b.WriteString("</div>\n")
	}

	if s.Memo != "" {
		b.WriteString("<div class=\"detail-card full-width\">\n")
		b.WriteString("<span class=\"label\">Memo</span>\n")
		fmt.Fprintf(b, "<span class=\"value syn-string\">%s</span>\n", html.EscapeString(s.Memo))
		b.WriteString("</div>\n")
	}

	b.WriteString("</div>\n") // grid-details

	if len(s.Preconds) > 0 {
		b.WriteString("<div class=\"preconds-card\">\n")
		b.WriteString("<h3>Preconditions</h3>\n<ul>\n")
		for _, pc := range s.Preconds {
			fmt.Fprintf(b, "<li>%s</li>\n", html.EscapeString(pc))
		}
		b.WriteString("</ul>\n</div>\n")
	}

	if len(s.Operations) > 0 {
		b.WriteString("<h3>Operations</h3>\n")
		b.WriteString("<div class=\"table-responsive\">\n")
		b.WriteString("<table class=\"ops-table\">\n")
		b.WriteString("<thead><tr><th>#</th><th>Type</th><th>Source</th><th>Details</th><th>Result</th></tr></thead>\n<tbody>\n")
		for _, op := range s.Operations {
			b.WriteString("<tr>\n")
			fmt.Fprintf(b, "<td>%d</td>\n", op.Index)
			fmt.Fprintf(b, "<td><code>%s</code></td>\n", html.EscapeString(op.Type))
			if op.Source != "" {
				fmt.Fprintf(b, "<td class=\"monospace syn-addr\">%s</td>\n", html.EscapeString(op.Source))
			} else {
				b.WriteString("<td><span class=\"dim\">(envelope)</span></td>\n")
			}
			fmt.Fprintf(b, "<td>%s</td>\n", html.EscapeString(op.Detail))
			if op.Result != nil {
				resClass := "op-fail"
				badge := svgCrossCircleIcon
				if op.Result.Success {
					resClass = "op-pass"
					badge = svgCheckCircleIcon
				}
				fmt.Fprintf(b, "<td class=\"%s\">%s <code>%s</code></td>\n",
					resClass, badge, html.EscapeString(op.Result.Code))
			} else {
				b.WriteString("<td><span class=\"dim\">-</span></td>\n")
			}
			b.WriteString("</tr>\n")
		}
		b.WriteString("</tbody>\n</table>\n</div>\n")
	}

	b.WriteString("</section>\n")
}

func (f *HTMLFormatter) renderNode(b *strings.Builder, n *lens.Node, depth int) {
	if n == nil {
		return
	}

	if len(n.Children) == 0 && (n.Kind == lens.KindScalar || n.Kind == lens.KindBytes) {
		b.WriteString("<div class=\"xdr-leaf\">\n")
		b.WriteString(svgLeafIcon)
		if n.Name != "" {
			fmt.Fprintf(b, "<span class=\"syn-key\">%s</span>: ", html.EscapeString(n.Name))
		}
		if n.TypeName != "" {
			fmt.Fprintf(b, "<span class=\"syn-type\">&lt;%s&gt;</span> ", html.EscapeString(n.TypeName))
		}
		b.WriteString(renderValueHTML(n.Value))
		if n.Note != "" {
			fmt.Fprintf(b, " <span class=\"syn-note\">/* %s */</span>", html.EscapeString(n.Note))
		}
		b.WriteString("\n</div>\n")
		return
	}

	// Collapsible pure CSS <details> / <summary> tree structure
	b.WriteString("<details class=\"xdr-node\" open>\n")
	b.WriteString("<summary class=\"xdr-summary\">\n")
	b.WriteString(svgChevronIcon)
	b.WriteString(svgFolderIcon)
	if n.Name != "" {
		fmt.Fprintf(b, "<span class=\"syn-key\">%s</span>", html.EscapeString(n.Name))
	} else if depth == 0 {
		b.WriteString("<span class=\"syn-key\">Root</span>")
	}
	if n.TypeName != "" {
		fmt.Fprintf(b, " <span class=\"syn-type\">&lt;%s&gt;</span>", html.EscapeString(n.TypeName))
	}
	if len(n.Children) > 0 {
		fmt.Fprintf(b, " <span class=\"node-badge\">%d items</span>", len(n.Children))
	}
	if n.Note != "" {
		fmt.Fprintf(b, " <span class=\"syn-note\">/* %s */</span>", html.EscapeString(n.Note))
	}
	b.WriteString("\n</summary>\n")

	b.WriteString("<div class=\"xdr-children\">\n")
	for _, child := range n.Children {
		f.renderNode(b, child, depth+1)
	}
	b.WriteString("</div>\n")
	b.WriteString("</details>\n")
}

func renderValueHTML(val any) string {
	if val == nil {
		return `<span class="syn-null">null</span>`
	}
	s := fmt.Sprintf("%v", val)
	escaped := html.EscapeString(s)

	if isStellarAddress(s) {
		return fmt.Sprintf(`<span class="syn-addr monospace" title="Stellar Address">%s</span>`, escaped)
	}
	if isHexString(s) {
		return fmt.Sprintf(`<span class="syn-hex monospace" title="Hex Data">%s</span>`, escaped)
	}
	switch val.(type) {
	case bool:
		return fmt.Sprintf(`<span class="syn-bool">%s</span>`, escaped)
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return fmt.Sprintf(`<span class="syn-number">%s</span>`, escaped)
	}
	if s == "true" || s == "false" {
		return fmt.Sprintf(`<span class="syn-bool">%s</span>`, escaped)
	}
	if isNumeric(s) {
		return fmt.Sprintf(`<span class="syn-number">%s</span>`, escaped)
	}
	return fmt.Sprintf(`<span class="syn-string">%s</span>`, escaped)
}

func isStellarAddress(s string) bool {
	if (len(s) == 56 && (s[0] == 'G' || s[0] == 'C' || s[0] == 'B')) ||
		(len(s) == 69 && s[0] == 'M') {
		for i := 0; i < len(s); i++ {
			c := s[i]
			if (c < 'A' || c > 'Z') && (c < '2' || c > '7') {
				return false
			}
		}
		return true
	}
	return false
}

func isHexString(s string) bool {
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		hexPart := s[2:]
		if len(hexPart) == 0 {
			return false
		}
		for i := 0; i < len(hexPart); i++ {
			c := hexPart[i]
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
				return false
			}
		}
		return true
	}
	if len(s) >= 8 && len(s)%2 == 0 {
		for i := 0; i < len(s); i++ {
			c := s[i]
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
				return false
			}
		}
		return true
	}
	return false
}

func isNumeric(s string) bool {
	if len(s) == 0 {
		return false
	}
	start := 0
	if s[0] == '-' || s[0] == '+' {
		start = 1
	}
	if start >= len(s) {
		return false
	}
	hasDot := false
	for i := start; i < len(s); i++ {
		if s[i] == '.' {
			if hasDot {
				return false
			}
			hasDot = true
			continue
		}
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// Inline SVGs for self-contained, zero-external-network offline rendering.
const (
	svgChevronIcon = `<svg class="svg-chevron" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="9 18 15 12 9 6"></polyline></svg>`

	svgFolderIcon = `<svg class="svg-icon icon-folder" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"></path></svg>`

	svgLeafIcon = `<svg class="svg-icon icon-leaf" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="4" y1="9" x2="20" y2="9"></line><line x1="4" y1="15" x2="20" y2="15"></line><line x1="10" y1="3" x2="8" y2="21"></line><line x1="16" y1="3" x2="14" y2="21"></line></svg>`

	svgSunIcon = `<svg class="svg-icon" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="5"></circle><line x1="12" y1="1" x2="12" y2="3"></line><line x1="12" y1="21" x2="12" y2="23"></line><line x1="4.22" y1="4.22" x2="5.64" y2="5.64"></line><line x1="18.36" y1="18.36" x2="19.78" y2="19.78"></line><line x1="1" y1="12" x2="3" y2="12"></line><line x1="21" y1="12" x2="23" y2="12"></line><line x1="4.22" y1="19.78" x2="5.64" y2="18.36"></line><line x1="18.36" y1="5.64" x2="19.78" y2="4.22"></line></svg>`

	svgMoonIcon = `<svg class="svg-icon" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"></path></svg>`

	svgCheckCircleIcon = `<svg class="svg-icon icon-pass" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M22 11.08V12a10 10 0 1 1-5.93-9.14"></path><polyline points="22 4 12 14.01 9 11.01"></polyline></svg>`

	svgCrossCircleIcon = `<svg class="svg-icon icon-fail" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"></circle><line x1="15" y1="9" x2="9" y2="15"></line><line x1="9" y1="9" x2="15" y2="15"></line></svg>`
)

const htmlStyles = `
:root {
	--bg-body: #f6f8fa;
	--bg-card: #ffffff;
	--bg-subtle: #f8f9fa;
	--text-primary: #1f2328;
	--text-secondary: #656d76;
	--border-color: #d0d7de;
	--border-subtle: #eaecef;
	--accent-color: #0969da;
	--syn-key: #0550ae;
	--syn-type: #8250df;
	--syn-val: #1a7f37;
	--syn-addr: #0969da;
	--syn-hex: #953800;
	--syn-bool: #cf222e;
	--syn-number: #0550ae;
	--syn-string: #0a3069;
	--syn-null: #8c959f;
	--syn-note: #6e7781;
	--badge-bg: #24292e;
	--badge-text: #ffffff;
	--status-pass-bg: #dafbe1;
	--status-pass-text: #1a7f37;
	--status-fail-bg: #ffebe9;
	--status-fail-text: #cf222e;
	--card-shadow: 0 1px 3px rgba(0,0,0,0.06);
	--toggle-bg: #d0d7de;
}

[data-theme="dark"], body:has(#theme-toggle:checked) {
	--bg-body: #0d1117;
	--bg-card: #161b22;
	--bg-subtle: #21262d;
	--text-primary: #e6edf3;
	--text-secondary: #8b949e;
	--border-color: #30363d;
	--border-subtle: #21262d;
	--accent-color: #2f81f7;
	--syn-key: #79c0ff;
	--syn-type: #d2a8ff;
	--syn-val: #7ee787;
	--syn-addr: #58a6ff;
	--syn-hex: #ffa657;
	--syn-bool: #ff7b72;
	--syn-number: #79c0ff;
	--syn-string: #a5d6ff;
	--syn-null: #6e7681;
	--syn-note: #8b949e;
	--badge-bg: #30363d;
	--badge-text: #e6edf3;
	--status-pass-bg: #1f4728;
	--status-pass-text: #3fb950;
	--status-fail-bg: #4e191d;
	--status-fail-text: #f85149;
	--card-shadow: 0 1px 3px rgba(0,0,0,0.3);
	--toggle-bg: #30363d;
}

@media (prefers-color-scheme: dark) {
	:root:not([data-theme="light"]) {
		--bg-body: #0d1117;
		--bg-card: #161b22;
		--bg-subtle: #21262d;
		--text-primary: #e6edf3;
		--text-secondary: #8b949e;
		--border-color: #30363d;
		--border-subtle: #21262d;
		--accent-color: #2f81f7;
		--syn-key: #79c0ff;
		--syn-type: #d2a8ff;
		--syn-val: #7ee787;
		--syn-addr: #58a6ff;
		--syn-hex: #ffa657;
		--syn-bool: #ff7b72;
		--syn-number: #79c0ff;
		--syn-string: #a5d6ff;
		--syn-null: #6e7681;
		--syn-note: #8b949e;
		--badge-bg: #30363d;
		--badge-text: #e6edf3;
		--status-pass-bg: #1f4728;
		--status-pass-text: #3fb950;
		--status-fail-bg: #4e191d;
		--status-fail-text: #f85149;
		--card-shadow: 0 1px 3px rgba(0,0,0,0.3);
		--toggle-bg: #30363d;
	}
}

body {
	font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
	line-height: 1.6;
	color: var(--text-primary);
	background-color: var(--bg-body);
	margin: 0;
	padding: 24px;
	transition: background-color 0.2s, color 0.2s;
}

main {
	max-width: 1100px;
	margin: 0 auto;
}

header.report-header {
	max-width: 1100px;
	margin: 0 auto 24px auto;
	padding-bottom: 16px;
	border-bottom: 2px solid var(--border-color);
	display: flex;
	align-items: center;
	justify-content: space-between;
}

header h1 {
	margin: 0;
	font-size: 1.8rem;
	color: var(--accent-color);
}

.header-controls {
	display: flex;
	align-items: center;
	gap: 16px;
}

.badge-type {
	background-color: var(--badge-bg);
	color: var(--badge-text);
	font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, monospace;
	font-size: 0.9rem;
	padding: 4px 10px;
	border-radius: 6px;
	font-weight: 600;
}

.theme-switch {
	position: relative;
	display: inline-flex;
	align-items: center;
	cursor: pointer;
}

.theme-switch input {
	position: absolute;
	opacity: 0;
	width: 0;
	height: 0;
}

.theme-slider {
	display: flex;
	align-items: center;
	justify-content: space-between;
	width: 48px;
	height: 24px;
	background-color: var(--toggle-bg);
	border-radius: 12px;
	padding: 2px 4px;
	box-sizing: border-box;
	transition: background-color 0.2s;
}

.theme-icon {
	display: inline-flex;
	align-items: center;
	justify-content: center;
	color: var(--text-secondary);
}

section {
	background: var(--bg-card);
	border-radius: 8px;
	border: 1px solid var(--border-color);
	padding: 24px;
	margin-bottom: 24px;
	box-shadow: var(--card-shadow);
}

h2 {
	margin-top: 0;
	margin-bottom: 16px;
	font-size: 1.4rem;
	border-bottom: 1px solid var(--border-subtle);
	padding-bottom: 8px;
}

h3 {
	margin-top: 20px;
	margin-bottom: 12px;
	font-size: 1.1rem;
}

.multi-value-header {
	margin-top: 24px;
	margin-bottom: 8px;
}

.headline-card {
	background: var(--bg-subtle);
	border-left: 4px solid var(--accent-color);
	padding: 12px 16px;
	border-radius: 4px;
	margin-bottom: 16px;
}

p.headline {
	margin: 0;
	font-weight: 500;
}

.grid-details {
	display: grid;
	grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
	gap: 12px;
	margin-bottom: 16px;
}

.detail-card {
	background: var(--bg-subtle);
	border: 1px solid var(--border-subtle);
	padding: 10px 14px;
	border-radius: 6px;
	display: flex;
	flex-direction: column;
}

.detail-card.full-width {
	grid-column: 1 / -1;
}

.detail-card .label {
	font-size: 0.75rem;
	text-transform: uppercase;
	color: var(--text-secondary);
	font-weight: 600;
	margin-bottom: 4px;
}

.detail-card .value {
	font-size: 0.95rem;
	word-break: break-all;
}

.monospace {
	font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, monospace;
}

.badge {
	display: inline-flex;
	align-items: center;
	gap: 4px;
	padding: 2px 8px;
	border-radius: 4px;
	font-weight: 600;
	font-size: 0.85rem;
	width: fit-content;
}

.status-success {
	background-color: var(--status-pass-bg);
	color: var(--status-pass-text);
}

.status-failed {
	background-color: var(--status-fail-bg);
	color: var(--status-fail-text);
}

.table-responsive {
	overflow-x: auto;
}

table.ops-table {
	width: 100%;
	border-collapse: collapse;
	margin-top: 8px;
	font-size: 0.9rem;
}

table.ops-table th, table.ops-table td {
	border: 1px solid var(--border-color);
	padding: 8px 12px;
	text-align: left;
}

table.ops-table th {
	background-color: var(--bg-subtle);
	font-weight: 600;
}

.op-pass {
	color: var(--status-pass-text);
	font-weight: 600;
}

.op-fail {
	color: var(--status-fail-text);
	font-weight: 600;
}

.dim {
	color: var(--text-secondary);
}

.preconds-card {
	background: var(--bg-subtle);
	border: 1px solid var(--border-color);
	border-radius: 6px;
	padding: 12px 16px;
	margin-bottom: 16px;
}

.preconds-card ul {
	margin: 0;
	padding-left: 20px;
}

.tree-container {
	font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, monospace;
	font-size: 0.85rem;
	background: var(--bg-subtle);
	border: 1px solid var(--border-color);
	border-radius: 6px;
	padding: 16px;
	overflow-x: auto;
}

details.xdr-node {
	margin: 2px 0;
}

summary.xdr-summary {
	display: flex;
	align-items: center;
	gap: 6px;
	padding: 4px 6px;
	border-radius: 4px;
	cursor: pointer;
	user-select: none;
	list-style: none;
}

summary.xdr-summary::-webkit-details-marker {
	display: none;
}

summary.xdr-summary:hover {
	background-color: var(--border-subtle);
}

.svg-chevron {
	transition: transform 0.15s ease-in-out;
	flex-shrink: 0;
	color: var(--text-secondary);
}

details[open] > summary.xdr-summary > .svg-chevron {
	transform: rotate(90deg);
}

.svg-icon {
	flex-shrink: 0;
}

.icon-folder {
	color: var(--syn-key);
}

.icon-leaf {
	color: var(--text-secondary);
}

.xdr-children {
	margin-left: 18px;
	padding-left: 8px;
	border-left: 1px dashed var(--border-color);
}

.xdr-leaf {
	display: flex;
	align-items: center;
	gap: 6px;
	padding: 3px 6px;
	margin-left: 18px;
	border-radius: 4px;
}

.xdr-leaf:hover {
	background-color: var(--border-subtle);
}

.node-badge {
	background-color: var(--border-subtle);
	color: var(--text-secondary);
	font-size: 0.75rem;
	padding: 1px 6px;
	border-radius: 10px;
	font-weight: 500;
}

.syn-key {
	color: var(--syn-key);
	font-weight: 600;
}

.syn-type {
	color: var(--syn-type);
}

.syn-addr {
	color: var(--syn-addr);
	font-weight: 500;
}

.syn-hex {
	color: var(--syn-hex);
	font-weight: 500;
}

.syn-number {
	color: var(--syn-number);
}

.syn-string {
	color: var(--syn-string);
}

.syn-bool {
	color: var(--syn-bool);
	font-weight: 600;
}

.syn-null {
	color: var(--syn-null);
	font-style: italic;
}

.syn-note {
	color: var(--syn-note);
	font-style: italic;
}

footer {
	text-align: center;
	color: var(--text-secondary);
	font-size: 0.85rem;
	margin-top: 32px;
}
`

const htmlThemeScript = `<script>
(function(){
	try {
		var t = document.getElementById('theme-toggle');
		if (!t) return;
		var saved = localStorage.getItem('stellar-xdr-lens-theme');
		if (saved === 'dark' || (!saved && window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches)) {
			t.checked = true;
			document.documentElement.setAttribute('data-theme', 'dark');
		}
		t.addEventListener('change', function() {
			var mode = t.checked ? 'dark' : 'light';
			document.documentElement.setAttribute('data-theme', mode);
			localStorage.setItem('stellar-xdr-lens-theme', mode);
		});
	} catch(e) {}
})();
</script>`

func (f *HTMLFormatter) formatInteractive(w io.Writer, v *lens.Value) error {
	var summary *lens.Summary
	if s, err := lens.Explain(v); err == nil {
		summary = s
	}

	b := &strings.Builder{}
	b.WriteString("<!DOCTYPE html>\n<html lang=\"en\" data-theme=\"light\">\n<head>\n")
	b.WriteString("<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	fmt.Fprintf(b, "<title>%s - %s</title>\n", html.EscapeString(f.title), html.EscapeString(v.Type))
	b.WriteString("<style>\n")
	b.WriteString(htmlStyles)
	b.WriteString(htmlInteractiveStyles)
	b.WriteString("</style>\n</head>\n<body>\n")

	b.WriteString("<header class=\"report-header\">\n")
	b.WriteString("<div class=\"header-left\">\n")
	fmt.Fprintf(b, "<h1>%s</h1>\n", html.EscapeString(f.title))
	fmt.Fprintf(b, "<div class=\"badge-type\">%s</div>\n", html.EscapeString(v.Type))
	b.WriteString("</div>\n")
	b.WriteString("<button id=\"theme-toggle\" class=\"toolbar-btn\" type=\"button\" title=\"Toggle dark/light theme\">Dark Theme</button>\n")
	b.WriteString("</header>\n\n<main>\n")

	if summary != nil {
		f.renderSummary(b, summary)
	}

	b.WriteString("<section class=\"tree-section interactive-section\">\n")
	b.WriteString("<div class=\"interactive-toolbar\">\n")
	b.WriteString("<div class=\"search-box\">\n")
	b.WriteString("<input id=\"search-input\" type=\"search\" placeholder=\"Search keys, types, or values... (/)\" autocomplete=\"off\" spellcheck=\"false\">\n")
	b.WriteString("<span id=\"search-count\" class=\"search-count\"></span>\n")
	b.WriteString("<button id=\"search-prev\" class=\"toolbar-btn\" type=\"button\" title=\"Previous match (Shift+Enter)\">&#x2191;</button>\n")
	b.WriteString("<button id=\"search-next\" class=\"toolbar-btn\" type=\"button\" title=\"Next match (Enter)\">&#x2193;</button>\n")
	b.WriteString("</div>\n")
	b.WriteString("<div class=\"toolbar-actions\">\n")
	b.WriteString("<button id=\"expand-all\" class=\"toolbar-btn\" type=\"button\">Expand All</button>\n")
	b.WriteString("<button id=\"collapse-all\" class=\"toolbar-btn\" type=\"button\">Collapse All</button>\n")
	b.WriteString("</div>\n")
	b.WriteString("</div>\n")

	b.WriteString("<nav id=\"breadcrumb\" class=\"breadcrumb\" aria-label=\"Current node path\">\n")
	fmt.Fprintf(b, "<span class=\"crumb\" data-target-path=\"\">%s</span>\n", html.EscapeString(v.Type))
	b.WriteString("</nav>\n")

	b.WriteString("<div class=\"kbd-hint\">Keys: <kbd>j</kbd>/<kbd>k</kbd> navigate &middot; <kbd>Enter</kbd> expand/collapse &middot; <kbd>/</kbd> search &middot; <kbd>p</kbd> copy path &middot; <kbd>c</kbd> copy value</div>\n")

	b.WriteString("<div id=\"tree-root\" class=\"tree-container interactive-tree\" role=\"tree\">\n")
	f.renderInteractiveNode(b, v.Node, "", 0)
	b.WriteString("</div>\n</section>\n")

	b.WriteString("</main>\n")
	b.WriteString("<div id=\"copy-toast\" class=\"copy-toast\" aria-live=\"polite\"></div>\n")
	b.WriteString("<footer>\n<p>Generated offline by <code>stellar-xdr-lens</code></p>\n</footer>\n")
	b.WriteString("<script>\n")
	b.WriteString(htmlInteractiveScript)
	b.WriteString("</script>\n</body>\n</html>\n")

	_, err := io.WriteString(w, b.String())
	return err
}

func (f *HTMLFormatter) renderInteractiveNode(b *strings.Builder, n *lens.Node, path string, depth int) {
	if n == nil {
		return
	}

	isBranch := n.Kind != lens.KindScalar && len(n.Children) > 0
	valStr := ""
	if n.Kind == lens.KindScalar && n.Value != nil {
		valStr = fmt.Sprintf("%v", n.Value)
	}

	stateClass := "tree-node"
	if isBranch {
		stateClass += " is-branch"
		if depth >= 2 {
			stateClass += " is-collapsed"
		}
	}

	fmt.Fprintf(b, "<div class=\"%s\" data-path=\"%s\" data-value=\"%s\" data-note=\"%s\" role=\"treeitem\" aria-expanded=\"%t\">\n",
		stateClass,
		html.EscapeString(path),
		html.EscapeString(valStr),
		html.EscapeString(n.Note),
		isBranch && depth < 2,
	)

	b.WriteString("<div class=\"tree-row\" tabindex=\"-1\">\n")
	if isBranch {
		b.WriteString("<span class=\"toggle-icon\" aria-hidden=\"true\"></span>")
	} else {
		b.WriteString("<span class=\"toggle-spacer\" aria-hidden=\"true\"></span>")
	}

	if n.Name != "" {
		fmt.Fprintf(b, "<span class=\"node-key searchable\">%s</span><span class=\"node-sep\">: </span>", html.EscapeString(n.Name))
	}
	if n.TypeName != "" {
		fmt.Fprintf(b, "<span class=\"node-type searchable\">&lt;%s&gt;</span> ", html.EscapeString(n.TypeName))
	}

	switch n.Kind {
	case lens.KindScalar:
		fmt.Fprintf(b, "<span class=\"node-val searchable\">%s</span>", html.EscapeString(valStr))
		if n.Note != "" {
			fmt.Fprintf(b, " <span class=\"node-note searchable\">/* %s */</span>", html.EscapeString(n.Note))
		}
	case lens.KindList:
		fmt.Fprintf(b, "<span class=\"node-count\">[%d items]</span>", len(n.Children))
	default:
		fmt.Fprintf(b, "<span class=\"node-count\">{%d fields}</span>", len(n.Children))
	}

	b.WriteString("<span class=\"row-actions\">")
	b.WriteString("<button class=\"copy-btn copy-path-btn\" type=\"button\" title=\"Copy path\">path</button>")
	if n.Kind == lens.KindScalar {
		b.WriteString("<button class=\"copy-btn copy-val-btn\" type=\"button\" title=\"Copy value\">copy</button>")
	}
	b.WriteString("</span>\n")
	b.WriteString("</div>\n")

	if isBranch {
		b.WriteString("<div class=\"tree-children\" role=\"group\">\n")
		for i, child := range n.Children {
			childPath := buildInteractiveChildPath(path, n.Kind, child, i)
			f.renderInteractiveNode(b, child, childPath, depth+1)
		}
		b.WriteString("</div>\n")
	}

	b.WriteString("</div>\n")
}

func buildInteractiveChildPath(parentPath string, parentKind lens.Kind, child *lens.Node, idx int) string {
	if parentKind == lens.KindList {
		return fmt.Sprintf("%s[%d]", parentPath, idx)
	}
	name := child.Name
	if name == "" {
		name = fmt.Sprintf("[%d]", idx)
	}
	if parentPath == "" {
		return name
	}
	return parentPath + "." + name
}

const htmlInteractiveStyles = `
:root {
	--bg: #f6f8fa;
	--surface: #ffffff;
	--surface-alt: #fafbfc;
	--border: #e1e4e8;
	--text: #24292e;
	--text-muted: #586069;
	--accent: #0366d6;
	--key: #005cc5;
	--type: #6f42c1;
	--val: #22863a;
	--note: #6a737d;
	--hover: #eef4fc;
	--selected: #dbeafe;
	--selected-border: #2563eb;
	--mark-bg: #fff3a3;
	--mark-fg: #111827;
	--mark-active-bg: #f59e0b;
	--btn-bg: #f3f4f6;
	--btn-hover: #e5e7eb;
}
[data-theme="dark"] {
	--bg: #0d1117;
	--surface: #161b22;
	--surface-alt: #1c2128;
	--border: #30363d;
	--text: #e6edf3;
	--text-muted: #8b949e;
	--accent: #58a6ff;
	--key: #79c0ff;
	--type: #d2a8ff;
	--val: #7ee787;
	--note: #8b949e;
	--hover: #21262d;
	--selected: #1f3a5f;
	--selected-border: #58a6ff;
	--mark-bg: #6e4e00;
	--mark-fg: #fef08a;
	--mark-active-bg: #d97706;
	--btn-bg: #21262d;
	--btn-hover: #30363d;
}
body {
	background-color: var(--bg);
	color: var(--text);
	transition: background-color 0.15s ease, color 0.15s ease;
}
header.report-header {
	border-bottom-color: var(--border);
	gap: 12px;
	flex-wrap: wrap;
}
.header-left {
	display: flex;
	align-items: center;
	gap: 12px;
	flex-wrap: wrap;
}
header h1 {
	color: var(--accent);
}
section {
	background: var(--surface);
	border-color: var(--border);
}
h2 {
	border-bottom-color: var(--border);
}
.detail-card, .preconds-card, table.ops-table th {
	background: var(--surface-alt);
	border-color: var(--border);
}
.detail-card .label, .dim, footer {
	color: var(--text-muted);
}
table.ops-table th, table.ops-table td {
	border-color: var(--border);
}
.interactive-toolbar {
	display: flex;
	flex-wrap: wrap;
	gap: 10px;
	align-items: center;
	justify-content: space-between;
	margin-bottom: 12px;
	position: sticky;
	top: 0;
	z-index: 10;
	background: var(--surface);
	padding: 8px 0;
	border-bottom: 1px solid var(--border);
}
.search-box {
	display: flex;
	align-items: center;
	gap: 6px;
	flex: 1;
	min-width: 240px;
}
#search-input {
	flex: 1;
	padding: 6px 10px;
	border: 1px solid var(--border);
	border-radius: 6px;
	background: var(--surface-alt);
	color: var(--text);
	font-size: 0.9rem;
}
#search-input:focus {
	outline: 2px solid var(--accent);
	border-color: var(--accent);
}
.search-count {
	font-size: 0.8rem;
	color: var(--text-muted);
	min-width: 64px;
	text-align: center;
}
.toolbar-actions {
	display: flex;
	gap: 6px;
}
.toolbar-btn {
	padding: 6px 12px;
	border: 1px solid var(--border);
	border-radius: 6px;
	background: var(--btn-bg);
	color: var(--text);
	font-size: 0.85rem;
	cursor: pointer;
	font-weight: 500;
}
.toolbar-btn:hover {
	background: var(--btn-hover);
}
.breadcrumb {
	display: flex;
	flex-wrap: wrap;
	align-items: center;
	gap: 4px;
	padding: 8px 12px;
	margin-bottom: 8px;
	background: var(--surface-alt);
	border: 1px solid var(--border);
	border-radius: 6px;
	font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, monospace;
	font-size: 0.82rem;
}
.crumb {
	cursor: pointer;
	color: var(--accent);
	padding: 1px 4px;
	border-radius: 3px;
}
.crumb:hover {
	background: var(--hover);
	text-decoration: underline;
}
.crumb-sep {
	color: var(--text-muted);
}
.kbd-hint {
	font-size: 0.78rem;
	color: var(--text-muted);
	margin-bottom: 10px;
}
.kbd-hint kbd {
	background: var(--btn-bg);
	border: 1px solid var(--border);
	border-radius: 3px;
	padding: 1px 5px;
	font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
	font-size: 0.75rem;
}
.interactive-tree {
	background: var(--surface-alt);
	border-color: var(--border);
	padding: 12px;
}
.tree-row {
	display: flex;
	align-items: baseline;
	flex-wrap: wrap;
	gap: 4px;
	padding: 3px 6px;
	border-radius: 4px;
	cursor: pointer;
	border: 1px solid transparent;
	position: relative;
}
.tree-row:hover {
	background: var(--hover);
}
.tree-row.is-selected {
	background: var(--selected);
	border-color: var(--selected-border);
	outline: none;
}
.tree-children {
	margin-left: 18px;
	border-left: 1px dashed var(--border);
	padding-left: 8px;
}
.tree-node.is-collapsed > .tree-children {
	display: none;
}
.toggle-icon {
	display: inline-block;
	width: 14px;
	font-size: 0.72rem;
	color: var(--text-muted);
	user-select: none;
}
.tree-node.is-branch > .tree-row > .toggle-icon::before {
	content: "\25BC";
}
.tree-node.is-branch.is-collapsed > .tree-row > .toggle-icon::before {
	content: "\25B6";
}
.toggle-spacer {
	display: inline-block;
	width: 14px;
}
.node-key { color: var(--key); }
.node-type { color: var(--type); }
.node-val { color: var(--val); }
.node-note { color: var(--note); }
.node-count {
	color: var(--text-muted);
	font-size: 0.8rem;
}
.row-actions {
	margin-left: auto;
	display: inline-flex;
	gap: 4px;
	opacity: 0;
	transition: opacity 0.1s ease;
}
.tree-row:hover .row-actions,
.tree-row.is-selected .row-actions {
	opacity: 1;
}
.copy-btn {
	border: 1px solid var(--border);
	background: var(--surface);
	color: var(--text-muted);
	border-radius: 3px;
	font-size: 0.72rem;
	padding: 1px 6px;
	cursor: pointer;
}
.copy-btn:hover {
	color: var(--text);
	background: var(--btn-hover);
}
mark.search-hit {
	background: var(--mark-bg);
	color: var(--mark-fg);
	padding: 0 2px;
	border-radius: 2px;
}
mark.search-hit.active-hit {
	background: var(--mark-active-bg);
	color: #ffffff;
}
.copy-toast {
	position: fixed;
	bottom: 20px;
	right: 20px;
	background: #24292e;
	color: #ffffff;
	padding: 8px 14px;
	border-radius: 6px;
	font-size: 0.85rem;
	opacity: 0;
	pointer-events: none;
	transition: opacity 0.2s ease;
	z-index: 100;
}
.copy-toast.visible {
	opacity: 1;
}
`

const htmlInteractiveScript = `
(function() {
	const rootEl = document.getElementById("tree-root");
	const searchInput = document.getElementById("search-input");
	const searchCount = document.getElementById("search-count");
	const searchPrev = document.getElementById("search-prev");
	const searchNext = document.getElementById("search-next");
	const expandAllBtn = document.getElementById("expand-all");
	const collapseAllBtn = document.getElementById("collapse-all");
	const themeToggle = document.getElementById("theme-toggle");
	const breadcrumbEl = document.getElementById("breadcrumb");
	const toastEl = document.getElementById("copy-toast");

	let selectedNode = rootEl.querySelector(".tree-node");
	let matches = [];
	let activeMatchIdx = -1;
	let toastTimer = null;

	// Store original text of searchable spans for clean highlight resets.
	rootEl.querySelectorAll(".searchable").forEach(function(el) {
		el.dataset.orig = el.textContent;
	});

	function showToast(msg) {
		toastEl.textContent = msg;
		toastEl.classList.add("visible");
		clearTimeout(toastTimer);
		toastTimer = setTimeout(function() {
			toastEl.classList.remove("visible");
		}, 1600);
	}

	function copyText(text, label) {
		if (navigator.clipboard && navigator.clipboard.writeText) {
			navigator.clipboard.writeText(text).then(function() {
				showToast("Copied " + label);
			}, function() {
				fallbackCopy(text, label);
			});
		} else {
			fallbackCopy(text, label);
		}
	}

	function fallbackCopy(text, label) {
		const ta = document.createElement("textarea");
		ta.value = text;
		ta.style.position = "fixed";
		ta.style.opacity = "0";
		document.body.appendChild(ta);
		ta.select();
		try {
			document.execCommand("copy");
			showToast("Copied " + label);
		} catch (e) {
			showToast("Copy failed");
		}
		document.body.removeChild(ta);
	}

	function setCollapsed(node, collapsed) {
		if (!node || !node.classList.contains("is-branch")) return;
		node.classList.toggle("is-collapsed", collapsed);
		node.setAttribute("aria-expanded", String(!collapsed));
	}

	function expandAncestors(node) {
		let cur = node ? node.parentElement : null;
		while (cur && cur !== rootEl) {
			if (cur.classList.contains("tree-node")) {
				setCollapsed(cur, false);
			}
			cur = cur.parentElement;
		}
	}

	function updateBreadcrumb(node) {
		breadcrumbEl.innerHTML = "";
		const trail = [];
		let cur = node;
		while (cur && cur !== rootEl) {
			if (cur.classList.contains("tree-node")) {
				trail.unshift(cur);
			}
			cur = cur.parentElement;
		}
		trail.forEach(function(item, idx) {
			if (idx > 0) {
				const sep = document.createElement("span");
				sep.className = "crumb-sep";
				sep.textContent = " / ";
				breadcrumbEl.appendChild(sep);
			}
			const span = document.createElement("span");
			span.className = "crumb";
			const path = item.dataset.path || "";
			const keyEl = item.querySelector(":scope > .tree-row > .node-key");
			const typeEl = item.querySelector(":scope > .tree-row > .node-type");
			span.textContent = keyEl ? keyEl.dataset.orig : (path || (typeEl ? typeEl.dataset.orig : "root"));
			span.title = path || "root";
			span.addEventListener("click", function() {
				expandAncestors(item);
				selectNode(item, true);
			});
			breadcrumbEl.appendChild(span);
		});
	}

	function selectNode(node, scroll) {
		if (!node) return;
		if (selectedNode) {
			const prevRow = selectedNode.querySelector(":scope > .tree-row");
			if (prevRow) prevRow.classList.remove("is-selected");
		}
		selectedNode = node;
		const row = node.querySelector(":scope > .tree-row");
		if (row) {
			row.classList.add("is-selected");
			if (scroll) {
				row.scrollIntoView({ block: "nearest" });
			}
		}
		updateBreadcrumb(node);
	}

	function visibleNodes() {
		const all = Array.from(rootEl.querySelectorAll(".tree-node"));
		return all.filter(function(n) {
			return n.offsetParent !== null;
		});
	}

	rootEl.addEventListener("click", function(e) {
		const pathBtn = e.target.closest(".copy-path-btn");
		if (pathBtn) {
			e.stopPropagation();
			const node = pathBtn.closest(".tree-node");
			copyText(node.dataset.path || "", "path");
			return;
		}
		const valBtn = e.target.closest(".copy-val-btn");
		if (valBtn) {
			e.stopPropagation();
			const node = valBtn.closest(".tree-node");
			copyText(node.dataset.value || "", "value");
			return;
		}
		const row = e.target.closest(".tree-row");
		if (!row) return;
		const node = row.closest(".tree-node");
		selectNode(node, false);
		if (node.classList.contains("is-branch")) {
			setCollapsed(node, !node.classList.contains("is-collapsed"));
		}
	});

	expandAllBtn.addEventListener("click", function() {
		rootEl.querySelectorAll(".tree-node.is-branch").forEach(function(n) {
			setCollapsed(n, false);
		});
	});

	collapseAllBtn.addEventListener("click", function() {
		rootEl.querySelectorAll(".tree-node.is-branch").forEach(function(n, idx) {
			setCollapsed(n, idx > 0);
		});
	});

	function escapeHTML(str) {
		return str.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
	}

	function runSearch() {
		const q = searchInput.value.trim();
		matches = [];
		activeMatchIdx = -1;

		rootEl.querySelectorAll(".searchable").forEach(function(el) {
			el.textContent = el.dataset.orig;
		});

		if (!q) {
			searchCount.textContent = "";
			return;
		}

		const lowerQ = q.toLowerCase();
		rootEl.querySelectorAll(".searchable").forEach(function(el) {
			const orig = el.dataset.orig || "";
			const lower = orig.toLowerCase();
			let pos = lower.indexOf(lowerQ);
			if (pos === -1) return;

			let htmlOut = "";
			let last = 0;
			while (pos !== -1) {
				htmlOut += escapeHTML(orig.slice(last, pos));
				htmlOut += '<mark class="search-hit">' + escapeHTML(orig.slice(pos, pos + q.length)) + "</mark>";
				last = pos + q.length;
				pos = lower.indexOf(lowerQ, last);
			}
			htmlOut += escapeHTML(orig.slice(last));
			el.innerHTML = htmlOut;

			const node = el.closest(".tree-node");
			expandAncestors(node);
			el.querySelectorAll("mark.search-hit").forEach(function(m) {
				matches.push({ mark: m, node: node });
			});
		});

		if (matches.length > 0) {
			jumpToMatch(0);
		} else {
			searchCount.textContent = "0 matches";
		}
	}

	function jumpToMatch(idx) {
		if (matches.length === 0) return;
		if (activeMatchIdx >= 0 && matches[activeMatchIdx]) {
			matches[activeMatchIdx].mark.classList.remove("active-hit");
		}
		activeMatchIdx = ((idx % matches.length) + matches.length) % matches.length;
		const target = matches[activeMatchIdx];
		target.mark.classList.add("active-hit");
		expandAncestors(target.node);
		selectNode(target.node, true);
		searchCount.textContent = (activeMatchIdx + 1) + " / " + matches.length;
	}

	searchInput.addEventListener("input", runSearch);
	searchInput.addEventListener("keydown", function(e) {
		if (e.key === "Enter") {
			e.preventDefault();
			jumpToMatch(activeMatchIdx + (e.shiftKey ? -1 : 1));
		} else if (e.key === "Escape") {
			searchInput.value = "";
			runSearch();
			searchInput.blur();
		}
	});
	searchPrev.addEventListener("click", function() { jumpToMatch(activeMatchIdx - 1); });
	searchNext.addEventListener("click", function() { jumpToMatch(activeMatchIdx + 1); });

	document.addEventListener("keydown", function(e) {
		if (document.activeElement === searchInput) return;
		if (e.metaKey || e.ctrlKey || e.altKey) return;

		if (e.key === "/") {
			e.preventDefault();
			searchInput.focus();
			searchInput.select();
			return;
		}

		const nodes = visibleNodes();
		if (nodes.length === 0) return;
		const curIdx = Math.max(0, nodes.indexOf(selectedNode));

		if (e.key === "j" || e.key === "ArrowDown") {
			e.preventDefault();
			selectNode(nodes[Math.min(nodes.length - 1, curIdx + 1)], true);
		} else if (e.key === "k" || e.key === "ArrowUp") {
			e.preventDefault();
			selectNode(nodes[Math.max(0, curIdx - 1)], true);
		} else if (e.key === "Enter" || e.key === " ") {
			e.preventDefault();
			if (selectedNode && selectedNode.classList.contains("is-branch")) {
				setCollapsed(selectedNode, !selectedNode.classList.contains("is-collapsed"));
			}
		} else if (e.key === "ArrowRight") {
			e.preventDefault();
			if (selectedNode && selectedNode.classList.contains("is-branch")) {
				setCollapsed(selectedNode, false);
			}
		} else if (e.key === "ArrowLeft") {
			e.preventDefault();
			if (selectedNode && selectedNode.classList.contains("is-branch") && !selectedNode.classList.contains("is-collapsed")) {
				setCollapsed(selectedNode, true);
			} else if (selectedNode && selectedNode.parentElement) {
				const parentNode = selectedNode.parentElement.closest(".tree-node");
				if (parentNode) selectNode(parentNode, true);
			}
		} else if (e.key === "p" && selectedNode) {
			e.preventDefault();
			copyText(selectedNode.dataset.path || "", "path");
		} else if (e.key === "c" && selectedNode) {
			e.preventDefault();
			copyText(selectedNode.dataset.value || "", "value");
		}
	});

	function applyTheme(theme) {
		document.documentElement.setAttribute("data-theme", theme);
		themeToggle.textContent = theme === "dark" ? "Light Theme" : "Dark Theme";
	}
	if (window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches) {
		applyTheme("dark");
	}
	themeToggle.addEventListener("click", function() {
		const cur = document.documentElement.getAttribute("data-theme");
		applyTheme(cur === "dark" ? "light" : "dark");
	});

	if (selectedNode) {
		selectNode(selectedNode, false);
	}
})();
`
