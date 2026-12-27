package lens

import (
	"fmt"
	"sort"
)

// ThreeWayKind classifies how a path changed relative to a common base.
type ThreeWayKind string

const (
	// ThreeWayLeftOnly means the path changed only on the left side.
	ThreeWayLeftOnly ThreeWayKind = "left-only"
	// ThreeWayRightOnly means the path changed only on the right side.
	ThreeWayRightOnly ThreeWayKind = "right-only"
	// ThreeWayBothSame means both sides changed the path identically.
	ThreeWayBothSame ThreeWayKind = "both-same"
	// ThreeWayConflict means the two sides changed the path differently.
	ThreeWayConflict ThreeWayKind = "conflict"
)

// ThreeWayChange is one path that differs from the common base in at least one
// of the two sides.
type threeWayChange struct {
	// Path locates the change relative to the common base.
	Path string `json:"path"`
	// Kind classifies the change relative to base, left and right.
	Kind ThreeWayKind `json:"kind"`
	// Base, Left and Right hold the values at Path on each side, or nil when
	// the path is absent there.
	Base  any `json:"base,omitempty"`
	Left  any `json:"left,omitempty"`
	Right any `json:"right,omitempty"`
	// BaseNote, LeftNote and RightNote hold enriched renderings.
	BaseNote  string `json:"base_note,omitempty"`
	LeftNote  string `json:"left_note,omitempty"`
	RightNote string `json:"right_note,omitempty"`
	// LeftChange and RightChange record the concrete change against base for
	// each side, when that side changed the path.
	LeftChange  *Change `json:"left_change,omitempty"`
	RightChange *Change `json:"right_change,omitempty"`
}

// ThreeWayDiffResult is the outcome of comparing left and right against a
// common ancestor.
type ThreeWayDiffResult struct {
	SchemaVersion int    `json:"schemaVersion"`
	BaseType      string `json:"base_type,omitempty"`
	LeftType      string `json:"left_type,omitempty"`
	RightType     string `json:"right_type,omitempty"`
	// Changes lists every path changed on at least one side, sorted by path.
	Changes []threeWayChange `json:"changes"`
}

// Equal reports whether both sides match the common base at every path.
func (r *ThreeWayDiffResult) Equal() bool {
	return r == nil || len(r.Changes) == 0
}

// HasConflicts reports whether both sides changed the same path differently.
func (r *ThreeWayDiffResult) HasConflicts() bool {
	if r == nil {
		return false
	}
	for _, c := range r.Changes {
		if c.Kind == ThreeWayConflict {
			return true
		}
	}
	return false
}

// DiffThreeWay compares left and right against a common base and classifies
// each changed path as left-only, right-only, both-same, or conflict.
func DiffThreeWay(base, left, right *Value) (*ThreeWayDiffResult, error) {
	if base == nil || left == nil || right == nil {
		return nil, fmt.Errorf("%w: three-way diff requires three decoded values", ErrInvalidArgument)
	}
	leftDiff, err := Diff(base, left)
	if err != nil {
		return nil, fmt.Errorf("diffing left against base: %w", err)
	}
	rightDiff, err := Diff(base, right)
	if err != nil {
		return nil, fmt.Errorf("diffing right against base: %w", err)
	}

	leftByPath := make(map[string]Change, len(leftDiff.Changes))
	rightByPath := make(map[string]Change, len(rightDiff.Changes))
	paths := make(map[string]struct{}, len(leftDiff.Changes)+len(rightDiff.Changes))
	for _, c := range leftDiff.Changes {
		leftByPath[c.Path] = c
		paths[c.Path] = struct{}{}
	}
	for _, c := range rightDiff.Changes {
		rightByPath[c.Path] = c
		paths[c.Path] = struct{}{}
	}

	sortedPaths := make([]string, 0, len(paths))
	for p := range paths {
		sortedPaths = append(sortedPaths, p)
	}
	sort.Strings(sortedPaths)

	res := &ThreeWayDiffResult{
		SchemaVersion: 1,
		BaseType:      base.Type,
		LeftType:      left.Type,
		RightType:     right.Type,
		Changes:       make([]threeWayChange, 0, len(sortedPaths)),
	}
	for _, p := range sortedPaths {
		lc, hasLeft := leftByPath[p]
		rc, hasRight := rightByPath[p]
		change := threeWayChange{Path: p}
		switch {
		case hasLeft && hasRight:
			if changesEqual(lc, rc) {
				change.Kind = ThreeWayBothSame
			} else {
				change.Kind = ThreeWayConflict
			}
			l := lc
			r := rc
			change.LeftChange = &l
			change.RightChange = &r
		case hasLeft:
			change.Kind = ThreeWayLeftOnly
			l := lc
			change.LeftChange = &l
		default:
			change.Kind = ThreeWayRightOnly
			r := rc
			change.RightChange = &r
		}
		change.Base, change.BaseNote = threeWayNodeValue(base.Node, p)
		change.Left, change.LeftNote = threeWayNodeValue(left.Node, p)
		change.Right, change.RightNote = threeWayNodeValue(right.Node, p)
		res.Changes = append(res.Changes, change)
	}
	return res, nil
}

func changesEqual(a, b Change) bool {
	return a.Op == b.Op &&
		fmt.Sprintf("%v", a.Before) == fmt.Sprintf("%v", b.Before) &&
		fmt.Sprintf("%v", a.After) == fmt.Sprintf("%v", b.After) &&
		a.BeforeNote == b.BeforeNote &&
		a.AfterNote == b.AfterNote
}

func threeWayNodeValue(root *Node, path string) (any, string) {
	n := root.Find(path)
	if n == nil {
		return nil, ""
	}
	return leafValue(n), n.Note
}
