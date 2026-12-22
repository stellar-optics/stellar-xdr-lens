package cli_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/internal/cli"
)

const diffTestSource = "GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ"

func signature(hint, payload byte) xdr.DecoratedSignature {
	return xdr.DecoratedSignature{
		Hint:      xdr.SignatureHint{hint, hint, hint, hint},
		Signature: []byte{payload, payload},
	}
}

func signedEnvelope(t *testing.T, signatures ...xdr.DecoratedSignature) string {
	t.Helper()
	op := xdr.Operation{Body: xdr.OperationBody{
		Type:           xdr.OperationTypeBumpSequence,
		BumpSequenceOp: &xdr.BumpSequenceOp{BumpTo: xdr.SequenceNumber(7)},
	}}
	env := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{
			Tx: xdr.Transaction{
				SourceAccount: xdr.MustMuxedAddress(diffTestSource),
				Fee:           100,
				SeqNum:        xdr.SequenceNumber(1),
				Cond:          xdr.Preconditions{Type: xdr.PreconditionTypePrecondNone},
				Memo:          xdr.Memo{Type: xdr.MemoTypeMemoNone},
				Operations:    []xdr.Operation{op},
				Ext:           xdr.TransactionExt{V: 0},
			},
			Signatures: signatures,
		},
	}
	payload, err := xdr.MarshalBase64(env)
	if err != nil {
		t.Fatalf("MarshalBase64(envelope): %v", err)
	}
	return payload
}

func TestDiffStatsFlag(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "diff", "--stats",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
	if err != nil {
		t.Fatalf("diff --stats error = %v", err)
	}
	for _, want := range []string{"change(s):", "Result"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("--stats output does not contain %q:\n%s", want, stdout)
		}
	}
}

func TestDiffStatsJSON(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "diff", "--stats", "--json",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
	if err != nil {
		t.Fatalf("diff --stats --json error = %v", err)
	}
	var doc struct {
		Total    int  `json:"total"`
		Equal    bool `json:"equal"`
		Modified int  `json:"modified"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stats JSON is invalid: %v\n%s", err, stdout)
	}
	if doc.Total == 0 || doc.Equal {
		t.Errorf("stats = %+v, want a non-empty difference", doc)
	}
}

func TestDiffUnorderedSignersFlag(t *testing.T) {
	t.Parallel()

	left := signedEnvelope(t, signature(1, 10), signature(2, 20))
	right := signedEnvelope(t, signature(2, 20), signature(1, 10))

	positional, _, err := run(t, "", "diff", left, right)
	if err != nil {
		t.Fatalf("diff error = %v", err)
	}
	if strings.Contains(positional, "no differences") {
		t.Error("positional diff treated reordered signatures as equal")
	}

	unordered, _, err := run(t, "", "diff", "--unordered-signers", left, right)
	if err != nil {
		t.Fatalf("diff --unordered-signers error = %v", err)
	}
	if !strings.Contains(unordered, "no differences") {
		t.Errorf("--unordered-signers output = %q, want no differences", unordered)
	}
}

func TestDiffFootprintFlag(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "diff", "--footprint",
		fixturePath("tx_soroban.env"), fixturePath("tx_failed.env"))
	if err != nil {
		t.Fatalf("diff --footprint error = %v", err)
	}
	for _, want := range []string{"read-only:", "read-write:", "common"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("--footprint output does not contain %q:\n%s", want, stdout)
		}
	}

	jsonOut, _, err := run(t, "", "diff", "--footprint", "--json",
		fixturePath("tx_soroban.env"), fixturePath("tx_failed.env"))
	if err != nil {
		t.Fatalf("diff --footprint --json error = %v", err)
	}
	var doc struct {
		ReadOnly struct {
			Added []string `json:"added"`
		} `json:"readOnly"`
		ReadWrite struct {
			Removed []string `json:"removed"`
		} `json:"readWrite"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &doc); err != nil {
		t.Fatalf("footprint JSON is invalid: %v\n%s", err, jsonOut)
	}
	if len(doc.ReadOnly.Added) == 0 && len(doc.ReadWrite.Removed) == 0 {
		t.Errorf("footprint JSON reported no set differences: %s", jsonOut)
	}
}

func TestDiffFootprintFlagRejectsTypelessInput(t *testing.T) {
	t.Parallel()

	_, _, err := run(t, "", "diff", "--footprint",
		fixturePath("asset_usdc"), fixturePath("asset_native"))
	if err == nil {
		t.Fatal("diff --footprint error = nil, want an error for values without footprints")
	}
}

func TestResultDiffCommand(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "result-diff",
		fixturePath("tx_failed.env"), fixturePath("tx_failed.res"))
	if err != nil {
		t.Fatalf("result-diff error = %v", err)
	}
	for _, want := range []string{"tx_fee_bump_inner_failed", "Operations (1)", "invoke_host_function_trapped"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("result-diff output does not contain %q:\n%s", want, stdout)
		}
	}
}

func TestResultDiffJSONAndExitCode(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "result-diff", "--json",
		fixturePath("tx_soroban.env"), fixturePath("tx_soroban.res"))
	if err != nil {
		t.Fatalf("result-diff --json error = %v", err)
	}
	var doc struct {
		Success    bool `json:"success"`
		Operations []struct {
			Status string `json:"status"`
		} `json:"operations"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("result-diff JSON is invalid: %v\n%s", err, stdout)
	}
	if !doc.Success {
		t.Errorf("result-diff JSON success = false for a successful transaction:\n%s", stdout)
	}
	for _, op := range doc.Operations {
		if op.Status != "success" {
			t.Errorf("operation status = %q, want success", op.Status)
		}
	}

	_, _, err = run(t, "", "result-diff", "--exit-code",
		fixturePath("tx_failed.env"), fixturePath("tx_failed.res"))
	if code, _ := cli.ExitCode(err); code != cli.ExitDiffFound {
		t.Errorf("result-diff --exit-code exit = %d, want %d (err=%v)", code, cli.ExitDiffFound, err)
	}

	_, _, err = run(t, "", "result-diff", "--exit-code",
		fixturePath("tx_soroban.env"), fixturePath("tx_soroban.res"))
	if code, _ := cli.ExitCode(err); code != 0 {
		t.Errorf("result-diff --exit-code on a clean pair exit = %d, want 0 (err=%v)", code, err)
	}
}

func TestDiffJSONPatchFlag(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "diff", "--json-patch",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
	if err != nil {
		t.Fatalf("diff --json-patch error = %v", err)
	}
	var ops []struct {
		Op    string `json:"op"`
		Path  string `json:"path"`
		Value any    `json:"value"`
	}
	if err := json.Unmarshal([]byte(stdout), &ops); err != nil {
		t.Fatalf("--json-patch output is not a JSON array: %v\n%s", err, stdout)
	}
	if len(ops) == 0 {
		t.Fatal("--json-patch emitted no operations")
	}
	found := false
	for _, op := range ops {
		if op.Path == "/Result/Code" && op.Op == "replace" {
			found = true
		}
	}
	if !found {
		t.Errorf("--json-patch has no replace for /Result/Code:\n%s", stdout)
	}
}

func TestDiffUnifiedFlag(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "diff", "--unified",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
	if err != nil {
		t.Fatalf("diff --unified error = %v", err)
	}
	for _, want := range []string{"--- a/TransactionResult", "+++ b/TransactionResult", "@@ -"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("--unified output does not contain %q:\n%s", want, stdout)
		}
	}
}

func TestDiffSideBySideFlag(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "diff", "--side-by-side", "--color", "never",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
	if err != nil {
		t.Fatalf("diff --side-by-side error = %v", err)
	}
	if !strings.Contains(stdout, "|") || !strings.Contains(stdout, "FeeCharged") {
		t.Errorf("--side-by-side output is missing columns or changes:\n%s", stdout)
	}
}

func TestDiffPathFilters(t *testing.T) {
	t.Parallel()

	excluded, _, err := run(t, "", "diff", "--exclude-paths", "Result.Code",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
	if err != nil {
		t.Fatalf("diff --exclude-paths error = %v", err)
	}
	// The top-level Result.Code change must be gone, but its deeper namesake
	// (Result.InnerResultPair.Result.Result.Code) must remain.
	if strings.Contains(excluded, "TxFeeBumpInnerFailed") {
		t.Errorf("--exclude-paths Result.Code still reported the top-level code:\n%s", excluded)
	}
	if !strings.Contains(excluded, "TransactionResultCodeTxFailed") {
		t.Errorf("--exclude-paths dropped unrelated changes:\n%s", excluded)
	}

	included, _, err := run(t, "", "diff", "--include-paths", "FeeCharged",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
	if err != nil {
		t.Fatalf("diff --include-paths error = %v", err)
	}
	if !strings.Contains(included, "FeeCharged") || strings.Contains(included, "TransactionResultCodeTxFailed") {
		t.Errorf("--include-paths FeeCharged output is wrong:\n%s", included)
	}
}

func TestDiffModeValidation(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"diff", "--json", "--unified"},
		{"diff", "--json-patch", "--side-by-side"},
		{"diff", "--stats", "--json-patch"},
	} {
		full := append(args, fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
		if _, _, err := run(t, "", full...); err == nil {
			t.Errorf("%v error = nil, want a mode-conflict error", args)
		}
	}
}

func TestDiffThresholdFlag(t *testing.T) {
	t.Parallel()

	op1 := xdr.Operation{Body: xdr.OperationBody{
		Type:           xdr.OperationTypeBumpSequence,
		BumpSequenceOp: &xdr.BumpSequenceOp{BumpTo: xdr.SequenceNumber(100)},
	}}
	op2 := xdr.Operation{Body: xdr.OperationBody{
		Type:           xdr.OperationTypeBumpSequence,
		BumpSequenceOp: &xdr.BumpSequenceOp{BumpTo: xdr.SequenceNumber(105)},
	}}
	v1_1 := xdr.TransactionV1Envelope{
		Tx: xdr.Transaction{
			SourceAccount: xdr.MustMuxedAddress(diffTestSource),
			Fee:           100,
			SeqNum:        xdr.SequenceNumber(1),
			Cond:          xdr.Preconditions{Type: xdr.PreconditionTypePrecondNone},
			Memo:          xdr.Memo{Type: xdr.MemoTypeMemoNone},
			Operations:    []xdr.Operation{op1},
			Ext:           xdr.TransactionExt{V: 0},
		},
	}
	v1_2 := v1_1
	v1_2.Tx.Operations = []xdr.Operation{op2}

	env1 := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1:   &v1_1,
	}
	env2 := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1:   &v1_2,
	}

	p1, err := xdr.MarshalBase64(env1)
	if err != nil {
		t.Fatalf("MarshalBase64: %v", err)
	}
	p2, err := xdr.MarshalBase64(env2)
	if err != nil {
		t.Fatalf("MarshalBase64: %v", err)
	}

	stdoutSmall, _, err := run(t, "", "diff", "--diff-threshold", "2", p1, p2)
	if err != nil {
		t.Fatalf("diff --diff-threshold 2 error = %v", err)
	}
	if !strings.Contains(stdoutSmall, "BumpTo") {
		t.Errorf("expected BumpTo change reported with threshold 2:\n%s", stdoutSmall)
	}

	stdoutLarge, _, err := run(t, "", "diff", "--diff-threshold", "10", p1, p2)
	if err != nil {
		t.Fatalf("diff --diff-threshold 10 error = %v", err)
	}
	if !strings.Contains(stdoutLarge, "no differences") {
		t.Errorf("expected 'no differences' with threshold 10:\n%s", stdoutLarge)
	}
}

func TestDiffThresholdValidation(t *testing.T) {
	t.Parallel()

	_, _, err := run(t, "", "diff", "--diff-threshold", "-1",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
	if err == nil {
		t.Fatal("expected error for negative --diff-threshold, got nil")
	}
	if !strings.Contains(err.Error(), "--diff-threshold must be non-negative") {
		t.Errorf("error = %v, want mention of non-negative", err)
	}
}

func TestDiffFormatJSON(t *testing.T) {
	t.Parallel()

	t.Run("diff differing values with --format json", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "diff", "--format", "json",
			fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
		if err != nil {
			t.Fatalf("diff --format json error = %v", err)
		}

		var doc struct {
			LeftType  string `json:"left_type"`
			RightType string `json:"right_type"`
			Equal     bool   `json:"equal"`
			Summary   string `json:"summary"`
			Changes   []struct {
				Path string `json:"path"`
				Op   string `json:"op"`
			} `json:"changes"`
		}
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
			t.Fatalf("unmarshal json: %v\nOutput:\n%s", err, stdout)
		}

		if doc.LeftType != "TransactionResult" || doc.RightType != "TransactionResult" {
			t.Errorf("types = %s/%s, want TransactionResult", doc.LeftType, doc.RightType)
		}
		if doc.Equal {
			t.Error("Equal = true, want false")
		}
		if len(doc.Changes) == 0 {
			t.Error("Changes is empty, want non-empty")
		}
	})

	t.Run("diff identical values with --format json", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "diff", "--format", "json",
			fixturePath("tx_failed.res"), fixturePath("tx_failed.res"))
		if err != nil {
			t.Fatalf("diff --format json identical error = %v", err)
		}

		var doc struct {
			Equal   bool   `json:"equal"`
			Summary string `json:"summary"`
			Changes []any  `json:"changes"`
		}
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
			t.Fatalf("unmarshal json: %v\nOutput:\n%s", err, stdout)
		}

		if !doc.Equal {
			t.Error("Equal = false, want true")
		}
		if doc.Summary != "no differences" {
			t.Errorf("Summary = %q, want 'no differences'", doc.Summary)
		}
		if len(doc.Changes) != 0 {
			t.Errorf("Changes len = %d, want 0", len(doc.Changes))
		}
	})

	t.Run("unknown format returns error", func(t *testing.T) {
		t.Parallel()

		_, _, err := run(t, "", "diff", "--format", "invalid_fmt",
			fixturePath("tx_failed.res"), fixturePath("tx_failed.res"))
		if err == nil {
			t.Fatal("expected error for unknown format, got nil")
		}
		if !strings.Contains(err.Error(), "unknown format") {
			t.Errorf("error = %v, want mention of unknown format", err)
		}
	})
}

func TestDiffFormatSummary(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "diff", "--format", "summary",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
	if err != nil {
		t.Fatalf("diff --format summary error = %v", err)
	}
	// Should contain summary table with sections
	for _, want := range []string{"SECTION", "ADDED", "REMOVED", "MODIFIED", "REORDERED", "TOTAL"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("--format summary output does not contain %q:\n%s", want, stdout)
		}
	}
}

func TestDiffSummaryFlag(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "diff", "--summary",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res"))
	if err != nil {
		t.Fatalf("diff --summary error = %v", err)
	}
	for _, want := range []string{"SECTION", "ADDED", "REMOVED", "MODIFIED", "REORDERED", "TOTAL", "Result"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("--summary output does not contain %q:\n%s", want, stdout)
		}
	}

	// --summary is the same mode as --format summary, so combining it with
	// another output mode must be rejected rather than silently pick one.
	if _, _, err := run(t, "", "diff", "--summary", "--json-patch",
		fixturePath("tx_soroban.res"), fixturePath("tx_failed.res")); err == nil {
		t.Error("--summary --json-patch error = nil, want a mode conflict")
	}
}

func TestDiffMaskPathsFlag(t *testing.T) {
	t.Parallel()

	// Use two envelopes that differ in SeqNum and Signatures
	op := xdr.Operation{Body: xdr.OperationBody{
		Type:           xdr.OperationTypeBumpSequence,
		BumpSequenceOp: &xdr.BumpSequenceOp{BumpTo: xdr.SequenceNumber(7)},
	}}
	env1 := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{
			Tx: xdr.Transaction{
				SourceAccount: xdr.MustMuxedAddress("GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ"),
				Fee:           100,
				SeqNum:        xdr.SequenceNumber(1),
				Cond:          xdr.Preconditions{Type: xdr.PreconditionTypePrecondNone},
				Memo:          xdr.Memo{Type: xdr.MemoTypeMemoNone},
				Operations:    []xdr.Operation{op},
				Ext:           xdr.TransactionExt{V: 0},
			},
			Signatures: []xdr.DecoratedSignature{
				{Hint: xdr.SignatureHint{1, 1, 1, 1}, Signature: []byte{0xaa, 0xaa}},
			},
		},
	}
	env2 := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{
			Tx: xdr.Transaction{
				SourceAccount: xdr.MustMuxedAddress("GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ"),
				Fee:           100,
				SeqNum:        xdr.SequenceNumber(999),
				Cond:          xdr.Preconditions{Type: xdr.PreconditionTypePrecondNone},
				Memo:          xdr.Memo{Type: xdr.MemoTypeMemoNone},
				Operations:    []xdr.Operation{op},
				Ext:           xdr.TransactionExt{V: 0},
			},
			Signatures: []xdr.DecoratedSignature{
				{Hint: xdr.SignatureHint{2, 2, 2, 2}, Signature: []byte{0xbb, 0xbb}},
			},
		},
	}

	p1, err := xdr.MarshalBase64(env1)
	if err != nil {
		t.Fatalf("MarshalBase64: %v", err)
	}
	p2, err := xdr.MarshalBase64(env2)
	if err != nil {
		t.Fatalf("MarshalBase64: %v", err)
	}

	// Without mask, differences are reported
	stdout, _, err := run(t, "", "diff", p1, p2)
	if err != nil {
		t.Fatalf("diff error = %v", err)
	}
	if strings.Contains(stdout, "no differences") {
		t.Error("expected differences without mask")
	}

	// With mask-paths SeqNum,Signatures, diff should report no differences
	stdout, _, err = run(t, "", "diff", "--mask-paths", "V1.Tx.SeqNum,V1.Signatures", p1, p2)
	if err != nil {
		t.Fatalf("diff --mask-paths error = %v", err)
	}
	if !strings.Contains(stdout, "no differences") {
		t.Errorf("expected 'no differences' with mask-paths, got:\n%s", stdout)
	}

	// With --mask-path singular alias (#345)
	stdout, _, err = run(t, "", "diff", "--mask-path", "V1.Tx.SeqNum,V1.Signatures", p1, p2)
	if err != nil {
		t.Fatalf("diff --mask-path error = %v", err)
	}
	if !strings.Contains(stdout, "no differences") {
		t.Errorf("expected 'no differences' with mask-path alias, got:\n%s", stdout)
	}

	// With --ignore-path alias (excludes from output)
	stdout, _, err = run(t, "", "diff", "--ignore-path", "V1.Tx.SeqNum,V1.Signatures", p1, p2)
	if err != nil {
		t.Fatalf("diff --ignore-path error = %v", err)
	}
	if strings.Contains(stdout, "SeqNum") || strings.Contains(stdout, "Signatures") {
		t.Errorf("expected SeqNum and Signatures excluded with ignore-path, got:\n%s", stdout)
	}
}

// TestDiffAlignOpsFlagExposesReorderingDetection verifies issue #285:
// the --align-ops flag is accepted by the diff command. Operation reordering
// detection is always-on in the library; the flag exposes this behaviour at
// the CLI level.
func TestDiffAlignOpsFlagExposesReorderingDetection(t *testing.T) {
	t.Parallel()

	destAccountID := xdr.MustAddress(diffTestSource)
	destMuxed := destAccountID.ToMuxedAccount()

	opA := xdr.Operation{Body: xdr.OperationBody{
		Type:           xdr.OperationTypeBumpSequence,
		BumpSequenceOp: &xdr.BumpSequenceOp{BumpTo: 1},
	}}
	opB := xdr.Operation{Body: xdr.OperationBody{
		Type:           xdr.OperationTypeBumpSequence,
		BumpSequenceOp: &xdr.BumpSequenceOp{BumpTo: 2},
	}}

	env1 := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{
			Tx: xdr.Transaction{
				SourceAccount: destMuxed,
				Fee:           100,
				SeqNum:        1,
				Operations:    []xdr.Operation{opA, opB},
			},
		},
	}
	env2 := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{
			Tx: xdr.Transaction{
				SourceAccount: destMuxed,
				Fee:           100,
				SeqNum:        1,
				Operations:    []xdr.Operation{opB, opA},
			},
		},
	}

	left, err := xdr.MarshalBase64(env1)
	if err != nil {
		t.Fatalf("MarshalBase64(env1): %v", err)
	}
	right, err := xdr.MarshalBase64(env2)
	if err != nil {
		t.Fatalf("MarshalBase64(env2): %v", err)
	}

	stdout, _, err := run(t, "", "diff", "--align-ops", left, right)
	// A diff with reordered operations exits with ExitDiffFound (2).
	if err != nil {
		if code, _ := cli.ExitCode(err); code != cli.ExitDiffFound {
			t.Fatalf("diff --align-ops error = %v, want ExitDiffFound", err)
		}
	}
	if !strings.Contains(stdout, "reorder") && !strings.Contains(stdout, "Operations") {
		t.Errorf("diff --align-ops output = %q, want Operations mention", stdout)
	}
}

func TestDiffReadsOperandsFromStdinAndAtPath(t *testing.T) {
	a := fixture(t, "tx_success.res")
	b := fixture(t, "tx_failed.res")
	run := func(stdin string, args ...string) (string, error) {
		var out, errOut bytes.Buffer
		err := cli.Execute(args, &out, &errOut, strings.NewReader(stdin))
		return out.String(), err
	}

	want, err := run("", "diff", a, b)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"diff", "-", "-"},
		{"diff", "@" + fixturePath("tx_success.res"), "@" + fixturePath("tx_failed.res")},
	} {
		got, err := run(a+"\n"+b+"\n", args...)
		if err != nil || got != want {
			t.Errorf("%v: err = %v, output:\n%s\nwant:\n%s", args, err, got, want)
		}
	}
	for _, stdin := range []string{a, a + "\n" + b + "\n" + a} {
		if _, err := run(stdin, "diff", "-", "-"); err == nil || !strings.Contains(err.Error(), "exactly two") {
			t.Errorf("error = %v, want a record count error", err)
		}
	}
	if _, err := run("", "diff", "@missing-file", b); err == nil {
		t.Error("missing @path: error = nil")
	}
}

func TestDiffMarkdownFlagAndFormat(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"diff", "--markdown", fixturePath("tx_soroban.res"), fixturePath("tx_failed.res")},
		{"diff", "--format", "markdown", fixturePath("tx_soroban.res"), fixturePath("tx_failed.res")},
	} {
		stdout, _, err := run(t, "", args...)
		if err != nil {
			t.Fatalf("%v: error = %v", args, err)
		}
		for _, want := range []string{"<details>", "<summary>", "| Path | Change | Before | After |", "</details>"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("%v: output missing %q:\n%s", args, want, stdout)
			}
		}
	}
}
