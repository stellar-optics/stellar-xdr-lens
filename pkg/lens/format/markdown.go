package format

import (
	"fmt"
	"io"
	"strings"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// MarkdownFormatter renders transaction summaries as GitHub-flavored Markdown
// tables.
type MarkdownFormatter struct{}

// NewMarkdownFormatter returns a MarkdownFormatter.
func NewMarkdownFormatter() *MarkdownFormatter {
	return &MarkdownFormatter{}
}

// Format explains a transaction value and writes its summary as Markdown.
func (f *MarkdownFormatter) Format(w io.Writer, v *lens.Value) error {
	if v == nil || v.Node == nil {
		return fmt.Errorf("format: nil value")
	}
	summary, err := lens.Explain(v)
	if err != nil {
		return fmt.Errorf("format: explain %s: %w", v.Type, err)
	}
	return f.FormatSummary(w, summary)
}

// FormatSummary writes a summary as a transaction details table and an
// operations table.
func (f *MarkdownFormatter) FormatSummary(w io.Writer, s *lens.Summary) error {
	if s == nil {
		return fmt.Errorf("format: nil summary")
	}

	var b strings.Builder
	if badges := markdownBadges(s); badges != "" {
		b.WriteString(badges)
		b.WriteString("\n\n")
	}
	b.WriteString("| Transaction | Details |\n")
	b.WriteString("| --- | --- |\n")
	markdownRow(&b, "Summary", s.Headline)
	if s.Outcome != nil {
		status := "Failed"
		if s.Outcome.Success {
			status = "Succeeded"
		}
		markdownRow(&b, "Status", status)
		markdownRow(&b, "Result", s.Outcome.Reason.Code+": "+s.Outcome.Reason.Summary)
		if s.Outcome.InnerReason != nil {
			markdownRow(&b, "Inner result", s.Outcome.InnerReason.Code+": "+s.Outcome.InnerReason.Summary)
		}
	}
	if s.Source != "" {
		markdownRow(&b, "Source", s.Source)
	}
	if s.FeeBumpSource != "" {
		markdownRow(&b, "Fee-bump source", s.FeeBumpSource)
	}
	if s.SeqNum != 0 {
		markdownRow(&b, "Sequence", fmt.Sprintf("%d", s.SeqNum))
	}
	if s.Fee != 0 {
		markdownRow(&b, "Fee bid (stroops)", fmt.Sprintf("%d", s.Fee))
	}
	if s.FeeCharged != 0 {
		markdownRow(&b, "Fee charged (stroops)", fmt.Sprintf("%d", s.FeeCharged))
	}
	if s.Memo != "" {
		markdownRow(&b, "Memo", s.Memo)
	}
	if s.SignatureCt > 0 {
		markdownRow(&b, "Signatures", fmt.Sprintf("%d", s.SignatureCt))
	}
	for _, precondition := range s.Preconds {
		markdownRow(&b, "Precondition", precondition)
	}

	b.WriteString("\n| # | Operation | Source | Status | Details |\n")
	b.WriteString("| ---: | --- | --- | --- | --- |\n")
	if len(s.Operations) == 0 {
		b.WriteString("| - | No operations | - | - | - |\n")
	} else {
		for _, op := range s.Operations {
			status := "Not reported"
			if op.Result != nil {
				status = "Failed"
				if op.Result.Success {
					status = "Succeeded"
				}
			}
			source := op.Source
			if source == "" {
				source = "-"
			}
			markdownCells(&b,
				fmt.Sprintf("%d", op.Index),
				op.Type,
				source,
				status,
				markdownOperationDetails(op),
			)
		}
	}

	if trace := markdownDiagnosticTrace(s); trace != "" {
		b.WriteString("\n")
		b.WriteString(trace)
	}

	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("format: write markdown summary: %w", err)
	}
	return nil
}

func markdownRow(b *strings.Builder, label, value string) {
	markdownCells(b, label, value)
}

func markdownCells(b *strings.Builder, cells ...string) {
	b.WriteString("| ")
	for i, cell := range cells {
		if i > 0 {
			b.WriteString(" | ")
		}
		b.WriteString(escapeMarkdownCell(cell))
	}
	b.WriteString(" |\n")
}

func escapeMarkdownCell(value string) string {
	replacer := strings.NewReplacer(
		"\\", "\\\\",
		"|", "\\|",
		"\r\n", "<br>",
		"\r", "<br>",
		"\n", "<br>",
	)
	return replacer.Replace(value)
}

// markdownBadges renders the status and fee badges shown above the tables.
// Each badge is an inline code span so it stands out in a pull request
// comment. A badge is omitted when the summary has nothing to report for it.
func markdownBadges(s *lens.Summary) string {
	var badges []string
	if s.Outcome != nil {
		status := "FAILED"
		if s.Outcome.Success {
			status = "SUCCEEDED"
		}
		badges = append(badges, "[STATUS: "+status+"]")
	}
	switch {
	case s.FeeCharged != 0:
		badges = append(badges, fmt.Sprintf("[FEE: %d stroops]", s.FeeCharged))
	case s.Fee != 0:
		badges = append(badges, fmt.Sprintf("[FEE: %d stroops]", s.Fee))
	}
	for i, badge := range badges {
		badges[i] = "`" + badge + "`"
	}
	return strings.Join(badges, " ")
}

// markdownOperationDetails combines everything known about one operation into
// the Details cell: what it does, how it ended, the advice for fixing it and
// any warnings.
func markdownOperationDetails(op lens.OpSummary) string {
	var parts []string
	if op.Detail != "" {
		detail := op.Detail
		if op.Deprecation != "" {
			detail += " — " + op.Deprecation
		}
		parts = append(parts, detail)
	} else if op.Deprecation != "" {
		parts = append(parts, op.Deprecation)
	}
	if op.Result != nil {
		result := op.Result.Code
		if op.Result.Summary != "" {
			result += ": " + op.Result.Summary
		}
		if op.Result.Context != "" {
			result += " — " + op.Result.Context
		}
		parts = append(parts, "Result: "+result)
		if op.Result.Hint != "" {
			parts = append(parts, "Hint: "+op.Result.Hint)
		}
	}
	for _, warning := range op.Warnings {
		parts = append(parts, "Warning: "+warning)
	}
	if len(parts) == 0 {
		return "-"
	}
	// A newline becomes a <br> when the cell is escaped.
	return strings.Join(parts, "\n")
}

// markdownDiagnosticTrace renders the raw failure evidence in a collapsed
// details block, so a long trace does not bury the tables in a pull request
// comment. It returns "" for a transaction that did not fail and carries no
// diagnostic events.
func markdownDiagnosticTrace(s *lens.Summary) string {
	var lines []string
	if o := s.Outcome; o != nil {
		if !o.Success {
			lines = append(lines, "transaction: "+o.Reason.Code)
			if o.InnerReason != nil {
				lines = append(lines, "inner transaction: "+o.InnerReason.Code)
			}
			for _, op := range s.Operations {
				if op.Result == nil || op.Result.Success {
					continue
				}
				line := fmt.Sprintf("operation %d (%s): %s", op.Index, op.Type, op.Result.Code)
				if op.Result.Context != "" {
					line += " — " + op.Result.Context
				}
				lines = append(lines, line)
			}
		}
		for _, event := range o.Diagnostics {
			prefix := "  "
			if event.Failed {
				prefix = "! "
			}
			lines = append(lines, prefix+strings.ReplaceAll(event.Text, "\n", " "))
		}
	}
	if len(lines) == 0 {
		return ""
	}

	body := strings.Join(lines, "\n")
	fence := "```"
	for strings.Contains(body, fence) {
		fence += "`"
	}
	return "<details><summary>Diagnostic Trace</summary>\n\n" + fence + "text\n" + body + "\n" + fence + "\n\n</details>\n"
}
