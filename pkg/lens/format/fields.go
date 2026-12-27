package format

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// fieldSegment represents one step in a field selection path.
type fieldSegment struct {
	name     string // field name, or "*" for glob of all direct children
	hasIndex bool   // true if an index selector [N] or [*] is present
	wildcard bool   // true if [*]
	index    int    // specific index when hasIndex && !wildcard
}

// ParseFields splits a comma-separated --fields expression into individual
// trimmed field paths, ignoring empty entries.
func ParseFields(expr string) []string {
	if strings.TrimSpace(expr) == "" {
		return nil
	}
	parts := strings.Split(expr, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// parseFieldPath parses a GraphQL-style field path into segments.
//
// Supported forms:
//   - Dot-separated paths: Tx.Fee
//   - Wildcard indices:    Operations[*].Body.Type
//   - Specific indices:    Operations[0].Body
//   - Glob direct children: Tx.*
func parseFieldPath(path string) ([]fieldSegment, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("format: empty field path")
	}

	var segs []fieldSegment
	for _, part := range strings.Split(path, ".") {
		if part == "" {
			return nil, fmt.Errorf("format: invalid field path %q: empty segment", path)
		}
		if part == "*" {
			segs = append(segs, fieldSegment{name: "*"})
			continue
		}

		rem := part
		for rem != "" {
			open := strings.IndexByte(rem, '[')
			if open < 0 {
				segs = append(segs, fieldSegment{name: rem})
				break
			}
			closeIdx := strings.IndexByte(rem[open:], ']')
			if closeIdx < 0 {
				return nil, fmt.Errorf("format: invalid field path %q: unclosed '['", path)
			}
			closeIdx += open
			name := rem[:open]
			idxStr := strings.TrimSpace(rem[open+1 : closeIdx])

			if idxStr == "*" {
				segs = append(segs, fieldSegment{
					name:     name,
					hasIndex: true,
					wildcard: true,
				})
			} else {
				idx, err := strconv.Atoi(idxStr)
				if err != nil || idx < 0 {
					return nil, fmt.Errorf("format: invalid index %q in field path %q", idxStr, path)
				}
				segs = append(segs, fieldSegment{
					name:     name,
					hasIndex: true,
					index:    idx,
				})
			}
			rem = rem[closeIdx+1:]
		}
	}
	return segs, nil
}

// SelectFields projects only the requested field paths from root into a
// JSON-serializable map. Multiple wildcard paths sharing a list prefix (such as
// "Tx.Operations[*].Body.Type" and "Tx.Operations[*].SourceAccount") are merged
// into the same array of objects under that prefix.
func SelectFields(root *lens.Node, fields []string, annotate bool) (map[string]any, error) {
	result := make(map[string]any)
	if root == nil || len(fields) == 0 {
		return result, nil
	}

	// Group wildcard array projections by prefix so multiple sub-fields merge
	// cleanly into each element object.
	type wildcardGroup struct {
		prefix   string
		listNode *lens.Node
		subPaths []string
	}
	wildcards := make(map[string]*wildcardGroup)
	var wildcardOrder []string

	for _, rawField := range fields {
		field := strings.TrimSpace(rawField)
		if field == "" {
			continue
		}
		segs, err := parseFieldPath(field)
		if err != nil {
			return nil, err
		}

		// Find if this path has a [*] wildcard index.
		wcIdx := -1
		for i, s := range segs {
			if s.hasIndex && s.wildcard {
				wcIdx = i
				break
			}
		}

		if wcIdx >= 0 {
			prefixSegs := make([]fieldSegment, wcIdx+1)
			copy(prefixSegs, segs[:wcIdx+1])
			// Resolve the list node itself (without indexing into it).
			prefixSegs[wcIdx].hasIndex = false
			prefixSegs[wcIdx].wildcard = false

			prefixKey := formatSegments(prefixSegs)
			listNode := resolveNode(root, prefixSegs)
			if listNode == nil || listNode.Kind != lens.KindList {
				continue
			}

			remPath := formatSegments(segs[wcIdx+1:])
			grp, ok := wildcards[prefixKey]
			if !ok {
				grp = &wildcardGroup{
					prefix:   prefixKey,
					listNode: listNode,
				}
				wildcards[prefixKey] = grp
				wildcardOrder = append(wildcardOrder, prefixKey)
			}
			grp.subPaths = append(grp.subPaths, remPath)
			continue
		}

		// Check if the last segment is a glob (*).
		if segs[len(segs)-1].name == "*" {
			parentSegs := segs[:len(segs)-1]
			parent := root
			if len(parentSegs) > 0 {
				parent = resolveNode(root, parentSegs)
			}
			if parent == nil {
				continue
			}
			prefix := formatSegments(parentSegs)
			switch parent.Kind {
			case lens.KindStruct:
				for _, child := range parent.Children {
					if child.Name == "" {
						continue
					}
					key := child.Name
					if prefix != "" {
						key = prefix + "." + child.Name
					}
					result[key] = convertNode(child, annotate)
				}
			case lens.KindList:
				for i, child := range parent.Children {
					key := fmt.Sprintf("[%d]", i)
					if prefix != "" {
						key = fmt.Sprintf("%s[%d]", prefix, i)
					}
					result[key] = convertNode(child, annotate)
				}
			}
			continue
		}

		// Standard direct path (with optional specific indices).
		node := resolveNode(root, segs)
		if node != nil {
			result[field] = convertNode(node, annotate)
		}
	}

	// Materialize grouped wildcard array projections.
	for _, prefix := range wildcardOrder {
		grp := wildcards[prefix]
		items := make([]any, 0, len(grp.listNode.Children))
		for _, elem := range grp.listNode.Children {
			// If a single empty remainder was requested (e.g., Operations[*]),
			// emit the full element directly.
			if len(grp.subPaths) == 1 && grp.subPaths[0] == "" {
				items = append(items, convertNode(elem, annotate))
				continue
			}
			obj, err := SelectFields(elem, grp.subPaths, annotate)
			if err != nil {
				return nil, err
			}
			items = append(items, obj)
		}
		result[prefix] = items
	}

	return result, nil
}

// resolveNode walks root along segs. If the first segment is not a direct child
// of root, it falls back to checking direct struct children (such as union arm
// wrappers like V1, V0, or FeeBump on TransactionEnvelope) so both "V1.Tx.Fee"
// and "Tx.Fee" resolve cleanly.
func resolveNode(root *lens.Node, segs []fieldSegment) *lens.Node {
	if root == nil || len(segs) == 0 {
		return root
	}
	if n := walkSegments(root, segs); n != nil {
		return n
	}
	// Union-arm fallback: try resolving from each direct KindStruct child.
	if root.Kind == lens.KindStruct {
		for _, child := range root.Children {
			if child.Kind == lens.KindStruct {
				if n := walkSegments(child, segs); n != nil {
					return n
				}
			}
		}
	}
	return nil
}

func walkSegments(start *lens.Node, segs []fieldSegment) *lens.Node {
	cur := start
	for _, seg := range segs {
		if cur == nil {
			return nil
		}
		if seg.name != "" {
			cur = cur.Child(seg.name)
			if cur == nil {
				return nil
			}
		}
		if seg.hasIndex {
			if cur.Kind != lens.KindList || seg.index < 0 || seg.index >= len(cur.Children) {
				return nil
			}
			cur = cur.Children[seg.index]
		}
	}
	return cur
}

func formatSegments(segs []fieldSegment) string {
	var b strings.Builder
	for i, s := range segs {
		if i > 0 && s.name != "" {
			b.WriteByte('.')
		}
		b.WriteString(s.name)
		if s.hasIndex {
			if s.wildcard {
				b.WriteString("[*]")
			} else {
				fmt.Fprintf(&b, "[%d]", s.index)
			}
		}
	}
	return b.String()
}
