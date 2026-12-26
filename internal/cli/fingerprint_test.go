package cli_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/internal/cli"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func TestFingerprintIsStableAcrossEncodings(t *testing.T) {
	t.Parallel()

	payload := fixture(t, "tx_success.env")
	hexPayload, err := lens.Base64ToHex(payload)
	if err != nil {
		t.Fatal(err)
	}
	urlSafe := strings.NewReplacer("+", "-", "/", "_").Replace(payload)
	wrapped := payload[:40] + "\n" + payload[40:]

	want, _, err := run(t, "", "fingerprint", "--file", fixturePath("tx_success.env"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^TransactionEnvelope:sha256:[0-9a-f]{64}\n$`).MatchString(want) {
		t.Fatalf("unexpected fingerprint %q", want)
	}

	tests := []struct {
		name  string
		stdin string
		args  []string
	}{
		{"argument", "", []string{payload}},
		{"stdin", payload, nil},
		{"line-wrapped base64", wrapped, nil},
		{"url-safe base64", "", []string{urlSafe}},
		{"hex flag", "", []string{"--hex", hexPayload}},
		{"upper-case hex flag", "", []string{"--hex", strings.ToUpper(hexPayload)}},
		{"0x prefix", "", []string{"0x" + hexPayload}},
		{"explicit type", "", []string{"--type", "transactionenvelope", payload}},
		{"explicit algorithm", "", []string{"--algorithm=SHA256", payload}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, _, err := run(t, tc.stdin, append([]string{"fingerprint"}, tc.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("fingerprint = %q, want %q", got, want)
			}
		})
	}
}

func TestFingerprintOutput(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "fingerprint", "--algorithm=blake2b", "--json", "--type", "Memo", "AAAAAA==")
	if err != nil {
		t.Fatal(err)
	}
	var got lens.ValueFingerprint
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	want := lens.ValueFingerprint{
		Type:      "Memo",
		Algorithm: "blake2b",
		Digest:    "11da6d1f761ddf9bdb4c9d6e5303ebd41f61858d0a5647a1a7bfe089bf921be9",
	}
	if got != want {
		t.Errorf("fingerprint = %+v, want %+v", got, want)
	}
}

func TestFingerprintErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{"unknown algorithm", []string{"--algorithm", "md5", "AAAAAA=="}, cli.ExitError},
		{"unknown type", []string{"--type", "Nope", "AAAAAA=="}, cli.ExitError},
		{"invalid XDR", []string{"not-base64!"}, cli.ExitInvalidXDR},
		{"invalid hex", []string{"--hex", "zz"}, cli.ExitInvalidXDR},
		{"no input", nil, cli.ExitError},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stdout, _, err := run(t, "", append([]string{"fingerprint"}, tc.args...)...)
			if err == nil {
				t.Fatalf("expected an error, got output %q", stdout)
			}
			if code, _ := cli.ExitCode(err); code != tc.wantCode {
				t.Errorf("exit code = %d, want %d (%v)", code, tc.wantCode, err)
			}
		})
	}
}
