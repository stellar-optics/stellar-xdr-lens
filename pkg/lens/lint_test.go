package lens_test

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

const lintAccount = "GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ"

func lintBumpOp() xdr.Operation {
	return xdr.Operation{Body: xdr.OperationBody{
		Type:           xdr.OperationTypeBumpSequence,
		BumpSequenceOp: &xdr.BumpSequenceOp{BumpTo: xdr.SequenceNumber(7)},
	}}
}

func lintMergeOp() xdr.Operation {
	dest := xdr.MustMuxedAddress(lintAccount)
	return xdr.Operation{Body: xdr.OperationBody{
		Type:        xdr.OperationTypeAccountMerge,
		Destination: &dest,
	}}
}

func lintSignature() xdr.DecoratedSignature {
	return xdr.DecoratedSignature{
		Hint:      xdr.SignatureHint{1, 2, 3, 4},
		Signature: []byte{0xde, 0xad, 0xbe, 0xef},
	}
}

// lintEnvelope builds a signed v1 envelope with the supplied fee, operations
// and preconditions.
func lintEnvelope(fee uint32, ops []xdr.Operation, cond xdr.Preconditions) *xdr.TransactionEnvelope {
	if cond.Type == xdr.PreconditionTypePrecondNone && cond.TimeBounds == nil && cond.V2 == nil {
		cond = xdr.Preconditions{Type: xdr.PreconditionTypePrecondNone}
	}
	env := &xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{
			Tx: xdr.Transaction{
				SourceAccount: xdr.MustMuxedAddress(lintAccount),
				Fee:           xdr.Uint32(fee),
				SeqNum:        xdr.SequenceNumber(1),
				Cond:          cond,
				Memo:          xdr.Memo{Type: xdr.MemoTypeMemoNone},
				Operations:    ops,
				Ext:           xdr.TransactionExt{V: 0},
			},
			Signatures: []xdr.DecoratedSignature{lintSignature()},
		},
	}
	return env
}

func lintFeeBumpEnvelope(outerFee int64, innerFee uint32, ops []xdr.Operation) *xdr.TransactionEnvelope {
	return &xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTxFeeBump,
		FeeBump: &xdr.FeeBumpTransactionEnvelope{
			Tx: xdr.FeeBumpTransaction{
				FeeSource: xdr.MustMuxedAddress(lintAccount),
				Fee:       xdr.Int64(outerFee),
				InnerTx: xdr.FeeBumpTransactionInnerTx{
					Type: xdr.EnvelopeTypeEnvelopeTypeTx,
					V1: &xdr.TransactionV1Envelope{
						Tx: xdr.Transaction{
							SourceAccount: xdr.MustMuxedAddress(lintAccount),
							Fee:           xdr.Uint32(innerFee),
							SeqNum:        xdr.SequenceNumber(1),
							Cond:          xdr.Preconditions{Type: xdr.PreconditionTypePrecondNone},
							Memo:          xdr.Memo{Type: xdr.MemoTypeMemoNone},
							Operations:    ops,
							Ext:           xdr.TransactionExt{V: 0},
						},
						Signatures: []xdr.DecoratedSignature{lintSignature()},
					},
				},
				Ext: xdr.FeeBumpTransactionExt{V: 0},
			},
			Signatures: []xdr.DecoratedSignature{lintSignature()},
		},
	}
}

func findLintIssue(issues []lens.LintIssue, rule string) *lens.LintIssue {
	for i := range issues {
		if issues[i].Rule == rule {
			return &issues[i]
		}
	}
	return nil
}

func TestLintFeeSufficiency(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		fee          uint32
		ops          int
		wantRule     string
		wantSeverity lens.LintSeverity
	}{
		{name: "single operation below base fee", fee: 99, ops: 1, wantRule: "fee-below-minimum", wantSeverity: lens.LintWarning},
		{name: "single operation at base fee", fee: 100, ops: 1},
		{name: "multi operation below minimum", fee: 250, ops: 3, wantRule: "fee-below-minimum", wantSeverity: lens.LintWarning},
		{name: "multi operation at minimum", fee: 300, ops: 3},
		{name: "zero fee is an error", fee: 0, ops: 1, wantRule: "zero-fee-bid", wantSeverity: lens.LintError},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ops := make([]xdr.Operation, tc.ops)
			for i := range ops {
				ops[i] = lintBumpOp()
				// Distinct operations, so the redundant-operation rule stays quiet.
				ops[i].Body.BumpSequenceOp.BumpTo = xdr.SequenceNumber(7 + i)
			}
			issues := lens.LintEnvelope(lintEnvelope(tc.fee, ops, xdr.Preconditions{}))
			if tc.wantRule == "" {
				if len(issues) != 0 {
					t.Fatalf("clean envelope produced %d issue(s): %v", len(issues), issues)
				}
				return
			}
			issue := findLintIssue(issues, tc.wantRule)
			if issue == nil {
				t.Fatalf("missing %q rule; issues were %v", tc.wantRule, issues)
			}
			if issue.Severity != tc.wantSeverity {
				t.Errorf("severity = %q, want %q", issue.Severity, tc.wantSeverity)
			}
			if tc.wantRule == "fee-below-minimum" && !strings.Contains(issue.Message, strconv.Itoa(tc.ops*100)) {
				t.Errorf("message %q should name the %d stroop minimum", issue.Message, tc.ops*100)
			}
			if issue.Hint == "" {
				t.Error("finding has no remediation hint")
			}
		})
	}
}

// lintSorobanEnvelope builds a signed v1 Soroban envelope with the supplied
// fee, resource fee and operation count.
func lintSorobanEnvelope(fee uint32, resourceFee int64, ops []xdr.Operation) *xdr.TransactionEnvelope {
	env := lintEnvelope(fee, ops, xdr.Preconditions{})
	env.V1.Tx.Ext = xdr.TransactionExt{
		V: 1,
		SorobanData: &xdr.SorobanTransactionData{
			ResourceFee: xdr.Int64(resourceFee),
		},
	}
	return env
}

func TestLintSorobanFeeSplit(t *testing.T) {
	t.Parallel()

	t.Run("resource fee equal to fee leaves zero inclusion", func(t *testing.T) {
		t.Parallel()
		env := lintSorobanEnvelope(120000, 120000, []xdr.Operation{lintBumpOp()})
		issues := lens.LintEnvelope(env)
		issue := findLintIssue(issues, "fee-below-minimum")
		if issue == nil {
			t.Fatalf("missing fee-below-minimum; issues were %v", issues)
		}
		if issue.Severity != lens.LintWarning {
			t.Errorf("severity = %q, want WARN", issue.Severity)
		}
		want := "fee 120000 = resource 120000 + inclusion 0; inclusion must be >= 100"
		if issue.Message != want {
			t.Errorf("message = %q, want %q", issue.Message, want)
		}
		if issue.Hint == "" {
			t.Error("finding has no remediation hint")
		}
	})

	t.Run("inclusion below minimum names both components", func(t *testing.T) {
		t.Parallel()
		env := lintSorobanEnvelope(120000, 119950, []xdr.Operation{lintBumpOp()})
		issues := lens.LintEnvelope(env)
		issue := findLintIssue(issues, "fee-below-minimum")
		if issue == nil {
			t.Fatalf("missing fee-below-minimum; issues were %v", issues)
		}
		want := "fee 120000 = resource 119950 + inclusion 50; inclusion must be >= 100"
		if issue.Message != want {
			t.Errorf("message = %q, want %q", issue.Message, want)
		}
	})

	t.Run("resource fee larger than fee is an error", func(t *testing.T) {
		t.Parallel()
		env := lintSorobanEnvelope(100000, 120000, []xdr.Operation{lintBumpOp()})
		issues := lens.LintEnvelope(env)
		issue := findLintIssue(issues, "resource-fee-exceeds-fee")
		if issue == nil {
			t.Fatalf("missing resource-fee-exceeds-fee; issues were %v", issues)
		}
		if issue.Severity != lens.LintError {
			t.Errorf("severity = %q, want ERROR", issue.Severity)
		}
		if findLintIssue(issues, "fee-below-minimum") != nil {
			t.Errorf("negative inclusion should not also report fee-below-minimum: %v", issues)
		}
	})

	t.Run("correctly funded Soroban envelope is clean", func(t *testing.T) {
		t.Parallel()
		env := lintSorobanEnvelope(120000, 119950, []xdr.Operation{lintBumpOp()})
		env.V1.Tx.Fee = xdr.Uint32(120050)
		issues := lens.LintEnvelope(env)
		if issue := findLintIssue(issues, "fee-below-minimum"); issue != nil {
			t.Errorf("funded Soroban envelope was flagged: %v", *issue)
		}
		if issue := findLintIssue(issues, "resource-fee-exceeds-fee"); issue != nil {
			t.Errorf("funded Soroban envelope was flagged: %v", *issue)
		}
		if len(issues) != 0 {
			t.Errorf("funded Soroban envelope produced %d issue(s): %v", len(issues), issues)
		}
	})

	t.Run("fee-bump inner Soroban transaction uses the same split", func(t *testing.T) {
		t.Parallel()
		env := lintFeeBumpEnvelope(120000, 120000, []xdr.Operation{lintBumpOp()})
		env.FeeBump.Tx.InnerTx.V1.Tx.Ext = xdr.TransactionExt{
			V: 1,
			SorobanData: &xdr.SorobanTransactionData{
				ResourceFee: xdr.Int64(119950),
			},
		}
		issues := lens.LintEnvelope(env)
		issue := findLintIssue(issues, "fee-below-minimum")
		if issue == nil {
			t.Fatalf("missing fee-below-minimum for fee-bump inner transaction; issues were %v", issues)
		}
		if !strings.Contains(issue.Message, "resource 119950 + inclusion 50") {
			t.Errorf("message = %q, want the resource/inclusion split", issue.Message)
		}
		if !strings.Contains(issue.Path, "InnerTx") {
			t.Errorf("path = %q, want the inner transaction fee", issue.Path)
		}
	})

	t.Run("fixture correctly funded Soroban envelope has no fee finding", func(t *testing.T) {
		t.Parallel()
		value, err := lens.DecodeAs(loadFixture(t, "tx_soroban.env"), "TransactionEnvelope")
		if err != nil {
			t.Fatalf("DecodeAs() error = %v", err)
		}
		env, ok := value.Raw.(*xdr.TransactionEnvelope)
		if !ok {
			t.Fatalf("Raw is %T, want *xdr.TransactionEnvelope", value.Raw)
		}
		issues := lens.LintEnvelope(env)
		if issue := findLintIssue(issues, "fee-below-minimum"); issue != nil {
			t.Errorf("fixture produced fee-below-minimum: %v", *issue)
		}
		if issue := findLintIssue(issues, "resource-fee-exceeds-fee"); issue != nil {
			t.Errorf("fixture produced resource-fee-exceeds-fee: %v", *issue)
		}
	})
}

func TestLintZeroFeeBidSorobanHint(t *testing.T) {
	t.Parallel()

	env := lintSorobanEnvelope(0, 5000, []xdr.Operation{lintBumpOp()})
	issues := lens.LintEnvelope(env)
	zero := findLintIssue(issues, "zero-fee-bid")
	if zero == nil {
		t.Fatalf("missing zero-fee-bid; issues were %v", issues)
	}
	if !strings.Contains(zero.Hint, "5000") {
		t.Errorf("zero-fee hint = %q, want it to mention the Soroban resource fee", zero.Hint)
	}
	if exceed := findLintIssue(issues, "resource-fee-exceeds-fee"); exceed == nil || exceed.Severity != lens.LintError {
		t.Errorf("resource fee above a zero fee must be an error: %v", issues)
	}
}

func TestLintFeeBumpMinimum(t *testing.T) {
	t.Parallel()

	underpaid := lens.LintEnvelope(lintFeeBumpEnvelope(500, 500, []xdr.Operation{lintBumpOp()}))
	issue := findLintIssue(underpaid, "fee-bump-fee-too-low")
	if issue == nil {
		t.Fatalf("missing fee-bump-fee-too-low; issues were %v", underpaid)
	}
	if issue.Severity != lens.LintError {
		t.Errorf("severity = %q, want ERROR", issue.Severity)
	}

	covered := lens.LintEnvelope(lintFeeBumpEnvelope(1000, 500, []xdr.Operation{lintBumpOp()}))
	if issue := findLintIssue(covered, "fee-bump-fee-too-low"); issue != nil {
		t.Errorf("a covered fee bump was flagged: %v", *issue)
	}
	if len(covered) != 0 {
		t.Errorf("covered fee bump produced %d issue(s): %v", len(covered), covered)
	}
}

func TestLintMissingSignatures(t *testing.T) {
	t.Parallel()

	env := lintEnvelope(100, []xdr.Operation{lintBumpOp()}, xdr.Preconditions{})
	env.V1.Signatures = nil
	issues := lens.LintEnvelope(env)
	if findLintIssue(issues, "missing-signatures") == nil {
		t.Fatalf("missing-signatures was not reported: %v", issues)
	}
}

func TestLintMissingInnerFeeBumpSignatures(t *testing.T) {
	t.Parallel()

	env := lintFeeBumpEnvelope(500, 500, []xdr.Operation{lintBumpOp()})
	env.FeeBump.Tx.InnerTx.V1.Signatures = nil
	issues := lens.LintEnvelope(env)
	issue := findLintIssue(issues, "missing-signatures")
	if issue == nil {
		t.Fatalf("missing inner signatures were not reported: %v", issues)
	}
	if !strings.Contains(issue.Path, "InnerTx") {
		t.Errorf("path = %q, want the inner transaction signatures", issue.Path)
	}
}

func TestLintInvertedTimeBounds(t *testing.T) {
	t.Parallel()

	cond := xdr.Preconditions{
		Type:       xdr.PreconditionTypePrecondTime,
		TimeBounds: &xdr.TimeBounds{MinTime: 200, MaxTime: 100},
	}
	issues := lens.LintEnvelope(lintEnvelope(100, []xdr.Operation{lintBumpOp()}, cond))
	if findLintIssue(issues, "inverted-timebounds") == nil {
		t.Fatalf("inverted time bounds were not reported: %v", issues)
	}

	// A zero maxTime means "no upper bound" and must not be inverted.
	unbounded := xdr.Preconditions{
		Type:       xdr.PreconditionTypePrecondTime,
		TimeBounds: &xdr.TimeBounds{MinTime: 200, MaxTime: 0},
	}
	if issues := lens.LintEnvelope(lintEnvelope(100, []xdr.Operation{lintBumpOp()}, unbounded)); findLintIssue(issues, "inverted-timebounds") != nil {
		t.Errorf("unbounded time bounds were reported as inverted: %v", issues)
	}
}

func TestLintInvertedLedgerBounds(t *testing.T) {
	t.Parallel()

	cond := xdr.Preconditions{
		Type: xdr.PreconditionTypePrecondV2,
		V2: &xdr.PreconditionsV2{
			LedgerBounds: &xdr.LedgerBounds{MinLedger: 500, MaxLedger: 100},
		},
	}
	issues := lens.LintEnvelope(lintEnvelope(100, []xdr.Operation{lintBumpOp()}, cond))
	if findLintIssue(issues, "inverted-timebounds") == nil {
		t.Fatalf("inverted ledger bounds were not reported: %v", issues)
	}
}

func TestLintUnreachableOperations(t *testing.T) {
	t.Parallel()

	ops := []xdr.Operation{lintMergeOp(), lintBumpOp(), lintBumpOp()}
	issues := lens.LintEnvelope(lintEnvelope(300, ops, xdr.Preconditions{}))

	warnings := 0
	for _, issue := range issues {
		if issue.Rule != "unreachable-operation" {
			continue
		}
		warnings++
		if issue.Severity != lens.LintWarning {
			t.Errorf("severity = %q, want WARN", issue.Severity)
		}
	}
	if warnings != 2 {
		t.Errorf("got %d unreachable-operation warning(s), want 2: %v", warnings, issues)
	}
}

func TestLintOrderingIsDeterministic(t *testing.T) {
	t.Parallel()

	cond := xdr.Preconditions{
		Type:       xdr.PreconditionTypePrecondTime,
		TimeBounds: &xdr.TimeBounds{MinTime: 200, MaxTime: 100},
	}
	env := lintEnvelope(50, []xdr.Operation{lintMergeOp(), lintBumpOp()}, cond)
	env.V1.Signatures = nil

	first := lens.LintEnvelope(env)
	second := lens.LintEnvelope(env)
	if len(first) != len(second) {
		t.Fatalf("issue counts differ across runs: %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i] != second[i] {
			t.Errorf("issue %d differs across runs: %+v vs %+v", i, first[i], second[i])
		}
	}
}

func TestLintRulesRegistered(t *testing.T) {
	t.Parallel()

	seen := make(map[string]bool)
	for _, rule := range lens.LintRules() {
		if rule.Name == "" || rule.Description == "" || rule.Check == nil {
			t.Errorf("incomplete rule: %+v", rule)
		}
		if seen[rule.Name] {
			t.Errorf("duplicate rule name %q", rule.Name)
		}
		seen[rule.Name] = true
	}
	for _, want := range []string{"zero-fee-bid", "fee-below-minimum", "missing-signatures", "inverted-timebounds", "unreachable-operation", "redundant-operation"} {
		if !seen[want] {
			t.Errorf("rule %q is not registered", want)
		}
	}
}

func TestLintConcurrentRegisterAndLint(t *testing.T) {
	t.Parallel()

	env := lintEnvelope(100, []xdr.Operation{lintBumpOp()}, xdr.Preconditions{})
	start := make(chan struct{})
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		lens.RegisterLintRule(lens.LintRule{
			Name:        "concurrent-registration-test",
			Description: "rule registered while linting runs",
			Check: func(*xdr.TransactionEnvelope) []lens.LintIssue {
				return nil
			},
		})
	}()

	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for j := 0; j < 100; j++ {
				lens.LintEnvelope(env)
				lens.LintRules()
			}
		}()
	}

	close(start)
	wg.Wait()
}

func TestLintNilEnvelope(t *testing.T) {
	t.Parallel()

	issues := lens.LintEnvelope(nil)
	issue := findLintIssue(issues, "invalid-envelope")
	if issue == nil {
		t.Fatalf("nil envelope was not reported: %v", issues)
	}
	if issue.Severity != lens.LintError {
		t.Errorf("severity = %q, want ERROR", issue.Severity)
	}
}

func uint32Ptr(v uint32) *xdr.Uint32 {
	u := xdr.Uint32(v)
	return &u
}

func lintAuthEnvelope(hint uint32, expiration uint32) *xdr.TransactionEnvelope {
	contractID := xdr.ContractId{1}
	addr := xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeContract, ContractId: &contractID}
	invokeArgs := xdr.InvokeContractArgs{ContractAddress: addr, FunctionName: xdr.ScSymbol("f")}
	auth := xdr.SorobanAuthorizationEntry{
		RootInvocation: xdr.SorobanAuthorizedInvocation{
			Function: xdr.SorobanAuthorizedFunction{
				Type:       xdr.SorobanAuthorizedFunctionTypeSorobanAuthorizedFunctionTypeContractFn,
				ContractFn: &invokeArgs,
			},
		},
		Credentials: xdr.SorobanCredentials{
			Type: xdr.SorobanCredentialsTypeSorobanCredentialsAddress,
			Address: &xdr.SorobanAddressCredentials{
				Address:                   addr,
				SignatureExpirationLedger: xdr.Uint32(expiration),
				Signature:                 xdr.ScVal{Type: xdr.ScValTypeScvVoid},
			},
		},
	}
	op := xdr.Operation{Body: xdr.OperationBody{
		Type: xdr.OperationTypeInvokeHostFunction,
		InvokeHostFunctionOp: &xdr.InvokeHostFunctionOp{
			HostFunction: xdr.HostFunction{
				Type:           xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
				InvokeContract: &invokeArgs,
			},
			Auth: []xdr.SorobanAuthorizationEntry{auth},
		},
	}}
	cond := xdr.Preconditions{
		Type: xdr.PreconditionTypePrecondV2,
		V2: &xdr.PreconditionsV2{
			LedgerBounds: &xdr.LedgerBounds{MinLedger: xdr.Uint32(hint), MaxLedger: xdr.Uint32(hint + 100)},
		},
	}
	return lintEnvelope(100, []xdr.Operation{op}, cond)
}

func lintSetOptionsOp(op *xdr.SetOptionsOp) xdr.Operation {
	return xdr.Operation{Body: xdr.OperationBody{
		Type:         xdr.OperationTypeSetOptions,
		SetOptionsOp: op,
	}}
}

func TestLintAuthEntryTTLTooTight(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		hint       uint32
		expiration uint32
		wantIssue  bool
	}{
		{name: "already expired", hint: 100, expiration: 100, wantIssue: true},
		{name: "tight below default threshold", hint: 100, expiration: 104, wantIssue: true},
		{name: "safe gap", hint: 100, expiration: 150, wantIssue: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			issues := lens.LintEnvelope(lintAuthEnvelope(tc.hint, tc.expiration))
			issue := findLintIssue(issues, "auth-entry-ttl-too-tight")
			if tc.wantIssue {
				if issue == nil {
					t.Fatalf("auth-entry-ttl-too-tight did not fire: %v", issues)
				}
				if issue.Severity != lens.LintWarning {
					t.Errorf("severity = %q, want WARN", issue.Severity)
				}
				if issue.Hint == "" {
					t.Error("Hint is empty")
				}
				return
			}
			if issue != nil {
				t.Errorf("auth-entry-ttl-too-tight fired unexpectedly: %+v", *issue)
			}
		})
	}

	t.Run("configurable threshold", func(t *testing.T) {
		t.Parallel()

		env := lintAuthEnvelope(100, 105)
		if issue := findLintIssue(lens.LintEnvelope(env), "auth-entry-ttl-too-tight"); issue == nil {
			t.Fatal("default threshold did not flag a 5-ledger gap")
		}
		relaxed := lens.LintEnvelopeWithOptions(env, lens.LintOptions{AuthEntryTTLThreshold: 3})
		if issue := findLintIssue(relaxed, "auth-entry-ttl-too-tight"); issue != nil {
			t.Errorf("threshold 3 flagged a 5-ledger gap: %+v", *issue)
		}
	})
}

func TestLintSetOptionsLockoutRisk(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		op        *xdr.SetOptionsOp
		wantIssue bool
	}{
		{
			name: "all thresholds zero",
			op: &xdr.SetOptionsOp{
				LowThreshold:  uint32Ptr(0),
				MedThreshold:  uint32Ptr(0),
				HighThreshold: uint32Ptr(0),
			},
			wantIssue: true,
		},
		{
			name: "removes signer and zeroes master weight",
			op: &xdr.SetOptionsOp{
				MasterWeight: uint32Ptr(0),
				Signer: &xdr.Signer{
					Key:    xdr.SignerKey{Type: xdr.SignerKeyTypeSignerKeyTypeEd25519, Ed25519: &xdr.Uint256{1}},
					Weight: 0,
				},
			},
			wantIssue: true,
		},
		{
			name: "master weight remains positive",
			op: &xdr.SetOptionsOp{
				MasterWeight: uint32Ptr(1),
				Signer: &xdr.Signer{
					Key:    xdr.SignerKey{Type: xdr.SignerKeyTypeSignerKeyTypeEd25519, Ed25519: &xdr.Uint256{1}},
					Weight: 0,
				},
			},
			wantIssue: false,
		},
		{
			name: "signer weight remains positive",
			op: &xdr.SetOptionsOp{
				LowThreshold:  uint32Ptr(1),
				MedThreshold:  uint32Ptr(1),
				HighThreshold: uint32Ptr(1),
				Signer: &xdr.Signer{
					Key:    xdr.SignerKey{Type: xdr.SignerKeyTypeSignerKeyTypeEd25519, Ed25519: &xdr.Uint256{1}},
					Weight: 10,
				},
			},
			wantIssue: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			env := lintEnvelope(100, []xdr.Operation{lintSetOptionsOp(tc.op)}, xdr.Preconditions{})
			issue := findLintIssue(lens.LintEnvelope(env), "setopt-lockout-risk")
			if tc.wantIssue {
				if issue == nil {
					t.Fatal("setopt-lockout-risk did not fire")
				}
				if issue.Severity != lens.LintWarning {
					t.Errorf("severity = %q, want WARN", issue.Severity)
				}
				return
			}
			if issue != nil {
				t.Errorf("setopt-lockout-risk fired unexpectedly: %+v", *issue)
			}
		})
	}
}

func lintPathPaymentOps(send, dest xdr.Asset, path []xdr.Asset) (xdr.Operation, xdr.Operation) {
	to := xdr.MustMuxedAddress(lintAccount)
	recv := xdr.Operation{Body: xdr.OperationBody{
		Type: xdr.OperationTypePathPaymentStrictReceive,
		PathPaymentStrictReceiveOp: &xdr.PathPaymentStrictReceiveOp{
			SendAsset: send, SendMax: 100, Destination: to, DestAsset: dest, DestAmount: 90, Path: path,
		},
	}}
	sendOp := xdr.Operation{Body: xdr.OperationBody{
		Type: xdr.OperationTypePathPaymentStrictSend,
		PathPaymentStrictSendOp: &xdr.PathPaymentStrictSendOp{
			SendAsset: send, SendAmount: 100, Destination: to, DestAsset: dest, DestMin: 90, Path: path,
		},
	}}
	return recv, sendOp
}

func redundantIssues(issues []lens.LintIssue) []lens.LintIssue {
	var out []lens.LintIssue
	for _, issue := range issues {
		if issue.Rule == "redundant-operation" {
			out = append(out, issue)
		}
	}
	return out
}

func TestLintRedundantPathPayment(t *testing.T) {
	t.Parallel()

	usd := xdr.MustNewCreditAsset("USD", lintAccount)
	eur := xdr.MustNewCreditAsset("EUR", lintAccount)
	native := xdr.MustNewNativeAsset()

	tests := []struct {
		name string
		send xdr.Asset
		dest xdr.Asset
		path []xdr.Asset
		want int
	}{
		{"same credit asset, empty path", usd, usd, nil, 1},
		{"same native asset, empty path", native, native, nil, 1},
		{"different assets", usd, eur, nil, 0},
		{"same asset with a path", usd, usd, []xdr.Asset{eur}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			recv, send := lintPathPaymentOps(tt.send, tt.dest, tt.path)
			for label, op := range map[string]xdr.Operation{"strict receive": recv, "strict send": send} {
				got := redundantIssues(lens.LintEnvelope(lintEnvelope(100, []xdr.Operation{op}, xdr.Preconditions{})))
				if len(got) != tt.want {
					t.Fatalf("%s: got %d redundant-operation issue(s), want %d: %v", label, len(got), tt.want, got)
				}
				if tt.want == 1 {
					if got[0].Severity != lens.LintWarning || got[0].Line != 1 || got[0].Path != "Operations[0]" {
						t.Errorf("%s: unexpected issue %+v", label, got[0])
					}
					if !strings.Contains(got[0].Message, "nothing is converted") {
						t.Errorf("%s: message %q does not explain the conversion", label, got[0].Message)
					}
				}
			}
		})
	}
}

func lintChangeTrustOp(limit int64) xdr.Operation {
	return xdr.Operation{Body: xdr.OperationBody{
		Type: xdr.OperationTypeChangeTrust,
		ChangeTrustOp: &xdr.ChangeTrustOp{
			Line:  xdr.ChangeTrustAsset{Type: xdr.AssetTypeAssetTypeCreditAlphanum4, AlphaNum4: &xdr.AlphaNum4{AssetCode: xdr.AssetCode4{'U', 'S', 'D', 0}, Issuer: xdr.MustAddress(lintAccount)}},
			Limit: xdr.Int64(limit),
		},
	}}
}

func TestLintConsecutiveIdenticalOperations(t *testing.T) {
	t.Parallel()

	t.Run("identical neighbours are flagged once per repeat", func(t *testing.T) {
		t.Parallel()
		ops := []xdr.Operation{lintChangeTrustOp(500), lintChangeTrustOp(500), lintChangeTrustOp(500)}
		got := redundantIssues(lens.LintEnvelope(lintEnvelope(300, ops, xdr.Preconditions{})))
		if len(got) != 2 {
			t.Fatalf("got %d issue(s), want 2: %v", len(got), got)
		}
		if got[0].Line != 2 || got[1].Line != 3 {
			t.Errorf("lines = %d, %d; want 2, 3", got[0].Line, got[1].Line)
		}
		if !strings.Contains(got[0].Message, "identical to operation 0") {
			t.Errorf("message = %q", got[0].Message)
		}
	})

	t.Run("different limits are not duplicates", func(t *testing.T) {
		t.Parallel()
		ops := []xdr.Operation{lintChangeTrustOp(500), lintChangeTrustOp(600)}
		if got := redundantIssues(lens.LintEnvelope(lintEnvelope(200, ops, xdr.Preconditions{}))); len(got) != 0 {
			t.Errorf("unexpected issues: %v", got)
		}
	})

	t.Run("identical operations that are not adjacent are not flagged", func(t *testing.T) {
		t.Parallel()
		ops := []xdr.Operation{lintChangeTrustOp(500), lintBumpOp(), lintChangeTrustOp(500)}
		if got := redundantIssues(lens.LintEnvelope(lintEnvelope(300, ops, xdr.Preconditions{}))); len(got) != 0 {
			t.Errorf("unexpected issues: %v", got)
		}
	})

	t.Run("a different source account makes operations distinct", func(t *testing.T) {
		t.Parallel()
		other := xdr.MustMuxedAddress("GBRPYHIL2CI3FNQ4BXLFMNDLFJUNPU2HY3ZMFSHONUCEOASW7QC7OX2H")
		a, b := lintBumpOp(), lintBumpOp()
		b.SourceAccount = &other
		if got := redundantIssues(lens.LintEnvelope(lintEnvelope(200, []xdr.Operation{a, b}, xdr.Preconditions{}))); len(got) != 0 {
			t.Errorf("unexpected issues: %v", got)
		}
	})

	t.Run("fee bump inner operations are checked", func(t *testing.T) {
		t.Parallel()
		ops := []xdr.Operation{lintBumpOp(), lintBumpOp()}
		if got := redundantIssues(lens.LintEnvelope(lintFeeBumpEnvelope(400, 200, ops))); len(got) != 1 {
			t.Errorf("got %d issue(s), want 1: %v", len(got), got)
		}
	})
}

func TestLintConfigBaseFee(t *testing.T) {
	t.Parallel()

	beneficiary := lintEnvelope(150, []xdr.Operation{lintBumpOp()}, xdr.Preconditions{})
	if issue := findLintIssue(lens.LintEnvelope(beneficiary), "fee-below-minimum"); issue != nil {
		t.Fatalf("default base fee flagged fee 150: %v", *issue)
	}
	issue := findLintIssue(lens.LintEnvelopeWithConfig(beneficiary, lens.LintConfig{BaseFee: 200}), "fee-below-minimum")
	if issue == nil {
		t.Fatal("base fee 200 did not flag fee 150")
	}
	if !strings.Contains(issue.Message, "200 stroop") {
		t.Errorf("message %q does not name the custom base fee", issue.Message)
	}
	if issue.Hint == "" || !strings.Contains(issue.Hint, "200") {
		t.Errorf("hint %q does not name the custom base fee", issue.Hint)
	}

	atMinimum := lintEnvelope(200, []xdr.Operation{lintBumpOp()}, xdr.Preconditions{})
	if got := lens.LintEnvelope(atMinimum, lens.LintConfig{BaseFee: 200}); len(got) != 0 {
		t.Errorf("fee at custom minimum produced issues: %v", got)
	}
}

func TestLintConfigRuleSelectionAndSeverity(t *testing.T) {
	t.Parallel()

	unsignedZeroFee := lintEnvelope(0, []xdr.Operation{lintBumpOp()}, xdr.Preconditions{})
	unsignedZeroFee.V1.Signatures = nil

	onlyMissing := lens.LintEnvelope(unsignedZeroFee, lens.LintConfig{Rules: []string{"missing-signatures"}})
	if len(onlyMissing) != 1 || onlyMissing[0].Rule != "missing-signatures" {
		t.Errorf("Rules selection = %v, want only missing-signatures", onlyMissing)
	}

	withoutZero := lens.LintEnvelopeWithConfig(unsignedZeroFee, lens.LintConfig{DisableRules: []string{"zero-fee-bid"}})
	if findLintIssue(withoutZero, "zero-fee-bid") != nil {
		t.Errorf("disabled rule still reported: %v", withoutZero)
	}
	if findLintIssue(withoutZero, "missing-signatures") == nil {
		t.Errorf("remaining rule disappeared: %v", withoutZero)
	}

	overridden := lens.LintEnvelopeWithConfig(lintEnvelope(0, []xdr.Operation{lintBumpOp()}, xdr.Preconditions{}), lens.LintConfig{
		SeverityOverrides: map[string]lens.LintSeverity{"zero-fee-bid": lens.LintWarning},
	})
	issue := findLintIssue(overridden, "zero-fee-bid")
	if issue == nil || issue.Severity != lens.LintWarning {
		t.Errorf("severity override = %v, want zero-fee-bid WARN", issue)
	}
}

func TestLintConfigValidate(t *testing.T) {
	t.Parallel()

	valid := []lens.LintConfig{
		{},
		{BaseFee: 200, Rules: []string{"zero-fee-bid"}},
		{DisableRules: []string{"missing-signatures"}},
		{SeverityOverrides: map[string]lens.LintSeverity{"zero-fee-bid": lens.LintWarning}},
	}
	for _, cfg := range valid {
		if err := cfg.Validate(); err != nil {
			t.Errorf("Validate(%+v) error = %v", cfg, err)
		}
	}
	invalid := []lens.LintConfig{
		{Rules: []string{"not-a-rule"}},
		{DisableRules: []string{"not-a-rule"}},
		{SeverityOverrides: map[string]lens.LintSeverity{"not-a-rule": lens.LintError}},
		{SeverityOverrides: map[string]lens.LintSeverity{"zero-fee-bid": "INFO"}},
	}
	for _, cfg := range invalid {
		if err := cfg.Validate(); err == nil {
			t.Errorf("Validate(%+v) error = nil, want error", cfg)
		}
	}
}

func TestLintDuplicateTrustlineLimit(t *testing.T) {
	t.Parallel()

	t.Run("same trustline same limit is flagged", func(t *testing.T) {
		t.Parallel()
		ops := []xdr.Operation{lintChangeTrustOp(1000), lintChangeTrustOp(1000)}
		issues := lens.LintEnvelope(lintEnvelope(200, ops, xdr.Preconditions{}))
		iss := findLintIssue(issues, "duplicate-trustline-limit")
		if iss == nil {
			t.Fatal("expected duplicate-trustline-limit issue, got nil")
		}
		if iss.Severity != lens.LintWarning {
			t.Errorf("severity = %q, want %q", iss.Severity, lens.LintWarning)
		}
	})

	t.Run("same trustline different limit is clean", func(t *testing.T) {
		t.Parallel()
		ops := []xdr.Operation{lintChangeTrustOp(1000), lintChangeTrustOp(2000)}
		issues := lens.LintEnvelope(lintEnvelope(200, ops, xdr.Preconditions{}))
		if iss := findLintIssue(issues, "duplicate-trustline-limit"); iss != nil {
			t.Errorf("unexpected duplicate-trustline-limit issue: %v", iss)
		}
	})

	t.Run("single change trust is clean", func(t *testing.T) {
		t.Parallel()
		ops := []xdr.Operation{lintChangeTrustOp(1000)}
		issues := lens.LintEnvelope(lintEnvelope(100, ops, xdr.Preconditions{}))
		if iss := findLintIssue(issues, "duplicate-trustline-limit"); iss != nil {
			t.Errorf("unexpected duplicate-trustline-limit issue: %v", iss)
		}
	})
}

func TestLintTimeBoundsUnbounded(t *testing.T) {
	t.Parallel()

	t.Run("maxTime zero is flagged", func(t *testing.T) {
		t.Parallel()
		cond := xdr.Preconditions{
			Type:       xdr.PreconditionTypePrecondTime,
			TimeBounds: &xdr.TimeBounds{MinTime: 0, MaxTime: 0},
		}
		ops := []xdr.Operation{lintBumpOp()}
		issues := lens.LintEnvelope(lintEnvelope(100, ops, cond))
		iss := findLintIssue(issues, "timebounds-unbounded")
		if iss == nil {
			t.Fatal("expected timebounds-unbounded issue, got nil")
		}
		if iss.Severity != lens.LintWarning {
			t.Errorf("severity = %q, want %q", iss.Severity, lens.LintWarning)
		}
	})

	t.Run("maxTime nonzero is clean", func(t *testing.T) {
		t.Parallel()
		future := xdr.TimePoint(time.Now().Add(10 * time.Minute).Unix())
		cond := xdr.Preconditions{
			Type:       xdr.PreconditionTypePrecondTime,
			TimeBounds: &xdr.TimeBounds{MinTime: 0, MaxTime: future},
		}
		ops := []xdr.Operation{lintBumpOp()}
		issues := lens.LintEnvelope(lintEnvelope(100, ops, cond))
		if iss := findLintIssue(issues, "timebounds-unbounded"); iss != nil {
			t.Errorf("unexpected timebounds-unbounded issue: %v", iss)
		}
	})
}

func TestLintTimeBoundsExpired(t *testing.T) {
	t.Parallel()

	t.Run("past maxTime is flagged", func(t *testing.T) {
		t.Parallel()
		past := xdr.TimePoint(time.Now().Add(-1 * time.Hour).Unix())
		cond := xdr.Preconditions{
			Type:       xdr.PreconditionTypePrecondTime,
			TimeBounds: &xdr.TimeBounds{MinTime: 0, MaxTime: past},
		}
		ops := []xdr.Operation{lintBumpOp()}
		issues := lens.LintEnvelope(lintEnvelope(100, ops, cond))
		iss := findLintIssue(issues, "timebounds-expired")
		if iss == nil {
			t.Fatal("expected timebounds-expired issue, got nil")
		}
		if iss.Severity != lens.LintError {
			t.Errorf("severity = %q, want %q", iss.Severity, lens.LintError)
		}
	})

	t.Run("future maxTime is clean", func(t *testing.T) {
		t.Parallel()
		future := xdr.TimePoint(time.Now().Add(10 * time.Minute).Unix())
		cond := xdr.Preconditions{
			Type:       xdr.PreconditionTypePrecondTime,
			TimeBounds: &xdr.TimeBounds{MinTime: 0, MaxTime: future},
		}
		ops := []xdr.Operation{lintBumpOp()}
		issues := lens.LintEnvelope(lintEnvelope(100, ops, cond))
		if iss := findLintIssue(issues, "timebounds-expired"); iss != nil {
			t.Errorf("unexpected timebounds-expired issue: %v", iss)
		}
	})

	t.Run("maxTime zero is not flagged as expired", func(t *testing.T) {
		t.Parallel()
		cond := xdr.Preconditions{
			Type:       xdr.PreconditionTypePrecondTime,
			TimeBounds: &xdr.TimeBounds{MinTime: 0, MaxTime: 0},
		}
		ops := []xdr.Operation{lintBumpOp()}
		issues := lens.LintEnvelope(lintEnvelope(100, ops, cond))
		if iss := findLintIssue(issues, "timebounds-expired"); iss != nil {
			t.Errorf("unexpected timebounds-expired issue for maxTime=0: %v", iss)
		}
	})
}

func TestLintNumericMemoText(t *testing.T) {
	withMemo := func(m xdr.Memo) *xdr.TransactionEnvelope {
		env := lintEnvelope(100, []xdr.Operation{lintBumpOp()}, xdr.Preconditions{})
		env.V1.Tx.Memo = m
		return env
	}
	text := func(s string) xdr.Memo { return xdr.Memo{Type: xdr.MemoTypeMemoText, Text: &s} }
	id := xdr.Uint64(12345678)

	cases := []struct {
		name string
		memo xdr.Memo
		want bool
	}{
		{"numeric text", text("12345678"), true},
		{"max uint64", text("18446744073709551615"), true},
		{"leading zeros", text("0012345"), true},
		{"over uint64", text("18446744073709551616"), false},
		{"over 20 digits", text("123456789012345678901"), false},
		{"hex looking", text("0xdeadbeef"), false},
		{"plain text", text("rent for may"), false},
		{"mixed", text("123abc"), false},
		{"empty", text(""), false},
		{"memo id", xdr.Memo{Type: xdr.MemoTypeMemoId, Id: &id}, false},
		{"no memo", xdr.Memo{Type: xdr.MemoTypeMemoNone}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			issue := findLintIssue(lens.LintEnvelope(withMemo(tc.memo)), "numeric-memo-text")
			if (issue != nil) != tc.want {
				t.Fatalf("flagged = %v, want %v (%+v)", issue != nil, tc.want, issue)
			}
			if issue != nil && issue.Severity != lens.LintWarning {
				t.Fatalf("severity = %v, want WARN", issue.Severity)
			}
		})
	}
}
