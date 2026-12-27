package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens/format"
)

func newExplainCmd(g *globalFlags, stdout io.Writer, stdin io.Reader) *cobra.Command {
	var (
		resultArg      string
		resultFile     string
		metaArg        string
		metaFile       string
		envelopeArg    string
		envelopeFile   string
		asJSON         bool
		asMarkdown     bool
		verbose        bool
		failOnErr      bool
		isolate        bool
		resources      bool
		checkExpiry    bool
		refTimeStr     string
		formatName     string
		network        string
		simulationFile string
		typeName       string
		envName        string
		resultEnv      string
		ledgerCloseMs  int
		previousArg    string
		previousFile   string
		specFlags      []string
	)

	cmd := &cobra.Command{
		Use:   "explain [base64]",
		Short: "Explain a transaction in plain English",
		Long: `Explain what a transaction does, and why it failed.

Given an envelope, explain describes the source account, preconditions and
each operation. Given a result, it explains the outcome. Given both — via
--result — it attributes each result code to the operation that produced it,
which is what actually answers "why did this fail".

Use --isolate to pinpoint the exact failing operation and distinguish
pre-operation check failures from operation execution failures.
Use --meta / --meta-file to correlate trapped Soroban host invocations with
diagnostic events and display contract panic messages.
Use --resources to add a Soroban resource and fee breakdown, including
protocol-limit comparison and an explicit EXCEEDED marker.

Paired results also deepen account_merge failures: the guidance names the
subentry classes that still block the merge and the operations that close
them, the ledger-sequence bound behind seqnum_too_far, and the destination's
lumen buying liabilities behind dest_full.

Use --type ConfigUpgradeSet to explain a network upgrade proposal. Each
ConfigSettingEntry is listed with its setting type, proposed values and units.
A proposal carries only the new values, so old-to-new changes are shown only
when a previous ConfigUpgradeSet is supplied with --previous or
--previous-file; otherwise the output states that no baseline is available.`,
		Example: `  # Envelope alone: what would this transaction do?
  lens explain "$ENVELOPE"

  # Result alone: what happened?
  lens explain "$RESULT"

  # Both: which operation failed, and why
  lens explain "$ENVELOPE" --result "$RESULT"

  # Both, from environment variables
  lens explain --env TX_ENVELOPE --result-env TX_RESULT

  # GitHub-flavored Markdown tables for a report or pull request
  lens explain "$ENVELOPE" --result "$RESULT" --markdown

  # Pinpoint failing operation index and pre-op vs execution failure
  lens explain "$ENVELOPE" --result "$RESULT" --isolate

  # Decode Soroban contract panic message from diagnostic events
  lens explain "$ENVELOPE" --result "$RESULT" --meta "$META"

  # In CI: exit non-zero when the transaction failed
  lens explain "$ENVELOPE" --result "$RESULT" --fail-on-error

  # SARIF for GitHub Code Scanning / GitLab Security
  lens explain "$ENVELOPE" --result "$RESULT" --format sarif > lens.sarif

  # Soroban resource and fee breakdown against protocol limits
  lens explain "$ENVELOPE" --resources
  lens explain "$ENVELOPE" --meta "$META" --resources

  # Network upgrade proposal, with and without a previous baseline
  lens explain --type ConfigUpgradeSet "$UPGRADE_SET"
  lens explain --type ConfigUpgradeSet "$UPGRADE_SET" --previous "$CURRENT_SET"

  # Name Soroban arguments and event fields using contract specs
  lens explain "$ENVELOPE" --spec CXXX:contract.wasm
  lens explain "$ENVELOPE" --result "$RESULT" --meta "$META" --spec CAAA:a.wasm --spec CBBB:b.wasm

  # Ledger entries each operation created, updated or removed, from metadata
  lens explain --envelope "$ENVELOPE" --meta "$META"`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if ledgerCloseMs < 0 {
				return fmt.Errorf("%w: --ledger-close-ms must be non-negative, got %d", lens.ErrInvalidArgument, ledgerCloseMs)
			}
			decodeCtx := context.Background()
			var enrichOpts lens.EnrichOptions
			if ledgerCloseMs > 0 {
				enrichOpts.LedgerCloseInterval = time.Duration(ledgerCloseMs) * time.Millisecond
				decodeCtx = lens.WithEnrichOptions(decodeCtx, enrichOpts)
			}
			if simulationFile != "" {
				return runSimulationExplain(stdout, simulationFile, asJSON, asMarkdown, g.maxInputSize)
			}
			arg, err := payloadArg(cmd, args, g.file, envName)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("result-env") {
				if resultArg != "" || resultFile != "" {
					return fmt.Errorf("%w: --result-env cannot be combined with --result or --result-file", lens.ErrInvalidArgument)
				}
				if resultArg, err = envPayload("result-env", resultEnv); err != nil {
					return err
				}
			}
			payload, err := resolveEnvelopePayload(arg, envelopeArg, envelopeFile, g, stdin)
			if err != nil {
				return err
			}

			var primary *lens.Value
			if typeName != "" {
				primary, err = lens.DecodeAs(payload, typeName)
			} else {
				primary, err = lens.DecodeContext(decodeCtx, payload)
			}
			if err != nil {
				return err
			}

			if primary.Type == "ConfigUpgradeSet" {
				return runConfigUpgradeExplain(stdout, primary, previousArg, previousFile, asJSON, asMarkdown, formatName)
			}
			if previousArg != "" || previousFile != "" {
				return fmt.Errorf("%w: --previous and --previous-file apply only to ConfigUpgradeSet", lens.ErrInvalidArgument)
			}

			summary, resultVal, err := buildSummary(decodeCtx, primary, resultArg, resultFile, g.maxInputSize)
			if err != nil {
				return err
			}

			// Handle optional metadata correlation for Soroban trapped host calls
			metaPayload, err := readOptional(metaArg, metaFile, g.maxInputSize)
			if err != nil {
				return err
			}
			var metaVal *lens.Value
			if metaPayload != "" {
				metaVal, err = lens.DecodeContext(decodeCtx, metaPayload)
				if err != nil {
					return fmt.Errorf("decoding --meta: %w", err)
				}
			}

			if metaVal != nil {
				lens.AttachDiagnosticEvents(summary, lens.DiagnosticEventsFromValue(metaVal))
				lens.AttachAssetEvents(summary, lens.AssetEventsFromValue(metaVal))
				if err := lens.AttachOperationEffects(summary, metaVal); err != nil {
					return fmt.Errorf("explaining --meta: %w", err)
				}
			}

			if len(specFlags) > 0 {
				specSet, err := lens.LoadContractSpecSet(specFlags)
				if err != nil {
					return fmt.Errorf("loading contract spec: %w", err)
				}
				specSet.ApplyToSummary(summary, primary, metaVal)
			}

			var breakdown *lens.ResourceBreakdown
			if resources {
				breakdown, err = lens.ExplainResourcesWithMeta(primary, metaVal, lens.DefaultResourceLimits())
				if err != nil {
					return err
				}
			}

			if checkExpiry {
				var refTime time.Time
				if refTimeStr != "" {
					if t, err := time.Parse(time.RFC3339, refTimeStr); err == nil {
						refTime = t
					} else if t, err := time.Parse("2006-01-02T15:04:05", refTimeStr); err == nil {
						refTime = t
					} else if t, err := time.Parse("2006-01-02", refTimeStr); err == nil {
						refTime = t
					} else if sec, err := strconv.ParseInt(refTimeStr, 10, 64); err == nil {
						refTime = time.Unix(sec, 0)
					} else {
						return fmt.Errorf("parsing --reference-time: invalid timestamp %q", refTimeStr)
					}
				} else {
					refTime = time.Now().UTC()
				}

				var envVal *lens.Value
				if primary.Type == "TransactionEnvelope" {
					envVal = primary
				}
				if envVal != nil {
					if expiry, err := lens.CheckPreconditionExpiryWithOptions(envVal, refTime, enrichOpts); err == nil && expiry != nil {
						summary.Expiry = expiry
					}
				}
			}

			if metaVal != nil {
				var resVal *lens.Value
				if primary.Type == "TransactionResult" {
					resVal = primary
				} else {
					resVal = resultVal
				}
				if resVal != nil {
					if trap, err := lens.CorrelateTrapFromValues(resVal, metaVal); err == nil && trap.Trapped {
						summary.DiagnosticTrace = trap.DiagnosticTrace
					}
				}
			}

			if formatName == "sarif" {
				if err := format.NewSARIFFormatter().FormatSummary(stdout, summary); err != nil {
					return err
				}
				if failOnErr && summary.Outcome != nil && !summary.Outcome.Success {
					return errTransactionFailed
				}
				return nil
			}

			if summary.Explanation != "" {
				switch {
				case asJSON:
					enc := json.NewEncoder(stdout)
					enc.SetIndent("", "  ")
					if err := enc.Encode(summary); err != nil {
						return fmt.Errorf("encoding explanation: %w", err)
					}
				case asMarkdown:
					if _, err := fmt.Fprintf(stdout, "## %s\n\n```\n%s```\n", summary.Headline, summary.Explanation); err != nil {
						return fmt.Errorf("writing explanation: %w", err)
					}
				default:
					if _, err := fmt.Fprint(stdout, summary.Explanation); err != nil {
						return fmt.Errorf("writing explanation: %w", err)
					}
				}
				if breakdown != nil {
					if _, err := fmt.Fprintf(stdout, "\n%s", breakdown.String()); err != nil {
						return fmt.Errorf("writing resource breakdown: %w", err)
					}
				}
				return nil
			}

			if asMarkdown {
				if formatName == "" {
					formatName = "markdown"
				}
			} else if asJSON && formatName == "" {
				formatName = "json"
			}
			if formatName == "" {
				formatName = "text"
			}
			entry, ok := format.DefaultRegistry.Lookup(formatName)
			if !ok || !entry.Capabilities.Supports(format.CapSummary) || entry.NewSummary == nil {
				return fmt.Errorf("%w: unsupported --format %q; explain supports %s",
					lens.ErrInvalidArgument, formatName, format.DefaultRegistry.QuotedNames(format.CapSummary))
			}
			if breakdown != nil {
				summary.Resources = breakdown
			}
			palette, err := paletteForOutput(stdout, g.color)
			if err != nil {
				return err
			}
			f := entry.NewSummary(format.SummaryOptions{
				Palette:    palette,
				Verbose:    verbose,
				Hyperlinks: explorerBaseURL(network),
				Indent:     "  ",
			})
			if err := f.FormatSummary(stdout, summary); err != nil {
				return err
			}
			formatName = entry.Name

			if formatName == "markdown" {
				if breakdown != nil {
					if _, err := fmt.Fprintf(stdout, "\n## Soroban Resources\n\n```\n%s```\n", breakdown.String()); err != nil {
						return fmt.Errorf("writing resource breakdown: %w", err)
					}
				}
				if checkExpiry && summary.Expiry != nil {
					fmt.Fprintf(stdout, "\n## Preconditions Expiry\n\n")
					if summary.Expiry.Warning != "" {
						fmt.Fprintf(stdout, "> **WARNING:** %s\n\n", summary.Expiry.Warning)
					} else {
						fmt.Fprintf(stdout, "> **Preconditions Valid** as of %s\n\n", summary.Expiry.ReferenceTime.Format(time.RFC3339))
					}
					for _, d := range summary.Expiry.Details {
						fmt.Fprintf(stdout, "- %s\n", d)
					}
				}
			}

			if formatName == "text" {
				if breakdown != nil {
					if _, err := fmt.Fprintf(stdout, "\n%s", breakdown.String()); err != nil {
						return fmt.Errorf("writing resource breakdown: %w", err)
					}
				}

				if checkExpiry && summary.Expiry != nil {
					fmt.Fprintln(stdout)
					if summary.Expiry.Warning != "" {
						fmt.Fprintf(stdout, "WARNING: %s\n", summary.Expiry.Warning)
						for _, d := range summary.Expiry.Details {
							fmt.Fprintf(stdout, "  • %s\n", d)
						}
					} else {
						fmt.Fprintf(stdout, "Preconditions verified: valid as of %s\n", summary.Expiry.ReferenceTime.Format(time.RFC3339))
						for _, d := range summary.Expiry.Details {
							fmt.Fprintf(stdout, "  • %s\n", d)
						}
					}
				}

				// If failure isolation requested, print the report
				if isolate && summary.Outcome != nil {
					var envVal *lens.Value
					if primary.Type == "TransactionEnvelope" {
						envVal = primary
					}
					resVal := resultVal
					if resVal == nil {
						resVal = lens.ResultValue(primary)
					}
					if resVal != nil {
						if isolated, err := lens.IsolateFailureFromValue(resVal, envVal); err == nil {
							fmt.Fprintln(stdout)
							fmt.Fprint(stdout, isolated.DiagnosticReport())
						}
					}
				}

				// If meta is supplied and transaction had trapped operations, display trap reason
				if metaVal != nil && summary.Outcome != nil {
					resVal := resultVal
					if resVal == nil {
						resVal = lens.ResultValue(primary)
					}
					if resVal != nil {
						if trap, err := lens.CorrelateTrapFromValues(resVal, metaVal); err == nil && trap.Trapped {
							fmt.Fprintln(stdout)
							fmt.Fprintf(stdout, "Trapped Reason: %s\n", trap.Summary)
							if trap.PanicMessage != "" {
								fmt.Fprintf(stdout, "Panic Message:  %s\n", trap.PanicMessage)
							}
							if trap.Hint != "" {
								fmt.Fprintf(stdout, "Hint:           %s\n", trap.Hint)
							}
						}
					}
				}
			}

			// Reporting failure through the exit code is what makes this
			// usable as a CI gate.
			if failOnErr && summary.Outcome != nil && !summary.Outcome.Success {
				return errTransactionFailed
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&envName, "env", "",
		"read the XDR payload from this environment variable")
	cmd.Flags().StringVar(&resultArg, "result", "",
		"the base64 TransactionResult that accompanies the envelope")
	cmd.Flags().StringVar(&resultFile, "result-file", "",
		"read the TransactionResult from a file")
	cmd.Flags().StringVar(&resultEnv, "result-env", "",
		"read the TransactionResult from this environment variable")
	cmd.Flags().StringVar(&metaArg, "meta", "",
		"the base64 TransactionMeta to correlate diagnostic events and explain ledger effects")
	cmd.Flags().StringVar(&metaFile, "meta-file", "",
		"read the TransactionMeta from a file")
	cmd.Flags().StringVar(&envelopeArg, "envelope", "",
		"the base64 TransactionEnvelope to explain (same as the positional payload)")
	cmd.Flags().StringVar(&envelopeFile, "envelope-file", "",
		"read the TransactionEnvelope from a file")
	cmd.Flags().BoolVar(&isolate, "isolate", false,
		"isolate and pinpoint the exact failing operation index")
	cmd.Flags().BoolVar(&asJSON, "json", false, "deprecated alias for --format json")
	cmd.Flags().BoolVar(&asMarkdown, "markdown", false,
		"deprecated alias for --format markdown")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false,
		"include the underlying XDR result-code constants")
	cmd.Flags().BoolVar(&failOnErr, "fail-on-error", false,
		"exit with a non-zero status when the transaction failed")
	cmd.Flags().BoolVar(&resources, "resources", false,
		"add a Soroban resource and fee breakdown compared with protocol limits")
	cmd.Flags().BoolVar(&checkExpiry, "check-expiry", false,
		"verify transaction precondition expiration (TimeBounds and LedgerBounds)")
	cmd.Flags().StringVar(&refTimeStr, "reference-time", "",
		"optional reference timestamp (RFC 3339 or Unix seconds) for --check-expiry")
	cmd.Flags().StringVar(&simulationFile, "simulation", "",
		"explain a simulateTransaction RPC response JSON from this file")
	cmd.Flags().StringVar(&formatName, "format", "",
		fmt.Sprintf("output format: %s", format.DefaultRegistry.QuotedNames(format.CapSummary)))
	cmd.Flags().StringVar(&network, "network", "public",
		`network name or passphrase: "mainnet/public/pubnet", "testnet", "futurenet", "local/standalone"`)
	cmd.Flags().IntVar(&ledgerCloseMs, "ledger-close-ms", 0,
		"target ledger close interval in milliseconds for TTL and archival duration estimates (0 uses SCP timing if present, else 5000)")
	cmd.Flags().StringVarP(&typeName, "type", "t", "",
		"decode the input as this XDR type before explaining (e.g. LedgerHeader, SorobanTransactionData, ScpStatement)")
	cmd.Flags().StringVar(&previousArg, "previous", "",
		"base64 ConfigUpgradeSet to compare against; only valid with a ConfigUpgradeSet payload")
	cmd.Flags().StringVar(&previousFile, "previous-file", "",
		"read the previous ConfigUpgradeSet from a file; only valid with a ConfigUpgradeSet payload")
	cmd.Flags().StringArrayVar(&specFlags, "spec", nil,
		"contract spec as <path> or <contract-id>:<path> (repeatable); accepts WASM, JSON spec export or ScSpecEntry files")

	return cmd
}

// resolveEnvelopePayload resolves the envelope to explain. --envelope and
// --envelope-file name it explicitly, which is the form that reads well next to
// --meta; otherwise the positional payload, --file, --env or stdin supply it.
func resolveEnvelopePayload(arg, envelope, envelopeFile string, g *globalFlags, stdin io.Reader) (string, error) {
	switch {
	case envelope != "" && envelopeFile != "":
		return "", fmt.Errorf("%w: --envelope cannot be combined with --envelope-file", lens.ErrInvalidArgument)
	case envelopeFile != "":
		data, err := readFilePayload(envelopeFile)
		if err != nil {
			return "", err
		}
		return textPayload(envelopeFile, data)
	case envelope != "":
		if arg != "" || g.file != "" {
			return "", fmt.Errorf("%w: --envelope cannot be combined with a payload argument, --file or --env", lens.ErrInvalidArgument)
		}
		return strings.TrimSpace(envelope), nil
	default:
		return resolveInput(arg, g.file, stdin)
	}
}

// runSimulationExplain loads a simulateTransaction RPC response JSON and
// renders its outcome, refundable fee, resource usage and restore preamble.
func runSimulationExplain(stdout io.Writer, path string, asJSON, asMarkdown bool, maxInputSize ...int64) error {
	b, err := readFileLimited(path, inputSizeLimit(maxInputSize))
	if err != nil {
		return fmt.Errorf("reading simulation response: %w", err)
	}
	var resp lens.SimulationResponse
	if err := json.Unmarshal(b, &resp); err != nil {
		return fmt.Errorf("parsing simulation response JSON: %w", err)
	}
	exp, err := lens.SummarizeSimulationResponse(&resp)
	if err != nil {
		return err
	}
	switch {
	case asJSON:
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(exp); err != nil {
			return fmt.Errorf("encoding simulation explanation: %w", err)
		}
	case asMarkdown:
		if _, err := fmt.Fprintf(stdout, "## Soroban Simulation\n\n```\n%s\n```\n", exp.String()); err != nil {
			return err
		}
	default:
		if _, err := fmt.Fprintln(stdout, exp.String()); err != nil {
			return err
		}
	}
	return nil
}

// errTransactionFailed lives in exitcodes.go along with the strict exit-code
// policy; --fail-on-error and the diff-found slot share exit code 2.

// runConfigUpgradeExplain renders a network upgrade proposal. A proposal
// carries only the new values, so the previous set is optional; when it is
// absent the output says no baseline was supplied rather than inventing one.
func runConfigUpgradeExplain(stdout io.Writer, primary *lens.Value, previousArg, previousFile string, asJSON, asMarkdown bool, formatName string) error {
	set, ok := primary.Raw.(*xdr.ConfigUpgradeSet)
	if !ok || set == nil {
		return fmt.Errorf("%w: input is not a ConfigUpgradeSet", lens.ErrInvalidArgument)
	}
	if formatName != "" {
		return fmt.Errorf("%w: --format is not supported for ConfigUpgradeSet", lens.ErrInvalidArgument)
	}

	previousPayload, err := readOptional(previousArg, previousFile)
	if err != nil {
		return err
	}
	var previous *xdr.ConfigUpgradeSet
	if previousPayload != "" {
		value, err := lens.DecodeAs(previousPayload, "ConfigUpgradeSet")
		if err != nil {
			return fmt.Errorf("decoding --previous: %w", err)
		}
		previous, ok = value.Raw.(*xdr.ConfigUpgradeSet)
		if !ok || previous == nil {
			return fmt.Errorf("%w: --previous is not a ConfigUpgradeSet", lens.ErrInvalidArgument)
		}
	}

	explanation, err := lens.ExplainConfigUpgradeSet(set, previous)
	if err != nil {
		return err
	}
	switch {
	case asJSON:
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(explanation); err != nil {
			return fmt.Errorf("encoding config upgrade explanation: %w", err)
		}
	case asMarkdown:
		if _, err := fmt.Fprintf(stdout, "## Config Upgrade Proposal\n\n```\n%s\n```\n", explanation.String()); err != nil {
			return err
		}
	default:
		if _, err := fmt.Fprintln(stdout, explanation.String()); err != nil {
			return err
		}
	}
	return nil
}

// buildSummary decides whether to explain one value or a pair, based on what
// the user supplied and what the primary payload turned out to be.
func buildSummary(ctx context.Context, primary *lens.Value, resultArg, resultFile string, maxInputSize ...int64) (*lens.Summary, *lens.Value, error) {
	resultPayload, err := readOptional(resultArg, resultFile, maxInputSize...)
	if err != nil {
		return nil, nil, err
	}
	if resultPayload == "" {
		summary, err := lens.Explain(primary)
		if err != nil {
			return nil, nil, err
		}
		return summary, nil, nil
	}

	result, err := lens.DecodeContext(ctx, resultPayload)
	if err != nil {
		return nil, nil, fmt.Errorf("decoding --result: %w", err)
	}
	summary, err := lens.ExplainPair(primary, result)
	if err != nil {
		return nil, nil, err
	}
	return summary, result, nil
}

// readOptional resolves an optional payload from an inline value or a file.
func readOptional(inline, file string, maxInputSize ...int64) (string, error) {
	if file != "" {
		b, err := readFileLimited(file, inputSizeLimit(maxInputSize))
		if err != nil {
			return "", fmt.Errorf("reading %s: %w", file, err)
		}
		return strings.TrimSpace(string(b)), nil
	}
	return strings.TrimSpace(inline), nil
}
