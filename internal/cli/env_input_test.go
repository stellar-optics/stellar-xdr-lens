package cli_test

import (
	"strings"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/internal/cli"
)

// These tests set environment variables, so they cannot run in parallel.

func TestEnvInputMatchesArgument(t *testing.T) {
	envelope := fixture(t, "tx_failed.env")
	result := fixture(t, "tx_failed.res")
	other := fixture(t, "tx_soroban.res")
	t.Setenv("LENS_TEST_ENVELOPE", envelope+"\n")
	t.Setenv("LENS_TEST_RESULT", result)
	t.Setenv("LENS_TEST_OTHER", other)

	tests := []struct {
		name string
		env  []string
		args []string
	}{
		{"decode", []string{"decode", "--env", "LENS_TEST_ENVELOPE"}, []string{"decode", envelope}},
		{"decode select", []string{"decode", "--env", "LENS_TEST_ENVELOPE", "--select", "FeeBump.Tx.Fee"}, []string{"decode", envelope, "--select", "FeeBump.Tx.Fee"}},
		{"decode multi", []string{"decode", "--multi", "--env", "LENS_TEST_ENVELOPE"}, []string{"decode", "--multi", envelope}},
		{"lint", []string{"lint", "--env", "LENS_TEST_ENVELOPE"}, []string{"lint", envelope}},
		{"explain", []string{"explain", "--env", "LENS_TEST_ENVELOPE"}, []string{"explain", envelope}},
		{"explain with result", []string{"explain", "--env", "LENS_TEST_ENVELOPE", "--result-env", "LENS_TEST_RESULT"}, []string{"explain", envelope, "--result", result}},
		{"explain mixing sources", []string{"explain", envelope, "--result-env", "LENS_TEST_RESULT"}, []string{"explain", envelope, "--result", result}},
		{"diff both from env, in flag order", []string{"diff", "--env", "LENS_TEST_RESULT", "--env", "LENS_TEST_OTHER"}, []string{"diff", result, other}},
		{"diff env fills the first operand", []string{"diff", other, "--env", "LENS_TEST_RESULT"}, []string{"diff", result, other}},
		{"diff three-way", []string{"diff", "--base", result, "--env", "LENS_TEST_RESULT", "--env", "LENS_TEST_OTHER"}, []string{"diff", "--base", result, result, other}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want, _, wantErr := run(t, "", tc.args...)
			got, _, gotErr := run(t, "", tc.env...)
			wantCode, _ := cli.ExitCode(wantErr)
			gotCode, _ := cli.ExitCode(gotErr)
			if gotCode != wantCode {
				t.Fatalf("exit code = %d (%v), want %d (%v)", gotCode, gotErr, wantCode, wantErr)
			}
			if want == "" || got != want {
				t.Errorf("output differs from the argument form:\n got: %s\nwant: %s", got, want)
			}
		})
	}
}

func TestEnvInputErrors(t *testing.T) {
	const secret = "s3cr3t-not-xdr"
	path := fixturePath("tx_failed.res")
	t.Setenv("LENS_TEST_ENVELOPE", fixture(t, "tx_failed.env"))
	t.Setenv("LENS_TEST_EMPTY", " \n")
	t.Setenv("LENS_TEST_DASH", "-")
	t.Setenv("LENS_TEST_SECRET", secret)
	t.Setenv("LENS_TEST_PATH", path)

	tests := []struct {
		name     string
		args     []string
		wantErr  string
		wantCode int
	}{
		{"unset", []string{"decode", "--env", "LENS_TEST_UNSET"}, "LENS_TEST_UNSET is not set", cli.ExitError},
		{"unset lint", []string{"lint", "--env", "LENS_TEST_UNSET"}, "LENS_TEST_UNSET is not set", cli.ExitError},
		{"unset diff", []string{"diff", "--env", "LENS_TEST_UNSET", path}, "LENS_TEST_UNSET is not set", cli.ExitError},
		{"unset result", []string{"explain", "--env", "LENS_TEST_ENVELOPE", "--result-env", "LENS_TEST_UNSET"}, "--result-env: environment variable LENS_TEST_UNSET is not set", cli.ExitError},
		{"empty", []string{"explain", "--env", "LENS_TEST_EMPTY"}, "LENS_TEST_EMPTY is empty", cli.ExitError},
		{"empty name", []string{"decode", "--env", ""}, "needs an environment variable name", cli.ExitError},
		{"dash does not read stdin", []string{"decode", "--env", "LENS_TEST_DASH"}, "holds no XDR payload", cli.ExitError},
		{"with argument", []string{"decode", "AAAAAA==", "--env", "LENS_TEST_ENVELOPE"}, "payload argument", cli.ExitError},
		{"with file", []string{"lint", "--file", path, "--env", "LENS_TEST_ENVELOPE"}, "--file", cli.ExitError},
		{"with batch", []string{"decode", "--batch", path, "--env", "LENS_TEST_ENVELOPE"}, "--batch", cli.ExitError},
		{"result env with result", []string{"explain", "--env", "LENS_TEST_ENVELOPE", "--result", "AAAA", "--result-env", "LENS_TEST_ENVELOPE"}, "--result-env cannot be combined", cli.ExitError},
		{"too many diff operands", []string{"diff", path, path, "--env", "LENS_TEST_ENVELOPE"}, "two values", cli.ExitError},
		{"invalid payload", []string{"decode", "--env", "LENS_TEST_SECRET"}, "invalid base64", cli.ExitInvalidXDR},
		{"diff does not open a path held in a variable", []string{"diff", "--env", "LENS_TEST_PATH", path}, "", cli.ExitInvalidXDR},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := run(t, fixture(t, "tx_success.env"), tc.args...)
			if err == nil {
				t.Fatal("expected an error")
			}
			if code, _ := cli.ExitCode(err); code != tc.wantCode {
				t.Errorf("exit code = %d, want %d (%v)", code, tc.wantCode, err)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not contain %q", err, tc.wantErr)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error leaks the variable's value: %q", err)
			}
		})
	}
}
