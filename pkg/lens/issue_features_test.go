package lens_test

import (
	"encoding/base64"
	"errors"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func TestDetectAllReportsRankedScores(t *testing.T) {
	t.Parallel()

	cands, err := lens.DetectAll("AAAAAA==")
	if err != nil {
		t.Fatalf("DetectAll() error = %v", err)
	}
	if len(cands) < 2 {
		t.Fatalf("DetectAll() matched %d types, want at least 2", len(cands))
	}
	if cands[0].Type != "Memo" {
		t.Errorf("DetectAll() best = %q, want Memo", cands[0].Type)
	}
	for i, c := range cands {
		if c.Priority <= 0 {
			t.Errorf("candidate %s Priority = %d, want positive", c.Type, c.Priority)
		}
		if c.Nodes <= 0 {
			t.Errorf("candidate %s Nodes = %d, want positive", c.Type, c.Nodes)
		}
		if i > 0 && c.Score > cands[i-1].Score {
			t.Errorf("candidates not sorted by score: %d > %d", c.Score, cands[i-1].Score)
		}
	}
}

func TestDecodeMultiRawFrames(t *testing.T) {
	t.Parallel()

	payload := loadFixture(t, "tx_success.env")
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}
	stream := append(append([]byte(nil), raw...), raw...)

	values, err := lens.DecodeMulti(string(stream), "TransactionEnvelope")
	if err != nil {
		t.Fatalf("DecodeMulti() error = %v", err)
	}
	if len(values) != 2 {
		t.Fatalf("DecodeMulti() returned %d values, want 2", len(values))
	}
	for i, v := range values {
		if v.Type != "TransactionEnvelope" {
			t.Errorf("values[%d].Type = %q, want TransactionEnvelope", i, v.Type)
		}
		if v.Node == nil || v.Raw == nil {
			t.Errorf("values[%d] has a nil tree or raw value", i)
		}
	}

	if _, err := lens.DecodeMulti(string(stream), ""); !errors.Is(err, lens.ErrInvalidArgument) {
		t.Errorf("DecodeMulti(no type) error = %v, want ErrInvalidArgument", err)
	}
	if _, err := lens.DecodeMulti(string(stream), "NotAType"); !errors.Is(err, lens.ErrUnknownType) {
		t.Errorf("DecodeMulti(unknown type) error = %v, want ErrUnknownType", err)
	}
	if _, err := lens.DecodeMulti("", "TransactionEnvelope"); !errors.Is(err, lens.ErrEmptyInput) {
		t.Errorf("DecodeMulti(empty) error = %v, want ErrEmptyInput", err)
	}
}

func TestParseClaimPredicate(t *testing.T) {
	t.Parallel()

	p, err := lens.ParseClaimPredicate("BEFORE_ABS(1735689600) AND NOT(BEFORE_REL(86400))")
	if err != nil {
		t.Fatalf("ParseClaimPredicate() error = %v", err)
	}
	if p.Type != xdr.ClaimPredicateTypeClaimPredicateAnd {
		t.Fatalf("Type = %v, want AND", p.Type)
	}
	if p.AndPredicates == nil || len(*p.AndPredicates) != 2 {
		t.Fatalf("AndPredicates = %v, want 2 children", p.AndPredicates)
	}
	left := (*p.AndPredicates)[0]
	if left.Type != xdr.ClaimPredicateTypeClaimPredicateBeforeAbsoluteTime || left.AbsBefore == nil || *left.AbsBefore != 1735689600 {
		t.Errorf("left child = %+v, want BEFORE_ABS(1735689600)", left)
	}
	right := (*p.AndPredicates)[1]
	if right.Type != xdr.ClaimPredicateTypeClaimPredicateNot || right.NotPredicate == nil || *right.NotPredicate == nil {
		t.Fatalf("right child = %+v, want NOT", right)
	}
	inner := **right.NotPredicate
	if inner.Type != xdr.ClaimPredicateTypeClaimPredicateBeforeRelativeTime || inner.RelBefore == nil || *inner.RelBefore != 86400 {
		t.Errorf("NOT child = %+v, want BEFORE_REL(86400)", inner)
	}

	for _, expr := range []string{"", "BEFORE_ABS(abc)", "AND(UNCONDITIONAL)", "NOPE(1)", "UNCONDITIONAL extra"} {
		if _, err := lens.ParseClaimPredicate(expr); err == nil {
			t.Errorf("ParseClaimPredicate(%q) error = nil, want an error", expr)
		} else if !errors.Is(err, lens.ErrInvalidArgument) {
			t.Errorf("ParseClaimPredicate(%q) error = %v, want ErrInvalidArgument", expr, err)
		}
	}
}

func TestEncodeClaimPredicateExpressionInJSON(t *testing.T) {
	t.Parallel()

	doc := `{"type":"ClaimPredicate","value":"OR(UNCONDITIONAL, BEFORE_ABS(1735689600))"}`
	encoded, err := lens.EncodeJSON([]byte(doc))
	if err != nil {
		t.Fatalf("EncodeJSON() error = %v", err)
	}
	v, err := lens.DecodeAs(encoded, "ClaimPredicate")
	if err != nil {
		t.Fatalf("DecodeAs() error = %v", err)
	}
	if v.Type != "ClaimPredicate" {
		t.Errorf("Type = %q, want ClaimPredicate", v.Type)
	}
	if got := v.Node.Value; got != "(unconditional or before 2025-01-01T00:00:00Z)" {
		t.Errorf("decoded predicate = %v, want OR expression", got)
	}
}

func TestBuildCreateClaimableBalanceWithExpressionPredicate(t *testing.T) {
	t.Parallel()

	spec := `{
		"source_account": "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
		"fee": 100,
		"sequence": 1,
		"operations": [
			{
				"type": "create_claimable_balance",
				"amount": "100.0",
				"asset": "native",
				"claimants": [
					{
						"destination": "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF",
						"predicate": "BEFORE_ABS(1735689600) AND NOT(BEFORE_REL(86400))"
					}
				]
			}
		]
	}`
	encoded, err := lens.EncodeJSON([]byte(spec))
	if err != nil {
		t.Fatalf("EncodeJSON() error = %v", err)
	}
	v, err := lens.DecodeAs(encoded, "TransactionEnvelope")
	if err != nil {
		t.Fatalf("DecodeAs() error = %v", err)
	}
	pred := v.Node.Find("V1.Tx.Operations[0].Body.CreateClaimableBalanceOp.Claimants[0].V0.Predicate")
	if pred == nil {
		t.Fatal("predicate node not found in decoded envelope")
	}
	if got := pred.Value; got != "(before 2025-01-01T00:00:00Z and not (before 86400 seconds after creation))" {
		t.Errorf("predicate = %v, want parsed AND/NOT expression", got)
	}
}

func TestDiffThreeWayClassifiesChanges(t *testing.T) {
	t.Parallel()

	decodeDontHave := func(marker byte) *lens.Value {
		t.Helper()
		var hash xdr.Uint256
		hash[0] = marker
		raw, err := (&xdr.DontHave{Type: xdr.MessageTypeDontHave, ReqHash: hash}).MarshalBinary()
		if err != nil {
			t.Fatalf("MarshalBinary: %v", err)
		}
		v, err := lens.DecodeAs(base64.StdEncoding.EncodeToString(raw), "DontHave")
		if err != nil {
			t.Fatalf("DecodeAs: %v", err)
		}
		return v
	}

	base := decodeDontHave(1)

	t.Run("left only", func(t *testing.T) {
		res, err := lens.DiffThreeWay(base, decodeDontHave(2), decodeDontHave(1))
		if err != nil {
			t.Fatalf("DiffThreeWay() error = %v", err)
		}
		if len(res.Changes) != 1 || res.Changes[0].Kind != lens.ThreeWayLeftOnly || res.Changes[0].Path != "ReqHash" {
			t.Fatalf("Changes = %+v, want one left-only ReqHash change", res.Changes)
		}
		if res.HasConflicts() {
			t.Error("HasConflicts() = true, want false")
		}
	})

	t.Run("right only", func(t *testing.T) {
		res, err := lens.DiffThreeWay(base, decodeDontHave(1), decodeDontHave(3))
		if err != nil {
			t.Fatalf("DiffThreeWay() error = %v", err)
		}
		if len(res.Changes) != 1 || res.Changes[0].Kind != lens.ThreeWayRightOnly || res.Changes[0].Path != "ReqHash" {
			t.Fatalf("Changes = %+v, want one right-only ReqHash change", res.Changes)
		}
	})

	t.Run("both same", func(t *testing.T) {
		res, err := lens.DiffThreeWay(base, decodeDontHave(2), decodeDontHave(2))
		if err != nil {
			t.Fatalf("DiffThreeWay() error = %v", err)
		}
		if len(res.Changes) != 1 || res.Changes[0].Kind != lens.ThreeWayBothSame {
			t.Fatalf("Changes = %+v, want one both-same change", res.Changes)
		}
		if res.HasConflicts() {
			t.Error("HasConflicts() = true, want false")
		}
	})

	t.Run("conflict", func(t *testing.T) {
		res, err := lens.DiffThreeWay(base, decodeDontHave(2), decodeDontHave(3))
		if err != nil {
			t.Fatalf("DiffThreeWay() error = %v", err)
		}
		if len(res.Changes) != 1 || res.Changes[0].Kind != lens.ThreeWayConflict {
			t.Fatalf("Changes = %+v, want one conflict", res.Changes)
		}
		if !res.HasConflicts() {
			t.Error("HasConflicts() = false, want true")
		}
	})

	t.Run("identical", func(t *testing.T) {
		res, err := lens.DiffThreeWay(base, base, base)
		if err != nil {
			t.Fatalf("DiffThreeWay() error = %v", err)
		}
		if !res.Equal() || len(res.Changes) != 0 {
			t.Fatalf("Changes = %+v, want none", res.Changes)
		}
	})
}
