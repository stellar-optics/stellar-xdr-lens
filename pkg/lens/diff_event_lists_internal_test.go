package lens

import (
	"strconv"
	"testing"
)

// eventNode builds the minimal ContractEvent shape that eventLogMeta reads, so
// the event matcher can be exercised without marshalling XDR.
func eventNode(contractID string) *Node {
	return &Node{
		Name:     "event",
		Kind:     KindStruct,
		TypeName: "ContractEvent",
		Children: []*Node{
			{Name: "ContractId", Kind: KindScalar, Value: contractID},
			{Name: "Body", Kind: KindStruct},
		},
	}
}

func TestDiffEventListsSizeGuardFallsBackToPositional(t *testing.T) {
	t.Parallel()

	// Each list is large enough that len(left)*len(right) exceeds
	// maxAlignmentCells, which triggers the bounded fallback.
	const count = 1025
	if count <= maxAlignmentCells/count {
		t.Fatalf("test setup: %d events do not exceed maxAlignmentCells", count)
	}

	left := &Node{Name: "Events", Kind: KindList, TypeName: "ContractEventList"}
	right := &Node{Name: "Events", Kind: KindList, TypeName: "ContractEventList"}
	for i := range count {
		// Distinct IDs on each side: the quadratic matchers would find no
		// pairs at all, while positional comparison pairs by index.
		left.Children = append(left.Children, eventNode("L"+strconv.Itoa(i)))
		right.Children = append(right.Children, eventNode("R"+strconv.Itoa(i)))
	}

	var changes []Change
	diffEventLists(left, right, "Events", &changes, DiffOptions{})

	// Positional comparison pairs equal indexes. Distinct contract IDs would
	// otherwise leave every event unmatched: count removals plus count
	// additions. A positional match instead reports one change per index.
	if len(changes) != count {
		t.Fatalf("len(changes) = %d, want %d (positional pairing)", len(changes), count)
	}
	for i, c := range changes {
		if c.Path != "Events["+strconv.Itoa(i)+"].ContractId" {
			t.Fatalf("change %d path = %q, want Events[%d].ContractId", i, c.Path, i)
		}
		if c.Op != ChangeModified {
			t.Fatalf("change %d op = %v, want ChangeModified", i, c.Op)
		}
	}
}
