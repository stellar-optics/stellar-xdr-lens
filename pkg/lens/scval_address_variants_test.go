package lens

import (
	"errors"
	"testing"

	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// TestParseScAddressStrkeyVariants round-trips every strkey kind a ScAddress
// can carry: encode the strkey to an ScAddress, then back to the same strkey.
func TestParseScAddressStrkeyVariants(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	muxed := append(append([]byte{}, key...), 0, 0, 0, 0, 0, 0, 0x01, 0x02)
	balance := append([]byte{0}, key...)

	cases := []struct {
		name    string
		version strkey.VersionByte
		payload []byte
		typ     xdr.ScAddressType
	}{
		{"account", strkey.VersionByteAccountID, key, xdr.ScAddressTypeScAddressTypeAccount},
		{"contract", strkey.VersionByteContract, key, xdr.ScAddressTypeScAddressTypeContract},
		{"muxed", strkey.VersionByteMuxedAccount, muxed, xdr.ScAddressTypeScAddressTypeMuxedAccount},
		{"claimable balance", strkey.VersionByteClaimableBalance, balance, xdr.ScAddressTypeScAddressTypeClaimableBalance},
		{"liquidity pool", strkey.VersionByteLiquidityPool, key, xdr.ScAddressTypeScAddressTypeLiquidityPool},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := strkey.MustEncode(tc.version, tc.payload)
			addr, err := ParseScAddress(s)
			if err != nil {
				t.Fatalf("ParseScAddress(%q): %v", s, err)
			}
			if addr.Type != tc.typ {
				t.Fatalf("type = %v, want %v", addr.Type, tc.typ)
			}
			if _, err := addr.MarshalBinary(); err != nil {
				t.Fatalf("not valid XDR: %v", err)
			}
			// Bare strings are detected as addresses too.
			v, err := ParseScVal(s)
			if err != nil || v.Type != xdr.ScValTypeScvAddress {
				t.Fatalf("ParseScVal(%q) = %v, %v; want an address", s, v.Type, err)
			}
			got, err := addr.String()
			if err != nil || got != s {
				t.Fatalf("round trip = %q, %v; want %q", got, err, s)
			}
		})
	}

	t.Run("muxed id", func(t *testing.T) {
		addr, err := ParseScAddress(strkey.MustEncode(strkey.VersionByteMuxedAccount, muxed))
		if err != nil || addr.MuxedAccount == nil || addr.MuxedAccount.Id != 0x0102 {
			t.Fatalf("muxed id = %+v, %v; want 258", addr.MuxedAccount, err)
		}
	})
}

func TestParseScAddressRejectsBadStrkeys(t *testing.T) {
	good := strkey.MustEncode(strkey.VersionByteMuxedAccount, make([]byte, 40))
	cases := map[string]string{
		"corrupt checksum muxed": good[:len(good)-1] + "A",
		"bad claimable balance":  "B" + good[1:58],
		"bad pool":               "L" + good[1:56],
		"unknown prefix":         "Z" + good[1:],
		"wrong version for M":    strkey.MustEncode(strkey.VersionByteAccountID, make([]byte, 32)),
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			if name == "wrong version for M" {
				// A valid G... is accepted; this case guards that it stays an account.
				addr, err := ParseScAddress(in)
				if err != nil || addr.Type != xdr.ScAddressTypeScAddressTypeAccount {
					t.Fatalf("got %v, %v", addr.Type, err)
				}
				return
			}
			_, err := ParseScAddress(in)
			if !errors.Is(err, ErrInvalidScVal) {
				t.Fatalf("ParseScAddress(%q) error = %v, want ErrInvalidScVal", in, err)
			}
		})
	}
}
