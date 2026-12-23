package lens

import (
	"fmt"
	"sort"
)

// WASMChange is one difference between the exported interfaces of two modules.
type WASMChange struct {
	// Kind is "added", "removed" or "changed".
	Kind string `json:"kind"`
	// Name is the export name.
	Name string `json:"name"`
	// Export kind: function, table, memory or global.
	ExportKind string `json:"export_kind"`
	// Old and New hold the signatures for functions (empty otherwise).
	Old string `json:"old,omitempty"`
	New string `json:"new,omitempty"`
	// Breaking is true when existing callers can fail: a removed export, a
	// changed signature, or an export that changed kind.
	Breaking bool `json:"breaking"`
}

// WASMDiff is the semantic difference between two contract WASM modules.
type WASMDiff struct {
	Changes []WASMChange `json:"changes"`
}

// HasBreaking reports whether any change can break an existing caller.
func (d *WASMDiff) HasBreaking() bool {
	for _, c := range d.Changes {
		if c.Breaking {
			return true
		}
	}
	return false
}

// DiffWASM compares the exports of two WASM binaries. Adding an export is
// compatible; removing one, or changing a function's parameter or result types,
// is breaking. Changes are ordered by name so the output is deterministic.
func DiffWASM(oldWASM, newWASM []byte) (*WASMDiff, error) {
	oldMod, err := ParseWASM(oldWASM)
	if err != nil {
		return nil, fmt.Errorf("old module: %w", err)
	}
	newMod, err := ParseWASM(newWASM)
	if err != nil {
		return nil, fmt.Errorf("new module: %w", err)
	}

	oldExports := indexExports(oldMod)
	newExports := indexExports(newMod)

	names := make(map[string]struct{}, len(oldExports)+len(newExports))
	for n := range oldExports {
		names[n] = struct{}{}
	}
	for n := range newExports {
		names[n] = struct{}{}
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)

	diff := &WASMDiff{Changes: []WASMChange{}}
	for _, name := range sorted {
		o, inOld := oldExports[name]
		n, inNew := newExports[name]
		switch {
		case !inOld:
			diff.Changes = append(diff.Changes, WASMChange{Kind: "added", Name: name, ExportKind: n.Kind.String(), New: n.Signature})
		case !inNew:
			diff.Changes = append(diff.Changes, WASMChange{Kind: "removed", Name: name, ExportKind: o.Kind.String(), Old: o.Signature, Breaking: true})
		case o.Kind != n.Kind:
			diff.Changes = append(diff.Changes, WASMChange{Kind: "changed", Name: name, ExportKind: n.Kind.String(), Old: o.Kind.String(), New: n.Kind.String(), Breaking: true})
		case o.Signature != n.Signature:
			diff.Changes = append(diff.Changes, WASMChange{Kind: "changed", Name: name, ExportKind: n.Kind.String(), Old: o.Signature, New: n.Signature, Breaking: true})
		}
	}
	return diff, nil
}

func indexExports(mod *WASMModule) map[string]WASMExport {
	m := make(map[string]WASMExport, len(mod.Exports))
	for _, e := range mod.Exports {
		m[e.Name] = e
	}
	return m
}
