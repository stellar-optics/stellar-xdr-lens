package lens_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens/format"
)

func makeProtocol23ScAddresses(t *testing.T) map[string]struct {
	addr   xdr.ScAddress
	prefix string
} {
	t.Helper()

	var ed25519 xdr.Uint256
	for i := range ed25519 {
		ed25519[i] = byte(i + 1)
	}
	accID := xdr.AccountId{
		Type:    xdr.PublicKeyTypePublicKeyTypeEd25519,
		Ed25519: &ed25519,
	}

	var contractID xdr.ContractId
	copy(contractID[:], []byte("TokenContract")) // printable ASCII: must still encode as C...

	var cbHash xdr.Hash
	for i := range cbHash {
		cbHash[i] = byte(0x20 + i)
	}
	cbID := xdr.ClaimableBalanceId{
		Type: xdr.ClaimableBalanceIdTypeClaimableBalanceIdTypeV0,
		V0:   &cbHash,
	}

	var poolID xdr.PoolId
	for i := range poolID {
		poolID[i] = byte(0x40 + i)
	}

	return map[string]struct {
		addr   xdr.ScAddress
		prefix string
	}{
		"account": {
			addr: xdr.ScAddress{
				Type:      xdr.ScAddressTypeScAddressTypeAccount,
				AccountId: &accID,
			},
			prefix: "G",
		},
		"contract": {
			addr: xdr.ScAddress{
				Type:       xdr.ScAddressTypeScAddressTypeContract,
				ContractId: &contractID,
			},
			prefix: "C",
		},
		"muxed": {
			addr: xdr.ScAddress{
				Type: xdr.ScAddressTypeScAddressTypeMuxedAccount,
				MuxedAccount: &xdr.MuxedEd25519Account{
					Id:      98765,
					Ed25519: ed25519,
				},
			},
			prefix: "M",
		},
		"claimable_balance": {
			addr: xdr.ScAddress{
				Type:               xdr.ScAddressTypeScAddressTypeClaimableBalance,
				ClaimableBalanceId: &cbID,
			},
			prefix: "B",
		},
		"liquidity_pool": {
			addr: xdr.ScAddress{
				Type:            xdr.ScAddressTypeScAddressTypeLiquidityPool,
				LiquidityPoolId: &poolID,
			},
			prefix: "L",
		},
	}
}

func TestScAddressStringAllFiveArms(t *testing.T) {
	t.Parallel()

	addrs := makeProtocol23ScAddresses(t)
	for name, tc := range addrs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, ok := lens.ScAddressString(tc.addr)
			if !ok {
				t.Fatalf("ScAddressString(%s) returned ok=false", name)
			}
			if !strings.HasPrefix(got, tc.prefix) {
				t.Errorf("ScAddressString(%s) = %q, want prefix %q", name, got, tc.prefix)
			}
			if got == "address" || got == "unknown_contract" || got == "TokenContract" {
				t.Errorf("ScAddressString(%s) returned placeholder/identifier %q", name, got)
			}
			// Verify round-trip via strkey.DecodeAny.
			vb, _, err := strkey.DecodeAny(got)
			if err != nil {
				t.Errorf("strkey.DecodeAny(%q) failed: %v", got, err)
			}
			_ = vb
		})
	}
}

func TestScAddressStringMalformedDeclinesWithoutPanic(t *testing.T) {
	t.Parallel()

	malformed := []struct {
		name string
		addr xdr.ScAddress
	}{
		{"nil account", xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeAccount}},
		{"nil ed25519", xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeAccount, AccountId: &xdr.AccountId{Type: xdr.PublicKeyTypePublicKeyTypeEd25519}}},
		{"nil contract", xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeContract}},
		{"nil muxed", xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeMuxedAccount}},
		{"nil claimable balance", xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeClaimableBalance}},
		{"nil claimable balance v0", xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeClaimableBalance, ClaimableBalanceId: &xdr.ClaimableBalanceId{Type: xdr.ClaimableBalanceIdTypeClaimableBalanceIdTypeV0}}},
		{"nil liquidity pool", xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeLiquidityPool}},
		{"unknown type", xdr.ScAddress{Type: xdr.ScAddressType(99)}},
	}

	for _, tc := range malformed {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if s, ok := lens.ScAddressString(tc.addr); ok || s != "" {
				t.Errorf("ScAddressString(%s) = (%q, %v), want (\"\", false)", tc.name, s, ok)
			}
		})
	}
}

func TestScAddressRenderersAllFiveArms(t *testing.T) {
	t.Parallel()

	addrs := makeProtocol23ScAddresses(t)
	for name, tc := range addrs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			wantStr, ok := lens.ScAddressString(tc.addr)
			if !ok {
				t.Fatalf("ScAddressString(%s) failed", name)
			}

			addrCopy := tc.addr
			scVal := xdr.ScVal{
				Type:    xdr.ScValTypeScvAddress,
				Address: &addrCopy,
			}

			// 1. ScValToString (used by trap reasons and diagnostic events)
			if got := lens.ScValToString(scVal); got != wantStr {
				t.Errorf("ScValToString(%s) = %q, want %q", name, got, wantStr)
			}

			// 2. FormatScValShort (used by auth trees and flow diagrams)
			if got := lens.FormatScValShort(scVal); got != wantStr {
				t.Errorf("FormatScValShort(%s) = %q, want %q", name, got, wantStr)
			}

			// 3. FormatContractCall (auth tree)
			fn := xdr.SorobanAuthorizedFunction{
				Type: xdr.SorobanAuthorizedFunctionTypeSorobanAuthorizedFunctionTypeContractFn,
				ContractFn: &xdr.InvokeContractArgs{
					ContractAddress: tc.addr,
					FunctionName:    "transfer",
					Args:            []xdr.ScVal{scVal},
				},
			}
			callStr := lens.FormatContractCall(fn)
			if !strings.Contains(callStr, wantStr) || strings.Contains(callStr, "unknown_contract") || strings.Contains(callStr, "address") {
				t.Errorf("FormatContractCall(%s) = %q, want %q", name, callStr, wantStr)
			}

			// 4. DiagnosticEvent / FormatContractEvent
			sym := xdr.ScSymbol("transfer")
			ev := xdr.ContractEvent{
				Type: xdr.ContractEventTypeContract,
				Body: xdr.ContractEventBody{
					V: 0,
					V0: &xdr.ContractEventV0{
						Topics: []xdr.ScVal{
							{Type: xdr.ScValTypeScvSymbol, Sym: &sym},
							scVal,
						},
						Data: scVal,
					},
				},
			}
			evStr := lens.FormatContractEvent(&ev)
			if !strings.Contains(evStr, wantStr) {
				t.Errorf("FormatContractEvent(%s) = %q, want %q", name, evStr, wantStr)
			}

			diagStr := lens.FormatDiagnosticEvent(xdr.DiagnosticEvent{
				InSuccessfulContractCall: true,
				Event:                    ev,
			})
			if !strings.Contains(diagStr, wantStr) || strings.Contains(diagStr, "address") {
				t.Errorf("FormatDiagnosticEvent(%s) = %q, want %q", name, diagStr, wantStr)
			}

			// 5. scvalShortKey (used by frozen ledger keys / contract data keys)
			shortKey := lens.TestScvalShortKey(scVal)
			if shortKey != "address:"+wantStr {
				t.Errorf("scvalShortKey(%s) = %q, want %q", name, shortKey, "address:"+wantStr)
			}

			// 6. Tree and annotated JSON output via DecodeAs
			b64, err := xdr.MarshalBase64(scVal)
			if err != nil {
				t.Fatalf("MarshalBase64(%s): %v", name, err)
			}
			v, err := lens.DecodeAs(b64, "ScVal")
			if err != nil {
				t.Fatalf("DecodeAs(ScVal, %s): %v", name, err)
			}

			var treeBuf strings.Builder
			if err := format.NewTreeFormatter().Format(&treeBuf, v); err != nil {
				t.Fatalf("TreeFormatter(%s): %v", name, err)
			}
			if !strings.Contains(treeBuf.String(), wantStr) {
				t.Errorf("tree output for %s missing %q:\n%s", name, wantStr, treeBuf.String())
			}

			var jsonBuf strings.Builder
			if err := format.NewJSONFormatter(format.WithAnnotations(true)).Format(&jsonBuf, v); err != nil {
				t.Fatalf("JSONFormatter(%s): %v", name, err)
			}
			if !strings.Contains(jsonBuf.String(), wantStr) {
				t.Errorf("JSON annotated output for %s missing %q:\n%s", name, wantStr, jsonBuf.String())
			}
			var parsed map[string]any
			if err := json.Unmarshal([]byte(jsonBuf.String()), &parsed); err != nil {
				t.Errorf("invalid JSON output for %s: %v", name, err)
			}
		})
	}
}

func TestDecodeProtocol23ScAddressFixtures(t *testing.T) {
	t.Parallel()

	cases := []struct {
		fixture    string
		wantPrefix string
		wantNote   string
	}{
		{"sc_address_muxed", "M", "muxed id 42"},
		{"sc_address_claimable_balance", "B", ""},
		{"sc_address_liquidity_pool", "L", ""},
	}

	for _, tc := range cases {
		t.Run(tc.fixture, func(t *testing.T) {
			t.Parallel()

			v, err := lens.DecodeAs(loadFixture(t, tc.fixture), "ScVal")
			if err != nil {
				t.Fatalf("DecodeAs(%s) error = %v", tc.fixture, err)
			}
			addrNode := v.Node.Child("Address")
			if addrNode == nil {
				t.Fatalf("missing Address node in %s", tc.fixture)
			}
			str, ok := addrNode.Value.(string)
			if !ok || !strings.HasPrefix(str, tc.wantPrefix) {
				t.Errorf("Address.Value = %v, want string with prefix %q", addrNode.Value, tc.wantPrefix)
			}
			if tc.wantNote != "" && addrNode.Note != tc.wantNote {
				t.Errorf("Address.Note = %q, want %q", addrNode.Note, tc.wantNote)
			}
		})
	}
}

func TestCAP67TransferWithProtocol23Endpoints(t *testing.T) {
	t.Parallel()

	addrs := makeProtocol23ScAddresses(t)
	muxedAddr := addrs["muxed"].addr
	poolAddr := addrs["liquidity_pool"].addr
	wantFrom, _ := lens.ScAddressString(muxedAddr)
	wantTo, _ := lens.ScAddressString(poolAddr)

	sym := xdr.ScSymbol("transfer")
	assetStr := xdr.ScString("native")
	amt := xdr.Int128Parts{Hi: 0, Lo: 100_000_000}

	ev := xdr.ContractEvent{
		Type: xdr.ContractEventTypeContract,
		Body: xdr.ContractEventBody{
			V: 0,
			V0: &xdr.ContractEventV0{
				Topics: []xdr.ScVal{
					{Type: xdr.ScValTypeScvSymbol, Sym: &sym},
					{Type: xdr.ScValTypeScvAddress, Address: &muxedAddr},
					{Type: xdr.ScValTypeScvAddress, Address: &poolAddr},
					{Type: xdr.ScValTypeScvString, Str: &assetStr},
				},
				Data: xdr.ScVal{
					Type: xdr.ScValTypeScvI128,
					I128: &amt,
				},
			},
		},
	}

	parsed, ok := lens.ParseCAP67Event(ev)
	if !ok {
		t.Fatal("ParseCAP67Event() returned ok=false")
	}
	if parsed.From != wantFrom {
		t.Errorf("From = %q, want %q", parsed.From, wantFrom)
	}
	if parsed.To != wantTo {
		t.Errorf("To = %q, want %q", parsed.To, wantTo)
	}
}
