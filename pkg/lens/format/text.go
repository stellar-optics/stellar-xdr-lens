package format

import (
	"fmt"
	"io"
	"strings"

	"github.com/stellar/go-stellar-sdk/amount"
	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// SummaryFormatter renders a lens.Summary as readable prose.
type SummaryFormatter struct {
	palette  Palette
	verbose  bool
	explorer string
}

// SummaryOption configures a SummaryFormatter.
type SummaryOption func(*SummaryFormatter)

// WithSummaryPalette sets the colour palette.
func WithSummaryPalette(p Palette) SummaryOption {
	return func(s *SummaryFormatter) { s.palette = p }
}

// WithVerbose includes the underlying XDR constant alongside each short code,
// which is useful when cross-referencing the protocol definition.
func WithVerbose(on bool) SummaryOption {
	return func(s *SummaryFormatter) { s.verbose = on }
}

// WithSummaryHyperlinks makes account addresses clickable in OSC 8 terminals,
// linking them to the Stellar Expert network identified by base (see
// ExplorerBaseURL). Links are emitted only when the palette is coloured, so
// `--color never` and non-TTY output stay plain text.
func WithSummaryHyperlinks(base string) SummaryOption {
	return func(s *SummaryFormatter) { s.explorer = base }
}

// NewSummaryFormatter returns a SummaryFormatter.
func NewSummaryFormatter(opts ...SummaryOption) *SummaryFormatter {
	s := &SummaryFormatter{palette: NoColor}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Format writes a human-readable rendering of s to w.
func (f *SummaryFormatter) Format(w io.Writer, s *lens.Summary) error {
	if s == nil {
		return fmt.Errorf("format: nil summary")
	}
	p := f.palette
	var b strings.Builder

	// Headline, coloured by outcome so failures are obvious at a glance.
	headColor := p.Note
	if s.Outcome != nil {
		if s.Outcome.Success {
			headColor = p.Add
		} else {
			headColor = p.Remove
		}
	}
	b.WriteString(headColor + s.Headline + p.Reset + "\n")

	// Transaction-level facts.
	b.WriteString("\n")
	if s.Source != "" {
		f.field(&b, "Source", f.link(s.Source))
	}
	if s.FeeBumpSource != "" {
		f.field(&b, "Fee-bump source", f.link(s.FeeBumpSource))
	}
	if s.SeqNum != 0 {
		f.field(&b, "Sequence", fmt.Sprintf("%d", s.SeqNum))
	}
	if s.Fee != 0 {
		f.field(&b, "Fee bid", stroops(s.Fee))
	}
	if s.FeeCharged != 0 {
		f.field(&b, "Fee charged", stroops(s.FeeCharged))
	}
	if s.Memo != "" {
		f.field(&b, "Memo", s.Memo)
	}
	if s.SignatureCt > 0 {
		f.field(&b, "Signatures", fmt.Sprintf("%d", s.SignatureCt))
	}
	for _, pc := range s.Preconds {
		f.field(&b, "Precondition", pc)
	}

	// Protocol 23 automatic restoration of archived footprint entries.
	if len(s.AutoRestoredEntries) > 0 {
		fmt.Fprintf(&b, "\n%sAutomatic restorations (%d)%s\n", p.Key, len(s.AutoRestoredEntries), p.Reset)
		for _, entry := range s.AutoRestoredEntries {
			fmt.Fprintf(&b, "  %s[%d]%s %s\n", p.Dim, entry.FootprintIndex, p.Reset, entry.Key)
			if entry.Path != "" {
				fmt.Fprintf(&b, "      %spath: %s%s\n", p.Dim, entry.Path, p.Reset)
			}
		}
		if s.AutoRestoreCostNote != "" {
			f.field(&b, "Restore cost", s.AutoRestoreCostNote)
		}
	}

	// Operations.
	if len(s.Operations) > 0 {
		fmt.Fprintf(&b, "\n%sOperations (%d)%s\n", p.Key, len(s.Operations), p.Reset)
		for _, op := range s.Operations {
			f.operation(&b, op)
		}
	}

	// Outcome, including the actionable hint.
	if s.Outcome != nil {
		f.outcome(&b, s.Outcome)
	}

	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("format: write summary: %w", err)
	}
	return nil
}

func (f *SummaryFormatter) field(b *strings.Builder, label, value string) {
	p := f.palette
	fmt.Fprintf(b, "  %s%-16s%s %s\n", p.Key, label, p.Reset, value)
}

// link wraps an address in an OSC 8 hyperlink to the configured explorer. It
// is a no-op for non-addresses and whenever hyperlinks are suppressed.
func (f *SummaryFormatter) link(value string) string {
	return hyperlinkAddress(f.palette, f.explorer, value)
}

func (f *SummaryFormatter) operation(b *strings.Builder, op lens.OpSummary) {
	p := f.palette

	marker, colour := " ", p.Reset
	if op.Result != nil {
		if op.Result.Success {
			marker, colour = "✓", p.Add
		} else {
			marker, colour = "✗", p.Remove
		}
	}

	fmt.Fprintf(b, "  %s%s%s %s[%d]%s %s%s%s",
		colour, marker, p.Reset, p.Dim, op.Index, p.Reset, p.Type, op.Type, p.Reset)
	if op.Detail != "" && op.Detail != op.Type {
		fmt.Fprintf(b, " — %s", op.Detail)
	}
	b.WriteString("\n")

	if op.Source != "" {
		fmt.Fprintf(b, "      %ssource: %s%s\n", p.Dim, f.link(op.Source), p.Reset)
	}
	if len(op.Effects) > 0 {
		fmt.Fprintf(b, "      %seffects:%s\n", p.Dim, p.Reset)
		for _, effect := range op.Effects {
			fmt.Fprintf(b, "        %s%s%s %s", p.Note, effect.Kind, p.Reset, effect.EntryType)
			if effect.Key != "" {
				fmt.Fprintf(b, " %s", effect.Key)
			}
			if effect.Role != "" {
				fmt.Fprintf(b, " (%s)", effect.Role)
			}
			b.WriteString("\n")
			for _, change := range effect.Changes {
				fmt.Fprintf(b, "          %s%s:%s %s\n", p.Key, change.Field, p.Reset, change)
			}
		}
	}
	for _, warn := range op.Warnings {
		fmt.Fprintf(b, "      %s%s%s\n", p.Note, warn, p.Reset)
	}
	if op.Deprecation != "" {
		fmt.Fprintf(b, "      %s%s%s\n", p.Note, op.Deprecation, p.Reset)
	}
	if op.Result != nil && !op.Result.Success {
		fmt.Fprintf(b, "      %s%s%s: %s\n", p.Remove, op.Result.Code, p.Reset, op.Result.Summary)
		if op.Result.Context != "" {
			fmt.Fprintf(b, "      %s%s%s\n", p.Dim, op.Result.Context, p.Reset)
		}
		if f.verbose {
			fmt.Fprintf(b, "      %s%s%s\n", p.Dim, op.Result.Constant, p.Reset)
		}
		if op.Result.Hint != "" {
			fmt.Fprintf(b, "      %s→ %s%s\n", p.Note, op.Result.Hint, p.Reset)
		}
	}
}

func (f *SummaryFormatter) outcome(b *strings.Builder, o *lens.Outcome) {
	p := f.palette
	fmt.Fprintf(b, "\n%sOutcome%s\n", p.Key, p.Reset)

	f.reason(b, "  ", o.Reason)
	if o.InnerReason != nil {
		fmt.Fprintf(b, "  %sinner transaction:%s\n", p.Dim, p.Reset)
		f.reason(b, "  ", *o.InnerReason)
	}
	f.diagnostics(b, o.Diagnostics)
}

// diagnostics lists the diagnostic event trace, marking the events emitted
// inside the failed call so the error trace stands out from the calls that
// completed.
func (f *SummaryFormatter) diagnostics(b *strings.Builder, events []lens.DiagnosticEventSummary) {
	if len(events) == 0 {
		return
	}
	p := f.palette
	fmt.Fprintf(b, "\n%sDiagnostic events (%d)%s\n", p.Key, len(events), p.Reset)
	for _, e := range events {
		marker, colour := "·", p.Dim
		if e.Failed {
			marker, colour = "✗", p.Remove
		}
		fmt.Fprintf(b, "  %s%s [%d] %s%s\n", colour, marker, e.Index, e.Text, p.Reset)
	}
}

func (f *SummaryFormatter) reason(b *strings.Builder, indent string, r lens.Reason) {
	p := f.palette
	colour := p.Remove
	if r.Success {
		colour = p.Add
	}
	fmt.Fprintf(b, "%s%s%s%s: %s\n", indent, colour, r.Code, p.Reset, r.Summary)
	if f.verbose {
		fmt.Fprintf(b, "%s  %s%s%s\n", indent, p.Dim, r.Constant, p.Reset)
	}
	if r.Hint != "" {
		fmt.Fprintf(b, "%s  %s→ %s%s\n", indent, p.Note, r.Hint, p.Reset)
	}
}

// stroops renders a stroop count as both XLM and the raw integer, since fee
// discussions happen in both units.
func stroops(v int64) string {
	return fmt.Sprintf("%s XLM (%d stroops)", amount.String(xdr.Int64(v)), v)
}
