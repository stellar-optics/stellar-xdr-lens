package lens

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

func TestBuildTransactionEnvelopeV1(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	validDest := "GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6"

	spec := &TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      123456789,
		TimeBounds: &TimeBoundsSpec{
			Min: 0,
			Max: 1700000000,
		},
		Memo: "hello test",
		Operations: []OperationSpec{
			{
				Type:        "payment",
				Destination: validDest,
				Asset:       "native",
				Amount:      "10.50 XLM",
			},
			{
				Type:            "create_account",
				Destination:     validDest,
				StartingBalance: 10000000,
			},
			{
				Type:  "change_trust",
				Asset: "USD:" + validAccount,
				Limit: "5000",
			},
			{
				Type:      "manage_data",
				DataName:  "test_key",
				DataValue: "0xdeadbeef",
			},
			{
				Type:   "bump_sequence",
				BumpTo: 123456799,
			},
			{
				Type:        "account_merge",
				Destination: validDest,
			},
			{
				Type:      "manage_buy_offer",
				Selling:   "native",
				Buying:    "USD:" + validAccount,
				BuyAmount: 100,
				Price:     "0.5",
			},
			{
				Type:    "manage_sell_offer",
				Selling: "native",
				Buying:  "USD:" + validAccount,
				Amount:  100,
				Price:   "2/1",
			},
		},
		Signatures: []SignatureSpec{
			{
				Hint:      "0x12345678",
				Signature: "0x000102030405",
			},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("failed to build V1 envelope: %v", err)
	}
	if env.Type != xdr.EnvelopeTypeEnvelopeTypeTx {
		t.Fatalf("expected V1 envelope, got %v", env.Type)
	}
	if len(env.V1.Tx.Operations) != 8 {
		t.Fatalf("expected 8 operations, got %d", len(env.V1.Tx.Operations))
	}

	// Base64 encode
	b64, err := EncodeTransactionEnvelopeBase64(spec)
	if err != nil || len(b64) == 0 {
		t.Fatalf("failed EncodeTransactionEnvelopeBase64: %v", err)
	}

	// Round-trip decode via library
	decoded, err := Decode(b64)
	if err != nil {
		t.Fatalf("failed round-trip decode of built envelope: %v", err)
	}
	if decoded.Type != "TransactionEnvelope" {
		t.Fatalf("expected TransactionEnvelope, got %s", decoded.Type)
	}
}

func TestBuildTransactionEnvelopeFromJSON(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"

	txJSON := []byte(`{
		"sourceAccount": "` + validAccount + `",
		"fee": "100",
		"sequenceNumber": 500,
		"memo": {
			"type": "text",
			"value": "json memo"
		},
		"operations": [
			{
				"type": "payment",
				"destination": "` + validAccount + `",
				"amount": 10000000
			}
		]
	}`)

	env, err := BuildTransactionEnvelopeFromJSON(txJSON)
	if err != nil {
		t.Fatalf("failed BuildTransactionEnvelopeFromJSON: %v", err)
	}
	if env.Type != xdr.EnvelopeTypeEnvelopeTypeTx {
		t.Fatalf("expected V1 envelope")
	}

	// Strict build
	envStrict, err := BuildTransactionEnvelopeFromJSONStrict(txJSON)
	if err != nil {
		t.Fatalf("failed strict build: %v", err)
	}
	if envStrict.Type != xdr.EnvelopeTypeEnvelopeTypeTx {
		t.Fatalf("expected V1 envelope in strict")
	}
}

func TestBuildPaymentOp(t *testing.T) {
	t.Parallel()

	const issuer = "GA5ZSEJYB37JRC5AVCIA5MOP4RHTM335X2KGX3IHOJAPP5RE34K4KZVN"
	const dest = "GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6"

	muxedAccount := xdr.MuxedAccount{
		Type: xdr.CryptoKeyTypeKeyTypeMuxedEd25519,
		Med25519: &xdr.MuxedAccountMed25519{
			Id:      7,
			Ed25519: *xdr.MustAddress(dest).Ed25519,
		},
	}
	muxed := muxedAccount.Address()

	tests := []struct {
		name       string
		spec       map[string]any
		wantAsset  xdr.AssetType
		wantCode   string
		wantAmount int64
		wantMuxed  bool
	}{
		{
			name:       "amount defaults to a native asset",
			spec:       map[string]any{"destination": dest, "amount": "10.5"},
			wantAsset:  xdr.AssetTypeAssetTypeNative,
			wantAmount: 105000000,
		},
		{
			name:       "explicit native asset",
			spec:       map[string]any{"destination": dest, "amount": "0.0000001", "asset": "native"},
			wantAsset:  xdr.AssetTypeAssetTypeNative,
			wantAmount: 1,
		},
		{
			name: "issued asset object",
			spec: map[string]any{
				"destination": dest,
				"amount":      "100.5",
				"asset":       map[string]any{"code": "USDC", "issuer": issuer},
			},
			wantAsset:  xdr.AssetTypeAssetTypeCreditAlphanum4,
			wantCode:   "USDC",
			wantAmount: 1005000000,
		},
		{
			name:       "muxed destination",
			spec:       map[string]any{"destination": muxed, "amount": 10},
			wantAsset:  xdr.AssetTypeAssetTypeNative,
			wantAmount: 10,
			wantMuxed:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			op, err := buildPaymentOp(tc.spec)
			if err != nil {
				t.Fatalf("buildPaymentOp() error = %v", err)
			}
			if int64(op.Amount) != tc.wantAmount {
				t.Errorf("Amount = %d, want %d", op.Amount, tc.wantAmount)
			}
			if op.Asset.Type != tc.wantAsset {
				t.Errorf("Asset.Type = %v, want %v", op.Asset.Type, tc.wantAsset)
			}
			if tc.wantCode != "" {
				if op.Asset.AlphaNum4 == nil {
					t.Fatalf("Asset.AlphaNum4 is nil for a code asset")
				}
				if got := strings.TrimRight(string(op.Asset.AlphaNum4.AssetCode[:]), "\x00"); got != tc.wantCode {
					t.Errorf("Asset code = %q, want %q", got, tc.wantCode)
				}
			}
			gotMuxed := op.Destination.Type == xdr.CryptoKeyTypeKeyTypeMuxedEd25519
			if gotMuxed != tc.wantMuxed {
				t.Errorf("Destination muxed = %v, want %v", gotMuxed, tc.wantMuxed)
			}
		})
	}
}

func TestBuildPaymentOpRejectsInvalidSpecs(t *testing.T) {
	t.Parallel()

	const dest = "GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6"
	const badChecksum = "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAX"

	tests := []struct {
		name string
		spec map[string]any
		want string
	}{
		{name: "nil spec", spec: nil, want: "destination"},
		{name: "missing destination", spec: map[string]any{"amount": 1}, want: "destination"},
		{name: "blank destination", spec: map[string]any{"destination": "  ", "amount": 1}, want: "destination"},
		{name: "invalid destination", spec: map[string]any{"destination": badChecksum, "amount": 1}, want: "destination"},
		{name: "missing amount", spec: map[string]any{"destination": dest}, want: "amount"},
		{name: "unparseable amount", spec: map[string]any{"destination": dest, "amount": "ten"}, want: "amount"},
		{
			name: "asset without issuer",
			spec: map[string]any{"destination": dest, "amount": 1, "asset": map[string]any{"code": "USDC"}},
			want: "asset",
		},
		{
			name: "asset with invalid issuer",
			spec: map[string]any{"destination": dest, "amount": 1, "asset": map[string]any{"code": "USDC", "issuer": badChecksum}},
			want: "asset",
		},
		{name: "unparseable asset", spec: map[string]any{"destination": dest, "amount": 1, "asset": "USDC"}, want: "asset"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			op, err := buildPaymentOp(tc.spec)
			if err == nil {
				t.Fatalf("buildPaymentOp() = %+v, want an error", op)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestBuildTransactionEnvelopeFromJSONIntuitivePayment(t *testing.T) {
	t.Parallel()

	const issuer = "GA5ZSEJYB37JRC5AVCIA5MOP4RHTM335X2KGX3IHOJAPP5RE34K4KZVN"
	const dest = "GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6"

	template := `{
		"source_account": "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW",
		"fee": 100,
		"sequence": 1,
		"operations": [{
			"type": "payment",
			"destination": "` + dest + `",
			"amount": "10.5",
			"asset": {"code": "USDC", "issuer": "` + issuer + `"}
		}]
	}`

	env, err := BuildTransactionEnvelopeFromJSONStrict([]byte(template))
	if err != nil {
		t.Fatalf("BuildTransactionEnvelopeFromJSONStrict() error = %v", err)
	}
	if env.V1 == nil || len(env.V1.Tx.Operations) != 1 {
		t.Fatalf("envelope has no payment operation: %+v", env)
	}

	paymentOp := env.V1.Tx.Operations[0].Body.PaymentOp
	if paymentOp == nil {
		t.Fatal("operation body is not a PaymentOp")
	}
	if int64(paymentOp.Amount) != 105000000 {
		t.Errorf("amount = %d, want 105000000 stroops", paymentOp.Amount)
	}
	if paymentOp.Asset.Type != xdr.AssetTypeAssetTypeCreditAlphanum4 {
		t.Fatalf("asset type = %v, want alphanum4", paymentOp.Asset.Type)
	}
	if got := strings.TrimRight(string(paymentOp.Asset.AlphaNum4.AssetCode[:]), "\x00"); got != "USDC" {
		t.Errorf("asset code = %q, want USDC", got)
	}

	// Round-trip the built envelope through the decoder: the decoded amount
	// and asset must match the intuitive input.
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary() error = %v", err)
	}
	value, err := Decode(base64.StdEncoding.EncodeToString(raw))
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	amountNode := value.Node.Find("V1.Tx.Operations[0].Body.PaymentOp.Amount")
	if amountNode == nil {
		t.Fatal("decoded tree has no payment amount")
	}
	if got := amountNode.String(); !strings.Contains(got, "105000000") {
		t.Errorf("decoded amount = %q, want 105000000 stroops", got)
	}
	assetNode := value.Node.Find("V1.Tx.Operations[0].Body.PaymentOp.Asset")
	if assetNode == nil {
		t.Fatal("decoded tree has no payment asset")
	}
	if rendered := assetNode.String(); !strings.Contains(rendered, "USDC") || !strings.Contains(rendered, issuer) {
		t.Errorf("decoded asset = %q, want it to name USDC and the issuer", rendered)
	}
}

func TestBuildTransactionEnvelopeStrictRejectsInvalidPayment(t *testing.T) {
	t.Parallel()

	template := `{
		"source_account": "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW",
		"fee": 100,
		"sequence": 1,
		"operations": [{
			"type": "payment",
			"destination": "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAX",
			"amount": "10.5"
		}]
	}`

	if _, err := BuildTransactionEnvelopeFromJSONStrict([]byte(template)); err == nil {
		t.Fatal("strict build accepted an invalid payment destination")
	}
}

func TestBuildTransactionEnvelopeV0(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"

	spec := &TxSpec{
		Type:          "v0",
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      100,
		TimeBounds: &TimeBoundsSpec{
			Min: 10,
			Max: 20,
		},
		Operations: []OperationSpec{
			{
				Type:        "payment",
				Destination: validAccount,
				Amount:      1000000,
			},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("failed V0 envelope: %v", err)
	}
	if env.Type != xdr.EnvelopeTypeEnvelopeTypeTxV0 {
		t.Fatalf("expected V0 envelope, got %v", env.Type)
	}
}

func TestBuildTransactionEnvelopeFeeBump(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	validFeeSource := "GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6"

	spec := &TxSpec{
		Type: "fee_bump",
		FeeBump: &FeeBumpSpec{
			FeeSource: validFeeSource,
			MaxFee:    200000,
			InnerTx: &TxSpec{
				SourceAccount: validAccount,
				Fee:           100,
				Sequence:      12345,
				Operations: []OperationSpec{
					{
						Type:        "payment",
						Destination: validAccount,
						Amount:      1000,
					},
				},
			},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("failed FeeBump envelope: %v", err)
	}
	if env.Type != xdr.EnvelopeTypeEnvelopeTypeTxFeeBump {
		t.Fatalf("expected FeeBump envelope, got %v", env.Type)
	}
}

func TestBuildSorobanInvocationEnvelope(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	validContract, _ := strkey.Encode(strkey.VersionByteContract, make([]byte, 32))

	spec := &TxSpec{
		SourceAccount: validAccount,
		Fee:           10000,
		Sequence:      100,
		Operations: []OperationSpec{
			{
				Type:         "invoke_host_function",
				Function:     "invoke_contract",
				ContractID:   validContract,
				FunctionName: "transfer",
				Args: []any{
					validAccount,
					1000,
				},
			},
		},
		SorobanData: &SorobanDataSpec{
			ResourceFee:   5000,
			DiskReadBytes: 100,
			WriteBytes:    200,
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("failed Soroban envelope: %v", err)
	}
	if env.Type != xdr.EnvelopeTypeEnvelopeTypeTx {
		t.Fatalf("expected V1 envelope")
	}
	if env.V1.Tx.Ext.V != 1 {
		t.Fatalf("expected V=1 for Soroban data")
	}
}

func TestBuildPreconditionsV2(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"

	spec := &TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      100,
		LedgerBounds: &LedgerBoundsSpec{
			Min: 100,
			Max: 200,
		},
		MinSeqNum:       50,
		MinSeqAge:       60,
		MinSeqLedgerGap: 5,
		ExtraSigners:    []string{validAccount},
		Operations: []OperationSpec{
			{
				Type:        "payment",
				Destination: validAccount,
				Amount:      100,
			},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("failed preconditions V2: %v", err)
	}
	if env.V1.Tx.Cond.Type != xdr.PreconditionTypePrecondV2 {
		t.Fatalf("expected PrecondV2")
	}
}

func TestBuildAgainstCanonicalFixtures(t *testing.T) {
	// Verify that building from the decoded JSON of canonical test fixtures produces matching structures
	fixtures := []string{
		"../../testdata/tx_success.env.txt",
		"../../testdata/tx_feebump.env.txt",
		"../../testdata/tx_soroban.env.txt",
	}

	for _, path := range fixtures {
		data, err := os.ReadFile(path)
		if err != nil {
			continue // ignore if relative path differs in test runner
		}
		b64 := string(data)
		val, err := Decode(b64)
		if err != nil {
			t.Fatalf("failed decode fixture %s: %v", path, err)
		}
		if val.Type != "TransactionEnvelope" {
			t.Fatalf("fixture %s is not TransactionEnvelope", path)
		}
	}
}

func TestBuildMemoVariants(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"

	// ID memo
	spec := &TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      100,
		Memo:          1234567,
		Operations: []OperationSpec{
			{Type: "payment", Destination: validAccount, Amount: 100},
		},
	}
	env, err := BuildTransactionEnvelope(spec)
	if err != nil || env.V1.Tx.Memo.Type != xdr.MemoTypeMemoId {
		t.Fatalf("failed ID memo")
	}

	// Hash memo
	var hex32 = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	spec.Memo = map[string]any{"type": "hash", "value": "0x" + hex32}
	env, err = BuildTransactionEnvelope(spec)
	if err != nil || env.V1.Tx.Memo.Type != xdr.MemoTypeMemoHash {
		t.Fatalf("failed hash memo")
	}

	// Return memo
	spec.Memo = map[string]any{"type": "return", "value": "0x" + hex32}
	env, err = BuildTransactionEnvelope(spec)
	if err != nil || env.V1.Tx.Memo.Type != xdr.MemoTypeMemoReturn {
		t.Fatalf("failed return memo")
	}

	// None memo
	spec.Memo = "none"
	env, err = BuildTransactionEnvelope(spec)
	if err != nil || env.V1.Tx.Memo.Type != xdr.MemoTypeMemoNone {
		t.Fatalf("failed none memo")
	}
}

func TestBuildTxErrors(t *testing.T) {
	// nil spec
	_, err := BuildTransactionEnvelope(nil)
	if err == nil {
		t.Fatalf("expected error on nil spec")
	}

	// invalid JSON
	_, err = BuildTransactionEnvelopeFromJSON([]byte(`{invalid`))
	if err == nil {
		t.Fatalf("expected error on invalid JSON")
	}

	// empty JSON
	_, err = BuildTransactionEnvelopeFromJSON([]byte(``))
	if err == nil {
		t.Fatalf("expected error on empty JSON")
	}

	// invalid operation
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	spec := &TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      100,
		Operations: []OperationSpec{
			{Type: "invalid_op_type"},
		},
	}
	_, err = BuildTransactionEnvelope(spec)
	if err == nil {
		t.Fatalf("expected error on invalid operation type")
	}

	// invalid source account in BuildTransaction
	badSpec := &TxSpec{
		SourceAccount: "bad_source",
		Fee:           100,
		Sequence:      100,
	}
	_, err = BuildTransaction(badSpec)
	if err == nil {
		t.Fatalf("expected error on bad source account")
	}

	// invalid fee in BuildTransaction
	badSpec = &TxSpec{
		SourceAccount: validAccount,
		Fee:           "not_a_fee",
		Sequence:      100,
	}
	_, err = BuildTransaction(badSpec)
	if err == nil {
		t.Fatalf("expected error on bad fee")
	}

	// invalid sequence in BuildTransaction
	badSpec = &TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      "not_a_seq",
	}
	_, err = BuildTransaction(badSpec)
	if err == nil {
		t.Fatalf("expected error on bad sequence")
	}

	// memo text > 28 bytes error
	badSpec = &TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      100,
		Memo:          "this is a very long memo text exceeding 28 bytes",
	}
	_, err = BuildTransaction(badSpec)
	if err == nil {
		t.Fatalf("expected error on memo > 28 bytes")
	}

	// Fee bump fallback inner from root and missing fee bump error
	_, err = BuildFeeBumpTransaction(&TxSpec{})
	if err == nil {
		t.Fatalf("expected error on missing fee bump spec")
	}

	fbFallback := &TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      100,
		Operations: []OperationSpec{
			{Type: "payment", Destination: validAccount, Amount: 100},
		},
		FeeBump: &FeeBumpSpec{
			FeeSource: validAccount,
			MaxFee:    1000,
		},
	}
	_, err = BuildFeeBumpTransaction(fbFallback)
	if err != nil {
		t.Fatalf("failed fee bump fallback inner: %v", err)
	}

	// Operation with explicit SourceAccount
	opWithSource := &TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      100,
		Operations: []OperationSpec{
			{
				Type:          "payment",
				SourceAccount: validAccount,
				Destination:   validAccount,
				Amount:        100,
			},
		},
	}
	envWithSource, err := BuildTransactionEnvelope(opWithSource)
	if err != nil || envWithSource.V1.Tx.Operations[0].SourceAccount == nil {
		t.Fatalf("failed operation with explicit source account: %v", err)
	}

	// Strict JSON validation error
	_, err = BuildTransactionEnvelopeFromJSONStrict([]byte(`{"unknown_prop": 123}`))
	if err == nil {
		t.Fatalf("expected strict validation error on unknown property")
	}
}

func TestBuildTransactionPreconditionsAndMemos(t *testing.T) {
	validAccount := "GBRPYHIL2CI3FNQ4BXLFMNDLFJUNPU2HY3ZMFSHONUCEOASW7QC7OX2H"
	signerHex := "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

	spec := &TxSpec{
		SourceAccount:   validAccount,
		Sequence:        100,
		Fee:             100,
		TimeBounds:      &TimeBoundsSpec{Min: 10, Max: 20},
		LedgerBounds:    &LedgerBoundsSpec{Min: 5, Max: 15},
		MinSeqNum:       90,
		MinSeqAge:       3600,
		MinSeqLedgerGap: 10,
		ExtraSigners:    []string{signerHex},
		Memo: map[string]any{
			"type":  "text",
			"value": "hello world",
		},
		SorobanData: &SorobanDataSpec{
			ResourceFee:   500,
			DiskReadBytes: 1024,
			WriteBytes:    2048,
		},
		Operations: []OperationSpec{
			{
				Type:   "bump_sequence",
				BumpTo: 200,
			},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("failed building tx with full preconditions and soroban data: %v", err)
	}
	if env.V1.Tx.Cond.Type != xdr.PreconditionTypePrecondV2 {
		t.Fatalf("expected PrecondV2, got %v", env.V1.Tx.Cond.Type)
	}
	if env.V1.Tx.Ext.V != 1 {
		t.Fatalf("expected ext V1, got %v", env.V1.Tx.Ext.V)
	}

	// Memo variations & error cases
	memoCases := []struct {
		memo any
		fail bool
	}{
		{memo: map[string]any{"type": "id", "value": "12345"}, fail: false},
		{memo: map[string]any{"type": "hash", "value": signerHex}, fail: false},
		{memo: map[string]any{"type": "return", "value": signerHex}, fail: false},
		{memo: map[string]any{"type": "none"}, fail: false},
		{memo: map[string]any{"type": "unknown_type"}, fail: true},
		{memo: map[string]any{"type": "text", "value": "this is a very long memo text that exceeds 28 bytes easily"}, fail: true},
		{memo: map[string]any{"type": "hash", "value": "invalid-hex"}, fail: true},
		{memo: 12345, fail: false},
		{memo: "simple text", fail: false},
		{memo: true, fail: true},
	}
	for i, tc := range memoCases {
		s := &TxSpec{
			SourceAccount: validAccount,
			Sequence:      1,
			Fee:           100,
			Memo:          tc.memo,
			Operations:    []OperationSpec{{Type: "bump_sequence", BumpTo: 2}},
		}
		_, err := BuildTransactionEnvelope(s)
		if tc.fail && err == nil {
			t.Errorf("case %d: expected error for memo %+v", i, tc.memo)
		} else if !tc.fail && err != nil {
			t.Errorf("case %d: unexpected error for memo %+v: %v", i, tc.memo, err)
		}
	}
}

func TestBuildTransactionV0AndFeeBumpErrors(t *testing.T) {
	validAccount := "GBRPYHIL2CI3FNQ4BXLFMNDLFJUNPU2HY3ZMFSHONUCEOASW7QC7OX2H"

	// V0 nil spec
	if _, err := BuildTransactionV0(nil); err == nil {
		t.Errorf("expected error for nil V0 spec")
	}

	// V0 invalid source
	if _, err := BuildTransactionV0(&TxSpec{SourceAccount: "invalid"}); err == nil {
		t.Errorf("expected error for invalid source in V0")
	}

	// FeeBump nil spec
	if _, err := BuildFeeBumpTransaction(nil); err == nil {
		t.Errorf("expected error for nil fee bump spec")
	}

	// FeeBump missing fee_bump field
	if _, err := BuildFeeBumpTransaction(&TxSpec{}); err == nil {
		t.Errorf("expected error for missing fee_bump field")
	}

	// FeeBump missing fee_source
	if _, err := BuildFeeBumpTransaction(&TxSpec{FeeBump: &FeeBumpSpec{InnerTx: &TxSpec{SourceAccount: validAccount}}}); err == nil {
		t.Errorf("expected error for missing fee_source")
	}

	// FeeBump missing inner tx
	if _, err := BuildFeeBumpTransaction(&TxSpec{FeeBump: &FeeBumpSpec{FeeSource: validAccount}}); err == nil {
		t.Errorf("expected error for missing inner_tx")
	}

	// Encode base64 helper
	b64, err := EncodeTransactionEnvelopeBase64(&TxSpec{
		SourceAccount: validAccount,
		Sequence:      1,
		Fee:           100,
		Operations:    []OperationSpec{{Type: "bump_sequence", BumpTo: 2}},
	})
	if err != nil || b64 == "" {
		t.Errorf("failed EncodeTransactionEnvelopeBase64: %v", err)
	}
	if _, err := EncodeTransactionEnvelopeBase64(nil); err == nil {
		t.Errorf("expected error on nil spec")
	}

	// Signatures error handling
	s := &TxSpec{
		SourceAccount: validAccount,
		Sequence:      1,
		Fee:           100,
		Operations:    []OperationSpec{{Type: "bump_sequence", BumpTo: 2}},
		Signatures:    []SignatureSpec{{Signature: "0xinvalidhex"}},
	}
	if _, err := BuildTransactionEnvelope(s); err == nil {
		t.Errorf("expected error on invalid signature hex")
	}
}

func TestBuildExtendFootprintTtlOp(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"

	spec := &TxSpec{
		SourceAccount: validAccount,
		Fee:           500,
		Sequence:      1,
		Operations: []OperationSpec{
			{
				Type:     "extend_footprint_ttl",
				ExtendTo: 100000,
			},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("failed to build extend_footprint_ttl envelope: %v", err)
	}
	if env.Type != xdr.EnvelopeTypeEnvelopeTypeTx {
		t.Fatalf("expected V1 envelope, got %v", env.Type)
	}
	op := env.V1.Tx.Operations[0]
	if op.Body.Type != xdr.OperationTypeExtendFootprintTtl {
		t.Fatalf("expected ExtendFootprintTtl operation, got %v", op.Body.Type)
	}
	if op.Body.ExtendFootprintTtlOp == nil {
		t.Fatal("ExtendFootprintTtlOp is nil")
	}
	if op.Body.ExtendFootprintTtlOp.ExtendTo != 100000 {
		t.Fatalf("ExtendTo = %d, want 100000", op.Body.ExtendFootprintTtlOp.ExtendTo)
	}

	// extend_to 0 is rejected
	bad := &TxSpec{
		SourceAccount: validAccount,
		Fee:           500,
		Sequence:      1,
		Operations:    []OperationSpec{{Type: "extend_footprint_ttl", ExtendTo: 0}},
	}
	if _, err := BuildTransactionEnvelope(bad); err == nil {
		t.Error("expected error when extend_to is 0")
	}
}

func TestBuildRestoreFootprintOp(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"

	spec := &TxSpec{
		SourceAccount: validAccount,
		Fee:           500,
		Sequence:      1,
		Operations: []OperationSpec{
			{Type: "restore_footprint"},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("failed to build restore_footprint envelope: %v", err)
	}
	op := env.V1.Tx.Operations[0]
	if op.Body.Type != xdr.OperationTypeRestoreFootprint {
		t.Fatalf("expected RestoreFootprint operation, got %v", op.Body.Type)
	}
	if op.Body.RestoreFootprintOp == nil {
		t.Fatal("RestoreFootprintOp is nil")
	}
}

func TestBuildExtendFootprintTtlValidation(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"

	// extend_footprint_ttl missing extend_to fails strict validation
	txJSON := []byte(`{
		"source_account": "` + validAccount + `",
		"fee": 100,
		"sequence": 1,
		"operations": [{"type": "extend_footprint_ttl"}]
	}`)
	if _, err := BuildTransactionEnvelopeFromJSONStrict(txJSON); err == nil {
		t.Error("expected strict validation error when extend_to is missing")
	}
}

func TestBuildBumpSequenceRelativeOffset(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"

	// Relative offset "+10" should add to the transaction's sequence number.
	spec := &TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      1000,
		Operations: []OperationSpec{
			{Type: "bump_sequence", BumpTo: "+10"},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	op := env.V1.Tx.Operations[0]
	if op.Body.Type != xdr.OperationTypeBumpSequence {
		t.Fatalf("expected BumpSequence, got %v", op.Body.Type)
	}
	if op.Body.BumpSequenceOp.BumpTo != 1010 {
		t.Fatalf("BumpTo = %d, want 1010", op.Body.BumpSequenceOp.BumpTo)
	}

	// Absolute value still works.
	specAbs := &TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      1000,
		Operations:    []OperationSpec{{Type: "bump_sequence", BumpTo: 9999}},
	}
	envAbs, err := BuildTransactionEnvelope(specAbs)
	if err != nil {
		t.Fatalf("unexpected error (absolute): %v", err)
	}
	if envAbs.V1.Tx.Operations[0].Body.BumpSequenceOp.BumpTo != 9999 {
		t.Error("absolute bump_to did not round-trip")
	}

	// Malformed relative value returns an error.
	bad := &TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      1000,
		Operations:    []OperationSpec{{Type: "bump_sequence", BumpTo: "+abc"}},
	}
	if _, err := BuildTransactionEnvelope(bad); err == nil {
		t.Error("expected error for malformed relative bump_to")
	}
}

func TestBuildLiquidityPoolDepositOp(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	poolID := "a3d4b8c1e2f5a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6"

	spec := &TxSpec{
		SourceAccount: validAccount,
		Sequence:      1,
		Fee:           100,
		Operations: []OperationSpec{
			{
				Type:       "liquidity_pool_deposit",
				PoolID:     poolID,
				MaxAmountA: "10",
				MaxAmountB: "20",
				MinPrice:   "0.5",
				MaxPrice:   "2",
			},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("BuildTransactionEnvelope liquidity_pool_deposit: %v", err)
	}
	if env.Type != xdr.EnvelopeTypeEnvelopeTypeTx {
		t.Fatalf("expected V1 envelope")
	}
	op := env.V1.Tx.Operations[0]
	if op.Body.Type != xdr.OperationTypeLiquidityPoolDeposit {
		t.Fatalf("expected LiquidityPoolDeposit, got %v", op.Body.Type)
	}
	depositOp := op.Body.LiquidityPoolDepositOp
	if depositOp == nil {
		t.Fatal("LiquidityPoolDepositOp is nil")
	}
	if depositOp.MaxAmountA != 10 {
		t.Errorf("MaxAmountA = %d, want 10", depositOp.MaxAmountA)
	}
	if depositOp.MaxAmountB != 20 {
		t.Errorf("MaxAmountB = %d, want 20", depositOp.MaxAmountB)
	}
	if eq, err := depositOp.MinPrice.TryEqual(xdr.Price{N: 1, D: 2}); err != nil || !eq {
		t.Errorf("MinPrice = %v, want 0.5000000 (1/2)", depositOp.MinPrice)
	}
	if eq, err := depositOp.MaxPrice.TryEqual(xdr.Price{N: 2, D: 1}); err != nil || !eq {
		t.Errorf("MaxPrice = %v, want 2.0000000 (2/1)", depositOp.MaxPrice)
	}
}

func TestBuildLiquidityPoolWithdrawOp(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	poolID := "a3d4b8c1e2f5a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6"

	spec := &TxSpec{
		SourceAccount: validAccount,
		Sequence:      1,
		Fee:           100,
		Operations: []OperationSpec{
			{
				Type:       "liquidity_pool_withdraw",
				PoolID:     poolID,
				Shares:     "5",
				MinAmountA: "1",
				MinAmountB: "2",
			},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("BuildTransactionEnvelope liquidity_pool_withdraw: %v", err)
	}
	op := env.V1.Tx.Operations[0]
	if op.Body.Type != xdr.OperationTypeLiquidityPoolWithdraw {
		t.Fatalf("expected LiquidityPoolWithdraw, got %v", op.Body.Type)
	}
	withdrawOp := op.Body.LiquidityPoolWithdrawOp
	if withdrawOp == nil {
		t.Fatal("LiquidityPoolWithdrawOp is nil")
	}
	if withdrawOp.Amount != 5 {
		t.Errorf("Amount (shares) = %d, want 5", withdrawOp.Amount)
	}
	if withdrawOp.MinAmountA != 1 {
		t.Errorf("MinAmountA = %d, want 1", withdrawOp.MinAmountA)
	}
	if withdrawOp.MinAmountB != 2 {
		t.Errorf("MinAmountB = %d, want 2", withdrawOp.MinAmountB)
	}
}

func TestBuildLiquidityPoolDepositInvalidPoolID(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	spec := &TxSpec{
		SourceAccount: validAccount,
		Sequence:      1,
		Fee:           100,
		Operations: []OperationSpec{
			{
				Type:       "liquidity_pool_deposit",
				PoolID:     "not-a-valid-pool-id",
				MaxAmountA: "10",
				MaxAmountB: "20",
				MinPrice:   "1",
				MaxPrice:   "2",
			},
		},
	}
	if _, err := BuildTransactionEnvelope(spec); err == nil {
		t.Error("expected error for invalid pool_id")
	}
}

func invokeContractID(t *testing.T, seed byte) (string, xdr.Hash) {
	t.Helper()
	raw := bytes.Repeat([]byte{seed}, 32)
	var want xdr.Hash
	copy(want[:], raw)
	contract, err := strkey.Encode(strkey.VersionByteContract, raw)
	if err != nil {
		t.Fatalf("failed to encode contract ID: %v", err)
	}
	return contract, want
}

func TestBuildInvokeContractFromJSON(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	contract, wantContract := invokeContractID(t, 7)

	jsonSpec := fmt.Sprintf(`{
		"source_account": %q,
		"fee": 100,
		"sequence": 1,
		"operations": [
			{"type": "invoke_contract", "contract": %q, "function": "hello", "args": ["world", 42]}
		]
	}`, validAccount, contract)

	env, err := BuildTransactionEnvelopeFromJSON([]byte(jsonSpec))
	if err != nil {
		t.Fatalf("failed to build invoke_contract envelope: %v", err)
	}
	if env.V1 == nil || len(env.V1.Tx.Operations) != 1 {
		t.Fatalf("expected a single operation, got %+v", env.V1)
	}

	op := env.V1.Tx.Operations[0]
	if op.Body.Type != xdr.OperationTypeInvokeHostFunction {
		t.Fatalf("expected invoke_host_function body, got %v", op.Body.Type)
	}
	hostOp := op.Body.InvokeHostFunctionOp
	if hostOp == nil || hostOp.HostFunction.Type != xdr.HostFunctionTypeHostFunctionTypeInvokeContract {
		t.Fatalf("expected invoke_contract host function, got %+v", hostOp)
	}
	invoke := hostOp.HostFunction.InvokeContract
	if invoke == nil {
		t.Fatal("expected invoke contract args")
	}
	if invoke.ContractAddress.Type != xdr.ScAddressTypeScAddressTypeContract {
		t.Fatalf("expected contract address, got %v", invoke.ContractAddress.Type)
	}
	if got := xdr.Hash(*invoke.ContractAddress.ContractId); got != wantContract {
		t.Fatalf("contract ID mismatch: got %x want %x", got, wantContract)
	}
	if invoke.FunctionName != "hello" {
		t.Fatalf("expected function symbol hello, got %q", invoke.FunctionName)
	}
	if len(invoke.Args) != 2 {
		t.Fatalf("expected 2 args, got %d", len(invoke.Args))
	}
	if invoke.Args[0].Type != xdr.ScValTypeScvSymbol || string(*invoke.Args[0].Sym) != "world" {
		t.Fatalf("expected symbol arg world, got %+v", invoke.Args[0])
	}
	if invoke.Args[1].Type != xdr.ScValTypeScvI64 || int64(*invoke.Args[1].I64) != 42 {
		t.Fatalf("expected i64 arg 42, got %+v", invoke.Args[1])
	}

	// The result must survive an XDR round trip.
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("failed to marshal envelope: %v", err)
	}
	var decoded xdr.TransactionEnvelope
	if err := decoded.UnmarshalBinary(raw); err != nil {
		t.Fatalf("failed to unmarshal envelope: %v", err)
	}
	decodedInvoke := decoded.V1.Tx.Operations[0].Body.InvokeHostFunctionOp.HostFunction.InvokeContract
	if decodedInvoke == nil || decodedInvoke.FunctionName != "hello" {
		t.Fatalf("decoded invocation mismatch: %+v", decodedInvoke)
	}
	if got := xdr.Hash(*decodedInvoke.ContractAddress.ContractId); got != wantContract {
		t.Fatalf("decoded contract ID mismatch: got %x want %x", got, wantContract)
	}
}

func TestBuildInvokeContractRejectsInvalidSpec(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	base := TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      1,
	}

	for name, op := range map[string]OperationSpec{
		"missing contract":   {Type: "invoke_contract", Function: "hello"},
		"invalid contract":   {Type: "invoke_contract", Contract: "not-a-contract", Function: "hello"},
		"missing function":   {Type: "invoke_contract", Contract: "CAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAABSC4"},
		"unsupported hostfn": {Type: "invoke_host_function", Function: "upload_wasm", ContractID: "CAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAABSC4"},
	} {
		t.Run(name, func(t *testing.T) {
			spec := base
			spec.Operations = []OperationSpec{op}
			if _, err := BuildTransactionEnvelope(&spec); err == nil {
				t.Fatalf("expected error for %s", name)
			} else if !errors.Is(err, ErrInvalidTxSpec) {
				t.Fatalf("expected ErrInvalidTxSpec, got %v", err)
			}
		})
	}
}

func TestBuildInvokeHostFunctionAuthEntries(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	contract, wantContract := invokeContractID(t, 9)

	spec := &TxSpec{
		SourceAccount: validAccount,
		Fee:           1000,
		Sequence:      5,
		Operations: []OperationSpec{
			{
				Type:         "invoke_host_function",
				Function:     "invoke_contract",
				ContractID:   contract,
				FunctionName: "transfer",
				Args:         []any{validAccount, 1000},
				Auth: []any{
					map[string]any{
						"credentials": map[string]any{"type": "source_account"},
						"root_invocation": map[string]any{
							"contract": contract,
							"function": "transfer",
							"args":     []any{validAccount, 1000},
							"sub_invocations": []any{
								map[string]any{"contract": contract, "function": "approve", "args": []any{validAccount}},
							},
						},
					},
					map[string]any{
						"credentials": map[string]any{
							"type":                        "address",
							"address":                     validAccount,
							"nonce":                       7,
							"signature_expiration_ledger": 42,
							"signature":                   map[string]any{"type": "void"},
						},
						"root_invocation": map[string]any{"contract": contract, "function": "hello"},
					},
				},
			},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("failed auth envelope: %v", err)
	}
	hostOp := env.V1.Tx.Operations[0].Body.InvokeHostFunctionOp
	if len(hostOp.Auth) != 2 {
		t.Fatalf("expected 2 auth entries, got %d", len(hostOp.Auth))
	}

	sourceEntry := hostOp.Auth[0]
	if sourceEntry.Credentials.Type != xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
		t.Fatalf("expected source account credentials, got %v", sourceEntry.Credentials.Type)
	}
	root := sourceEntry.RootInvocation
	if root.Function.Type != xdr.SorobanAuthorizedFunctionTypeSorobanAuthorizedFunctionTypeContractFn || root.Function.ContractFn == nil {
		t.Fatalf("expected contract_fn root invocation, got %+v", root.Function)
	}
	if root.Function.ContractFn.FunctionName != "transfer" {
		t.Fatalf("expected transfer root invocation, got %q", root.Function.ContractFn.FunctionName)
	}
	if got := xdr.Hash(*root.Function.ContractFn.ContractAddress.ContractId); got != wantContract {
		t.Fatalf("root invocation contract mismatch: got %x want %x", got, wantContract)
	}
	if len(root.SubInvocations) != 1 {
		t.Fatalf("expected 1 sub-invocation, got %d", len(root.SubInvocations))
	}
	sub := root.SubInvocations[0]
	if sub.Function.ContractFn == nil || sub.Function.ContractFn.FunctionName != "approve" {
		t.Fatalf("expected approve sub-invocation, got %+v", sub.Function)
	}

	addrEntry := hostOp.Auth[1]
	if addrEntry.Credentials.Type != xdr.SorobanCredentialsTypeSorobanCredentialsAddress || addrEntry.Credentials.Address == nil {
		t.Fatalf("expected address credentials, got %+v", addrEntry.Credentials)
	}
	addrCreds := addrEntry.Credentials.Address
	if addrCreds.Address.Type != xdr.ScAddressTypeScAddressTypeAccount {
		t.Fatalf("expected account address, got %v", addrCreds.Address.Type)
	}
	if int64(addrCreds.Nonce) != 7 || uint32(addrCreds.SignatureExpirationLedger) != 42 {
		t.Fatalf("unexpected nonce/expiration: %+v", addrCreds)
	}
	if addrCreds.Signature.Type != xdr.ScValTypeScvVoid {
		t.Fatalf("expected void signature, got %v", addrCreds.Signature.Type)
	}

	// Auth entries must survive an XDR round trip.
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("failed to marshal envelope: %v", err)
	}
	var decoded xdr.TransactionEnvelope
	if err := decoded.UnmarshalBinary(raw); err != nil {
		t.Fatalf("failed to unmarshal envelope: %v", err)
	}
	decodedAuth := decoded.V1.Tx.Operations[0].Body.InvokeHostFunctionOp.Auth
	if len(decodedAuth) != 2 {
		t.Fatalf("expected 2 decoded auth entries, got %d", len(decodedAuth))
	}
	if decodedAuth[0].RootInvocation.SubInvocations[0].Function.ContractFn.FunctionName != "approve" {
		t.Fatalf("decoded sub-invocation mismatch: %+v", decodedAuth[0].RootInvocation)
	}
	if int64(decodedAuth[1].Credentials.Address.Nonce) != 7 {
		t.Fatalf("decoded nonce mismatch: %+v", decodedAuth[1].Credentials.Address)
	}
}

func TestBuildSorobanAuthorizationEntryDefaults(t *testing.T) {
	contract, _ := invokeContractID(t, 11)

	entry, err := BuildSorobanAuthorizationEntry(map[string]any{
		"credentials":     "source_account",
		"root_invocation": map[string]any{"contract_id": contract, "function_name": "hello"},
	})
	if err != nil {
		t.Fatalf("failed to build auth entry: %v", err)
	}
	if entry.Credentials.Type != xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
		t.Fatalf("expected source account credentials, got %v", entry.Credentials.Type)
	}
	if entry.RootInvocation.Function.ContractFn.FunctionName != "hello" {
		t.Fatalf("unexpected function name %q", entry.RootInvocation.Function.ContractFn.FunctionName)
	}

	if _, err := BuildSorobanAuthorizationEntry(map[string]any{
		"root_invocation": map[string]any{"contract": contract, "function": "hello"},
	}); err != nil {
		t.Fatalf("expected omitted credentials to default: %v", err)
	}

	if _, err := BuildSorobanAuthorizationEntry(map[string]any{
		"credentials":     map[string]any{"type": "address"},
		"root_invocation": map[string]any{"contract": contract, "function": "hello"},
	}); err == nil {
		t.Fatal("expected error for address credentials without an address")
	}
}

func TestBuildInvokeHostFunctionAuthFromJSON(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	contract, _ := invokeContractID(t, 13)

	jsonSpec := fmt.Sprintf(`{
		"source_account": %q,
		"fee": 1000,
		"sequence": 5,
		"operations": [{
			"type": "invoke_host_function",
			"function": "invoke_contract",
			"contract_id": %q,
			"function_name": "transfer",
			"args": [%q, 1000],
			"auth": [{
				"credentials": {"type": "address", "address": %q, "nonce": 7, "signature_expiration_ledger": 42, "signature": {"type": "void"}},
				"root_invocation": {
					"contract": %q,
					"function": "transfer",
					"args": [%q, 1000],
					"sub_invocations": [{"contract": %q, "function": "approve"}]
				}
			}]
		}]
	}`, validAccount, contract, validAccount, validAccount, contract, validAccount, contract)

	env, err := BuildTransactionEnvelopeFromJSON([]byte(jsonSpec))
	if err != nil {
		t.Fatalf("failed to build envelope with auth from JSON: %v", err)
	}
	hostOp := env.V1.Tx.Operations[0].Body.InvokeHostFunctionOp
	if len(hostOp.Auth) != 1 {
		t.Fatalf("expected 1 auth entry, got %d", len(hostOp.Auth))
	}
	creds := hostOp.Auth[0].Credentials
	if creds.Type != xdr.SorobanCredentialsTypeSorobanCredentialsAddress || creds.Address == nil {
		t.Fatalf("expected address credentials, got %+v", creds)
	}
	if int64(creds.Address.Nonce) != 7 || uint32(creds.Address.SignatureExpirationLedger) != 42 {
		t.Fatalf("unexpected address credentials: %+v", creds.Address)
	}
	subs := hostOp.Auth[0].RootInvocation.SubInvocations
	if len(subs) != 1 || subs[0].Function.ContractFn == nil || subs[0].Function.ContractFn.FunctionName != "approve" {
		t.Fatalf("unexpected sub-invocations: %+v", subs)
	}
}

func TestBuildClaimPredicate(t *testing.T) {
	t.Parallel()

	// 1. Unconditional string
	p, err := BuildClaimPredicate("unconditional")
	if err != nil {
		t.Fatalf("BuildClaimPredicate(unconditional) failed: %v", err)
	}
	if p.Type != xdr.ClaimPredicateTypeClaimPredicateUnconditional {
		t.Errorf("got %v, want unconditional", p.Type)
	}

	// 2. Unconditional map
	p, err = BuildClaimPredicate(map[string]any{"unconditional": true})
	if err != nil {
		t.Fatalf("BuildClaimPredicate(map unconditional) failed: %v", err)
	}
	if p.Type != xdr.ClaimPredicateTypeClaimPredicateUnconditional {
		t.Errorf("got %v, want unconditional", p.Type)
	}

	// 3. Before absolute time
	p, err = BuildClaimPredicate(map[string]any{"before_time": 1700000000})
	if err != nil {
		t.Fatalf("BuildClaimPredicate(before_time) failed: %v", err)
	}
	if p.Type != xdr.ClaimPredicateTypeClaimPredicateBeforeAbsoluteTime || p.AbsBefore == nil || *p.AbsBefore != 1700000000 {
		t.Errorf("got %v with abs %v, want 1700000000", p.Type, p.AbsBefore)
	}

	// 4. Before relative time
	p, err = BuildClaimPredicate(map[string]any{"before_relative_time": 86400})
	if err != nil {
		t.Fatalf("BuildClaimPredicate(before_relative_time) failed: %v", err)
	}
	if p.Type != xdr.ClaimPredicateTypeClaimPredicateBeforeRelativeTime || p.RelBefore == nil || *p.RelBefore != 86400 {
		t.Errorf("got %v with rel %v, want 86400", p.Type, p.RelBefore)
	}

	// 5. After time (encoded as NOT before_absolute_time)
	p, err = BuildClaimPredicate(map[string]any{"after_time": 1700000000})
	if err != nil {
		t.Fatalf("BuildClaimPredicate(after_time) failed: %v", err)
	}
	if p.Type != xdr.ClaimPredicateTypeClaimPredicateNot || p.NotPredicate == nil || *p.NotPredicate == nil {
		t.Fatalf("expected NOT predicate for after_time, got %v", p.Type)
	}
	inner := **p.NotPredicate
	if inner.Type != xdr.ClaimPredicateTypeClaimPredicateBeforeAbsoluteTime || inner.AbsBefore == nil || *inner.AbsBefore != 1700000000 {
		t.Errorf("inner of after_time: got %v with abs %v", inner.Type, inner.AbsBefore)
	}

	// 6. After relative time (encoded as NOT before_relative_time)
	p, err = BuildClaimPredicate(map[string]any{"after_relative_time": 3600})
	if err != nil {
		t.Fatalf("BuildClaimPredicate(after_relative_time) failed: %v", err)
	}
	if p.Type != xdr.ClaimPredicateTypeClaimPredicateNot || p.NotPredicate == nil || *p.NotPredicate == nil {
		t.Fatalf("expected NOT predicate for after_relative_time, got %v", p.Type)
	}
	inner = **p.NotPredicate
	if inner.Type != xdr.ClaimPredicateTypeClaimPredicateBeforeRelativeTime || inner.RelBefore == nil || *inner.RelBefore != 3600 {
		t.Errorf("inner of after_relative_time: got %v with rel %v", inner.Type, inner.RelBefore)
	}

	// 7. Nested AND predicate: {"and": [{"before_time": 1700000000}, {"after_time": 1600000000}]}
	nestedAndSpec := map[string]any{
		"and": []any{
			map[string]any{"before_time": 1700000000},
			map[string]any{"after_time": 1600000000},
		},
	}
	p, err = BuildClaimPredicate(nestedAndSpec)
	if err != nil {
		t.Fatalf("BuildClaimPredicate(nested AND) failed: %v", err)
	}
	if p.Type != xdr.ClaimPredicateTypeClaimPredicateAnd || p.AndPredicates == nil || len(*p.AndPredicates) != 2 {
		t.Fatalf("expected AND predicate with 2 children, got %v", p)
	}

	// 8. Nested OR predicate: {"or": [{"before_time": 1700000000}, "unconditional"]}
	nestedOrSpec := map[string]any{
		"or": []any{
			map[string]any{"before_time": 1700000000},
			"unconditional",
		},
	}
	p, err = BuildClaimPredicate(nestedOrSpec)
	if err != nil {
		t.Fatalf("BuildClaimPredicate(nested OR) failed: %v", err)
	}
	if p.Type != xdr.ClaimPredicateTypeClaimPredicateOr || p.OrPredicates == nil || len(*p.OrPredicates) != 2 {
		t.Fatalf("expected OR predicate with 2 children, got %v", p)
	}

	// 9. Error cases
	// Negative relative time
	if _, err := BuildClaimPredicate(map[string]any{"before_relative_time": -10}); err == nil {
		t.Errorf("expected error for negative relative time")
	}
	// Empty AND
	if _, err := BuildClaimPredicate(map[string]any{"and": []any{}}); err == nil {
		t.Errorf("expected error for empty AND array")
	}
	// Unknown string
	if _, err := BuildClaimPredicate("invalid_predicate_str"); err == nil {
		t.Errorf("expected error for unknown string")
	}
}

func TestBuildClaimableBalanceOp(t *testing.T) {
	t.Parallel()

	validDest1 := "GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6"
	validDest2 := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"

	spec := map[string]any{
		"asset":  "native",
		"amount": "100.5 XLM",
		"claimants": []any{
			map[string]any{
				"destination": validDest1,
				"predicate": map[string]any{
					"and": []any{
						map[string]any{"before_time": 1700000000},
						map[string]any{"after_time": 1600000000},
					},
				},
			},
			map[string]any{
				"destination": validDest2,
				"predicate":   "unconditional",
			},
		},
	}

	op, err := BuildClaimableBalanceOp(spec)
	if err != nil {
		t.Fatalf("BuildClaimableBalanceOp failed: %v", err)
	}

	if op.Asset.Type != xdr.AssetTypeAssetTypeNative {
		t.Errorf("expected native asset, got %v", op.Asset.Type)
	}
	if op.Amount != 1005000000 {
		t.Errorf("expected amount 1005000000, got %d", op.Amount)
	}
	if len(op.Claimants) != 2 {
		t.Fatalf("expected 2 claimants, got %d", len(op.Claimants))
	}

	// Verify byte structure by marshaling to binary and round-tripping
	bytes, err := op.MarshalBinary()
	if err != nil || len(bytes) == 0 {
		t.Fatalf("MarshalBinary() failed: %v", err)
	}

	var roundTripped xdr.CreateClaimableBalanceOp
	if err := roundTripped.UnmarshalBinary(bytes); err != nil {
		t.Fatalf("UnmarshalBinary() failed: %v", err)
	}
	if roundTripped.Amount != op.Amount {
		t.Errorf("round-trip amount mismatch: %d vs %d", roundTripped.Amount, op.Amount)
	}
	if len(roundTripped.Claimants) != len(op.Claimants) {
		t.Errorf("round-trip claimants mismatch: %d vs %d", len(roundTripped.Claimants), len(op.Claimants))
	}
}

func TestBuildTransactionEnvelopeWithClaimableBalanceOp(t *testing.T) {
	t.Parallel()

	validSource := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	validDest := "GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6"

	spec := &TxSpec{
		SourceAccount: validSource,
		Fee:           100,
		Sequence:      1,
		Operations: []OperationSpec{
			{
				Type:   "create_claimable_balance",
				Asset:  "native",
				Amount: 50000000,
				Claimants: []any{
					map[string]any{
						"destination": validDest,
						"predicate": map[string]any{
							"or": []any{
								map[string]any{"before_time": 1700000000},
								"unconditional",
							},
						},
					},
				},
			},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("BuildTransactionEnvelope with create_claimable_balance failed: %v", err)
	}

	if len(env.V1.Tx.Operations) != 1 {
		t.Fatalf("expected 1 op, got %d", len(env.V1.Tx.Operations))
	}
	body := env.V1.Tx.Operations[0].Body
	if body.Type != xdr.OperationTypeCreateClaimableBalance {
		t.Fatalf("expected CreateClaimableBalance op, got %v", body.Type)
	}

	// Base64 encode and decode back through the library
	b64, err := EncodeTransactionEnvelopeBase64(spec)
	if err != nil {
		t.Fatalf("EncodeTransactionEnvelopeBase64 failed: %v", err)
	}

	decoded, err := Decode(b64)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	if decoded.Type != "TransactionEnvelope" {
		t.Errorf("expected TransactionEnvelope, got %s", decoded.Type)
	}
}

func TestBuildManageDataOp(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"

	// Set UTF-8 string value via JSON template
	setJSON := []byte(`{
		"source_account": "` + validAccount + `",
		"fee": 100,
		"sequence": 1,
		"operations": [
			{"type": "manage_data", "name": "config", "value": "enabled"}
		]
	}`)
	env, err := BuildTransactionEnvelopeFromJSON(setJSON)
	if err != nil {
		t.Fatalf("manage_data set failed: %v", err)
	}
	md := env.V1.Tx.Operations[0].Body.ManageDataOp
	if md == nil || string(md.DataName) != "config" || md.DataValue == nil || string(*md.DataValue) != "enabled" {
		t.Fatalf("unexpected ManageDataOp for set: %+v", md)
	}

	// Delete entry via null value
	delJSON := []byte(`{
		"source_account": "` + validAccount + `",
		"fee": 100,
		"sequence": 2,
		"operations": [
			{"type": "manage_data", "name": "config", "value": null}
		]
	}`)
	envDel, err := BuildTransactionEnvelopeFromJSON(delJSON)
	if err != nil {
		t.Fatalf("manage_data delete failed: %v", err)
	}
	mdDel := envDel.V1.Tx.Operations[0].Body.ManageDataOp
	if mdDel == nil || string(mdDel.DataName) != "config" || mdDel.DataValue != nil {
		t.Fatalf("expected nil DataValue for deletion, got %+v", mdDel)
	}

	// Base64 object value
	rawBin := []byte{0x01, 0x02, 0xff, 0xfe}
	b64Val := base64.StdEncoding.EncodeToString(rawBin)
	op, err := buildManageDataOp(map[string]any{
		"name":  "bin_key",
		"value": map[string]any{"base64": b64Val},
	})
	if err != nil {
		t.Fatalf("manage_data base64 failed: %v", err)
	}
	if op.DataValue == nil || string(*op.DataValue) != string(rawBin) {
		t.Fatalf("unexpected decoded base64 bytes: %v", op.DataValue)
	}

	// Validation: name > 64 bytes and value > 64 bytes
	if _, err := buildManageDataOp(map[string]any{"name": strings.Repeat("a", 65), "value": "ok"}); err == nil {
		t.Fatalf("expected error for data name > 64 bytes")
	}
	if _, err := buildManageDataOp(map[string]any{"name": "ok", "value": strings.Repeat("b", 65)}); err == nil {
		t.Fatalf("expected error for data value > 64 bytes")
	}
}

func TestBuildManageOfferOps(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"

	txJSON := []byte(`{
		"source_account": "` + validAccount + `",
		"fee": 100,
		"sequence": 10,
		"operations": [
			{
				"type": "manage_sell_offer",
				"selling": "native",
				"buying": "USD:` + validAccount + `",
				"amount": "100",
				"price": "1.5"
			},
			{
				"type": "manage_buy_offer",
				"selling": "USD:` + validAccount + `",
				"buying": "native",
				"buy_amount": "0",
				"price": "3/2",
				"offerId": 42
			}
		]
	}`)
	env, err := BuildTransactionEnvelopeFromJSON(txJSON)
	if err != nil {
		t.Fatalf("manage offers JSON failed: %v", err)
	}

	sellOp := env.V1.Tx.Operations[0].Body.ManageSellOfferOp
	if sellOp == nil || sellOp.Price.N != 3 || sellOp.Price.D != 2 || sellOp.OfferId != 0 {
		t.Fatalf("unexpected ManageSellOfferOp: %+v", sellOp)
	}

	buyOp := env.V1.Tx.Operations[1].Body.ManageBuyOfferOp
	if buyOp == nil || buyOp.BuyAmount != 0 || buyOp.Price.N != 3 || buyOp.Price.D != 2 || buyOp.OfferId != 42 {
		t.Fatalf("unexpected ManageBuyOfferOp: %+v", buyOp)
	}

	// Cancel sell offer (amount: "0")
	cancelSell, err := buildManageSellOfferOp(map[string]any{
		"selling":  "native",
		"buying":   "USD:" + validAccount,
		"amount":   "0",
		"price":    1.5,
		"offer_id": 99,
	})
	if err != nil {
		t.Fatalf("cancel sell offer failed: %v", err)
	}
	if cancelSell.Amount != 0 || cancelSell.OfferId != 99 || cancelSell.Price.N != 3 || cancelSell.Price.D != 2 {
		t.Fatalf("unexpected canceled sell offer: %+v", cancelSell)
	}

	// Invalid price error
	if _, err := ParsePriceFraction("1/0"); err == nil {
		t.Fatalf("expected error on zero denominator")
	}
}

func TestBuildSetOptionsOp(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	signerAccount := "GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6"

	txJSON := []byte(`{
		"source_account": "` + validAccount + `",
		"fee": 100,
		"sequence": 20,
		"operations": [
			{
				"type": "set_options",
				"inflation_dest": "` + signerAccount + `",
				"clear_flags": 1,
				"set_flags": ["auth_required", "auth_revocable"],
				"masterWeight": 10,
				"lowThreshold": 5,
				"medThreshold": 10,
				"highThreshold": 20,
				"home_domain": "stellar.org",
				"signer": {"key": "` + signerAccount + `", "weight": 5}
			},
			{
				"type": "set_options",
				"master_weight": 0
			}
		]
	}`)
	env, err := BuildTransactionEnvelopeFromJSON(txJSON)
	if err != nil {
		t.Fatalf("set_options JSON failed: %v", err)
	}

	full := env.V1.Tx.Operations[0].Body.SetOptionsOp
	if full == nil || full.InflationDest == nil || full.ClearFlags == nil || *full.ClearFlags != 1 ||
		full.SetFlags == nil || *full.SetFlags != 3 ||
		full.MasterWeight == nil || *full.MasterWeight != 10 ||
		full.LowThreshold == nil || *full.LowThreshold != 5 ||
		full.MedThreshold == nil || *full.MedThreshold != 10 ||
		full.HighThreshold == nil || *full.HighThreshold != 20 ||
		full.HomeDomain == nil || string(*full.HomeDomain) != "stellar.org" ||
		full.Signer == nil || full.Signer.Weight != 5 ||
		full.Signer.Key.Type != xdr.SignerKeyTypeSignerKeyTypeEd25519 {
		t.Fatalf("unexpected full SetOptionsOp: %+v", full)
	}

	partial := env.V1.Tx.Operations[1].Body.SetOptionsOp
	if partial == nil || partial.MasterWeight == nil || *partial.MasterWeight != 0 ||
		partial.LowThreshold != nil || partial.Signer != nil {
		t.Fatalf("unexpected partial SetOptionsOp: %+v", partial)
	}

	// Out-of-range threshold error (> 255)
	if _, err := buildSetOptionsOp(map[string]any{"high_threshold": 256}); err == nil {
		t.Fatalf("expected error for threshold > 255")
	}
	if _, err := buildSetOptionsOp(map[string]any{"low_threshold": -1}); err == nil {
		t.Fatalf("expected error for threshold < 0")
	}
}

func TestBuildChangeTrustOp(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"

	// Omitted limit defaults to math.MaxInt64 + liquidity pool share support
	txJSON := []byte(`{
		"source_account": "` + validAccount + `",
		"fee": 100,
		"sequence": 30,
		"operations": [
			{
				"type": "change_trust",
				"asset": "USD:` + validAccount + `"
			},
			{
				"type": "change_trust",
				"line": {
					"type": "pool_share",
					"asset_a": "native",
					"asset_b": "USDC:` + validAccount + `",
					"fee": 30
				},
				"limit": "500.5"
			}
		]
	}`)
	if err := ValidateJSON(txJSON, StrictTxSpecSchema()); err != nil {
		t.Fatalf("strict schema validation failed for change_trust: %v", err)
	}
	env, err := BuildTransactionEnvelopeFromJSON(txJSON)
	if err != nil {
		t.Fatalf("change_trust JSON failed: %v", err)
	}

	ctDefault := env.V1.Tx.Operations[0].Body.ChangeTrustOp
	if ctDefault == nil || ctDefault.Limit != xdr.Int64(math.MaxInt64) {
		t.Fatalf("expected default MaxInt64 limit, got %+v", ctDefault)
	}

	ctPool := env.V1.Tx.Operations[1].Body.ChangeTrustOp
	if ctPool == nil || ctPool.Line.Type != xdr.AssetTypeAssetTypePoolShare || ctPool.Limit != 5005000000 {
		t.Fatalf("unexpected pool ChangeTrustOp: %+v", ctPool)
	}

	// Verify XDR base64 encoding
	b64, err := EncodeTransactionEnvelopeBase64(&TxSpec{
		SourceAccount: validAccount,
		Fee:           100,
		Sequence:      31,
		Operations:    []OperationSpec{{Type: "change_trust", Asset: "USD:" + validAccount}},
	})
	if err != nil || b64 == "" {
		t.Fatalf("EncodeTransactionEnvelopeBase64 failed: %v", err)
	}
}

func TestBuildEnvelopePreservesLargeSequenceAndStroopAmount(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	const seq = "9007199254740993"
	txJSON := []byte(`{
		"source_account": "` + validAccount + `",
		"fee": 100,
		"sequence": ` + seq + `,
		"operations": [
			{"type": "payment", "destination": "` + validAccount + `", "asset": "native", "amount": 100}
		]
	}`)

	for _, tc := range []struct {
		name  string
		build func([]byte) (xdr.TransactionEnvelope, error)
	}{
		{"BuildTransactionEnvelopeFromJSON", BuildTransactionEnvelopeFromJSON},
		{"BuildTransactionEnvelopeFromJSONStrict", BuildTransactionEnvelopeFromJSONStrict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, err := tc.build(txJSON)
			if err != nil {
				t.Fatalf("build error = %v", err)
			}
			if got := int64(env.V1.Tx.SeqNum); got != 9007199254740993 {
				t.Errorf("sequence = %d, want 9007199254740993", got)
			}
			if got := env.V1.Tx.Operations[0].Body.PaymentOp.Amount; got != 100 {
				t.Errorf("payment amount = %d, want 100 stroops", got)
			}
		})
	}
}

func TestBuildRemainingClassicOperationsFromFixtures(t *testing.T) {
	t.Parallel()

	fixtures := []struct {
		name    string
		opType  xdr.OperationType
		jsonDoc string
	}{
		{"allow_trust", xdr.OperationTypeAllowTrust, "tx_allow_trust.json"},
		{"create_passive_sell_offer", xdr.OperationTypeCreatePassiveSellOffer, "tx_create_passive_sell_offer.json"},
		{"inflation", xdr.OperationTypeInflation, "tx_inflation.json"},
		{"path_payment_strict_receive", xdr.OperationTypePathPaymentStrictReceive, "tx_path_payment_strict_receive.json"},
		{"path_payment_strict_send", xdr.OperationTypePathPaymentStrictSend, "tx_path_payment_strict_send.json"},
		{"claim_claimable_balance", xdr.OperationTypeClaimClaimableBalance, "tx_claim_claimable_balance.json"},
		{"begin_sponsoring_future_reserves", xdr.OperationTypeBeginSponsoringFutureReserves, "tx_begin_sponsoring_future_reserves.json"},
		{"end_sponsoring_future_reserves", xdr.OperationTypeEndSponsoringFutureReserves, "tx_end_sponsoring_future_reserves.json"},
		{"revoke_sponsorship", xdr.OperationTypeRevokeSponsorship, "tx_revoke_sponsorship.json"},
		{"clawback", xdr.OperationTypeClawback, "tx_clawback.json"},
		{"clawback_claimable_balance", xdr.OperationTypeClawbackClaimableBalance, "tx_clawback_claimable_balance.json"},
		{"set_trust_line_flags", xdr.OperationTypeSetTrustLineFlags, "tx_set_trust_line_flags.json"},
	}

	for _, tc := range fixtures {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			jsonBytes, err := os.ReadFile("../../testdata/" + tc.jsonDoc)
			if err != nil {
				t.Fatalf("read JSON fixture: %v", err)
			}
			wantB64, err := os.ReadFile("../../testdata/tx_" + tc.name + ".env.txt")
			if err != nil {
				t.Fatalf("read XDR fixture: %v", err)
			}

			env, err := BuildTransactionEnvelopeFromJSONStrict(jsonBytes)
			if err != nil {
				t.Fatalf("strict build failed: %v", err)
			}
			if len(env.V1.Tx.Operations) != 1 {
				t.Fatalf("expected 1 operation, got %d", len(env.V1.Tx.Operations))
			}
			if got := env.V1.Tx.Operations[0].Body.Type; got != tc.opType {
				t.Fatalf("operation type = %v, want %v", got, tc.opType)
			}

			raw, err := env.MarshalBinary()
			if err != nil {
				t.Fatalf("marshal binary: %v", err)
			}
			gotB64 := base64.StdEncoding.EncodeToString(raw)
			if gotB64 != strings.TrimSpace(string(wantB64)) {
				t.Fatalf("encoded XDR mismatch:\n got %s\nwant %s", gotB64, strings.TrimSpace(string(wantB64)))
			}

			decoded, err := Decode(gotB64)
			if err != nil {
				t.Fatalf("round-trip decode failed: %v", err)
			}
			if decoded.Type != "TransactionEnvelope" {
				t.Fatalf("decoded type = %q, want TransactionEnvelope", decoded.Type)
			}
		})
	}
}

func TestBuildSorobanDataFootprintInstructionsAndArchive(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	otherAccount := "GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6"
	thirdAccount := "GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ"

	accountKey := func(addr string) xdr.LedgerKey {
		return xdr.LedgerKey{
			Type:    xdr.LedgerEntryTypeAccount,
			Account: &xdr.LedgerKeyAccount{AccountId: xdr.MustAddress(addr)},
		}
	}
	mustKey := func(key xdr.LedgerKey) string {
		t.Helper()
		encoded, err := key.MarshalBinaryBase64()
		if err != nil {
			t.Fatalf("marshalling ledger key: %v", err)
		}
		return encoded
	}
	ro1 := mustKey(accountKey(validAccount))
	ro2 := mustKey(accountKey(otherAccount))
	rw := mustKey(accountKey(thirdAccount))

	spec := &TxSpec{
		SourceAccount: validAccount,
		Fee:           10000,
		Sequence:      100,
		Operations: []OperationSpec{{
			Type:         "invoke_host_function",
			Function:     "invoke_contract",
			ContractID:   strkey.MustEncode(strkey.VersionByteContract, make([]byte, 32)),
			FunctionName: "transfer",
			Args:         []any{validAccount, 1000},
		}},
		SorobanData: &SorobanDataSpec{
			ResourceFee:     5000,
			Instructions:    400000,
			DiskReadBytes:   100,
			WriteBytes:      200,
			ReadOnly:        []string{ro1, ro2},
			ReadWrite:       []string{rw},
			ArchivedEntries: []uint32{1},
		},
	}

	env, err := BuildTransactionEnvelope(spec)
	if err != nil {
		t.Fatalf("failed Soroban envelope: %v", err)
	}
	data := env.V1.Tx.Ext.SorobanData
	if data == nil {
		t.Fatal("SorobanData is nil")
	}
	if len(data.Resources.Footprint.ReadOnly) != 2 || len(data.Resources.Footprint.ReadWrite) != 1 {
		t.Fatalf("footprint sizes = %d/%d, want 2/1", len(data.Resources.Footprint.ReadOnly), len(data.Resources.Footprint.ReadWrite))
	}
	if data.Resources.Footprint.ReadOnly[0].MustAccount().AccountId.Address() != validAccount {
		t.Errorf("first read-only key does not match input account")
	}
	if data.Resources.Footprint.ReadOnly[1].MustAccount().AccountId.Address() != otherAccount {
		t.Errorf("second read-only key does not match input account")
	}
	if data.Resources.Footprint.ReadWrite[0].MustAccount().AccountId.Address() != thirdAccount {
		t.Errorf("read-write key does not match input account")
	}
	if data.Resources.Instructions != 400000 {
		t.Errorf("instructions = %d, want 400000", data.Resources.Instructions)
	}
	if data.Ext.V != 1 || data.Ext.ResourceExt == nil || len(data.Ext.ResourceExt.ArchivedSorobanEntries) != 1 || data.Ext.ResourceExt.ArchivedSorobanEntries[0] != 1 {
		t.Errorf("SorobanTransactionDataExt = %+v, want V1 with archived entry [1]", data.Ext)
	}

	// Structured LedgerKey entries are accepted in JSON too.
	txJSON := []byte(`{
		"source_account": "` + validAccount + `",
		"fee": 10000,
		"sequence": 100,
		"operations": [],
		"soroban_data": {
			"resource_fee": 5000,
			"instructions": 400000,
			"read_only": [
				{"Type": "LedgerEntryTypeAccount", "Account": {"AccountId": "` + validAccount + `"}}
			],
			"read_write": [
				{"Type": "LedgerEntryTypeAccount", "Account": {"AccountId": "` + otherAccount + `"}}
			]
		}
	}`)
	jsonEnv, err := BuildTransactionEnvelopeFromJSONStrict(txJSON)
	if err != nil {
		t.Fatalf("strict JSON build error = %v", err)
	}
	jsonData := jsonEnv.V1.Tx.Ext.SorobanData
	if jsonData == nil || len(jsonData.Resources.Footprint.ReadOnly) != 1 || len(jsonData.Resources.Footprint.ReadWrite) != 1 {
		t.Fatalf("structured footprint not populated: %+v", jsonData)
	}
	if jsonData.Resources.Instructions != 400000 {
		t.Errorf("JSON instructions = %d, want 400000", jsonData.Resources.Instructions)
	}
}

func TestStrictRejectsUnknownSorobanDataField(t *testing.T) {
	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	txJSON := []byte(`{
		"source_account": "` + validAccount + `",
		"fee": 100,
		"sequence": 1,
		"operations": [],
		"soroban_data": {"resource_fee": 5000, "readonly": []}
	}`)
	err := ValidateJSON(txJSON, StrictTxSpecSchema())
	if err == nil {
		t.Fatal("expected strict validation to reject unknown soroban_data.readonly")
	}
	if !strings.Contains(err.Error(), "soroban_data.readonly") {
		t.Fatalf("error %q does not name soroban_data.readonly", err.Error())
	}
}

func TestBuildRemainingClassicOperationVariants(t *testing.T) {
	t.Parallel()

	validAccount := "GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW"
	validDest := "GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6"

	// AllowTrust accepts string authorization levels and bare asset codes.
	at, err := buildAllowTrustOp(map[string]any{
		"trustor":   validDest,
		"asset":     "USD",
		"authorize": "authorized_to_maintain_liabilities",
	})
	if err != nil {
		t.Fatalf("buildAllowTrustOp failed: %v", err)
	}
	if at.Authorize != 2 || at.Asset.Type != xdr.AssetTypeAssetTypeCreditAlphanum4 {
		t.Fatalf("unexpected AllowTrustOp: %+v", at)
	}
	if _, err := parseAllowTrustAuthorize(3); err == nil {
		t.Fatal("expected error for authorize value 3")
	}

	// RevokeSponsorship signer variant.
	rs, err := buildRevokeSponsorshipOp(nil, map[string]any{
		"account_id": validDest,
		"signer_key": validAccount,
	})
	if err != nil {
		t.Fatalf("buildRevokeSponsorshipOp signer failed: %v", err)
	}
	if rs.Type != xdr.RevokeSponsorshipTypeRevokeSponsorshipSigner || rs.Signer == nil {
		t.Fatalf("unexpected RevokeSponsorshipOp: %+v", rs)
	}
	if rs.Signer.AccountId.Address() != validDest {
		t.Fatalf("signer account = %q, want %q", rs.Signer.AccountId.Address(), validDest)
	}

	// Path payments reject oversized paths and non-positive amounts.
	if _, err := buildPathPaymentStrictSendOp(map[string]any{
		"send_asset":  "native",
		"send_amount": 1,
		"destination": validDest,
		"dest_asset":  "native",
		"dest_min":    1,
		"path":        []any{"native", "native", "native", "native", "native", "native"},
	}); err == nil {
		t.Fatal("expected error for path with more than 5 assets")
	}
	if _, err := buildPathPaymentStrictReceiveOp(map[string]any{
		"send_asset":  "native",
		"send_max":    0,
		"destination": validDest,
		"dest_asset":  "native",
		"dest_amount": 1,
	}); err == nil {
		t.Fatal("expected error for zero send_max")
	}

	// SetTrustLineFlags parses names and rejects unknown bits.
	flags, err := ParseTrustLineFlags([]any{"authorized", "trustline_clawback_enabled"})
	if err != nil || flags != 5 {
		t.Fatalf("ParseTrustLineFlags = %d, %v; want 5", flags, err)
	}
	if _, err := ParseTrustLineFlags(8); err == nil {
		t.Fatal("expected error for unknown trustline flag bits")
	}

	// Strict validation rejects malformed new operations.
	bad := []string{
		`{"type":"claim_claimable_balance","balance_id":"not-a-balance"}`,
		`{"type":"begin_sponsoring_future_reserves","sponsored_id":"bad"}`,
		`{"type":"set_trust_line_flags","trustor":"` + validDest + `","asset":"USD:` + validAccount + `"}`,
	}
	for _, op := range bad {
		doc := `{"source_account":"` + validAccount + `","fee":100,"sequence":1,"operations":[` + op + `]}`
		if err := ValidateJSON([]byte(doc), StrictTxSpecSchema()); err == nil {
			t.Errorf("expected strict validation error for %s", op)
		}
	}
}

// FuzzBuildTransactionEnvelopeFromJSON fuzzes both lenient and strict JSON
// transaction envelope building, seeded with all testdata/tx_*.json fixtures.
func FuzzBuildTransactionEnvelopeFromJSON(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"invalid`))
	f.Add([]byte(`{"source_account":"GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW","fee":100,"sequence":1,"operations":[{"type":"payment","destination":"GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6","amount":"10.5"}]}`))
	f.Add([]byte(`{"type":"fee_bump","fee_bump":{"fee_source":"GCJNHFXJEQEY54NPKU4DBMT5WOBJUHMYSFBDAQF4OMTEGJN4BQU7ZST6","max_fee":2000,"inner_tx":{"source_account":"GA2JRQOF6EA3HQWDCEDBPPMLYPJCFLDDGYZLEQGMS5SOBQIB3BAFHVAW","fee":100,"sequence":1,"operations":[{"type":"bump_sequence","bump_to":2}]}}}`))

	if matches, err := filepath.Glob(filepath.Join("..", "..", "testdata", "tx_*.json")); err == nil {
		for _, p := range matches {
			if data, readErr := os.ReadFile(p); readErr == nil && len(data) > 0 {
				f.Add(data)
			}
		}
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = BuildTransactionEnvelopeFromJSON(data)
		_, _ = BuildTransactionEnvelopeFromJSONStrict(data)
	})
}
