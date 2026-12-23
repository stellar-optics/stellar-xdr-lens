package format

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func TestMermaidLabelGolden(t *testing.T) {
	var b strings.Builder
	NewMermaidFormatter().formatTransactionGraph(&b, &lens.Summary{
		Source:     "a|b]c",
		Operations: []lens.OpSummary{{Type: "payment", Detail: `a|b]c [<"#;>]`}},
	})
	for _, want := range []string{
		`["a#124;b#93;c (Source)"]`,
		`-->|"a#124;b#93;c #91;#lt;#quot;#35;#59;#gt;#93;"| op_0`,
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("output does not contain %q:\n%s", want, b.String())
		}
	}
}

// Every flowchart line must be a header, a node or an edge whose quoted label
// holds no character that could end it.
var mermaidLine = regexp.MustCompile(`^(  \w+\["[^"|\[\]<>\r\n]*"\]|  \w+ -->(\|"?[^"|\[\]<>\r\n]*"?\|)? \w+)$`)

func FuzzMermaidLabels(f *testing.F) {
	for _, seed := range []string{"a|b]c", `"];#<>`, "x\r\ny", "`md`"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, label string) {
		var b strings.Builder
		m := NewMermaidFormatter()
		m.formatTransactionGraph(&b, &lens.Summary{
			Source:     label,
			Operations: []lens.OpSummary{{Type: label, Detail: label}},
		})
		m.formatNodeGraph(&b, &lens.Node{TypeName: label, Children: []*lens.Node{{Name: label}}})
		for _, line := range strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n") {
			if !mermaidLine.MatchString(line) {
				t.Errorf("label %q produced invalid line %q", label, line)
			}
		}
	})
}
