package lens

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// Kind classifies a Node in the neutral tree.
type Kind uint8

const (
	// KindScalar is a leaf value: number, string, bool, enum name, hex blob.
	KindScalar Kind = iota
	// KindStruct is a named record with ordered fields.
	KindStruct
	// KindList is an ordered sequence of values.
	KindList
	// KindBytes is a leaf binary value whose Value is []byte. Using a distinct
	// kind allows the differ to normalize representations (hex, base64, raw
	// byte slices) before comparing, so that encoding differences are not
	// reported as semantic changes.
	KindBytes
)

func (k Kind) String() string {
	switch k {
	case KindScalar:
		return "scalar"
	case KindStruct:
		return "struct"
	case KindList:
		return "list"
	case KindBytes:
		return "bytes"
	default:
		return "unknown"
	}
}

// Node is the neutral, format-independent representation of a decoded XDR
// value. Every formatter and the differ consume Node trees rather than the
// concrete xdr.* Go types, which keeps rendering and diffing decoupled from
// the 400-odd generated XDR structs.
//
// A Node is a tree: Children is populated for KindStruct and KindList, and
// Value is populated for KindScalar.
type Node struct {
	// Name is the field name within the parent. Empty at the root and for
	// list elements (which are addressed by index).
	Name string
	// Kind determines whether Value or Children carries the payload.
	Kind Kind
	// TypeName is the originating XDR type, e.g. "TransactionEnvelope".
	// It is best-effort and may be empty for anonymous values.
	TypeName string
	// Value holds the payload for KindScalar. It is one of: string, bool,
	// int64, uint64, or float64, so that formatters need no reflection.
	Value any
	// Note carries a human-friendly rendering derived by an enricher, such
	// as a strkey address or a formatted amount. Formatters show it
	// alongside the raw Value.
	Note string
	// Children holds the members of a struct or the elements of a list.
	Children []*Node
}

// IsZero reports whether the node carries no meaningful payload.
func (n *Node) IsZero() bool {
	return n == nil || (n.Kind == KindScalar && n.Value == nil && n.Note == "")
}

// Child returns the first direct child with the given name, or nil.
func (n *Node) Child(name string) *Node {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// Find walks a dotted path such as "Result.Results[0].Code" and returns the
// node at that location, or nil when the path does not resolve.
func (n *Node) Find(path string) *Node {
	cur := n
	for _, seg := range splitPath(path) {
		if cur == nil {
			return nil
		}
		if seg.index >= 0 {
			if seg.name != "" {
				cur = cur.Child(seg.name)
				if cur == nil {
					return nil
				}
			}
			if seg.index >= len(cur.Children) {
				return nil
			}
			cur = cur.Children[seg.index]
			continue
		}
		cur = cur.Child(seg.name)
	}
	return cur
}

// QueryPath walks a path such as "tx.seqNum" or "V1.Tx.Fee" and returns the
// node at that location, or nil when the path does not resolve. Matching is
// case-insensitive and tolerates the union-variant wrappers and "Op" suffixes
// that appear in the underlying XDR struct field names, so shell-friendly
// paths like "tx.seqNum" resolve to the same node as "V1.Tx.SeqNum".
func (n *Node) QueryPath(path string) *Node {
	return queryPath(n, path, nil)
}

// queryPath implements QueryPath. The expand function, when set, is called
// before a node's children are read, which lets a partially built tree fill
// them in on demand; see treeBuilder.
func queryPath(n *Node, path string, expand func(*Node)) *Node {
	cur := n
	for _, seg := range splitPath(path) {
		if cur == nil {
			return nil
		}
		if seg.index >= 0 {
			if seg.name != "" {
				child := findChildNode(cur, seg.name, expand)
				if child == nil {
					return nil
				}
				cur = child
			}
			if expand != nil && cur != nil {
				expand(cur)
			}
			if cur == nil || cur.Kind != KindList {
				// Allow indexing into a struct's children as a fallback.
				if cur == nil || seg.index >= len(cur.Children) {
					return nil
				}
			}
			if seg.index >= len(cur.Children) {
				return nil
			}
			cur = cur.Children[seg.index]
			continue
		}
		child := findChildNode(cur, seg.name, expand)
		if child == nil {
			return nil
		}
		cur = child
	}
	return cur
}

// findChildNode resolves a single path segment against n's subtree. It tries
// a direct case-insensitive match first, then an unambiguous case-insensitive
// prefix match (so "payment" resolves to "PaymentOp"), and finally descends a
// few levels to skip union-variant wrappers such as the "V1" arm of an
// envelope.
//
// A prefix that matches more than one sibling is ambiguous: two fields such as
// Amount and AmountBought both start with "Amount", so guessing between them
// would silently return the wrong value. In that case the lookup returns nil
// unless a deeper exact match resolves it.
func findChildNode(n *Node, name string, expand func(*Node)) *Node {
	if n == nil || name == "" {
		return nil
	}
	if expand != nil {
		expand(n)
	}
	needle := strings.ToLower(name)

	// Direct match (case-insensitive).
	if c := n.childLower(needle); c != nil {
		return c
	}
	// Unambiguous prefix match (case-insensitive): "payment" -> "PaymentOp".
	var only *Node
	for _, c := range n.Children {
		if !hasLowerPrefix(c.Name, needle) {
			continue
		}
		if only != nil {
			// Two siblings share the prefix. Do not pick one arbitrarily.
			return findChildNodeDeep(n, needle, 3, expand)
		}
		only = c
	}
	if only != nil {
		return only
	}

	// Descend into children to skip wrappers (e.g. V1 -> Tx). Bound the
	// search depth to avoid runaway traversal on large trees.
	return findChildNodeDeep(n, needle, 3, expand)
}

// findChildNodeDeep searches n's subtree for name, preferring an exact match
// over a prefix match at every level. It only returns a prefix match when it
// is the single such sibling; an ambiguous prefix is never resolved to an
// arbitrary child.
func findChildNodeDeep(n *Node, needle string, depth int, expand func(*Node)) *Node {
	if n == nil || depth <= 0 {
		return nil
	}
	if expand != nil {
		expand(n)
	}
	// Exact matches win over prefix matches, at this level first and then
	// deeper, so "Amount" resolves to Amount even when AmountBought exists.
	if c := n.childLower(needle); c != nil {
		return c
	}
	var only *Node
	ambiguous := false
	for _, c := range n.Children {
		if !hasLowerPrefix(c.Name, needle) {
			continue
		}
		if only == nil {
			only = c
			continue
		}
		ambiguous = true
		break
	}
	// A deeper exact match beats a prefix match at this level.
	for _, c := range n.Children {
		if res := findChildNodeDeep(c, needle, depth-1, expand); res != nil {
			return res
		}
	}
	if ambiguous {
		return nil
	}
	return only
}

// childLower returns the first child of n whose lower-cased name is lower.
func (n *Node) childLower(lower string) *Node {
	for _, c := range n.Children {
		if equalsLower(c.Name, lower) {
			return c
		}
	}
	return nil
}

// equalsLower reports whether strings.ToLower(name) == lower, without
// allocating when name is ASCII, as XDR field names are.
func equalsLower(name, lower string) bool {
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= utf8.RuneSelf {
			return strings.ToLower(name) == lower
		}
		if i >= len(lower) || lowerASCII(c) != lower[i] {
			return false
		}
	}
	return len(name) == len(lower)
}

// hasLowerPrefix reports whether strings.ToLower(name) starts with lower,
// without allocating when name is ASCII.
func hasLowerPrefix(name, lower string) bool {
	for i := 0; i < len(lower); i++ {
		if i >= len(name) {
			return false
		}
		c := name[i]
		if c >= utf8.RuneSelf {
			return strings.HasPrefix(strings.ToLower(name), lower)
		}
		if lowerASCII(c) != lower[i] {
			return false
		}
	}
	return true
}

func lowerASCII(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

// String renders the scalar payload for display. Struct and list nodes render
// as a short type summary rather than their full contents.
func (n *Node) String() string {
	if n == nil {
		return "<nil>"
	}
	switch n.Kind {
	case KindScalar, KindBytes:
		if n.Value == nil {
			return n.Note
		}
		s := fmt.Sprintf("%v", n.Value)
		if n.Note != "" {
			return s + " (" + n.Note + ")"
		}
		return s
	case KindList:
		return fmt.Sprintf("[%d item(s)]", len(n.Children))
	default:
		if n.TypeName != "" {
			return n.TypeName
		}
		return "{...}"
	}
}

// maxDepth bounds the tree walk. XDR itself is decoded with the SDK's own
// depth limit, so this is a second belt-and-braces guard against a
// pathological value producing an unbounded walk.
const maxDepth = 200

// Buffers larger than these limits are left to the garbage collector, so one
// unusually wide struct or large WASM blob does not stay pinned in a pool.
const (
	maxPooledChildren = 256
	maxPooledBytes    = 64 << 10
)

// childScratchPool and byteScratchPool hold the temporary buffers used while a
// tree is built. Nothing reachable from a finished Node refers to them. They
// store pointers so that returning a buffer does not itself allocate.
var (
	childScratchPool sync.Pool // of *[]*Node
	byteScratchPool  sync.Pool // of *[]byte
)

// getChildScratch returns an empty buffer for collecting a node's children.
func getChildScratch() *[]*Node {
	if scratch, ok := childScratchPool.Get().(*[]*Node); ok {
		return scratch
	}
	scratch := make([]*Node, 0, 32)
	return &scratch
}

// releaseChildScratch copies children into an exactly sized slice and returns
// the buffer to the pool. The buffer is cleared first so the pool never keeps a
// finished tree alive. With no children the result is nil, as for a node that
// was never appended to.
func releaseChildScratch(scratch *[]*Node, children []*Node) []*Node {
	var out []*Node
	if len(children) > 0 {
		out = make([]*Node, len(children))
		copy(out, children)
	}
	if cap(children) > maxPooledChildren {
		return out
	}
	clear(children)
	*scratch = children[:0]
	childScratchPool.Put(scratch)
	return out
}

// getByteScratch returns an empty buffer for rendering a byte sequence.
func getByteScratch() *[]byte {
	if scratch, ok := byteScratchPool.Get().(*[]byte); ok {
		return scratch
	}
	scratch := make([]byte, 0, 128)
	return &scratch
}

// releaseByteScratch returns buf, which may have grown from scratch, to the pool.
func releaseByteScratch(scratch *[]byte, buf []byte) {
	if cap(buf) > maxPooledBytes {
		return
	}
	*scratch = buf[:0]
	byteScratchPool.Put(scratch)
}

// nodeHooks maps a concrete XDR type to a function that appends derived
// children to its struct node once the declared fields have been walked. It is
// the extension point for content that is not itself an XDR field but is
// embedded in one: a Soroban contract's WASM code section, for example. A hook
// receives the concrete decoded value, not a reflect.Value, so feature files
// stay free of reflection.
//
// Hooks are registered from feature init functions before any decoding
// happens and the map is read-only afterwards, so it needs no locking.
var nodeHooks = map[reflect.Type]func(*Node, any){}

// nodeHooksWithOptions is the options-aware counterpart of nodeHooks for hooks
// that depend on EnrichOptions (such as the ledger close interval).
var nodeHooksWithOptions = map[reflect.Type]func(*Node, any, EnrichOptions){}

// runNodeHook invokes the hook registered for rv's type using default options.
func runNodeHook(n *Node, rv reflect.Value) {
	runNodeHookWithOptions(n, rv, EnrichOptions{})
}

// runNodeHookWithOptions invokes the hook registered for rv's type, if any.
// Hooks walk untrusted input, so one that panics is treated as absent rather
// than being allowed to take the process down.
func runNodeHookWithOptions(n *Node, rv reflect.Value, opts EnrichOptions) {
	if hook, found := nodeHooksWithOptions[rv.Type()]; found {
		defer func() {
			if r := recover(); r != nil {
				rethrowFatalRuntimePanic(r)
				return
			}
		}()
		hook(n, rv.Interface(), opts)
		return
	}
	hook, found := nodeHooks[rv.Type()]
	if !found {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			rethrowFatalRuntimePanic(r)
			return
		}
	}()
	hook(n, rv.Interface())
}

var scpTimingType = reflect.TypeOf(xdr.ConfigSettingScpTiming{})

// extractScpTimingInterval scans rv for an embedded ConfigSettingScpTiming
// value with a positive LedgerTargetCloseTimeMilliseconds and returns it as a
// time.Duration, or 0 if none is present. This allows sibling TTL and archival
// durations in the same decoded value (e.g. a ConfigUpgradeSet, LedgerCloseMeta
// or TransactionMeta) to automatically adopt the network's target close time.
func extractScpTimingInterval(rv reflect.Value, depth int) time.Duration {
	if depth > maxDepth || !rv.IsValid() {
		return 0
	}
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return 0
		}
		rv = rv.Elem()
	}
	if rv.Type() == scpTimingType {
		if timing, ok := rv.Interface().(xdr.ConfigSettingScpTiming); ok && timing.LedgerTargetCloseTimeMilliseconds > 0 {
			return time.Duration(timing.LedgerTargetCloseTimeMilliseconds) * time.Millisecond
		}
		return 0
	}
	switch rv.Kind() {
	case reflect.Struct:
		rt := rv.Type()
		for i := range rv.NumField() {
			if rt.Field(i).PkgPath != "" {
				continue
			}
			if d := extractScpTimingInterval(rv.Field(i), depth+1); d > 0 {
				return d
			}
		}
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return 0
		}
		for i := range rv.Len() {
			if d := extractScpTimingInterval(rv.Index(i), depth+1); d > 0 {
				return d
			}
		}
	}
	return 0
}

// nodeFor builds a Node tree for an arbitrary decoded value. It is the
// entry point node hooks use to graft values they find inside a field, such
// as the spec entries embedded in contract bytecode, onto the main tree.
func nodeFor(name string, v any) *Node {
	if v == nil {
		return nil
	}
	return buildNode(name, reflect.ValueOf(v), 0)
}

// buildNode converts an arbitrary decoded XDR value into a neutral Node tree.
//
// This function, and the enricher lookup it calls, are the only places in the
// project that use reflection. Everything downstream — formatters, the
// differ, explain — operates on Node. Keeping the reflection confined here is
// deliberate: adding a new output format never requires touching reflect.
func buildNode(name string, rv reflect.Value, depth int) *Node {
	return buildNodeWithOptions(nil, EnrichOptions{}, name, rv, depth)
}

// buildNodeCancel is buildNode with periodic cancellation checks. Once c has
// stopped the partial tree is meaningless and the caller must discard it.
func buildNodeCancel(c *canceller, name string, rv reflect.Value, depth int) *Node {
	return buildNodeWithOptions(c, EnrichOptions{}, name, rv, depth)
}

// buildNodeWithOptions is buildNodeCancel carrying EnrichOptions. At the root
// (depth == 0), if no explicit LedgerCloseInterval was configured, any
// ConfigSettingScpTiming present in rv supplies the interval for sibling
// durations in the same decoded value.
func buildNodeWithOptions(c *canceller, opts EnrichOptions, name string, rv reflect.Value, depth int) *Node {
	b := treeBuilder{c: c, opts: opts}
	return b.build(name, rv, depth)
}

// treeBuilder converts decoded values into Node trees.
//
// By default it builds whole trees. When deferred is set it stops at every
// struct, list and map, records the value there, and leaves Children empty
// until expand is called for that node. A path query over such a tree builds
// only the branches it visits.
type treeBuilder struct {
	c        *canceller
	opts     EnrichOptions
	deferred map[*Node]deferredChildren
}

// deferredChildren is what expand needs to fill in a node's children.
type deferredChildren struct {
	rv    reflect.Value
	depth int
}

// expand fills in the children of n if they were deferred. Containers among
// those children are deferred in turn.
func (b *treeBuilder) expand(n *Node) {
	if d, ok := b.deferred[n]; ok {
		delete(b.deferred, n)
		b.fill(n, d.rv, d.depth)
	}
}

// complete builds everything that is still deferred at or beneath n.
func (b *treeBuilder) complete(n *Node) {
	if d, ok := b.deferred[n]; ok {
		delete(b.deferred, n)
		whole := treeBuilder{c: b.c, opts: b.opts}
		whole.fill(n, d.rv, d.depth)
		return
	}
	for _, child := range n.Children {
		b.complete(child)
	}
}

// container returns n with its children built, or deferred when the builder
// defers them. A node hook may read or annotate anything beneath its node, so
// a hooked struct is always built whole.
func (b *treeBuilder) container(n *Node, rv reflect.Value, depth int) *Node {
	if b.deferred == nil {
		b.fill(n, rv, depth)
		return n
	}
	_, hooked := nodeHooks[rv.Type()]
	if !hooked {
		_, hooked = nodeHooksWithOptions[rv.Type()]
	}
	if hooked {
		whole := treeBuilder{c: b.c, opts: b.opts}
		whole.fill(n, rv, depth)
		return n
	}
	b.deferred[n] = deferredChildren{rv: rv, depth: depth}
	return n
}

// build returns the node for rv, or nil when rv is an absent value.
func (b *treeBuilder) build(name string, rv reflect.Value, depth int) *Node {
	if b.c.stopped() {
		return nil
	}
	if depth > maxDepth {
		return &Node{Name: name, Kind: KindScalar, Value: "<max depth exceeded>"}
	}
	if depth == 0 && b.opts.LedgerCloseInterval <= 0 {
		if d := extractScpTimingInterval(rv, 0); d > 0 {
			b.opts.LedgerCloseInterval = d
		}
	}

	// Unwrap pointers and interfaces. A nil pointer means an absent union arm
	// or optional field, which we prune entirely rather than render as null.
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if !rv.IsValid() {
		return nil
	}

	typeName := rv.Type().Name()

	// A registered enricher wins over the generic rendering: this is how
	// AccountId becomes G..., Asset becomes CODE:ISSUER, and so on.
	if note, raw, ok := enrich(rv); ok {
		return &Node{Name: name, Kind: KindScalar, TypeName: typeName, Value: raw, Note: note}
	}

	// Named enum types carry a String() method generated by the XDR
	// toolchain. Using it turns "Code: -13" into a readable constant name,
	// which is most of the value of the tool.
	if s, ok := stringerName(rv); ok {
		return &Node{Name: name, Kind: KindScalar, TypeName: typeName, Value: s}
	}

	switch rv.Kind() {
	case reflect.Struct, reflect.Map:
		return b.container(&Node{Name: name, Kind: KindStruct, TypeName: typeName}, rv, depth)

	case reflect.Slice, reflect.Array:
		if rv.Kind() == reflect.Slice && rv.IsNil() {
			return nil
		}
		// Byte sequences are hashes, signatures and keys. Rendering them as
		// a list of 32 integers is useless, so they become KindBytes nodes
		// whose Value carries the hex-encoded string. KindBytes distinguishes
		// binary fields from arbitrary scalars so the differ can normalise
		// cross-encoding comparisons (hex vs base64 vs raw bytes) in one place.
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			value, note := renderByteSequence(rv)
			return &Node{
				Name:     name,
				Kind:     KindBytes,
				TypeName: typeName,
				Value:    value,
				Note:     note,
			}
		}
		return b.container(&Node{Name: name, Kind: KindList, TypeName: typeName}, rv, depth)

	case reflect.Bool:
		return &Node{Name: name, Kind: KindScalar, TypeName: typeName, Value: rv.Bool()}

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return &Node{Name: name, Kind: KindScalar, TypeName: typeName, Value: rv.Int()}

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return &Node{Name: name, Kind: KindScalar, TypeName: typeName, Value: rv.Uint()}

	case reflect.Float32, reflect.Float64:
		return &Node{Name: name, Kind: KindScalar, TypeName: typeName, Value: rv.Float()}

	case reflect.String:
		return &Node{Name: name, Kind: KindScalar, TypeName: typeName, Value: rv.String()}

	default:
		return &Node{Name: name, Kind: KindScalar, TypeName: typeName, Value: fmt.Sprintf("%v", rv)}
	}
}

// fill builds the children of n, the container node for rv at depth.
func (b *treeBuilder) fill(n *Node, rv reflect.Value, depth int) {
	switch rv.Kind() {
	case reflect.Struct:
		rt := rv.Type()
		scratch := getChildScratch()
		children := *scratch
		for i := range rv.NumField() {
			f := rt.Field(i)
			if f.PkgPath != "" { // unexported
				continue
			}
			child := b.build(f.Name, rv.Field(i), depth+1)
			if child == nil {
				continue
			}
			// Field-name formatting (amounts, protocol versions, ledger
			// counts) depends on the field, not just the type, so it is
			// applied here rather than in the type registry.
			if note, ok := enrichFieldWithOptions(f.Name, rv.Field(i), b.opts); ok {
				child.Note = note
			}
			// Field notes go further and key on the containing struct too,
			// which is how TrustLineEntry.Flags gets its flag names without
			// every other uint32 field named "Flags" being misread.
			if note, ok := noteForField(rt, f.Name, rv.Field(i)); ok {
				child.Note = note
			}
			children = append(children, child)
		}
		n.Children = releaseChildScratch(scratch, children)
		runNodeHookWithOptions(n, rv, b.opts)

	case reflect.Slice, reflect.Array:
		if rv.Len() > 0 {
			n.Children = make([]*Node, 0, rv.Len())
		}
		for i := range rv.Len() {
			if b.c.stopped() {
				break
			}
			child := b.build("", rv.Index(i), depth+1)
			if child == nil {
				child = &Node{Kind: KindScalar, Value: nil}
			}
			n.Children = append(n.Children, child)
		}

	case reflect.Map:
		keys := rv.MapKeys()
		sort.Slice(keys, func(i, j int) bool {
			ki := fmt.Sprintf("%v", keys[i])
			kj := fmt.Sprintf("%v", keys[j])
			if ki != kj {
				return ki < kj
			}
			return fmt.Sprintf("%T|%#v", keys[i].Interface(), keys[i].Interface()) < fmt.Sprintf("%T|%#v", keys[j].Interface(), keys[j].Interface())
		})
		if len(keys) > 0 {
			n.Children = make([]*Node, 0, len(keys))
		}
		for _, k := range keys {
			if b.c.stopped() {
				break
			}
			child := b.build(fmt.Sprintf("%v", k), rv.MapIndex(k), depth+1)
			if child == nil {
				continue
			}
			n.Children = append(n.Children, child)
		}
		if len(n.Children) == 0 {
			n.Children = nil
		}
	}
}

// treeIsEmpty reports whether buildNode would return nil for rv, looking no
// further than the root: an absent value, or a nil slice that no Enricher
// renders. Detection uses it to drop the candidates valueFromDecoded would
// reject without building their trees.
func treeIsEmpty(rv reflect.Value) bool {
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return true
		}
		rv = rv.Elem()
	}
	if !rv.IsValid() {
		return true
	}
	if rv.Kind() == reflect.Slice && rv.IsNil() {
		// buildNode tries enrichers before pruning a nil slice, so build
		// it to find out; a nil slice is a single node at most.
		return buildNode("", rv, 0) == nil
	}
	return false
}

// renderByteSequence returns the hex form of a byte slice or array and its
// printable note. Arrays are copied element by element because a value reached
// through a struct obtained by value is not addressable. The copy and the hex
// text share one pooled buffer, so only the returned strings are allocated.
func renderByteSequence(rv reflect.Value) (value, note string) {
	scratch := getByteScratch()
	buf := *scratch

	var raw []byte
	if rv.Kind() == reflect.Slice {
		raw = rv.Bytes()
	} else {
		for i := range rv.Len() {
			buf = append(buf, byte(rv.Index(i).Uint()))
		}
		raw = buf
	}

	start := len(buf)
	buf = hex.AppendEncode(buf, raw)
	value = string(buf[start:])
	note = printableASCII(raw)
	releaseByteScratch(scratch, buf)
	return value, note
}

// printableASCII returns the string form of b when it is entirely printable
// ASCII, which makes asset codes and text memos readable. Otherwise it
// returns "" and the caller shows hex alone.
func printableASCII(b []byte) string {
	if len(b) == 0 || len(b) > 64 {
		return ""
	}
	trimmed := bytes.TrimRight(b, "\x00")
	if len(trimmed) == 0 {
		return ""
	}
	for _, c := range trimmed {
		if c < 0x20 || c > 0x7e {
			return ""
		}
	}
	return strconv.Quote(string(trimmed))
}

type pathSeg struct {
	name  string
	index int
}

// splitPath parses "a.b[2].c" into segments. An index of -1 means the segment
// addresses a named field rather than a list element.
func splitPath(path string) []pathSeg {
	var segs []pathSeg
	for _, part := range strings.Split(path, ".") {
		if part == "" {
			continue
		}
		name := part
		for {
			open := strings.IndexByte(name, '[')
			if open < 0 {
				if name != "" {
					segs = append(segs, pathSeg{name: name, index: -1})
				}
				break
			}
			closeIdx := strings.IndexByte(name[open:], ']')
			if closeIdx < 0 {
				segs = append(segs, pathSeg{name: name, index: -1})
				break
			}
			closeIdx += open
			idx := 0
			if _, err := fmt.Sscanf(name[open+1:closeIdx], "%d", &idx); err != nil {
				idx = -1
			}
			segs = append(segs, pathSeg{name: name[:open], index: idx})
			name = name[closeIdx+1:]
			if name == "" {
				break
			}
		}
	}
	return segs
}

// stringerName returns the String() rendering for named integer types, which
// is how the generated XDR enums expose their constant names. It deliberately
// does not fire for plain numeric types like Uint32 or Int64, whose String()
// output would be no more informative than the number itself.
func stringerName(rv reflect.Value) (string, bool) {
	t := rv.Type()
	if t.Name() == "" || t.PkgPath() == "" {
		return "", false
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
	default:
		return "", false
	}
	if !isEnumType(t) {
		return "", false
	}
	s, ok := rv.Interface().(fmt.Stringer)
	if !ok {
		return "", false
	}
	name := safeString(s)
	if name == "" {
		return "", false
	}
	return name, true
}

// FilterByAccount returns a new Node tree containing only nodes that reference
// the given account strkey address (G...). It recursively walks the tree and
// keeps nodes where an AccountID enricher matches the target, plus their
// ancestors up to the root. If the target is empty, the original tree is
// returned unchanged.
func FilterByAccount(root *Node, targetAccount string) *Node {
	if root == nil || targetAccount == "" {
		return root
	}
	return filterByAccountRecursive(root, targetAccount, nil)
}

// filterByAccountRecursive walks the tree and marks nodes to keep.
func filterByAccountRecursive(n *Node, targetAccount string, parent *Node) *Node {
	if n == nil {
		return nil
	}

	// Check if this node or any descendant matches the target account
	matches := nodeOrDescendantMatchesAccount(n, targetAccount)

	// Also check if this node itself is an AccountID or MuxedAccount that matches
	if n.Kind == KindScalar && (n.Note == targetAccount || nodeValueEquals(n.Value, targetAccount)) && (n.TypeName == "AccountId" || n.TypeName == "MuxedAccount") {
		matches = true
	}

	if !matches {
		return nil
	}

	// Create a copy of this node with filtered children
	newNode := &Node{
		Name:     n.Name,
		Kind:     n.Kind,
		TypeName: n.TypeName,
		Value:    n.Value,
		Note:     n.Note,
		Children: nil,
	}

	// Recursively filter children
	for _, child := range n.Children {
		filteredChild := filterByAccountRecursive(child, targetAccount, newNode)
		if filteredChild != nil {
			newNode.Children = append(newNode.Children, filteredChild)
		}
	}

	return newNode
}

// nodeOrDescendantMatchesAccount checks if a node or any of its descendants
// contains an AccountID or MuxedAccount that matches the target account.
func nodeOrDescendantMatchesAccount(n *Node, targetAccount string) bool {
	if n == nil {
		return false
	}

	// Check this node
	if n.Kind == KindScalar && (n.Note == targetAccount || nodeValueEquals(n.Value, targetAccount)) && (n.TypeName == "AccountId" || n.TypeName == "MuxedAccount") {
		return true
	}

	// Check children recursively
	for _, child := range n.Children {
		if nodeOrDescendantMatchesAccount(child, targetAccount) {
			return true
		}
	}

	return false
}

// nodeValueEquals checks if a node's Value equals the target account string.
func nodeValueEquals(value any, target string) bool {
	if value == nil {
		return false
	}
	if s, ok := value.(string); ok {
		return s == target
	}
	return false
}

// FilterByOpType returns a new Node tree containing only operation nodes that
// match the given operation type name (e.g., "payment", "invoke_host_function").
// The match is case-insensitive and supports both snake_case and camelCase
// variants. If opType is empty, the original tree is returned unchanged.
func FilterByOpType(root *Node, opType string) *Node {
	if root == nil || opType == "" {
		return root
	}
	normalized := normalizeOpType(opType)
	return filterByOpTypeRecursive(root, normalized)
}

// normalizeOpType converts operation type to a canonical form for comparison.
func normalizeOpType(s string) string {
	// Handle camelCase like "InvokeHostFunction" -> "invoke_host_function"
	// Do this BEFORE ToLower so we can detect uppercase boundaries
	var result strings.Builder
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' {
			result.WriteByte('_')
		}
		result.WriteRune(r)
	}
	s = result.String()
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, " ", "_")
	return s
}

func filterByOpTypeRecursive(n *Node, targetOpType string) *Node {
	if n == nil {
		return nil
	}

	// Check if this node is an operation list (TypeName may be empty)
	if n.Kind == KindList && (n.TypeName == "Operation" || n.Name == "Operations") {
		// Filter list elements
		var filteredChildren []*Node
		for _, child := range n.Children {
			if opMatchesType(child, targetOpType) {
				filteredChildren = append(filteredChildren, child)
			}
		}
		if len(filteredChildren) == 0 {
			return nil
		}
		newNode := &Node{
			Name:     n.Name,
			Kind:     n.Kind,
			TypeName: n.TypeName,
			Value:    n.Value,
			Note:     n.Note,
			Children: filteredChildren,
		}
		return newNode
	}

	// Check if this node is an operation struct
	if n.Kind == KindStruct && n.TypeName == "Operation" {
		if opMatchesType(n, targetOpType) {
			return n
		}
		return nil
	}

	// Recursively filter children
	var filteredChildren []*Node
	for _, child := range n.Children {
		filteredChild := filterByOpTypeRecursive(child, targetOpType)
		if filteredChild != nil {
			filteredChildren = append(filteredChildren, filteredChild)
		}
	}

	if len(filteredChildren) == 0 && n.Kind != KindScalar {
		// If no children match and this isn't a scalar, check if this node itself matches
		if n.Kind == KindStruct && n.TypeName == "Operation" && opMatchesType(n, targetOpType) {
			return n
		}
		return nil
	}

	newNode := &Node{
		Name:     n.Name,
		Kind:     n.Kind,
		TypeName: n.TypeName,
		Value:    n.Value,
		Note:     n.Note,
		Children: filteredChildren,
	}

	return newNode
}

func opMatchesType(opNode *Node, targetOpType string) bool {
	if opNode == nil || opNode.Kind != KindStruct {
		return false
	}
	// Find the "Body" field and then the "Type" field within it
	bodyNode := opNode.Child("Body")
	if bodyNode == nil {
		return false
	}
	typeNode := bodyNode.Child("Type")
	if typeNode == nil {
		return false
	}
	// typeNode.Value should be the enum string like "OperationTypePayment"
	if typeNode.Value == nil {
		return false
	}
	typeStr := fmt.Sprintf("%v", typeNode.Value)
	typeStr = strings.TrimPrefix(typeStr, "OperationType")
	typeStr = normalizeOpType(typeStr)
	return typeStr == targetOpType
}

// safeString calls String() while tolerating a panic. Generated XDR helpers
// can dereference union arms that are absent in a malformed value, and this
// tool is expected to survive hostile input rather than crash on it.
func safeString(s fmt.Stringer) (out string) {
	defer func() {
		if r := recover(); r != nil {
			rethrowFatalRuntimePanic(r)
			out = ""
		}
	}()
	return s.String()
}
