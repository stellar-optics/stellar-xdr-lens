package format

import (
	"fmt"
	"io"
	"strings"
	"unicode"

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
		markdownCells(&b, "Memo", markdownCodeSpan(s.Memo))
	}
	if s.SignatureCt > 0 {
		markdownRow(&b, "Signatures", fmt.Sprintf("%d", s.SignatureCt))
	}
	for _, precondition := range s.Preconds {
		markdownRow(&b, "Precondition", precondition)
	}

	b.WriteString("\n| # | Operation | Source | Description | Result | Status | Hint |\n")
	b.WriteString("| ---: | --- | --- | --- | --- | --- | --- |\n")
	if len(s.Operations) == 0 {
		b.WriteString("| - | No operations | - | - | - | - | - |\n")
	} else {
		for _, op := range s.Operations {
			result, status, hint := "-", "Not reported", "-"
			if op.Result != nil {
				result = op.Result.Code + ": " + op.Result.Summary
				if op.Result.Context != "" {
					result += " — " + op.Result.Context
				}
				status = "Failed"
				if op.Result.Success {
					status = "Succeeded"
				}
				if op.Result.Hint != "" {
					hint = op.Result.Hint
				}
			}
			description := escapeMarkdownCell(op.Detail)
			// Data names and values are raw on-chain bytes.
			if op.Type == "manage_data" && op.Detail != "" {
				description = markdownCodeSpan(op.Detail)
			}
			if len(op.Warnings) > 0 {
				warnings := escapeMarkdownCell(strings.Join(op.Warnings, "\n"))
				if description != "" {
					description += "<br>" + warnings
				} else {
					description = warnings
				}
			}
			if description == "" {
				description = "-"
			}
			if op.Deprecation != "" {
				description += " — " + escapeMarkdownCell(op.Deprecation)
			}
			source := op.Source
			if source == "" {
				source = "-"
			}
			markdownCells(&b,
				fmt.Sprintf("%d", op.Index),
				escapeMarkdownCell(op.Type),
				escapeMarkdownCell(source),
				description,
				escapeMarkdownCell(result),
				status,
				escapeMarkdownCell(hint),
			)
		}
	}

	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("format: write markdown summary: %w", err)
	}
	return nil
}

func markdownRow(b *strings.Builder, label, value string) {
	markdownCells(b, label, escapeMarkdownCell(value))
}

// markdownCells writes one table row. Cells must already be safe: pass
// untrusted text through escapeMarkdownCell or markdownCodeSpan first.
func markdownCells(b *strings.Builder, cells ...string) {
	b.WriteString("| ")
	b.WriteString(strings.Join(cells, " | "))
	b.WriteString(" |\n")
}

// escapeMarkdownCell neutralises Markdown, HTML and @mentions in text bound
// for a table cell. It is the one escaper for every Markdown-emitting path.
func escapeMarkdownCell(value string) string {
	var b strings.Builder
	runes := []rune(strings.ReplaceAll(value, "\r\n", "\n"))
	isWord := func(i int) bool {
		return i >= 0 && i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]))
	}
	for i, r := range runes {
		switch r {
		case '\\', '|', '`', '*', '[', ']':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '_':
			// An underscore inside a word cannot start emphasis in GFM, so
			// codes such as tx_failed stay readable in the source.
			if !isWord(i-1) || !isWord(i+1) {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '&':
			b.WriteString("&amp;")
		case '@':
			// A zero-width joiner stops GitHub linking the mention.
			b.WriteString("@\u200d")
		case '\r', '\n':
			b.WriteString("<br>")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// markdownCodeSpan renders value literally inside a code span whose fence is
// longer than any backtick run it contains.
func markdownCodeSpan(value string) string {
	value = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "|", "\\|").Replace(value)
	longest, run := 0, 0
	for _, r := range value {
		if r != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	fence := strings.Repeat("`", longest+1)
	if strings.HasPrefix(value, "`") || strings.HasSuffix(value, "`") {
		value = " " + value + " "
	}
	return fence + value + fence
}
