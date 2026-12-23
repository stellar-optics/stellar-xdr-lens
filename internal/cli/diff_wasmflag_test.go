package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// wasmWith builds a module exporting one no-argument function per name.
func wasmWith(names ...string) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x00, 0x61, 0x73, 0x6D, 0x01, 0x00, 0x00, 0x00})
	sec := func(id byte, body []byte) { buf.WriteByte(id); buf.WriteByte(byte(len(body))); buf.Write(body) }
	n := byte(len(names))
	types := []byte{n}
	funcs := []byte{n}
	exps := []byte{n}
	code := []byte{n}
	for i, name := range names {
		types = append(types, 0x60, 0, 0)
		funcs = append(funcs, byte(i))
		exps = append(exps, byte(len(name)))
		exps = append(exps, name...)
		exps = append(exps, 0x00, byte(i))
		code = append(code, 0x02, 0x00, 0x0B)
	}
	sec(1, types)
	sec(3, funcs)
	sec(7, exps)
	sec(10, code)
	return buf.Bytes()
}

func TestDiffWASMFlag(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "old.wasm")
	newPath := filepath.Join(dir, "new.wasm")
	if err := os.WriteFile(oldPath, wasmWith("keep", "gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, wasmWith("keep", "fresh"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	cmd := newDiffCmd(&globalFlags{}, &out, strings.NewReader(""))
	cmd.SetArgs([]string{"--wasm", oldPath, newPath})
	err := cmd.Execute()
	if !errors.Is(err, errBreakingWASM) {
		t.Fatalf("error = %v, want errBreakingWASM", err)
	}
	for _, want := range []string{"- function gone", "BREAKING", "+ function fresh"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	cmd = newDiffCmd(&globalFlags{}, &out, strings.NewReader(""))
	cmd.SetArgs([]string{"--wasm", oldPath, oldPath})
	if err := cmd.Execute(); err != nil || !strings.Contains(out.String(), "No interface changes") {
		t.Fatalf("identical modules: err=%v out=%q", err, out.String())
	}
}
