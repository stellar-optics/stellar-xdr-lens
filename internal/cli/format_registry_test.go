package cli_test

import (
	"strings"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens/format"
)

// TestEveryRegisteredFormatIsReachableAndCompletable keeps the format registry,
// the commands, --help and shell completion in lockstep: adding a formatter is
// one registration line, and all three surfaces pick it up automatically.
func TestEveryRegisteredFormatIsReachableAndCompletable(t *testing.T) {
	t.Parallel()

	fixture := fixture(t, "tx_success.env")
	cases := []struct {
		cmd    string
		cap    format.Capability
		args   []string
		argsFn func(name string) []string
	}{
		{
			cmd: "decode", cap: format.CapValue,
			argsFn: func(name string) []string {
				return []string{"decode", "--format", name, fixture}
			},
		},
		{
			cmd: "explain", cap: format.CapSummary,
			argsFn: func(name string) []string {
				return []string{"explain", "--format", name, fixture}
			},
		},
		{
			cmd: "diff", cap: format.CapDiff,
			argsFn: func(name string) []string {
				return []string{"diff", "--format", name, fixturePath("tx_soroban.res"), fixturePath("tx_failed.res")}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.cmd, func(t *testing.T) {
			t.Parallel()

			names := format.DefaultRegistry.Names(tc.cap)
			if len(names) == 0 {
				t.Fatalf("registry has no %s formats", tc.cmd)
			}
			for _, name := range names {
				_, _, err := run(t, "", tc.argsFn(name)...)
				if err != nil && (strings.Contains(err.Error(), "unknown format") || strings.Contains(err.Error(), "unsupported --format")) {
					t.Errorf("%s --format %s rejected by validator: %v", tc.cmd, name, err)
				}

				complete, _, err := run(t, "", "__complete", tc.cmd, "--format", name)
				if err != nil {
					t.Errorf("__complete %s --format %s: %v", tc.cmd, name, err)
				}
				if !strings.Contains(complete, name) {
					t.Errorf("completion for %s --format does not list %q:\n%s", tc.cmd, name, complete)
				}

				help, _, err := run(t, "", tc.cmd, "--help")
				if err != nil {
					t.Errorf("%s --help: %v", tc.cmd, err)
				}
				if !strings.Contains(help, `"`+name+`"`) {
					t.Errorf("%s --help does not list format %q:\n%s", tc.cmd, name, help)
				}
			}
		})
	}
}
