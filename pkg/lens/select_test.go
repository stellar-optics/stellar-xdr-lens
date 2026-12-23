package lens

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func selectFixtures(tb testing.TB) map[string]string {
	tb.Helper()
	files, err := filepath.Glob("../../testdata/*.txt")
	if err != nil || len(files) == 0 {
		tb.Fatalf("no fixtures found: %v", err)
	}
	payloads := map[string]string{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			tb.Fatal(err)
		}
		payloads[strings.TrimSuffix(filepath.Base(file), ".txt")] = strings.TrimSpace(string(data))
	}
	return payloads
}

// diffTrees describes the first difference between two trees, or returns "".
func diffTrees(got, want *Node, at string) string {
	if got.Name != want.Name || got.Kind != want.Kind || got.TypeName != want.TypeName ||
		got.Note != want.Note || !reflect.DeepEqual(got.Value, want.Value) {
		return fmt.Sprintf("%s: got %+v, want %+v", at, got, want)
	}
	if (got.Children == nil) != (want.Children == nil) || len(got.Children) != len(want.Children) {
		return fmt.Sprintf("%s: got %d children, want %d", at, len(got.Children), len(want.Children))
	}
	for i := range want.Children {
		if d := diffTrees(got.Children[i], want.Children[i], fmt.Sprintf("%s/%s[%d]", at, want.Children[i].Name, i)); d != "" {
			return d
		}
	}
	return ""
}

// queryVariants returns every path in the tree, and spellings of it that rely
// on QueryPath's case folding, prefix matching and wrapper skipping.
func queryVariants(root *Node) map[string]bool {
	paths := map[string]bool{"": true, "Missing": true, "[0]": true, "[99]": true}
	var walk func(n *Node, path string)
	walk = func(n *Node, path string) {
		for i, c := range n.Children {
			child := fmt.Sprintf("%s[%d]", path, i)
			if n.Kind != KindList {
				child = strings.TrimPrefix(path+"."+c.Name, ".")
				paths[c.Name] = true
				paths[strings.ToLower(child)] = true
				paths[child[:len(child)-len(c.Name)/2]] = true
				paths[child+".Missing"] = true
				paths[child+"[0]"] = true
				if _, rest, ok := strings.Cut(child, "."); ok {
					paths[rest] = true
				}
			}
			paths[child] = true
			walk(c, child)
		}
	}
	walk(root, "")
	return paths
}

func TestDecodeSelectedMatchesQueryPath(t *testing.T) {
	t.Parallel()

	for name, payload := range selectFixtures(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			full, err := Decode(payload)
			if err != nil {
				t.Skipf("not a single payload: %v", err)
			}
			for path := range queryVariants(full.Node) {
				want := full.Node.QueryPath(path)
				typeNames := []string{full.Type}
				if !strings.Contains(path, ".") {
					// Detection tries every registered type, which is slow and
					// does not depend on the path, so a sample is enough.
					typeNames = append(typeNames, "")
				}
				for _, typeName := range typeNames {
					got, err := DecodeSelected(payload, typeName, path)
					if want == nil {
						if !errors.Is(err, ErrNodeNotFound) {
							t.Errorf("path %q, type %q: error = %v, want ErrNodeNotFound", path, typeName, err)
						}
						continue
					}
					if err != nil {
						t.Errorf("path %q, type %q: %v", path, typeName, err)
						continue
					}
					if got.Type != full.Type || !reflect.DeepEqual(got.Raw, full.Raw) {
						t.Errorf("path %q, type %q: Type or Raw differs", path, typeName)
					}
					if d := diffTrees(got.Node, want, path); d != "" {
						t.Errorf("path %q, type %q: %s", path, typeName, d)
					}
				}
			}
		})
	}
}

func TestSelectionBuildsOnlyVisitedBranches(t *testing.T) {
	t.Parallel()

	value, err := DecodeAs(selectFixtures(t)["tx_success.env"], "TransactionEnvelope")
	if err != nil {
		t.Fatal(err)
	}
	b := treeBuilder{deferred: map[*Node]deferredChildren{}}
	root := b.build("", reflect.ValueOf(value.Raw).Elem(), 0)
	fee := queryPath(root, "V1.Tx.Fee", b.expand)
	if fee == nil {
		t.Fatal("V1.Tx.Fee not found")
	}
	operations := root.Find("V1.Tx.Operations")
	if operations == nil {
		t.Fatal("the siblings of the selected node should exist")
	}
	if operations.Children != nil {
		t.Error("Operations was built although the path does not visit it")
	}
	if built, whole := countNodes(root), countNodes(value.Node); built*2 > whole {
		t.Errorf("built %d of %d nodes for one field", built, whole)
	}
}

func TestDecodeSelectedErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, payload, typeName string
		want                    error
	}{
		{"empty input", " ", "", ErrEmptyInput},
		{"bad base64", "!!!!", "", ErrInvalidBase64},
		{"unknown type", "AAAAAA==", "Nope", ErrUnknownType},
		{"wrong type", "AAAAAA==", "LedgerHeader", ErrInvalidXDR},
		{"no type matches", "AAAAAAAA", "", ErrNoMatch},
		{"ambiguous type, missing path", "AAAAAA==", "", ErrNodeNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := DecodeSelected(tc.payload, tc.typeName, "Missing"); !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

// BenchmarkSelect compares selecting one field from a whole tree with building
// only the branches that lead to it.
func BenchmarkSelect(b *testing.B) {
	fixtures := selectFixtures(b)
	for _, bc := range []struct{ fixture, path string }{
		{"tx_success.env", "V1.Tx.Fee"},
		{"tx_success.env", "V1.Tx.Operations"},
		// A hook annotates fee bumps, so they are always built whole.
		{"tx_soroban.env", "FeeBump.Tx.Fee"},
	} {
		payload := fixtures[bc.fixture]
		for _, typeName := range []string{"TransactionEnvelope", ""} {
			name := bc.fixture + "/" + bc.path + "/typed"
			if typeName == "" {
				name = bc.fixture + "/" + bc.path + "/detected"
			}
			b.Run(name+"/whole", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					var value *Value
					var err error
					if typeName != "" {
						value, err = DecodeAs(payload, typeName)
					} else {
						value, err = Decode(payload)
					}
					if err != nil || value.Node.QueryPath(bc.path) == nil {
						b.Fatal("selection failed")
					}
				}
			})
			b.Run(name+"/pruned", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, err := DecodeSelected(payload, typeName, bc.path); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
