package cli_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func TestLintJSONIncludesNewRules(t *testing.T) {
	t.Parallel()

	contractID := xdr.ContractId{2}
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
				SignatureExpirationLedger: xdr.Uint32(105),
				Signature:                 xdr.ScVal{Type: xdr.ScValTypeScvVoid},
			},
		},
	}
	invoke := xdr.Operation{Body: xdr.OperationBody{
		Type: xdr.OperationTypeInvokeHostFunction,
		InvokeHostFunctionOp: &xdr.InvokeHostFunctionOp{
			HostFunction: xdr.HostFunction{
				Type:           xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
				InvokeContract: &invokeArgs,
			},
			Auth: []xdr.SorobanAuthorizationEntry{auth},
		},
	}}
	zero := xdr.Uint32(0)
	setopt := xdr.Operation{Body: xdr.OperationBody{
		Type: xdr.OperationTypeSetOptions,
		SetOptionsOp: &xdr.SetOptionsOp{
			LowThreshold:  &zero,
			MedThreshold:  &zero,
			HighThreshold: &zero,
		},
	}}
	env := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{
			Tx: xdr.Transaction{
				SourceAccount: xdr.MustMuxedAddress("GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ"),
				Fee:           xdr.Uint32(300),
				SeqNum:        xdr.SequenceNumber(1),
				Cond: xdr.Preconditions{
					Type: xdr.PreconditionTypePrecondV2,
					V2: &xdr.PreconditionsV2{
						LedgerBounds: &xdr.LedgerBounds{MinLedger: 100, MaxLedger: 200},
					},
				},
				Memo:       xdr.Memo{Type: xdr.MemoTypeMemoNone},
				Operations: []xdr.Operation{invoke, setopt},
				Ext:        xdr.TransactionExt{V: 0},
			},
			Signatures: []xdr.DecoratedSignature{{Hint: xdr.SignatureHint{1, 2, 3, 4}, Signature: []byte{1}}},
		},
	}
	payload, err := xdr.MarshalBase64(env)
	if err != nil {
		t.Fatalf("MarshalBase64() error = %v", err)
	}

	stdout, _, err := run(t, "", "lint", "--json", payload)
	if err == nil {
		t.Fatal("lint --json error = nil, want a non-zero issues error")
	}
	var envelope struct {
		SchemaVersion int              `json:"schemaVersion"`
		Issues        []lens.LintIssue `json:"issues"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("lint --json output is not JSON: %v\n%s", err, stdout)
	}
	if envelope.SchemaVersion != 1 {
		t.Errorf("lint --json schemaVersion = %d, want 1", envelope.SchemaVersion)
	}
	issues := envelope.Issues
	for _, want := range []string{"auth-entry-ttl-too-tight", "setopt-lockout-risk"} {
		found := false
		for _, issue := range issues {
			if issue.Rule == want {
				found = true
			}
		}
		if !found {
			t.Errorf("lint --json output missing rule %q: %s", want, stdout)
		}
	}
	if !strings.Contains(stdout, "auth-entry-ttl-too-tight") {
		t.Errorf("output does not mention auth-entry-ttl-too-tight:\n%s", stdout)
	}
}
