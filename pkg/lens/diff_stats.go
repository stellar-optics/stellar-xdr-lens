package lens

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// DiffStats is a compact statistical summary of a structural diff.
//
// Where DiffResult lists every changed path, DiffStats answers the
// higher-level question a reviewer or a CI job asks first: how much changed,
// what kind of changes they were, and which parts of the value moved. It is
// derived entirely from an existing DiffResult and adds no new decoding, so it
// stays offline and deterministic.
type DiffStats struct {
	// SchemaVersion is the version of the diff statistics JSON shape.
	SchemaVersion int `json:"schemaVersion"`
	// LeftType and RightType are the XDR types that were compared.
	LeftType  string `json:"leftType"`
	RightType string `json:"rightType"`
	// Equal reports whether the two values were identical.
	Equal bool `json:"equal"`
	// Total is the number of changes across every kind.
	Total int `json:"total"`
	// Modified counts paths present on both sides with different values.
	Modified int `json:"modified"`
	// Added counts paths that exist only on the right-hand side.
	Added int `json:"added"`
	// Removed counts paths that exist only on the left-hand side.
	Removed int `json:"removed"`
	// TypeChanged counts paths whose value changed kind, such as a union
	// switching arms.
	TypeChanged int `json:"typeChanged"`
	// Reordered counts list elements that moved to a different index without
	// changing their content.
	Reordered int `json:"reordered"`
	// Sections aggregates the changes by their top-level path segment, in
	// the order they first appear in the diff.
	Sections []diffSection `json:"sections,omitempty"`
	// DeepestPath is the path of the most deeply nested change. It is empty
	// when there are no changes.
	DeepestPath string `json:"deepestPath,omitempty"`
}

// DiffSection aggregates the changes that fall under one top-level path
// segment of a compared value, for example "V1" in a transaction envelope or
// "Result" in a transaction result.
type diffSection struct {
	// Path is the top-level segment, or "(root)" for changes at the root.
	Path string `json:"path"`
	// Total is the number of changes under this section.
	Total int `json:"total"`
	// Modified, Added, Removed, TypeChanged and Reordered break Total down
	// by kind.
	Modified    int `json:"modified"`
	Added       int `json:"added"`
	Removed     int `json:"removed"`
	TypeChanged int `json:"typeChanged"`
	Reordered   int `json:"reordered"`
}

// SummarizeDiff computes statistics for a DiffResult. A nil result is treated
// as no differences, which makes the helper safe to call on the optional
// output of a comparison.
func SummarizeDiff(result *DiffResult) DiffStats {
	if result == nil {
		return DiffStats{SchemaVersion: 1, Equal: true}
	}
	return SummarizeChanges(result.LeftType, result.RightType, result.Changes)
}

// SummarizeChanges computes statistics for a raw change list. It is the
// primitive behind SummarizeDiff and is useful to callers that already hold a
// []Change rather than a DiffResult.
func SummarizeChanges(leftType, rightType string, changes []Change) DiffStats {
	stats := DiffStats{
		SchemaVersion: 1,
		LeftType:      leftType,
		RightType:     rightType,
		Total:         len(changes),
		Equal:         len(changes) == 0,
	}

	var order []string
	byPath := make(map[string]*diffSection, len(changes))
	deepestDepth := -1

	for _, change := range changes {
		stats.add(change.Op)

		section := topLevelSection(change.Path)
		aggregate, ok := byPath[section]
		if !ok {
			aggregate = &diffSection{Path: section}
			byPath[section] = aggregate
			order = append(order, section)
		}
		aggregate.add(change.Op)
		aggregate.Total++

		if depth := pathDepth(change.Path); depth > deepestDepth {
			deepestDepth = depth
			stats.DeepestPath = change.Path
		}
	}

	if len(order) > 0 {
		stats.Sections = make([]diffSection, 0, len(order))
		for _, path := range order {
			stats.Sections = append(stats.Sections, *byPath[path])
		}
	}
	return stats
}

// add folds one change operation into the statistics.
func (s *DiffStats) add(op ChangeOp) {
	addChange(op, &s.Modified, &s.Added, &s.Removed, &s.TypeChanged, &s.Reordered)
}

// add folds one change operation into the section counters.
func (s *diffSection) add(op ChangeOp) {
	addChange(op, &s.Modified, &s.Added, &s.Removed, &s.TypeChanged, &s.Reordered)
}

// addChange increments the counter matching the change kind. A modified change
// is the fallback because every other kind is explicitly enumerated.
func addChange(op ChangeOp, modified, added, removed, typeChanged, reordered *int) {
	switch op {
	case ChangeAdded:
		*added++
	case ChangeRemoved:
		*removed++
	case ChangeTypeChanged:
		*typeChanged++
	case ChangeReordered:
		*reordered++
	default:
		*modified++
	}
}

// Section returns the aggregate for a top-level path segment, if present.
func (s DiffStats) Section(path string) (diffSection, bool) {
	for _, section := range s.Sections {
		if section.Path == path {
			return section, true
		}
	}
	return diffSection{}, false
}

// Summary renders a one-line description of the statistics, suitable for a CI
// log. It mirrors DiffResult.Summary but includes type changes explicitly and
// the total number of changes.
func (s DiffStats) Summary() string {
	if s.Total == 0 {
		return "no differences"
	}
	parts := make([]string, 0, 4)
	if s.Modified > 0 {
		parts = append(parts, strconv.Itoa(s.Modified)+" modified")
	}
	if s.Added > 0 {
		parts = append(parts, strconv.Itoa(s.Added)+" added")
	}
	if s.Removed > 0 {
		parts = append(parts, strconv.Itoa(s.Removed)+" removed")
	}
	if s.TypeChanged > 0 {
		parts = append(parts, strconv.Itoa(s.TypeChanged)+" type changed")
	}
	if s.Reordered > 0 {
		parts = append(parts, strconv.Itoa(s.Reordered)+" reordered")
	}
	return fmt.Sprintf("%d change(s): %s", s.Total, strings.Join(parts, ", "))
}

// String renders a multi-line report: the compared type, the one-line
// summary, and the per-section breakdown. Sections are emitted in the order
// they first appear in the diff, so the output is deterministic.
func (s DiffStats) String() string {
	var b strings.Builder
	header := s.LeftType
	switch {
	case s.RightType != "" && s.RightType != s.LeftType:
		header = s.LeftType + " vs " + s.RightType
	case header == "":
		header = s.RightType
	}
	if header != "" {
		b.WriteString(header)
		b.WriteString("\n")
	}
	b.WriteString(s.Summary())
	for _, section := range s.Sections {
		fmt.Fprintf(&b, "\n  %s: %d", section.Path, section.Total)
	}
	return b.String()
}

// topLevelSection returns the first path segment of a change path, or
// "(root)" when the change sits at the root. List indexes are rendered as
// "[N]" so changes to the elements of a top-level list group together.
func topLevelSection(path string) string {
	segments := splitPath(path)
	if len(segments) == 0 {
		return "(root)"
	}
	first := segments[0]
	if first.name == "" && first.index >= 0 {
		return "[" + strconv.Itoa(first.index) + "]"
	}
	return first.name
}

// pathDepth counts the segments in a change path, used to find the deepest
// change. An empty path has depth 0.
func pathDepth(path string) int {
	return len(splitPath(path))
}

// DiffDetailedSummary is the granular change breakdown returned by
// DiffResult.DetailedSummary. It answers how many changes occurred, how they
// split by kind, depth and section, which operations were affected, and where
// the deepest change sits. The JSON tags match the documented wire shape.
type DiffDetailedSummary struct {
	// SchemaVersion is the version of the detailed summary JSON shape.
	SchemaVersion int `json:"schemaVersion"`
	// TotalChanges is the total number of changed paths.
	TotalChanges int `json:"total_changes"`
	// ByOp counts changes by operation kind. Only kinds that occurred are
	// present.
	ByOp map[string]int `json:"by_op"`
	// ByDepth groups change paths into depth buckets "0-1", "2-3" and "4+".
	ByDepth map[string]int `json:"by_depth"`
	// BySection groups changes by their logical section, for example
	// "Tx.Operations" or "Tx.Fee". Only sections that changed are present.
	BySection map[string]int `json:"by_section"`
	// AffectedOperations lists the distinct operation indexes seen in the
	// changed paths, in ascending order.
	AffectedOperations []int `json:"affected_operations"`
	// DeepestPath is the path of the most deeply nested change, if any.
	DeepestPath string `json:"deepest_path"`
}

// DetailedSummary returns granular statistics for the diff: counts by change
// kind, path depth and section, the operation indexes affected, and the
// deepest changed path.
func (d *DiffResult) DetailedSummary() DiffDetailedSummary {
	out := DiffDetailedSummary{
		SchemaVersion:      1,
		ByOp:               map[string]int{},
		ByDepth:            map[string]int{},
		BySection:          map[string]int{},
		AffectedOperations: []int{},
	}
	if d == nil {
		return out
	}
	out.TotalChanges = len(d.Changes)
	seenOps := map[int]bool{}
	deepestDepth := -1
	for _, change := range d.Changes {
		opKey := change.Op.String()
		if opKey == "unknown" {
			opKey = "modified"
		}
		out.ByOp[opKey]++

		segs := splitPath(change.Path)
		depth := len(segs)
		switch {
		case depth <= 1:
			out.ByDepth["0-1"]++
		case depth <= 3:
			out.ByDepth["2-3"]++
		default:
			out.ByDepth["4+"]++
		}
		if depth > deepestDepth {
			deepestDepth = depth
			out.DeepestPath = change.Path
		}

		out.BySection[detailedSection(segs)]++

		for _, seg := range segs {
			if seg.name == "Operations" && seg.index >= 0 && !seenOps[seg.index] {
				seenOps[seg.index] = true
				out.AffectedOperations = append(out.AffectedOperations, seg.index)
			}
		}
	}
	sort.Ints(out.AffectedOperations)
	return out
}

// detailedSection names the section a changed path belongs to using the first
// two logical segments after any leading envelope union arm (V0, V1, FeeBump).
// List indexes are dropped so every operation change groups under
// "Tx.Operations".
func detailedSection(segs []pathSeg) string {
	if len(segs) > 1 {
		switch segs[0].name {
		case "V0", "V1", "FeeBump":
			segs = segs[1:]
		}
	}
	if len(segs) == 0 {
		return "(root)"
	}
	limit := len(segs)
	if limit > 2 {
		limit = 2
	}
	parts := make([]string, 0, limit)
	for _, seg := range segs[:limit] {
		if seg.name == "" && seg.index >= 0 {
			parts = append(parts, "["+strconv.Itoa(seg.index)+"]")
			continue
		}
		if seg.name != "" {
			parts = append(parts, seg.name)
		}
	}
	if len(parts) == 0 {
		return "(root)"
	}
	return strings.Join(parts, ".")
}
