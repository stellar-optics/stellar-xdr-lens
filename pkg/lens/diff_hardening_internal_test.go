package lens

import (
	"fmt"
	"testing"
)

func TestDiffOperationListsFallsBackForOversizedInput(t *testing.T) {
	t.Parallel()

	// The product of the two lists exceeds maxAlignmentCells, so permutation
	// matching must be skipped in favour of positional comparison.
	const n = 1025
	left := &Node{Kind: KindList}
	right := &Node{Kind: KindList}
	for i := 0; i < n; i++ {
		left.Children = append(left.Children, &Node{Kind: KindScalar, Value: i})
		right.Children = append(right.Children, &Node{Kind: KindScalar, Value: (i + 1) % n})
	}

	var changes []Change
	diffOperationLists(left, right, "Operations", &changes, DiffOptions{})

	if len(changes) != n {
		t.Fatalf("got %d changes, want %d positional modifications", len(changes), n)
	}
	for _, c := range changes {
		if c.Op == ChangeReordered {
			t.Fatalf("unexpected ChangeReordered for oversized list: %+v", c)
		}
	}
}

func TestExtractMemoArmHandlesKindBytes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		node     *Node
		wantType string
		wantVal  any
	}{
		{
			name: "MemoHash",
			node: &Node{Kind: KindStruct, TypeName: "Memo", Children: []*Node{
				{Name: "Type", Kind: KindScalar, Value: "MemoTypeMemoHash"},
				{Name: "Hash", Kind: KindBytes, Value: "01020304"},
			}},
			wantType: "Hash",
			wantVal:  "01020304",
		},
		{
			name: "MemoReturnRetHash",
			node: &Node{Kind: KindStruct, TypeName: "Memo", Children: []*Node{
				{Name: "Type", Kind: KindScalar, Value: "MemoTypeMemoReturn"},
				{Name: "RetHash", Kind: KindBytes, Value: "05060708"},
			}},
			wantType: "Return",
			wantVal:  "05060708",
		},
		{
			name: "MemoReturnLegacyName",
			node: &Node{Kind: KindStruct, TypeName: "Memo", Children: []*Node{
				{Name: "Type", Kind: KindScalar, Value: "MemoTypeMemoReturn"},
				{Name: "Return", Kind: KindBytes, Value: "090a0b0c"},
			}},
			wantType: "Return",
			wantVal:  "090a0b0c",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gotType, gotVal := extractMemoArm(tt.node)
			if gotType != tt.wantType || fmt.Sprint(gotVal) != fmt.Sprint(tt.wantVal) {
				t.Fatalf("extractMemoArm() = (%q, %v), want (%q, %v)", gotType, gotVal, tt.wantType, tt.wantVal)
			}
		})
	}
}

func TestHasLedgerEntryData(t *testing.T) {
	t.Parallel()

	entry := func(typeVal any) *Node {
		return &Node{Kind: KindStruct, Children: []*Node{
			{Name: "Data", Kind: KindStruct, Children: []*Node{
				{Name: "Type", Kind: KindScalar, Value: typeVal},
			}},
		}}
	}

	if hasLedgerEntryData(nil) {
		t.Fatal("nil node should not have data")
	}
	if !hasLedgerEntryData(entry("LedgerEntryTypeAccount")) {
		t.Fatal("account entry with data should be detected")
	}
	if hasLedgerEntryData(entry(nil)) {
		t.Fatal("entry with empty type should not have data")
	}
}
