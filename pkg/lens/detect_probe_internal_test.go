package lens

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// corpusPayloads returns every single-payload fixture in testdata, decoded to
// raw bytes and keyed by file name. Files that are not one base64 payload,
// such as the manifest and multi-payload batches, are skipped.
func corpusPayloads(t *testing.T) map[string][]byte {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "..", "testdata", "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string][]byte, len(paths))
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(raw) == 0 {
			continue
		}
		out[filepath.Base(path)] = raw
	}
	if len(out) < 50 {
		t.Fatalf("found only %d payload fixtures; the corpus moved or the glob is wrong", len(out))
	}
	return out
}

// TestTreeIsEmptyMatchesBuiltTree is what lets detection drop empty
// candidates without building them: for every fixture and every registry type
// that decodes it, treeIsEmpty must agree with whether buildNode returns nil.
func TestTreeIsEmptyMatchesBuiltTree(t *testing.T) {
	t.Parallel()

	checked := 0
	for name, raw := range corpusPayloads(t) {
		for _, typ := range registryEntries() {
			dest := typ.new()
			if err := unmarshalXDR(raw, dest, typ.name); err != nil {
				continue
			}
			rv := reflect.ValueOf(dest).Elem()
			want := buildNodeCancel(nil, "", rv, 0) == nil
			if got := treeIsEmpty(rv); got != want {
				t.Errorf("%s as %s: treeIsEmpty = %v, buildNode returned nil = %v", name, typ.name, got, want)
			}
			checked++
		}
	}
	if checked < 100 {
		t.Fatalf("compared only %d decodes; want broad coverage of the registry", checked)
	}
}

func TestTreeIsEmptyEdgeShapes(t *testing.T) {
	t.Parallel()

	hash := xdr.Hash{1}
	tests := []struct {
		name  string
		value any
		empty bool
	}{
		{name: "nil value", value: nil, empty: true},
		{name: "nil pointer", value: (*xdr.Hash)(nil), empty: true},
		{name: "pointer to value", value: &hash, empty: false},
		{name: "nil byte slice", value: []byte(nil), empty: true},
		{name: "nil list", value: []xdr.Uint32(nil), empty: true},
		{name: "empty list", value: []xdr.Uint32{}, empty: false},
		{name: "nil map", value: map[string]int(nil), empty: false},
		{name: "struct", value: xdr.TimeBounds{}, empty: false},
		{name: "scalar", value: xdr.Uint32(0), empty: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rv := reflect.ValueOf(tc.value)
			if built := buildNode("", rv, 0) == nil; built != tc.empty {
				t.Fatalf("test expectation is wrong: buildNode returned nil = %v", built)
			}
			if got := treeIsEmpty(rv); got != tc.empty {
				t.Errorf("treeIsEmpty = %v, want %v", got, tc.empty)
			}
		})
	}
}

// TestTreeIsEmptyDefersToEnrichers covers a nil slice whose type has an
// Enricher: buildNode offers it to the enricher before pruning it, so whether
// it is empty depends on what the enricher returns.
func TestTreeIsEmptyDefersToEnrichers(t *testing.T) {
	t.Parallel()

	rv := reflect.ValueOf(xdr.Signature(nil))
	want := buildNode("", rv, 0) == nil
	if got := treeIsEmpty(rv); got != want {
		t.Errorf("treeIsEmpty(nil Signature) = %v, buildNode returned nil = %v", got, want)
	}
}

// TestDetectBestMatchesDetectWinner checks the probe phase picks the type
// DetectContext ranks first, for every fixture in the corpus, and that a tree
// it built while ranking is the winner's.
func TestDetectBestMatchesDetectWinner(t *testing.T) {
	t.Parallel()

	for name, raw := range corpusPayloads(t) {
		payload := base64.StdEncoding.EncodeToString(raw)
		cands, detectErr := Detect(payload)
		best, bestErr := detectBest(t.Context(), payload)
		if (detectErr == nil) != (bestErr == nil) {
			t.Errorf("%s: Detect error = %v, detectBest error = %v", name, detectErr, bestErr)
			continue
		}
		if detectErr != nil {
			if detectErr.Error() != bestErr.Error() {
				t.Errorf("%s: Detect error %q, detectBest error %q", name, detectErr, bestErr)
			}
			continue
		}
		if best.t.name != cands[0].Type {
			t.Errorf("%s: detectBest = %s, Detect ranks %s first", name, best.t.name, cands[0].Type)
		}
		if best.value != nil && (best.value.Type != best.t.name || !reflect.DeepEqual(best.value.Raw, best.dest)) {
			t.Errorf("%s: detectBest kept a tree for %s, not for its winner %s", name, best.value.Type, best.t.name)
		}
	}
}

func TestPickWinner(t *testing.T) {
	t.Parallel()

	small := func(name string, priority int) probe {
		return probe{t: xdrType{name: name, priority: priority}, dest: new(xdr.Uint32)}
	}
	// A struct with a list grows with its length, so tree size decides
	// between equal priorities on a long payload.
	sized := func(name string, priority, ops int) probe {
		v := &xdr.TransactionMetaV3{Operations: make([]xdr.OperationMeta, ops)}
		return probe{t: xdrType{name: name, priority: priority}, dest: v}
	}

	tests := []struct {
		name      string
		decoded   []probe
		rawLen    int
		want      string
		wantBuilt bool
	}{
		{name: "single candidate", decoded: []probe{small("Only", 1)}, rawLen: 64, want: "Only"},
		{name: "short payload ranks by priority", decoded: []probe{small("Low", 1), small("High", 5)}, rawLen: 8, want: "High"},
		{name: "short payload tie keeps the first", decoded: []probe{small("First", 3), small("Second", 3)}, rawLen: 4, want: "First"},
		{name: "long payload ranks by tree size", decoded: []probe{sized("Small", 3, 1), sized("Large", 3, 4)}, rawLen: 64, want: "Large", wantBuilt: true},
		{name: "long payload tie keeps the first", decoded: []probe{sized("First", 3, 2), sized("Second", 3, 2)}, rawLen: 64, want: "First", wantBuilt: true},
		{name: "priority outweighs size", decoded: []probe{sized("Big", 1, 50), sized("Common", 2, 1)}, rawLen: 64, want: "Common", wantBuilt: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := pickWinner(tc.decoded, tc.rawLen)
			if err != nil {
				t.Fatalf("pickWinner() error = %v", err)
			}
			if got.t.name != tc.want {
				t.Errorf("pickWinner() = %s, want %s", got.t.name, tc.want)
			}
			if built := got.value != nil; built != tc.wantBuilt {
				t.Errorf("winner tree built = %v, want %v", built, tc.wantBuilt)
			}
		})
	}
}
