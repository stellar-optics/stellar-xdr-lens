package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func newFingerprintCmd(g *globalFlags, stdout io.Writer, stdin io.Reader) *cobra.Command {
	var (
		algorithm string
		typeName  string
		isHex     bool
		asJSON    bool
	)
	cmd := &cobra.Command{
		Use:   "fingerprint [xdr]",
		Short: "Compute a type-prefixed hash of an XDR value",
		Long: `Print a stable identifier for an XDR value, as type:algorithm:digest.

The value is decoded and re-serialized to canonical XDR before hashing, so
base64, URL-safe base64 and hex spellings of one value share a fingerprint. The
digest covers only those XDR bytes; the type name in front keeps apart values of
different types that encode to the same bytes.

The type is detected the way "lens decode" detects it. Short values can match
several types, so pass --type when fingerprints are stored or compared.

A fingerprint is not a transaction hash: it covers the signatures and does not
depend on the network. Use "lens hash" for the hash a ledger records.`,
		Example: `  lens fingerprint "$XDR"
  lens fingerprint --file tx.txt
  lens fingerprint --algorithm blake2b --file tx.txt
  lens fingerprint --type TransactionEnvelope --hex "$HEX"
  lens fingerprint --json "$XDR"`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			payload, err := resolveInput(firstArg(args), g.file, stdin, g.maxInputSize)
			if err != nil {
				return err
			}
			if isHex || strings.HasPrefix(payload, "0x") || strings.HasPrefix(payload, "0X") {
				if payload, err = lens.HexToBase64(payload); err != nil {
					return fmt.Errorf("decoding hex input: %w", err)
				}
			}
			value, err := decodeValue(payload, typeName)
			if err != nil {
				return err
			}
			fingerprint, err := lens.Fingerprint(value, lens.FingerprintAlgorithm(strings.ToLower(algorithm)))
			if err != nil {
				return err
			}
			if asJSON {
				return json.NewEncoder(stdout).Encode(fingerprint)
			}
			_, err = fmt.Fprintln(stdout, fingerprint)
			return err
		},
	}
	cmd.Flags().StringVar(&algorithm, "algorithm", string(lens.FingerprintSHA256),
		`hash function: "sha256" or "blake2b" (256-bit digest)`)
	cmd.Flags().StringVarP(&typeName, "type", "t", "",
		"decode as this XDR type instead of detecting it (see `lens types`)")
	cmd.Flags().BoolVar(&isHex, "hex", false, "parse input as hexadecimal XDR instead of base64")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit {type, algorithm, digest} as JSON")
	return cmd
}
