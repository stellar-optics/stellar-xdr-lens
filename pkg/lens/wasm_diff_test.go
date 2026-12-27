package lens

import (
	"bytes"
	"testing"
)

type testExport struct {
	name   string
	params int // number of i32 parameters
}

// buildExportsWASM builds a module that exports one function per entry, each
// taking `params` i32 values and returning nothing.
func buildExportsWASM(exports []testExport) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x00, 0x61, 0x73, 0x6D, 0x01, 0x00, 0x00, 0x00})
	section := func(id byte, body []byte) {
		buf.WriteByte(id)
		buf.WriteByte(byte(len(body)))
		buf.Write(body)
	}
	var types, funcs, exps, code bytes.Buffer
	types.WriteByte(byte(len(exports)))
	funcs.WriteByte(byte(len(exports)))
	exps.WriteByte(byte(len(exports)))
	code.WriteByte(byte(len(exports)))
	for i, e := range exports {
		types.WriteByte(0x60)
		types.WriteByte(byte(e.params))
		for j := 0; j < e.params; j++ {
			types.WriteByte(0x7F)
		}
		types.WriteByte(0)
		funcs.WriteByte(byte(i))
		exps.WriteByte(byte(len(e.name)))
		exps.WriteString(e.name)
		exps.WriteByte(0x00)
		exps.WriteByte(byte(i))
		code.Write([]byte{0x02, 0x00, 0x0B})
	}
	section(1, types.Bytes())
	section(3, funcs.Bytes())
	section(7, exps.Bytes())
	section(10, code.Bytes())
	return buf.Bytes()
}

func TestDiffWASMClassifiesChanges(t *testing.T) {
	oldW := buildExportsWASM([]testExport{{"keep", 1}, {"gone", 0}, {"resig", 1}})
	newW := buildExportsWASM([]testExport{{"keep", 1}, {"resig", 2}, {"fresh", 0}})

	d, err := DiffWASM(oldW, newW)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]WASMChange{}
	for _, c := range d.Changes {
		got[c.Name] = c
	}
	if len(got) != 3 {
		t.Fatalf("changes = %+v, want gone, resig and fresh only", d.Changes)
	}
	if c := got["gone"]; c.Kind != "removed" || !c.Breaking {
		t.Errorf("gone = %+v, want a breaking removal", c)
	}
	if c := got["resig"]; c.Kind != "changed" || !c.Breaking || c.Old == c.New {
		t.Errorf("resig = %+v, want a breaking signature change", c)
	}
	if c := got["fresh"]; c.Kind != "added" || c.Breaking {
		t.Errorf("fresh = %+v, want a non-breaking addition", c)
	}
	if !d.HasBreaking() {
		t.Error("HasBreaking = false, want true")
	}
}

func TestDiffWASMCompatibleAndIdentical(t *testing.T) {
	base := buildExportsWASM([]testExport{{"a", 0}})
	d, err := DiffWASM(base, base)
	if err != nil || len(d.Changes) != 0 || d.HasBreaking() {
		t.Fatalf("identical modules: %+v, %v", d, err)
	}
	d, err = DiffWASM(base, buildExportsWASM([]testExport{{"a", 0}, {"b", 1}}))
	if err != nil || len(d.Changes) != 1 || d.HasBreaking() {
		t.Fatalf("addition only: %+v, %v", d, err)
	}
}

func TestDiffWASMRejectsBadInput(t *testing.T) {
	if _, err := DiffWASM([]byte("nope"), buildExportsWASM(nil)); err == nil {
		t.Fatal("want an error for a non-WASM old module")
	}
}
