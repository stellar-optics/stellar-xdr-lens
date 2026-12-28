package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens/format"
)

func newLintCmd(g *globalFlags, stdout io.Writer, stdin io.Reader) *cobra.Command {
	var (
		asJSON           bool
		formatName       string
		baseFee          uint64
		rulesCSV         string
		disableCSV       string
		severityCSV      string
		minSeverity      string
		failOnWarning    bool
		authTTLThreshold uint32
		envName          string
	)
	cmd := &cobra.Command{
		Use:   "lint [base64]",
		Short: "Statically check a transaction envelope for common mistakes",
		Long: `Run offline static checks against a transaction envelope.

lint catches conditions that Stellar Core rejects before the transaction
reaches a ledger, and antipatterns that usually mean the transaction was
built incorrectly:

  zero-fee-bid          the fee bid is zero
  fee-below-minimum     the fee bid is under operations × 100 stroops
  fee-bump-fee-too-low  a fee bump bids less than its inner transaction
  missing-signatures    the envelope (or inner fee-bump transaction) is unsigned
  inverted-timebounds   a time or ledger bound has max before min
  unreachable-operation an operation follows an ACCOUNT_MERGE
  auth-entry-ttl-too-tight  a Soroban auth entry expires too close to the ledger hint
  setopt-lockout-risk   a SetOptions may leave the account unable to sign
  redundant-operation   a path payment converts an asset to itself, or an
                        operation repeats the one before it
  footprint-key-conflict       a key is in both read-only and read-write sets
  footprint-duplicate-key      a key is duplicated within a footprint set
  footprint-contract-instance-missing
                               an invoke_contract target lacks its instance key
  duplicate-trustline-limit    a ChangeTrust repeats the same limit set earlier
  timebounds-unbounded         the transaction has no upper time bound
  timebounds-expired           the transaction's upper time bound is in the past
  numeric-memo-text            the memo is text that parses as a uint64, which looks like a memo ID

Each finding names the field path, its severity (ERROR or WARN), the affected
line, and a remediation hint. The exit code is 0 when the envelope is clean and
2 when any finding is reported, so lint works as a CI gate. Decoding problems
still exit with 3.

Use --json for structured findings, or --format sarif for SARIF 2.1.0 output
that GitHub Code Scanning and VS Code can ingest. Use --base-fee, --rules,
--disable-rules and --severity to tune the checks.

  lens lint "$ENVELOPE"
  lens lint --file tx.env
  cat tx.env | lens lint -`,
		Example: `  lens lint "$ENVELOPE"
  lens lint --quiet "$ENVELOPE"   # exit code only
  lens lint --file transaction.env
  lens lint --env TX_ENVELOPE
  lens lint --json "$ENVELOPE"
  lens lint --format sarif "$ENVELOPE" > lens.sarif
  lens lint --base-fee 200 --disable-rules zero-fee-bid "$ENVELOPE"`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := lens.LintConfig{
				BaseFee:               baseFee,
				AuthEntryTTLThreshold: authTTLThreshold,
				Rules:                 parseRuleList(rulesCSV),
				DisableRules:          parseRuleList(disableCSV),
			}
			if strings.TrimSpace(severityCSV) != "" {
				overrides, err := parseSeverityOverrides(severityCSV)
				if err != nil {
					return err
				}
				cfg.SeverityOverrides = overrides
			}
			if err := cfg.Validate(); err != nil {
				return err
			}
			failOn, err := resolveLintFailThreshold(minSeverity, failOnWarning)
			if err != nil {
				return err
			}

			arg, err := payloadArg(cmd, args, g.file, envName)
			if err != nil {
				return err
			}
			payload, err := resolveInput(arg, g.file, stdin, g.maxInputSize)
			if err != nil {
				return err
			}

			value, err := lens.DecodeAs(payload, "TransactionEnvelope")
			if err != nil {
				return err
			}
			env, ok := value.Raw.(*xdr.TransactionEnvelope)
			if !ok || env == nil {
				return fmt.Errorf("%w: input is not a TransactionEnvelope", lens.ErrInvalidArgument)
			}

			issues := lens.LintEnvelopeWithConfig(env, cfg)
			if g.quiet {
				if hasFailingIssue(issues, failOn) {
					return errLintIssues
				}
				return nil
			}

			outputFormat := strings.ToLower(strings.TrimSpace(formatName))
			if outputFormat == "" {
				if asJSON {
					outputFormat = "json"
				} else {
					outputFormat = "text"
				}
			}
			if asJSON && outputFormat != "json" {
				return fmt.Errorf("%w: --json conflicts with --format %q", lens.ErrInvalidArgument, formatName)
			}

			switch outputFormat {
			case "text":
				if err := printLintText(stdout, value.Type, issues); err != nil {
					return err
				}
			case "json":
				if issues == nil {
					issues = []lens.LintIssue{}
				}
				enc := json.NewEncoder(stdout)
				enc.SetIndent("", "  ")
				doc := struct {
					SchemaVersion int              `json:"schemaVersion"`
					Issues        []lens.LintIssue `json:"issues"`
				}{SchemaVersion: 1, Issues: issues}
				if err := enc.Encode(doc); err != nil {
					return fmt.Errorf("encoding lint findings: %w", err)
				}
			case "sarif":
				if err := format.NewSARIFFormatter().FormatLint(stdout, issues, lens.LintRules()); err != nil {
					return err
				}
			default:
				return fmt.Errorf("%w: unsupported --format %q; lint supports \"text\", \"json\" and \"sarif\"", lens.ErrInvalidArgument, formatName)
			}

			if hasFailingIssue(issues, failOn) {
				return errLintIssues
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&envName, "env", "",
		"read the XDR payload from this environment variable")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit lint findings as a JSON array")
	cmd.Flags().StringVar(&formatName, "format", "",
		`output format: "text", "json" or "sarif" (SARIF 2.1.0 for GitHub Code Scanning)`)
	cmd.Flags().Uint64Var(&baseFee, "base-fee", lens.DefaultBaseFee,
		"minimum fee per operation in stroops for fee-below-minimum")
	cmd.Flags().Uint32Var(&authTTLThreshold, "auth-ttl-threshold", lens.DefaultAuthEntryTTLThreshold,
		"minimum ledgers between the ledger hint and a Soroban auth entry expiration")
	cmd.Flags().StringVar(&rulesCSV, "rules", "",
		"comma-separated list of rules to run (default: all rules)")
	cmd.Flags().StringVar(&disableCSV, "disable-rules", "",
		"comma-separated list of rules to skip")
	cmd.Flags().StringVar(&severityCSV, "severity", "",
		"comma-separated rule=LEVEL overrides (LEVEL is ERROR or WARN), e.g. zero-fee-bid=WARN")
	cmd.Flags().StringVar(&severityCSV, "severity-overrides", "",
		"alias for --severity")
	cmd.Flags().BoolVar(&failOnWarning, "fail-on-warning", false,
		"exit non-zero when any warning or error finding is reported")
	cmd.Flags().StringVar(&minSeverity, "min-severity", "",
		"minimum finding severity that causes a non-zero exit (error, warning, info)")

	return cmd
}

func printLintText(stdout io.Writer, typeName string, issues []lens.LintIssue) error {
	if len(issues) == 0 {
		_, err := fmt.Fprintln(stdout, "no lint issues found")
		return err
	}

	if _, err := fmt.Fprintf(stdout, "%d issue(s) found in %s:\n\n", len(issues), typeName); err != nil {
		return err
	}
	for i, issue := range issues {
		if _, err := fmt.Fprintf(stdout, "%d. [line %d] %s %s", i+1, issue.Line, issue.Severity, issue.Rule); err != nil {
			return err
		}
		if issue.Path != "" {
			if _, err := fmt.Fprintf(stdout, " (%s)", issue.Path); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(stdout, "\n   %s\n", issue.Message); err != nil {
			return err
		}
		if issue.Hint != "" {
			if _, err := fmt.Fprintf(stdout, "   hint: %s\n", issue.Hint); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(stdout); err != nil {
			return err
		}
	}
	return nil
}

func parseRuleList(csv string) []string {
	var out []string
	for _, part := range strings.Split(csv, ",") {
		if name := strings.TrimSpace(part); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func parseSeverityOverrides(csv string) (map[string]lens.LintSeverity, error) {
	overrides := map[string]lens.LintSeverity{}
	for _, part := range strings.Split(csv, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		sep := strings.IndexAny(part, "=:")
		if sep <= 0 || sep == len(part)-1 {
			return nil, fmt.Errorf("%w: invalid --severity entry %q; use rule=ERROR or rule=WARN", lens.ErrInvalidArgument, part)
		}
		rule := strings.TrimSpace(part[:sep])
		level := strings.ToUpper(strings.TrimSpace(part[sep+1:]))
		var severity lens.LintSeverity
		switch level {
		case "ERROR", "ERR":
			severity = lens.LintError
		case "WARN", "WARNING":
			severity = lens.LintWarning
		default:
			return nil, fmt.Errorf("%w: invalid severity %q for rule %q; use ERROR or WARN", lens.ErrInvalidArgument, level, rule)
		}
		overrides[rule] = severity
	}
	return overrides, nil
}

func resolveLintFailThreshold(minSeverity string, failOnWarning bool) (int, error) {
	trimmed := strings.ToLower(strings.TrimSpace(minSeverity))
	if trimmed == "" {
		if failOnWarning {
			return 1, nil // warning or error
		}
		return 0, nil // default: any issue fails (backward compatible)
	}

	var threshold int
	switch trimmed {
	case "error", "err":
		threshold = 2
	case "warning", "warn":
		threshold = 1
	case "info":
		threshold = 0
	default:
		return 0, fmt.Errorf("%w: invalid --min-severity %q; use error, warning, or info", lens.ErrInvalidArgument, minSeverity)
	}

	if failOnWarning && threshold > 1 {
		return 0, fmt.Errorf("%w: --fail-on-warning conflicts with --min-severity=%s", lens.ErrInvalidArgument, minSeverity)
	}
	return threshold, nil
}

func hasFailingIssue(issues []lens.LintIssue, threshold int) bool {
	if threshold <= 0 {
		return len(issues) > 0
	}
	for _, issue := range issues {
		rank := 0
		switch issue.Severity {
		case lens.LintError:
			rank = 2
		case lens.LintWarning:
			rank = 1
		}
		if rank >= threshold {
			return true
		}
	}
	return false
}
