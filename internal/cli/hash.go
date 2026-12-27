package cli

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

type hashResult struct {
	SchemaVersion int    `json:"schemaVersion"`
	Type          string `json:"type"`
	Hash          string `json:"hash"`
	InnerHash     string `json:"innerHash,omitempty"`
}

func newHashCmd(g *globalFlags, stdout io.Writer, stdin io.Reader) *cobra.Command {
	var networkName string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "hash [xdr]",
		Short: "Compute a transaction or ledger header hash offline",
		Example: `  lens hash "$ENVELOPE" --network testnet
  lens hash --file ledger_header.txt --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			payload, err := resolveInput(firstArg(args), g.file, stdin, g.maxInputSize)
			if err != nil {
				return err
			}
			result, err := hashPayload(payload, networkName)
			if err != nil {
				return err
			}
			if asJSON {
				return json.NewEncoder(stdout).Encode(result)
			}
			_, err = fmt.Fprintln(stdout, result.Hash)
			return err
		},
	}
	cmd.Flags().StringVar(&networkName, "network", "",
		`network of a transaction: "mainnet", "testnet", "futurenet", or a passphrase`)
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit {type, hash, innerHash} as JSON")
	return cmd
}

func hashPayload(payload, networkName string) (*hashResult, error) {
	var firstErr error
	for _, typeName := range []string{"TransactionEnvelope", "LedgerHeaderHistoryEntry", "LedgerHeader"} {
		value, err := lens.DecodeAs(payload, typeName)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		result := &hashResult{SchemaVersion: 1, Type: typeName}
		var sum [32]byte
		switch v := value.Raw.(type) {
		case *xdr.TransactionEnvelope:
			passphrase, _ := resolveNetwork(networkName)
			if passphrase == "" {
				return nil, errors.New("a transaction hash depends on the network: pass --network mainnet, testnet, futurenet or a passphrase")
			}
			if sum, err = lens.TransactionHash(v, passphrase); err != nil {
				return nil, err
			}
			if v.IsFeeBump() {
				inner, err := lens.InnerTransactionHash(v, passphrase)
				if err != nil {
					return nil, err
				}
				result.InnerHash = hex.EncodeToString(inner[:])
			}
		case *xdr.LedgerHeaderHistoryEntry:
			sum, err = lens.LedgerHeaderHash(&v.Header)
		case *xdr.LedgerHeader:
			sum, err = lens.LedgerHeaderHash(v)
		}
		if err != nil {
			return nil, err
		}
		result.Hash = hex.EncodeToString(sum[:])
		return result, nil
	}
	return nil, fmt.Errorf("expected a TransactionEnvelope, LedgerHeader or LedgerHeaderHistoryEntry: %w", firstErr)
}
