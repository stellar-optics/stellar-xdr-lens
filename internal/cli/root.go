// Package cli implements the lens command-line interface.
//
// Commands are deliberately thin: they resolve input, call pkg/lens, and hand
// the result to a formatter. Any behaviour worth testing lives in the library
// so that it is reusable and testable without a process.
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"
	"github.com/stellar/go-stellar-sdk/network"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens/format"
)

// Build information, overridden at build time via ldflags:
//
//	go build -ldflags "-X .../internal/cli.Version=v0.1.0 -X .../internal/cli.Commit=<sha> -X .../internal/cli.Date=<iso8601>"
var (
	// Version is the build version.
	Version = "dev"
	// Commit is the source revision the binary was built from.
	Commit = ""
	// Date is the build date in RFC 3339 format.
	Date = ""
)

// BuildInfo is the machine-readable description printed by `lens version --json`.
type BuildInfo struct {
	SchemaVersion int    `json:"schemaVersion"`
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	Dirty         bool   `json:"dirty"`
	Date          string `json:"date"`
	GoVersion     string `json:"goVersion"`
	SDKVersion    string `json:"sdkVersion"`
	XDRVersion    string `json:"xdrVersion"`

	GoVersionLegacy string `json:"go_version"`
}

// buildInfoFrom derives build information from ldflags values and the module
// build info recorded by the Go toolchain. Reading the build info keeps
// `go install ...@version` and plain `go build` binaries useful without
// ldflags. It is separated from currentBuildInfo so tests can inject build
// info without relying on the running binary's embedded metadata.
func buildInfoFrom(bi *debug.BuildInfo, version, commit, date, goVersion string) BuildInfo {
	info := BuildInfo{
		SchemaVersion:   1,
		Version:         version,
		Commit:          commit,
		Date:            date,
		GoVersion:       goVersion,
		GoVersionLegacy: goVersion,
	}
	if bi != nil {
		if info.Version == "" || info.Version == "dev" {
			if v := bi.Main.Version; v != "" && v != "(devel)" {
				info.Version = v
			}
		}
		for _, setting := range bi.Settings {
			switch setting.Key {
			case "vcs.revision":
				if info.Commit == "" {
					info.Commit = setting.Value
				}
			case "vcs.modified":
				info.Dirty = setting.Value == "true"
			case "vcs.time":
				if info.Date == "" {
					info.Date = setting.Value
				}
			}
		}
		for _, dep := range bi.Deps {
			switch dep.Path {
			case "github.com/stellar/go-stellar-sdk":
				info.SDKVersion = dep.Version
			case "github.com/stellar/go-xdr":
				info.XDRVersion = dep.Version
			}
		}
	}
	if info.Version == "" {
		info.Version = "dev"
	}
	if info.Commit == "" {
		info.Commit = "unknown"
	}
	if info.Date == "" {
		info.Date = "unknown"
	}
	return info
}

func currentBuildInfo() BuildInfo {
	bi, _ := debug.ReadBuildInfo()
	return buildInfoFrom(bi, Version, Commit, Date, runtime.Version())
}

// globalFlags holds options shared by every subcommand.
type globalFlags struct {
	// color is one of "auto", "always" or "never".
	color string
	// file reads the payload from a path instead of an argument.
	file string
	// quiet suppresses standard output without changing the exit status.
	quiet bool
	// output writes standard output to a file instead (an empty value means
	// stdout, and "-" is accepted as an explicit synonym for stdout).
	output string
	// redactAddresses masks Stellar public keys in command output. It is
	// applied to the whole stream at the sink so every formatter is covered.
	redactAddresses bool
	// maxInputSize is the maximum number of bytes accepted from arguments,
	// files, standard input and diff operands.
	maxInputSize int64
}

// Execute builds and runs the root command. It returns an error rather than
// exiting so that main stays in control of the process exit code.
func Execute(args []string, stdout, stderr io.Writer, stdin io.Reader) error {
	g := &globalFlags{}
	out := newOutputSink(stdout, g)
	root := newRootCmdWithFlags(g, out, stderr, stdin)
	root.SetArgs(args)
	err := root.Execute()
	if closeErr := out.Close(err == nil); err == nil && closeErr != nil {
		err = closeErr
	}
	return err
}

func newRootCmdWithFlags(g *globalFlags, stdout, stderr io.Writer, stdin io.Reader) *cobra.Command {
	root := &cobra.Command{
		Use:   "lens",
		Short: "Decode, explain and diff Stellar and Soroban XDR",
		Long: `lens inspects Stellar and Soroban XDR offline.

It decodes base64 XDR into a readable tree or stable JSON, explains what a
transaction did and why it failed in plain English, and structurally diffs
two XDR values by path.

Everything runs locally with no network access, so it is safe to use on
unsigned transactions and works in CI.`,
		Example: `  # Explain why a transaction failed, pairing envelope with result
  lens explain "$ENVELOPE" --result "$RESULT"

  # Decode from a pipeline
  curl -s "$HORIZON/transactions/$HASH" | jq -r .envelope_xdr | lens decode

  # Machine-readable output for scripting
  lens decode --json "$XDR" | jq '.value.V1.Tx.Fee'

  # See what changed between two envelopes
	lens diff a.xdr b.xdr

	# Summarize balance changes recorded in transaction metadata
	lens meta-diff transaction-meta.xdr`,
		SilenceUsage:  true,
		SilenceErrors: true,
		// Without args, print help rather than an error: a bare `lens` is a
		// request for orientation, not a mistake.
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetIn(stdin)

	root.PersistentFlags().StringVar(&g.color, "color", "auto",
		`when to colourise output: "auto", "always" or "never" (LENS_THEME selects light or dark colours)`)
	root.PersistentFlags().StringVarP(&g.file, "file", "f", "",
		"read the XDR payload from a file instead of an argument")
	root.PersistentFlags().BoolVarP(&g.quiet, "quiet", "q", false,
		"suppress standard output; the exit code still reports the result")
	root.PersistentFlags().StringVarP(&g.output, "output", "o", "",
		"write command output to a file instead of standard output")
	root.PersistentFlags().BoolVar(&g.redactAddresses, "redact-addresses", false,
		"mask Stellar public keys in output, keeping only their first and last four characters")
	root.PersistentFlags().Int64Var(&g.maxInputSize, "max-input-size", 256*1024*1024,
		"maximum input size in bytes")

	// Replace cobra's generic completion command with ours, so `lens
	// completion bash` and friends are documented behaviour of this tool.
	root.CompletionOptions.DisableDefaultCmd = true

	root.AddCommand(
		newDecodeCmd(g, stdout, stdin),
		newEncodeCmd(g, stdout, stdin),
		newConvertCmd(g, stdout, stdin),
		newExploreCmd(g, stdout, stdin),
		newExplainCmd(g, stdout, stdin),
		newLintCmd(g, stdout, stdin),
		newDiffCmd(g, stdout, stdin),
		newResultDiffCmd(g, stdout, stdin),
		newMetaDiffCmd(g, stdout, stdin),
		newAssetCmd(g, stdout, stdin),
		newHashCmd(g, stdout, stdin),
		newFingerprintCmd(g, stdout, stdin),
		newInspectCmd(g, stdout, stdin),
		newTypesCmd(stdout),
		newVersionCmd(stdout),
		newCompletionCmd(root, stdout, stderr),
	)

	// The completion engine attaches after the tree exists, so it can bind
	// to every command above.
	registerCompletions(root)
	return root
}

func paletteForOutput(w io.Writer, mode string) (format.Palette, error) {
	palette, err := format.ThemeFromEnv()
	if err != nil {
		return format.Palette{}, err
	}
	colorTarget := w
	if sink, ok := w.(*outputSink); ok {
		colorTarget = sink.colorTarget()
	}
	return format.PaletteForTheme(colorTarget, mode, palette), nil
}

// explorerBaseURL turns a --network value into the Stellar Expert base used for
// OSC 8 hyperlinks. A value that is not an explorer network name is a network
// passphrase (as --network is for txrep) or a typo, and disables links rather
// than guessing a network the addresses do not belong to.
func explorerBaseURL(network string) string {
	_, label := resolveNetwork(network)
	base, ok := format.ExplorerBaseURL(label)
	if !ok {
		return ""
	}
	return base
}

// resolveNetwork is the shared resolver used by every command that accepts
// --network. Known names are canonicalized to passphrases and base URLs; all
// unknown values remain usable as literal custom-network passphrases.
func resolveNetwork(name string) (passphrase, label string) {
	trimmed := strings.TrimSpace(name)
	switch strings.ToLower(trimmed) {
	case "mainnet", "public", "pubnet":
		return network.PublicNetworkPassphrase, "mainnet"
	case "testnet":
		return network.TestNetworkPassphrase, "testnet"
	case "futurenet":
		return network.FutureNetworkPassphrase, "futurenet"
	case "local", "standalone":
		return "Standalone Network ; February 2017", "standalone"
	default:
		if trimmed == "" {
			return "", ""
		}
		return trimmed, trimmed
	}
}

func newVersionCmd(stdout io.Writer) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print the lens version and build information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			info := currentBuildInfo()
			if asJSON {
				enc := json.NewEncoder(stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(info)
			}
			_, err := fmt.Fprintf(stdout, "lens %s\ncommit: %s\nbuilt: %s\ngo: %s\nsdk: %s\nxdr: %s\n",
				info.Version, info.Commit, info.Date, info.GoVersion, info.SDKVersion, info.XDRVersion)
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print build information as JSON")
	return cmd
}
