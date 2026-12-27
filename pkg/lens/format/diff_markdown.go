package format

import (
	"fmt"
	"io"
	"strings"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// defaultDiffMarkdownLimit caps the number of rows in a Markdown diff so a
// large value does not produce a comment too large for a pull request.
const defaultDiffMarkdownLimit = 100

// DiffMarkdownFormatter renders a lens.DiffResult as GitHub-flavored Markdown
// suitable for a pull request comment.
type DiffMarkdownFormatter struct {
	maxChanges int
}

// DiffMarkdownOption configures a DiffMarkdownFormatter.
type DiffMarkdownOption func(*DiffMarkdownFormatter)

// WithDiffMarkdownMaxChanges caps the number of rendered change rows. A
// non-positive value renders every change.
func WithDiffMarkdownMaxChanges(n int) DiffMarkdownOption {
	return func(f *DiffMarkdownFormatter) { f.maxChanges = n }
}

// NewDiffMarkdownFormatter returns a DiffMarkdownFormatter.
func NewDiffMarkdownFormatter(opts ...DiffMarkdownOption) *DiffMarkdownFormatter {
	f := &DiffMarkdownFormatter{maxChanges: defaultDiffMarkdownLimit}
	for _, opt := range opts {
		opt(f)
	}
	return f
}

// Format writes a collapsible Markdown table of the changes to w.
func (f *DiffMarkdownFormatter) Format(w io.Writer, d *lens.DiffResult) error {
	if d == nil {
		return fmt.Errorf("format: nil diff")
	}

	var b strings.Builder
	b.WriteString("<details>\n")
	fmt.Fprintf(&b, "<summary>%s</summary>\n\n", markdownText(d.Summary()))

	if d.LeftType != d.RightType {
		fmt.Fprintf(&b, "**Type:** %s → %s\n\n",
			markdownCode(markdownScalar(d.LeftType)), markdownCode(markdownScalar(d.RightType)))
	}

	if len(d.Changes) == 0 {
		b.WriteString("No differences.\n")
	} else {
		b.WriteString("| Path | Change | Before | After |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		limit := len(d.Changes)
		if f.maxChanges > 0 && limit > f.maxChanges {
			limit = f.maxChanges
		}
		for _, c := range d.Changes[:limit] {
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n",
				markdownCode(markdownScalar(c.Path)),
				c.Op.String(),
				markdownCode(markdownValue(c.Before, c.BeforeNote)),
				markdownCode(markdownValue(c.After, c.AfterNote)))
		}
		if omitted := len(d.Changes) - limit; omitted > 0 {
			fmt.Fprintf(&b, "\n_%d more change(s) omitted._\n", omitted)
		}
	}

	if len(d.Warnings) > 0 {
		b.WriteString("\n")
		for _, warn := range d.Warnings {
			fmt.Fprintf(&b, "> warning: %s\n", markdownText(warn))
		}
	}

	b.WriteString("\n</details>\n")
	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("format: write markdown diff: %w", err)
	}
	return nil
}

// markdownScalar renders a scalar value the same way the text formatter does.
func markdownScalar(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%v", v)
}

// markdownValue prefers the enriched note, which is what a reader expects to
// see for amounts and other values decoded into human form.
func markdownValue(v any, note string) string {
	if note != "" {
		return note
	}
	return markdownScalar(v)
}

// markdownText escapes text for a Markdown table cell or a summary line.
func markdownText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\n", "<br>")
	s = strings.ReplaceAll(s, "|", `\|`)
	return s
}

// markdownCode wraps a value in a code span unless it contains a backtick,
// which would close the span early.
func markdownCode(s string) string {
	if s == "" {
		return ""
	}
	s = markdownText(s)
	if strings.Contains(s, "`") {
		return s
	}
	return "`" + s + "`"
}
