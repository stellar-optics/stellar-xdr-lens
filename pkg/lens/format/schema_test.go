package format_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens/format"
)

// validateJSON implements the subset of JSON Schema draft 2020-12 used by the
// schemas under docs/schema. Keeping it in tests avoids adding a validator
// dependency to the module.
func validateJSON(t *testing.T, schema map[string]any, doc any, path string) []string {
	return validateJSONRoot(t, schema, schema, doc, path)
}

func validateJSONRoot(t *testing.T, root, schema map[string]any, doc any, path string) []string {
	t.Helper()
	var errs []string
	if ref, ok := schema["$ref"].(string); ok {
		if !strings.HasPrefix(ref, "#/$defs/") {
			return []string{fmt.Sprintf("%s: unsupported $ref %q", path, ref)}
		}
		defs, _ := root["$defs"].(map[string]any)
		target, _ := defs[strings.TrimPrefix(ref, "#/$defs/")].(map[string]any)
		if target == nil {
			return []string{fmt.Sprintf("%s: unresolved $ref %q", path, ref)}
		}
		return validateJSONRoot(t, root, target, doc, path)
	}
	if c, ok := schema["const"]; ok && !reflect.DeepEqual(c, doc) {
		errs = append(errs, fmt.Sprintf("%s: got %v, want const %v", path, doc, c))
	}
	if enum, ok := schema["enum"].([]any); ok {
		found := false
		for _, v := range enum {
			if reflect.DeepEqual(v, doc) {
				found = true
				break
			}
		}
		if !found {
			errs = append(errs, fmt.Sprintf("%s: got %v, not in enum %v", path, doc, enum))
		}
	}
	if typ, ok := schema["type"].(string); ok && !matchesType(typ, doc) {
		errs = append(errs, fmt.Sprintf("%s: got %T, want %s", path, doc, typ))
		return errs
	}
	obj, isObj := doc.(map[string]any)
	if isObj {
		if req, ok := schema["required"].([]any); ok {
			for _, r := range req {
				key, _ := r.(string)
				if _, present := obj[key]; !present {
					errs = append(errs, fmt.Sprintf("%s: missing required property %q", path, key))
				}
			}
		}
		props, _ := schema["properties"].(map[string]any)
		if add, ok := schema["additionalProperties"].(bool); ok && !add {
			for key := range obj {
				if _, known := props[key]; !known {
					errs = append(errs, fmt.Sprintf("%s: unexpected property %q", path, key))
				}
			}
		}
		for key, raw := range obj {
			if sub, ok := props[key].(map[string]any); ok {
				errs = append(errs, validateJSONRoot(t, root, sub, raw, path+"."+key)...)
			}
		}
	}
	if arr, isArr := doc.([]any); isArr {
		if items, ok := schema["items"].(map[string]any); ok {
			for i, item := range arr {
				errs = append(errs, validateJSONRoot(t, root, items, item, fmt.Sprintf("%s[%d]", path, i))...)
			}
		}
	}
	return errs
}

func matchesType(want string, doc any) bool {
	switch want {
	case "object":
		_, ok := doc.(map[string]any)
		return ok
	case "array":
		_, ok := doc.([]any)
		return ok
	case "string":
		_, ok := doc.(string)
		return ok
	case "boolean":
		_, ok := doc.(bool)
		return ok
	case "integer":
		f, ok := doc.(float64)
		return ok && math.Trunc(f) == f
	case "number":
		_, ok := doc.(float64)
		return ok
	case "null":
		return doc == nil
	default:
		return true
	}
}

func loadSchema(t *testing.T, name string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "schema", name))
	if err != nil {
		t.Fatalf("reading schema %s: %v", name, err)
	}
	var schema map[string]any
	if err := json.Unmarshal(b, &schema); err != nil {
		t.Fatalf("parsing schema %s: %v", name, err)
	}
	return schema
}

func validateMarshal(t *testing.T, schema map[string]any, value any) {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var doc any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if errs := validateJSON(t, schema, doc, "$"); len(errs) > 0 {
		t.Fatalf("schema validation failed:\n%s\n%s", strings.Join(errs, "\n"), b)
	}
}

func fixtureValues(t *testing.T) map[string]*lens.Value {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "..", "..", "testdata", "*.txt"))
	if err != nil {
		t.Fatalf("glob fixtures: %v", err)
	}
	sort.Strings(paths)
	values := make(map[string]*lens.Value)
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		payload := strings.TrimSpace(string(b))
		if payload == "" {
			continue
		}
		v, err := lens.Decode(payload)
		if err != nil {
			continue
		}
		values[filepath.Base(path)] = v
	}
	if len(values) < 20 {
		t.Fatalf("only %d testdata fixtures decoded; expected the corpus", len(values))
	}
	return values
}

func TestDecodeJSONValidatesAgainstSchema(t *testing.T) {
	t.Parallel()

	schema := loadSchema(t, "decode.schema.json")
	values := fixtureValues(t)
	for name, v := range values {
		var buf bytes.Buffer
		if err := format.NewJSONFormatter().Format(&buf, v); err != nil {
			t.Errorf("%s: JSONFormatter error = %v", name, err)
			continue
		}
		var doc any
		if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
			t.Errorf("%s: invalid JSON: %v", name, err)
			continue
		}
		if errs := validateJSON(t, schema, doc, "$"); len(errs) > 0 {
			t.Errorf("%s: decode JSON violates schema:\n%s", name, strings.Join(errs, "\n"))
		}
	}
}

func TestExplainJSONValidatesAgainstSchema(t *testing.T) {
	t.Parallel()

	schema := loadSchema(t, "explain.schema.json")
	values := fixtureValues(t)
	checked := 0
	for name, v := range values {
		summary, err := lens.Explain(v)
		if err != nil {
			continue
		}
		checked++
		if summary.SchemaVersion != 1 {
			t.Errorf("%s: SchemaVersion = %d, want 1", name, summary.SchemaVersion)
		}
		validateMarshal(t, schema, summary)
	}
	if checked == 0 {
		t.Fatal("no fixture produced an explain summary")
	}
}

func TestDiffAndMetaDiffJSONValidateAgainstSchema(t *testing.T) {
	t.Parallel()

	diffSchema := loadSchema(t, "diff.schema.json")
	metaSchema := loadSchema(t, "meta-diff.schema.json")
	values := fixtureValues(t)

	for name, v := range values {
		result, err := lens.Diff(v, v)
		if err != nil {
			t.Errorf("%s: Diff(v, v) error = %v", name, err)
			continue
		}
		validateMarshal(t, diffSchema, format.BuildDiffDocument(result))
	}

	metaChecked := 0
	paths, err := filepath.Glob(filepath.Join("..", "..", "..", "testdata", "*.txt"))
	if err != nil {
		t.Fatalf("glob fixtures: %v", err)
	}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		payload := strings.TrimSpace(string(b))
		var meta *xdr.TransactionMeta
		if v, err := lens.DecodeAs(payload, "TransactionMeta"); err == nil {
			meta, _ = v.Raw.(*xdr.TransactionMeta)
		} else if v4, err := lens.DecodeAs(payload, "TransactionMetaV4"); err == nil {
			if m4, ok := v4.Raw.(*xdr.TransactionMetaV4); ok {
				meta = &xdr.TransactionMeta{V: 4, V4: m4}
			}
		}
		if meta == nil {
			continue
		}
		delta, err := lens.DiffTransactionMetaBalances(meta)
		if err != nil {
			continue
		}
		metaChecked++
		if delta.SchemaVersion != 1 {
			t.Errorf("%s: meta-diff SchemaVersion = %d, want 1", filepath.Base(path), delta.SchemaVersion)
		}
		validateMarshal(t, metaSchema, delta)
	}
	if metaChecked == 0 {
		t.Fatal("no TransactionMeta fixture produced a meta-diff result")
	}
}
