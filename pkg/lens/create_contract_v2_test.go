package lens_test

import (
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func testCreateContractV2Args(t *testing.T) xdr.CreateContractArgsV2 {
	t.Helper()
	account := xdr.MustAddress("GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ")
	deployer := xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeAccount, AccountId: &account}
	var salt xdr.Uint256
	salt[0] = 0xAB
	salt[31] = 0xCD
	u32 := xdr.Uint32(42)
	return xdr.CreateContractArgsV2{
		ContractIdPreimage: xdr.ContractIdPreimage{
			Type: xdr.ContractIdPreimageTypeContractIdPreimageFromAddress,
			FromAddress: &xdr.ContractIdPreimageFromAddress{
				Address: deployer,
				Salt:    salt,
			},
		},
		Executable: xdr.ContractExecutable{Type: xdr.ContractExecutableTypeContractExecutableWasm, WasmHash: &xdr.Hash{1, 2, 3}},
		ConstructorArgs: []xdr.ScVal{
			{Type: xdr.ScValTypeScvU32, U32: &u32},
			makeSymbolScVal("admin"),
		},
	}
}

func TestExplainCreateContractV2ShowsConstructorArgs(t *testing.T) {
	t.Parallel()
	args := testCreateContractV2Args(t)
	source := xdr.MustAddress("GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ")
	key := source.MustEd25519()
	env := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{
			Tx: xdr.Transaction{
				SourceAccount: xdr.MuxedAccount{Type: xdr.CryptoKeyTypeKeyTypeEd25519, Ed25519: &key},
				Fee:           100,
				SeqNum:        1,
				Cond:          xdr.Preconditions{Type: xdr.PreconditionTypePrecondNone},
				Memo:          xdr.Memo{Type: xdr.MemoTypeMemoNone},
				Operations: []xdr.Operation{{
					Body: xdr.OperationBody{
						Type: xdr.OperationTypeInvokeHostFunction,
						InvokeHostFunctionOp: &xdr.InvokeHostFunctionOp{
							HostFunction: xdr.HostFunction{
								Type:             xdr.HostFunctionTypeHostFunctionTypeCreateContractV2,
								CreateContractV2: &args,
							},
						},
					},
				}},
				Ext: xdr.TransactionExt{V: 0},
			},
		},
	}
	v := mustDecodeForExplain(t, mustMarshal(t, env), "TransactionEnvelope")
	summary, err := lens.Explain(v)
	if err != nil {
		t.Fatalf("Explain() error = %v", err)
	}
	if len(summary.Operations) != 1 {
		t.Fatalf("Operations = %d, want 1", len(summary.Operations))
	}
	detail := summary.Operations[0].Detail
	for _, want := range []string{"create a contract instance", "constructor argument", "42", "admin"} {
		if !strings.Contains(detail, want) {
			t.Errorf("Detail = %q, want %q", detail, want)
		}
	}
}

func TestAuthTreeCreateContractV2ShowsDeployerPreimage(t *testing.T) {
	t.Parallel()
	args := testCreateContractV2Args(t)
	fn := xdr.SorobanAuthorizedFunction{
		Type:                   xdr.SorobanAuthorizedFunctionTypeSorobanAuthorizedFunctionTypeCreateContractV2HostFn,
		CreateContractV2HostFn: &args,
	}
	got := lens.FormatContractCall(fn)
	for _, want := range []string{"create_contract_v2", "deployer=GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ", "salt=ab000000000000000000000000000000000000000000000000000000000000cd", "constructor args", "42", "admin"} {
		if !strings.Contains(got, want) {
			t.Errorf("FormatContractCall() = %q, want %q", got, want)
		}
	}
	tree := lens.FormatAuthTree(xdr.SorobanAuthorizedInvocation{Function: fn})
	if !strings.Contains(tree, "deployer=") {
		t.Errorf("FormatAuthTree() = %q, want deployer preimage", tree)
	}
}
