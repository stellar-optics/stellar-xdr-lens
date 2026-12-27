package format

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// Capability describes what kind of input a format can render.
type Capability uint8

const (
	// CapValue marks a format that renders a decoded lens.Value tree.
	CapValue Capability = 1 << iota
	// CapSummary marks a format that renders an explain lens.Summary.
	CapSummary
	// CapDiff marks a format that renders a lens.DiffResult.
	CapDiff
)

// Supports reports whether c contains want.
func (c Capability) Supports(want Capability) bool { return c&want != 0 }

// ValueRenderer renders a decoded value.
type ValueRenderer interface {
	Format(w io.Writer, v *lens.Value) error
}

// SummaryRenderer renders an explain summary.
type SummaryRenderer interface {
	FormatSummary(w io.Writer, s *lens.Summary) error
}

// DiffRenderer renders a structural diff. left and right carry the decoded
// operands when the format needs them (for example json-patch, unified and
// side-by-side), and may be nil for formats that only need the DiffResult.
type DiffRenderer func(w io.Writer, d *lens.DiffResult, left, right *lens.Value) error

// ValueOptions carries the options the CLI derives from its flags when it
// constructs a value formatter.
type ValueOptions struct {
	Palette     Palette
	MaxDepth    int
	ShowTypes   bool
	Hyperlinks  string
	Indent      string
	Compact     bool
	Annotate    bool
	CSVRaw      bool
	Network     string
	FieldsExpr  string
	ColumnsExpr string
}

// SummaryOptions carries the options for a summary formatter.
type SummaryOptions struct {
	Palette    Palette
	Verbose    bool
	Hyperlinks string
	Indent     string
}

// DiffOptions carries the options for a diff formatter.
type DiffOptions struct {
	Palette Palette
	Indent  string
	Context int
	Width   int
	Filter  *lens.PathFilter
	JSON    bool
}

// Entry is one registered output format. Adding a format is one Entry in the
// default registry: its name, capabilities, capabilities metadata and the
// constructors for each kind of input it supports.
type Entry struct {
	Name         string
	Capabilities Capability
	// ColorAware reports whether the formatter uses ANSI colour when given a
	// coloured Palette.
	ColorAware bool
	// BinarySafe reports whether the formatter always emits safe UTF-8 text
	// even when the decoded XDR contains arbitrary bytes.
	BinarySafe bool
	Extension  string
	NewValue   func(ValueOptions) ValueRenderer
	NewSummary func(SummaryOptions) SummaryRenderer
	NewDiff    func(DiffOptions) DiffRenderer
	Aliases    []string
}

// Registry maps format names to constructors and capabilities.
type Registry struct {
	entries map[string]*Entry
	order   []*Entry
}

// NewRegistry returns an empty format registry.
func NewRegistry() *Registry {
	return &Registry{entries: make(map[string]*Entry)}
}

// Register adds e under e.Name. It panics on a duplicate name because that is
// a programming error in package initialization.
func (r *Registry) Register(e Entry) {
	name := strings.ToLower(strings.TrimSpace(e.Name))
	if name == "" {
		panic("format: empty registry entry name")
	}
	if _, dup := r.entries[name]; dup {
		panic("format: duplicate registry entry " + name)
	}
	cp := e
	cp.Name = name
	r.entries[name] = &cp
	r.order = append(r.order, &cp)
	for _, alias := range e.Aliases {
		a := strings.ToLower(strings.TrimSpace(alias))
		if a == "" || a == name {
			continue
		}
		if _, dup := r.entries[a]; dup {
			panic("format: duplicate registry alias " + a)
		}
		r.entries[a] = &cp
		cp.Aliases = append(cp.Aliases, a)
	}
}

// Lookup resolves name (including aliases) case-insensitively.
func (r *Registry) Lookup(name string) (*Entry, bool) {
	e, ok := r.entries[strings.ToLower(strings.TrimSpace(name))]
	return e, ok
}

// Entries returns the canonical entries in registration order.
func (r *Registry) Entries() []*Entry {
	out := make([]*Entry, len(r.order))
	copy(out, r.order)
	return out
}

// Names returns every accepted name that supports cap: each canonical name
// followed by its aliases, in registration order. Completion and flag help use
// this list so they cannot drift from the validator.
func (r *Registry) Names(cap Capability) []string {
	var names []string
	for _, e := range r.order {
		if !e.Capabilities.Supports(cap) {
			continue
		}
		names = append(names, e.Name)
		names = append(names, e.Aliases...)
	}
	return names
}

// CanonicalNames returns only canonical names supporting cap.
func (r *Registry) CanonicalNames(cap Capability) []string {
	var names []string
	for _, e := range r.order {
		if e.Capabilities.Supports(cap) {
			names = append(names, e.Name)
		}
	}
	return names
}

// QuotedNames renders Named(cap) as a comma-separated quoted list for help.
func (r *Registry) QuotedNames(cap Capability) string {
	names := r.Names(cap)
	sort.Strings(names)
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = fmt.Sprintf("%q", n)
	}
	return strings.Join(quoted, ", ")
}

// DefaultRegistry is the single registry shared by decode, explain, diff,
// completion and the generated flag help.
var DefaultRegistry = NewDefaultRegistry()

// NewDefaultRegistry builds the registry with every built-in output format.
func NewDefaultRegistry() *Registry {
	r := NewRegistry()

	r.Register(Entry{
		Name: "tree", Capabilities: CapValue, ColorAware: true, BinarySafe: true, Extension: "txt",
		NewValue: func(o ValueOptions) ValueRenderer {
			return NewTreeFormatter(WithPalette(o.Palette), WithMaxDepth(o.MaxDepth), WithTypeNames(o.ShowTypes), WithHyperlinks(o.Hyperlinks))
		},
	})
	r.Register(Entry{
		Name: "json", Capabilities: CapValue | CapSummary | CapDiff, BinarySafe: true, Extension: "json",
		NewValue: func(o ValueOptions) ValueRenderer {
			indent := o.Indent
			if o.Compact {
				indent = ""
			} else if indent == "" {
				indent = "  "
			}
			return NewJSONFormatter(WithIndent(indent), WithAnnotations(o.Annotate), WithFieldExpr(o.FieldsExpr))
		},
		NewSummary: func(o SummaryOptions) SummaryRenderer {
			return &summaryJSONRenderer{indent: o.Indent}
		},
		NewDiff: func(o DiffOptions) DiffRenderer {
			return func(w io.Writer, d *lens.DiffResult, _, _ *lens.Value) error {
				return NewDiffJSONFormatter(WithDiffJSONIndent(o.Indent)).Format(w, d)
			}
		},
	})
	r.Register(Entry{
		Name: "yaml", Capabilities: CapValue, BinarySafe: true, Extension: "yaml",
		NewValue: func(o ValueOptions) ValueRenderer {
			return valueFuncRenderer(func(w io.Writer, v *lens.Value) error {
				b, err := lens.ValueToYAML(v, o.Annotate)
				if err != nil {
					return fmt.Errorf("formatting YAML: %w", err)
				}
				_, err = w.Write(b)
				return err
			})
		},
	})
	r.Register(Entry{
		Name: "summary", Capabilities: CapValue | CapSummary | CapDiff, ColorAware: true, BinarySafe: true, Extension: "txt",
		NewValue: func(o ValueOptions) ValueRenderer {
			return NewCompactFormatter(WithCompactPalette(o.Palette))
		},
		NewSummary: func(o SummaryOptions) SummaryRenderer {
			return summaryText{NewSummaryFormatter(WithSummaryPalette(o.Palette), WithVerbose(o.Verbose), WithSummaryHyperlinks(o.Hyperlinks))}
		},
		NewDiff: func(o DiffOptions) DiffRenderer {
			return func(w io.Writer, d *lens.DiffResult, _, _ *lens.Value) error {
				return NewDiffSummaryFormatter(WithDiffSummaryPalette(o.Palette)).Format(w, d)
			}
		},
	})
	r.Register(Entry{
		Name: "text", Capabilities: CapSummary | CapDiff, ColorAware: true, BinarySafe: true, Extension: "txt",
		NewSummary: func(o SummaryOptions) SummaryRenderer {
			return summaryText{NewSummaryFormatter(WithSummaryPalette(o.Palette), WithVerbose(o.Verbose), WithSummaryHyperlinks(o.Hyperlinks))}
		},
		NewDiff: func(o DiffOptions) DiffRenderer {
			return func(w io.Writer, d *lens.DiffResult, _, _ *lens.Value) error {
				return NewDiffFormatter(WithDiffPalette(o.Palette)).Format(w, d)
			}
		},
	})
	r.Register(Entry{
		Name: "txrep", Capabilities: CapValue, ColorAware: true, BinarySafe: true, Extension: "txrep",
		NewValue: func(o ValueOptions) ValueRenderer {
			return NewTxRepFormatter(WithTxRepPalette(o.Palette), WithTxRepNetwork(o.Network))
		},
	})
	r.Register(Entry{
		Name: "csv", Capabilities: CapValue | CapSummary, BinarySafe: true, Extension: "csv",
		NewValue: func(o ValueOptions) ValueRenderer {
			return NewCSVFormatter(WithCSVRaw(o.CSVRaw))
		},
		NewSummary: func(SummaryOptions) SummaryRenderer { return NewCSVFormatter() },
	})
	r.Register(Entry{
		Name: "html", Capabilities: CapValue | CapSummary, BinarySafe: true, Extension: "html",
		NewValue:   func(ValueOptions) ValueRenderer { return NewHTMLFormatter() },
		NewSummary: func(SummaryOptions) SummaryRenderer { return NewHTMLFormatter() },
	})
	r.Register(Entry{
		Name: "html-interactive", Capabilities: CapValue, BinarySafe: true, Extension: "html",
		NewValue: func(ValueOptions) ValueRenderer { return NewInteractiveHTMLFormatter() },
	})
	r.Register(Entry{
		Name: "table", Capabilities: CapValue, BinarySafe: true, Extension: "txt",
		NewValue: func(o ValueOptions) ValueRenderer {
			return NewTableFormatter(WithTableColumnsExpr(o.ColumnsExpr))
		},
	})
	r.Register(Entry{
		Name: "mermaid", Capabilities: CapValue, BinarySafe: true, Extension: "mmd",
		NewValue: func(ValueOptions) ValueRenderer { return NewMermaidFormatter() },
	})
	r.Register(Entry{
		Name: "junit", Capabilities: CapValue, BinarySafe: true, Extension: "xml",
		NewValue: func(ValueOptions) ValueRenderer { return NewJUnitFormatter() },
	})
	r.Register(Entry{
		Name: "latex", Capabilities: CapValue, BinarySafe: true, Extension: "tex",
		NewValue: func(ValueOptions) ValueRenderer { return NewLaTeXFormatter() },
	})
	r.Register(Entry{
		Name: "dot", Capabilities: CapValue, BinarySafe: true, Extension: "dot",
		NewValue: func(ValueOptions) ValueRenderer { return NewDOTFormatter() },
	})
	r.Register(Entry{
		Name: "markdown", Capabilities: CapValue | CapSummary | CapDiff, BinarySafe: true, Extension: "md", Aliases: []string{"md"},
		NewValue:   func(ValueOptions) ValueRenderer { return NewMarkdownFormatter() },
		NewSummary: func(SummaryOptions) SummaryRenderer { return NewMarkdownFormatter() },
		NewDiff: func(DiffOptions) DiffRenderer {
			return func(w io.Writer, d *lens.DiffResult, _, _ *lens.Value) error {
				return NewDiffMarkdownFormatter().Format(w, d)
			}
		},
	})
	r.Register(Entry{
		Name: "sarif", Capabilities: CapValue | CapSummary, BinarySafe: true, Extension: "sarif",
		NewValue:   func(ValueOptions) ValueRenderer { return NewSARIFFormatter() },
		NewSummary: func(SummaryOptions) SummaryRenderer { return NewSARIFFormatter() },
	})
	r.Register(Entry{
		Name: "diff", Capabilities: CapDiff, ColorAware: true, BinarySafe: true, Extension: "txt",
		NewDiff: func(o DiffOptions) DiffRenderer {
			return func(w io.Writer, d *lens.DiffResult, _, _ *lens.Value) error {
				return NewDiffFormatter(WithDiffPalette(o.Palette)).Format(w, d)
			}
		},
	})
	r.Register(Entry{
		Name: "json-patch", Capabilities: CapDiff, BinarySafe: true, Extension: "json", Aliases: []string{"patch"},
		NewDiff: func(o DiffOptions) DiffRenderer {
			return func(w io.Writer, d *lens.DiffResult, left, right *lens.Value) error {
				return NewJSONPatchFormatter(WithJSONPatchSources(left, right)).Format(w, d)
			}
		},
	})
	r.Register(Entry{
		Name: "unified", Capabilities: CapDiff, ColorAware: true, BinarySafe: true, Extension: "diff",
		NewDiff: func(o DiffOptions) DiffRenderer {
			return func(w io.Writer, _ *lens.DiffResult, left, right *lens.Value) error {
				return NewUnifiedFormatter(WithUnifiedContext(o.Context), WithUnifiedFilter(o.Filter)).Format(w, left, right)
			}
		},
	})
	r.Register(Entry{
		Name: "side-by-side", Capabilities: CapDiff, ColorAware: true, BinarySafe: true, Extension: "txt",
		NewDiff: func(o DiffOptions) DiffRenderer {
			return func(w io.Writer, _ *lens.DiffResult, left, right *lens.Value) error {
				width := o.Width
				if width == 0 {
					width = 160
				}
				return NewSideBySideFormatter(WithSideBySidePalette(o.Palette), WithSideBySideContext(o.Context), WithSideBySideWidth(width), WithSideBySideFilter(o.Filter)).Format(w, left, right)
			}
		},
	})
	r.Register(Entry{
		Name: "stats", Capabilities: CapDiff, BinarySafe: true, Extension: "json",
		NewDiff: func(o DiffOptions) DiffRenderer {
			return func(w io.Writer, d *lens.DiffResult, _, _ *lens.Value) error {
				stats := lens.SummarizeDiff(d)
				if o.JSON {
					enc := json.NewEncoder(w)
					if o.Indent != "" {
						enc.SetIndent("", o.Indent)
					}
					if err := enc.Encode(stats); err != nil {
						return fmt.Errorf("encoding diff stats: %w", err)
					}
					return nil
				}
				_, err := fmt.Fprintln(w, stats.String())
				return err
			}
		},
	})
	r.Register(Entry{
		Name: "summary-detail", Capabilities: CapDiff, BinarySafe: true, Extension: "json",
		NewDiff: func(o DiffOptions) DiffRenderer {
			return func(w io.Writer, d *lens.DiffResult, _, _ *lens.Value) error {
				detail := d.DetailedSummary()
				enc := json.NewEncoder(w)
				if o.Indent != "" {
					enc.SetIndent("", o.Indent)
				}
				if err := enc.Encode(detail); err != nil {
					return fmt.Errorf("encoding detailed diff summary: %w", err)
				}
				return nil
			}
		},
	})
	return r
}

type summaryText struct{ f *SummaryFormatter }

func (s summaryText) FormatSummary(w io.Writer, sum *lens.Summary) error { return s.f.Format(w, sum) }

type valueFuncRenderer func(w io.Writer, v *lens.Value) error

func (f valueFuncRenderer) Format(w io.Writer, v *lens.Value) error { return f(w, v) }

type summaryJSONRenderer struct{ indent string }

func (r *summaryJSONRenderer) FormatSummary(w io.Writer, s *lens.Summary) error {
	if s == nil {
		return fmt.Errorf("format: nil summary")
	}
	if s.SchemaVersion == 0 {
		s.SchemaVersion = 1
	}
	enc := json.NewEncoder(w)
	if r.indent != "" {
		enc.SetIndent("", r.indent)
	}
	if err := enc.Encode(s); err != nil {
		return fmt.Errorf("encoding summary: %w", err)
	}
	return nil
}
