package lens

import (
	"strings"
	"testing"
)

func TestLookupSorobanHostFunction(t *testing.T) {
	cases := []struct{ module, field, name, category string }{
		{"x", "3", "get_ledger_sequence", "context"},
		{"d", "_", "call", "call"},
		{"i", "2", "obj_to_i64", "int"},
		{"l", "_", "put_contract_data", "ledger"},
	}
	for _, tc := range cases {
		hf, ok := LookupSorobanHostFunction(tc.module, tc.field)
		if !ok || hf.Name != tc.name || hf.Category != tc.category || hf.Doc == "" {
			t.Errorf("%s::%s = %+v, %v; want %s in %s with a doc", tc.module, tc.field, hf, ok, tc.name, tc.category)
		}
	}
	if _, ok := LookupSorobanHostFunction("env", "log"); ok {
		t.Error("an unknown import must not resolve")
	}
}

func TestInspectNamesAndGroupsImports(t *testing.T) {
	mod := &WASMModule{Imports: []WASMImport{
		{Module: "env", Field: "log", Kind: ExportKindFunction, Signature: "() -> ()"},
		{Module: "l", Field: "_", Kind: ExportKindFunction, Signature: "(i64, i64) -> i64"},
		{Module: "x", Field: "3", Kind: ExportKindFunction, Signature: "() -> i64"},
	}}
	for i := range mod.Imports {
		imp := &mod.Imports[i]
		if hf, ok := LookupSorobanHostFunction(imp.Module, imp.Field); ok {
			imp.HostFunction = &hf
		}
	}
	out := mod.Inspect()
	for _, want := range []string{"put_contract_data", "get_ledger_sequence", " ledger:", " context:", "env::log"} {
		if !strings.Contains(out, want) {
			t.Errorf("Inspect output missing %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "env::log") < strings.Index(out, " ledger:") {
		t.Errorf("unknown imports must come after the named categories:\n%s", out)
	}
}
