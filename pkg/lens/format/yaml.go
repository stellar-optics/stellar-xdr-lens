package format

import (
	"fmt"
	"io"
	"strconv"

	"gopkg.in/yaml.v3"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// YAMLFormatter renders a decoded XDR value as clean, human-readable YAML
// using gopkg.in/yaml.v3. Struct field ordering from the lens.Node tree is
// preserved so output is deterministic and matches the XDR definition order.
type YAMLFormatter struct {
	indent   int
	annotate bool
}

// YAMLOption configures a YAMLFormatter.
type YAMLOption func(*YAMLFormatter)

// WithYAMLIndent sets the indentation width in spaces. Values <= 0 default to 2.
func WithYAMLIndent(spaces int) YAMLOption {
	return func(y *YAMLFormatter) {
		if spaces > 0 {
			y.indent = spaces
		}
	}
}

// WithYAMLAnnotations includes enricher display notes alongside raw scalar
// values when present.
func WithYAMLAnnotations(on bool) YAMLOption {
	return func(y *YAMLFormatter) {
		y.annotate = on
	}
}

// NewYAMLFormatter returns a YAMLFormatter with 2-space indentation.
func NewYAMLFormatter(opts ...YAMLOption) *YAMLFormatter {
	y := &YAMLFormatter{indent: 2}
	for _, o := range opts {
		o(y)
	}
	return y
}

// Format implements Formatter, writing a single YAML document for v.
func (y *YAMLFormatter) Format(w io.Writer, v *lens.Value) error {
	if v == nil || v.Node == nil {
		return fmt.Errorf("format: nil value")
	}

	doc := y.buildDocumentNode(v)

	enc := yaml.NewEncoder(w)
	enc.SetIndent(y.indent)
	if err := enc.Encode(doc); err != nil {
		_ = enc.Close()
		return fmt.Errorf("format: encode yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("format: close yaml encoder: %w", err)
	}
	return nil
}

// FormatAll writes multiple decoded values as a multi-document YAML stream
// separated by "---".
func (y *YAMLFormatter) FormatAll(w io.Writer, values []*lens.Value) error {
	enc := yaml.NewEncoder(w)
	enc.SetIndent(y.indent)
	for i, v := range values {
		if v == nil || v.Node == nil {
			_ = enc.Close()
			return fmt.Errorf("format: value %d: nil value", i)
		}
		if err := enc.Encode(y.buildDocumentNode(v)); err != nil {
			_ = enc.Close()
			return fmt.Errorf("format: encode yaml value %d: %w", i, err)
		}
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("format: close yaml encoder: %w", err)
	}
	return nil
}

// buildDocumentNode constructs an ordered yaml.Node mapping with "type" and
// the decoded value tree.
func (y *YAMLFormatter) buildDocumentNode(v *lens.Value) *yaml.Node {
	root := &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
	}
	root.Content = append(root.Content,
		yamlStringNode("type"),
		yamlStringNode(v.Type),
		yamlStringNode("value"),
		y.nodeToYAML(v.Node),
	)
	return root
}

// nodeToYAML converts a lens.Node into a yaml.Node while preserving struct
// field order and scalar types.
func (y *YAMLFormatter) nodeToYAML(n *lens.Node) *yaml.Node {
	if n == nil {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	}

	switch n.Kind {
	case lens.KindList:
		seq := &yaml.Node{
			Kind: yaml.SequenceNode,
			Tag:  "!!seq",
		}
		for _, c := range n.Children {
			seq.Content = append(seq.Content, y.nodeToYAML(c))
		}
		return seq

	case lens.KindStruct:
		m := &yaml.Node{
			Kind: yaml.MappingNode,
			Tag:  "!!map",
		}
		for _, c := range n.Children {
			if c.Name == "" {
				continue
			}
			m.Content = append(m.Content,
				yamlStringNode(c.Name),
				y.nodeToYAML(c),
			)
		}
		return m

	default:
		if y.annotate && n.Note != "" {
			m := &yaml.Node{
				Kind: yaml.MappingNode,
				Tag:  "!!map",
			}
			m.Content = append(m.Content,
				yamlStringNode("value"),
				yamlScalarNode(n.Value),
				yamlStringNode("display"),
				yamlStringNode(n.Note),
			)
			return m
		}
		return yamlScalarNode(n.Value)
	}
}

func yamlStringNode(s string) *yaml.Node {
	return &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!str",
		Value: s,
	}
}

func yamlScalarNode(v any) *yaml.Node {
	switch val := v.(type) {
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(val)}
	case int:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(val)}
	case int64:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(val, 10)}
	case uint64:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatUint(val, 10)}
	case float64:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: strconv.FormatFloat(val, 'f', -1, 64)}
	case string:
		return yamlStringNode(val)
	default:
		return yamlStringNode(fmt.Sprintf("%v", val))
	}
}
