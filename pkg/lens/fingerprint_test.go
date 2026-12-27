package lens_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func TestFingerprint(t *testing.T) {
	t.Parallel()

	// Digests of the four zero bytes, from `printf '\0\0\0\0' | sha256sum`
	// and `... | b2sum -l 256`.
	const (
		zeroSHA256  = "df3f619804a92fdb4057192dc43dd748ea778adc52bc498ce80524c014b81119"
		zeroBLAKE2b = "11da6d1f761ddf9bdb4c9d6e5303ebd41f61858d0a5647a1a7bfe089bf921be9"
	)
	tests := []struct {
		name      string
		typeName  string
		algorithm lens.FingerprintAlgorithm
		want      string
	}{
		{"sha256", "Memo", lens.FingerprintSHA256, "Memo:sha256:" + zeroSHA256},
		{"blake2b", "Memo", lens.FingerprintBLAKE2b, "Memo:blake2b:" + zeroBLAKE2b},
		{"same bytes, another type", "Asset", lens.FingerprintSHA256, "Asset:sha256:" + zeroSHA256},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			value, err := lens.DecodeAs("AAAAAA==", tc.typeName)
			if err != nil {
				t.Fatal(err)
			}
			got, err := lens.Fingerprint(value, tc.algorithm)
			if err != nil {
				t.Fatal(err)
			}
			if got.String() != tc.want {
				t.Errorf("Fingerprint() = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestFingerprintCoversTheWholePayload(t *testing.T) {
	t.Parallel()

	payload, err := readFixture("tx_success.env")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := func(raw []byte) string {
		t.Helper()
		value, err := lens.DecodeAs(base64.StdEncoding.EncodeToString(raw), "TransactionEnvelope")
		if err != nil {
			t.Fatal(err)
		}
		fp, err := lens.Fingerprint(value, lens.FingerprintSHA256)
		if err != nil {
			t.Fatal(err)
		}
		return fp.String()
	}

	digest := sha256.Sum256(raw)
	want := "TransactionEnvelope:sha256:" + hex.EncodeToString(digest[:])
	if got := fingerprint(raw); got != want {
		t.Errorf("Fingerprint() = %s, want %s", got, want)
	}
	raw[len(raw)-1] ^= 1 // the last signature byte
	if got := fingerprint(raw); got == want {
		t.Error("changing a signature byte did not change the fingerprint")
	}
}

func TestFingerprintErrors(t *testing.T) {
	t.Parallel()

	value, err := lens.DecodeAs("AAAAAA==", "Memo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lens.Fingerprint(value, "md5"); !errors.Is(err, lens.ErrInvalidArgument) {
		t.Errorf("unknown algorithm: error = %v, want ErrInvalidArgument", err)
	}
	if _, err := lens.Fingerprint(nil, lens.FingerprintSHA256); !errors.Is(err, lens.ErrInvalidArgument) {
		t.Errorf("nil value: error = %v, want ErrInvalidArgument", err)
	}
}
