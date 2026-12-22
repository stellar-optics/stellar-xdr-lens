package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

type inspectLine struct {
	// SchemaVersion is the version of the inspect JSON line shape.
	SchemaVersion int `json:"schemaVersion"`
	// Index is the record position; the --total line carries the record count.
	Index int `json:"index"`
	lens.RecordStats
}

func newInspectCmd(g *globalFlags, stdout io.Writer, stdin io.Reader) *cobra.Command {
	var typeName string
	var asJSON, total bool
	cmd := &cobra.Command{
		Use:   "inspect [xdr]",
		Short: "Print one line of summary metrics per XDR record",
		Long: `Summarize one payload or a stream (newline-separated base64 or framed
binary). Columns: index, type, bytes, tx count, op count, failed tx count,
fee charged and Soroban instructions. "-" means not available.`,
		Example: `  lens inspect --file ledger_close_meta_batch.txt
  cat records.xdr | lens inspect --json --total`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r := stdin
			switch arg := firstArg(args); {
			case g.file != "":
				f, err := os.Open(g.file)
				if err != nil {
					return fmt.Errorf("opening %s: %w", g.file, err)
				}
				defer func() { _ = f.Close() }()
				r = f
			case arg != "" && arg != stdinMarker:
				r = strings.NewReader(arg)
			case arg == "" && isTerminal(os.Stdin):
				return errNoInput
			}

			write := func(line inspectLine) error {
				line.SchemaVersion = 1
				if asJSON {
					return json.NewEncoder(stdout).Encode(line)
				}
				index := strconv.Itoa(line.Index)
				if line.Type == "total" {
					index = "total"
				}
				fee, instructions := "-", "-"
				if line.FeeCharged != nil {
					fee = strconv.FormatInt(*line.FeeCharged, 10)
				}
				if line.SorobanInstructions != nil {
					instructions = strconv.FormatUint(*line.SorobanInstructions, 10)
				}
				_, err := fmt.Fprintf(stdout, "%s\t%s\tbytes=%d\ttx=%d\tops=%d\tfailed=%d\tfee=%s\tinstructions=%s\n",
					index, line.Type, line.Bytes, line.TxCount, line.OpCount, line.FailedTxCount, fee, instructions)
				return err
			}

			sum := inspectLine{RecordStats: lens.RecordStats{Type: "total"}}
			err := lens.NewStdinPipe(r).RawEach(func(_ int, raw []byte) error {
				stats, err := lens.InspectXDR(raw, typeName)
				if err != nil {
					return err
				}
				for _, s := range stats {
					sum.Add(s)
					if err := write(inspectLine{Index: sum.Index, RecordStats: s}); err != nil {
						return err
					}
					sum.Index++
				}
				return nil
			})
			if err != nil {
				return err
			}
			if total {
				return write(sum)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&typeName, "type", "t", "", "XDR type of every record (default: detect)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit one JSON object per line")
	cmd.Flags().BoolVar(&total, "total", false, "append an aggregate line")
	return cmd
}
