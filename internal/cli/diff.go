package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens/format"
)

func newDiffCmd(g *globalFlags, stdout io.Writer, stdin io.Reader) *cobra.Command {
	var (
		typeName          string
		formatName        string
		asJSON            bool
		jsonPatch         bool
		unified           bool
		sideBySide        bool
		exitDiff          bool
		alignLists        bool
		alignOps          bool
		semantic          bool
		unorderedSigners  bool
		statsOnly         bool
		summaryOnly       bool
		summaryDetail     bool
		markdownOnly      bool
		footprintMode     bool
		wasmMode          bool
		includePaths      []string
		excludePaths      []string
		maskPaths         []string
		redact            []string
		redactFields      []string
		context           int
		sideWidth         int
		diffThreshold     float64
		normalizeVersions []string
		baseXDR           string
		timeSeries        bool
		envNames          []string
	)

	cmd := &cobra.Command{
		Use:   "diff <a> <b>",
		Short: "Structurally compare two XDR values",
		Long: `Compare two XDR values and report every path that differs.

Each argument is resolved in this order:

  -       standard input; "lens diff - -" reads exactly two newline-separated
          payloads, the first being <a>
  @path   the file at path, which must exist
  path    an existing file is read, so no flag is needed to mix files and XDR
  other   base64 XDR

--env NAME reads an operand from an environment variable instead. Repeat it for
both values. The variables fill the operands first, in the order given, and
arguments fill the rest, so "lens diff --env BEFORE after.xdr" compares $BEFORE
with after.xdr.

Unlike a byte comparison, this names the fields that changed — so a one-line
answer to "why does my rebuilt transaction not match" is the field, not a
mismatched hash.

Three modes change what is compared rather than how it is printed:

  --unordered-signers  treat signature and signer collections as unordered
                        multisets, so reordering them is not a difference;
  --footprint          compare the Soroban ledger footprints of two
                        envelopes (or SorobanTransactionData) as sets;
  --stats              print only the statistical summary of the diff;
  --summary-detail     print JSON statistics of changes by kind, depth, section and operation;
  --time-series        compare a sequence of values and show each changed field's
                        evolution over time (ledger by ledger).

--include-paths and --exclude-paths narrow which changed paths are reported.
A pattern is a dot-separated field path; * and ? are glob metacharacters within
a segment, ** spans segments, and a pattern also matches everything beneath it.
Excludes win over includes. For example, ignoring the noise of a rebuild:

  lens diff --exclude-paths Signatures,SeqNum before.xdr after.xdr

--mask-paths excludes matching paths from the diff evaluation entirely.
Unlike --exclude-paths which only hides output, masked paths are never
compared, so differences in masked paths do not affect the Equal() result.
This is useful for ignoring dynamic fields like sequence numbers or signatures
when checking if two transactions are semantically equivalent.

  lens diff --mask-paths Signatures,SeqNum before.xdr after.xdr

--redact normalizes the dynamic cryptographic values that a rebuild cannot
reproduce — hashes, signatures and derived identifiers — before the comparison,
so two values that differ only in those fields compare equal. It accepts the
categories hashes, signatures, identifiers, or all, and --redact-fields
additionally redacts named fields (globs allowed). Redacted paths are reported
so the normalization is never silent.

Four output formats render the difference for other tools:

  --json-patch   an RFC 6902 JSON Patch (add/remove/replace operations);
  --unified      a standard unified diff for code review comments;
  --side-by-side a colourised two-column terminal view;
  --markdown     a collapsible Markdown table, ready for a pull request comment.

These are mutually exclusive with each other and with --json/--stats/--summary.`,
		Example: `  lens diff "$XDR_A" "$XDR_B"
  lens diff --base BASE_XDR LEFT_XDR RIGHT_XDR
  lens diff before.xdr after.xdr
  lens diff --env BEFORE --env AFTER
  lens diff --type TransactionEnvelope a.xdr b.xdr
  lens diff --align before.xdr after.xdr
  lens diff --semantic before.xdr after.xdr
  lens diff --unordered-signers a.xdr b.xdr
  lens diff --include-paths Result.Code a.xdr b.xdr
  lens diff --exclude-paths Signatures,SeqNum a.xdr b.xdr
  lens diff --mask-paths Signatures,SeqNum a.xdr b.xdr
  lens diff --redact hashes,signatures a.xdr b.xdr
  lens diff --redact all --redact-fields PrevHash a.xdr b.xdr
  lens diff --footprint before.env.xdr after.env.xdr
  lens diff --json-patch a.xdr b.xdr
  lens diff --unified a.xdr b.xdr
  lens diff --side-by-side a.xdr b.xdr
  lens diff --markdown a.xdr b.xdr
  lens diff --stats before.xdr after.xdr
  lens diff --summary before.xdr after.xdr
  lens diff --summary-detail before.xdr after.xdr
  lens diff --diff-threshold 5 before.xdr after.xdr
  lens diff --exit-code a.xdr b.xdr   # non-zero when they differ`,
		Args: func(cmd *cobra.Command, args []string) error {
			if timeSeries {
				return nil
			}
			return cobra.MaximumNArgs(3)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if timeSeries {
				if baseXDR != "" || jsonPatch || unified || sideBySide || markdownOnly || footprintMode || statsOnly || summaryOnly || summaryDetail {
					return fmt.Errorf("%w: --time-series cannot be combined with --base or other diff output modes", lens.ErrInvalidArgument)
				}
				return runTimeSeriesDiff(stdout, args, typeName, asJSON, g.quiet, exitDiff, includePaths, excludePaths, maskPaths, redact, redactFields, diffThreshold, alignLists, alignOps, semantic, unorderedSigners, normalizeVersions, stdin)
			}
			if diffThreshold < 0 {
				return fmt.Errorf("%w: --diff-threshold must be non-negative", lens.ErrInvalidArgument)
			}
			if formatName != "" {
				entry, ok := format.DefaultRegistry.Lookup(formatName)
				if !ok || !entry.Capabilities.Supports(format.CapDiff) || entry.NewDiff == nil {
					return fmt.Errorf("%w: unknown format %q (allowed: %s)",
						lens.ErrInvalidArgument, formatName, format.DefaultRegistry.QuotedNames(format.CapDiff))
				}
				formatName = entry.Name
				switch formatName {
				case "json":
					asJSON = true
				case "json-patch":
					jsonPatch = true
				case "unified":
					unified = true
				case "side-by-side":
					sideBySide = true
				case "stats":
					statsOnly = true
				case "summary":
					summaryOnly = true
				case "summary-detail":
					summaryDetail = true
				case "markdown":
					markdownOnly = true
				}
			} else {
				switch {
				case asJSON:
					formatName = "json"
				case jsonPatch:
					formatName = "json-patch"
				case unified:
					formatName = "unified"
				case sideBySide:
					formatName = "side-by-side"
				case statsOnly:
					formatName = "stats"
				case summaryOnly:
					formatName = "summary"
				case summaryDetail:
					formatName = "summary-detail"
				case markdownOnly:
					formatName = "markdown"
				default:
					formatName = "text"
				}
			}
			if err := validateDiffModes(asJSON, statsOnly, summaryOnly, summaryDetail, jsonPatch, unified, sideBySide, footprintMode, markdownOnly); err != nil {
				return err
			}
			operands, err := diffOperands(args, envNames)
			if err != nil {
				return err
			}
			if baseXDR != "" {
				if len(operands) != 2 {
					return fmt.Errorf("%w: --base takes LEFT and RIGHT as its two operands", lens.ErrInvalidArgument)
				}
				if jsonPatch || unified || sideBySide || statsOnly || summaryOnly || footprintMode {
					return fmt.Errorf("%w: --base supports only the text and --json output formats", lens.ErrInvalidArgument)
				}
				return runThreeWayDiff(stdout, baseXDR, operands[0], operands[1], typeName, asJSON, g.quiet, exitDiff, stdin, g.maxInputSize)
			}
			if len(operands) != 2 {
				return fmt.Errorf("%w: diff needs two values; use --base BASE for a three-way diff", lens.ErrInvalidArgument)
			}
			if wasmMode {
				if len(includePaths) > 0 || len(excludePaths) > 0 || len(maskPaths) > 0 || len(redact) > 0 || len(redactFields) > 0 || footprintMode {
					return fmt.Errorf("%w: --wasm cannot be combined with path filters, --redact or --footprint", lens.ErrInvalidArgument)
				}
				return runWASMDiff(stdout, args[0], args[1], asJSON, g.quiet)
			}
			if footprintMode && (len(includePaths) > 0 || len(excludePaths) > 0) {
				return fmt.Errorf("%w: --include-paths and --exclude-paths do not apply to --footprint",
					lens.ErrInvalidArgument)
			}
			if footprintMode && (len(redact) > 0 || len(redactFields) > 0) {
				return fmt.Errorf("%w: --redact does not apply to --footprint", lens.ErrInvalidArgument)
			}
			if footprintMode && len(maskPaths) > 0 {
				return fmt.Errorf("%w: --mask-paths does not apply to --footprint", lens.ErrInvalidArgument)
			}

			left, right, err := readOperandPair(operands[0], operands[1], stdin, g.maxInputSize)
			if err != nil {
				return err
			}

			if footprintMode {
				return runFootprintDiff(stdout, left, right, asJSON, g.quiet, exitDiff)
			}

			filter, err := lens.NewPathFilter(includePaths, excludePaths)
			if err != nil {
				return err
			}

			maskFilter, err := lens.NewPathFilter(maskPaths, nil)
			if err != nil {
				return err
			}

			redaction, err := lens.RedactionPolicyFromNames(redact)
			if err != nil {
				return err
			}
			if len(redactFields) > 0 {
				for _, fields := range redactFields {
					for _, field := range strings.Split(fields, ",") {
						if field = strings.TrimSpace(field); field != "" {
							redaction.Fields = append(redaction.Fields, field)
						}
					}
				}
			}

			result, err := lens.DiffBase64WithOptions(left, right, typeName, lens.DiffOptions{
				AlignLists:        alignLists,
				AlignOps:          alignOps,
				Semantic:          semantic,
				UnorderedSigners:  unorderedSigners,
				Filter:            filter,
				Mask:              maskFilter,
				Threshold:         diffThreshold,
				Redaction:         redaction,
				NormalizeVersions: len(normalizeVersions) > 0,
			})
			if err != nil {
				return err
			}

			switch {
			case g.quiet:
				// Print nothing; the exit code carries the answer.
			default:
				renderFormat := formatName
				switch {
				case summaryDetail:
					renderFormat = "summary-detail"
				case statsOnly:
					renderFormat = "stats"
				case summaryOnly:
					renderFormat = "summary"
				case jsonPatch:
					renderFormat = "json-patch"
				case unified:
					renderFormat = "unified"
				case markdownOnly:
					renderFormat = "markdown"
				case sideBySide:
					renderFormat = "side-by-side"
				case asJSON:
					renderFormat = "json"
				}
				entry, ok := format.DefaultRegistry.Lookup(renderFormat)
				if !ok || entry.NewDiff == nil {
					return fmt.Errorf("%w: unknown format %q", lens.ErrInvalidArgument, renderFormat)
				}
				opts := format.DiffOptions{
					Indent:  "  ",
					Context: context,
					Width:   sideWidth,
					Filter:  filter,
					JSON:    asJSON,
				}
				if entry.ColorAware {
					palette, err := paletteForOutput(stdout, g.color)
					if err != nil {
						return err
					}
					opts.Palette = palette
				}
				var leftValue, rightValue *lens.Value
				if renderFormat == "json-patch" || renderFormat == "unified" || renderFormat == "side-by-side" {
					leftValue, err = decodeValue(left, typeName)
					if err != nil {
						return fmt.Errorf("decoding first value: %w", err)
					}
					rightValue, err = decodeValue(right, typeName)
					if err != nil {
						return fmt.Errorf("decoding second value: %w", err)
					}
				}
				if err := entry.NewDiff(opts)(stdout, result, leftValue, rightValue); err != nil {
					return err
				}
				if renderFormat == "text" && len(result.Redacted) > 0 {
					fmt.Fprintf(stdout, "\n%d path(s) redacted: %s\n",
						len(result.Redacted), strings.Join(result.Redacted, ", "))
				}
			}

			if (exitDiff || g.quiet) && !result.Equal() {
				return errValuesDiffer
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&typeName, "type", "t", "",
		"decode both values as this XDR type instead of detecting each")
	cmd.Flags().StringVar(&formatName, "format", "",
		fmt.Sprintf("output format: %s", format.DefaultRegistry.QuotedNames(format.CapDiff)))
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit the diff as JSON")
	cmd.Flags().BoolVar(&jsonPatch, "json-patch", false, "emit an RFC 6902 JSON Patch of the difference")
	cmd.Flags().BoolVar(&unified, "unified", false, "emit a standard unified diff")
	cmd.Flags().BoolVar(&sideBySide, "side-by-side", false, "emit a colourised two-column diff")
	cmd.Flags().BoolVar(&markdownOnly, "markdown", false, "emit a collapsible Markdown diff for pull request comments")
	cmd.Flags().StringArrayVar(&includePaths, "include-paths", nil,
		"only report changes matching these path patterns (comma-separated, repeatable)")
	cmd.Flags().StringArrayVar(&includePaths, "include-path", nil,
		"alias for --include-paths")
	cmd.Flags().StringArrayVar(&excludePaths, "exclude-paths", nil,
		"ignore changes matching these path patterns (comma-separated, repeatable)")
	cmd.Flags().StringArrayVar(&excludePaths, "exclude-path", nil,
		"alias for --exclude-paths")
	cmd.Flags().StringArrayVar(&excludePaths, "ignore-paths", nil,
		"alias for --exclude-paths")
	cmd.Flags().StringArrayVar(&excludePaths, "ignore-path", nil,
		"alias for --exclude-paths")
	cmd.Flags().StringArrayVar(&maskPaths, "mask-paths", nil,
		"exclude matching paths from diff evaluation entirely (comma-separated, repeatable)")
	cmd.Flags().StringArrayVar(&maskPaths, "mask-path", nil,
		"alias for --mask-paths")
	cmd.Flags().StringArrayVar(&redact, "redact", nil,
		"normalize dynamic cryptographic values before diffing: hashes, signatures, identifiers or all")
	cmd.Flags().StringArrayVar(&redactFields, "redact-fields", nil,
		"field names (or globs) whose values are normalized before diffing (comma-separated, repeatable)")
	cmd.Flags().IntVar(&context, "context", 3, "context lines for --unified and --side-by-side")
	cmd.Flags().IntVar(&sideWidth, "side-by-side-width", 160, "total column width for --side-by-side")
	cmd.Flags().BoolVar(&alignLists, "align", false,
		"align list elements with LCS to reduce insertion and removal noise")
	cmd.Flags().BoolVar(&alignOps, "align-ops", false,
		"detect reordered operations and report them as reorder changes instead of removal/addition pairs")
	cmd.Flags().BoolVar(&semantic, "semantic", false,
		"compare supported values semantically, including exact ScVal wide integers")
	cmd.Flags().BoolVar(&unorderedSigners, "unordered-signers", false,
		"treat signature and signer collections as unordered multisets")
	cmd.Flags().BoolVar(&footprintMode, "footprint", false,
		"compare the Soroban ledger footprints of the two values as sets")
	cmd.Flags().BoolVar(&statsOnly, "stats", false,
		"print only the statistical summary of the diff")
	cmd.Flags().BoolVar(&summaryOnly, "summary", false,
		"print a table of change counts by top-level field path")
	cmd.Flags().BoolVar(&summaryDetail, "summary-detail", false,
		"print JSON statistics of changes by kind, depth, section and affected operation")
	cmd.Flags().Float64Var(&diffThreshold, "diff-threshold", 0,
		"ignore scalar numeric differences below the given delta")
	cmd.Flags().StringSliceVar(&normalizeVersions, "normalize-versions", nil,
		"normalize compatible transaction version pairs before diffing (e.g. V0_ENVELOPE,V1_ENVELOPE)")
	cmd.Flags().BoolVar(&wasmMode, "wasm", false,
		"compare the exported interfaces of two contract WASM modules (raw .wasm files or ContractCode XDR); exits non-zero on breaking changes")
	cmd.Flags().BoolVar(&exitDiff, "exit-code", false,
		"exit with a non-zero status when the values differ")
	cmd.Flags().StringArrayVar(&envNames, "env", nil,
		"read an operand from this environment variable (repeatable; fills operands before arguments)")
	cmd.Flags().StringVar(&baseXDR, "base", "",
		"common ancestor XDR for a three-way diff: --base BASE LEFT RIGHT")
	cmd.Flags().BoolVar(&timeSeries, "time-series", false,
		"compare a sequence of XDR values and show each changed field over time")

	return cmd
}

// runThreeWayDiff compares left and right against a common base and reports
// each changed path as left-only, right-only, both-same, or conflict.
func runThreeWayDiff(stdout io.Writer, baseArg string, leftOperand, rightOperand diffOperand, typeName string, asJSON, quietMode, exitDiff bool, stdin io.Reader, maxInputSize ...int64) error {
	basePayload, err := readOperand(baseArg, stdin, maxInputSize...)
	if err != nil {
		return fmt.Errorf("reading base value: %w", err)
	}
	leftPayload, err := leftOperand.read(stdin, maxInputSize...)
	if err != nil {
		return fmt.Errorf("reading left value: %w", err)
	}
	rightPayload, err := rightOperand.read(stdin, maxInputSize...)
	if err != nil {
		return fmt.Errorf("reading right value: %w", err)
	}

	baseValue, err := decodeValue(basePayload, typeName)
	if err != nil {
		return fmt.Errorf("decoding base value: %w", err)
	}
	leftValue, err := decodeValue(leftPayload, typeName)
	if err != nil {
		return fmt.Errorf("decoding left value: %w", err)
	}
	rightValue, err := decodeValue(rightPayload, typeName)
	if err != nil {
		return fmt.Errorf("decoding right value: %w", err)
	}

	result, err := lens.DiffThreeWay(baseValue, leftValue, rightValue)
	if err != nil {
		return err
	}

	switch {
	case quietMode:
		// Print nothing; the exit code carries the answer.
	case asJSON:
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(result); err != nil {
			return fmt.Errorf("encoding three-way diff: %w", err)
		}
	default:
		if err := writeThreeWayDiff(stdout, result); err != nil {
			return err
		}
	}

	if (exitDiff || quietMode) && !result.Equal() {
		return errValuesDiffer
	}
	return nil
}

func writeThreeWayDiff(w io.Writer, result *lens.ThreeWayDiffResult) error {
	counts := map[lens.ThreeWayKind]int{}
	var b strings.Builder
	b.WriteString("Three-way diff (base, left, right):\n")
	for _, c := range result.Changes {
		counts[c.Kind]++
		fmt.Fprintf(&b, "  [%s] %s: base=%s left=%s right=%s\n",
			c.Kind, c.Path,
			threeWayDisplay(c.Base, c.BaseNote),
			threeWayDisplay(c.Left, c.LeftNote),
			threeWayDisplay(c.Right, c.RightNote))
	}
	if len(result.Changes) == 0 {
		b.WriteString("  (no changes)\n")
	}
	fmt.Fprintf(&b, "Summary: %d conflict(s), %d left-only, %d right-only, %d both-same\n",
		counts[lens.ThreeWayConflict], counts[lens.ThreeWayLeftOnly],
		counts[lens.ThreeWayRightOnly], counts[lens.ThreeWayBothSame])
	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("writing three-way diff: %w", err)
	}
	return nil
}

func threeWayDisplay(v any, note string) string {
	if v == nil && note == "" {
		return "(absent)"
	}
	if v == nil {
		return note
	}
	s := fmt.Sprintf("%v", v)
	if note != "" {
		return s + " (" + note + ")"
	}
	return s
}

// validateDiffModes rejects combinations of output modes that would otherwise
// silently pick one. --stats --json is a single mode (the JSON statistics), so
// it is allowed.
func validateDiffModes(asJSON, statsOnly, summaryOnly, summaryDetail, jsonPatch, unified, sideBySide, footprint, markdown bool) error {
	modes := 0
	if asJSON || statsOnly || summaryOnly || summaryDetail {
		modes++
	}
	for _, on := range []bool{jsonPatch, unified, sideBySide, markdown} {
		if on {
			modes++
		}
	}
	if modes > 1 {
		return fmt.Errorf("%w: choose one of --json/--stats/--summary/--summary-detail, --json-patch, --unified, --side-by-side or --markdown", lens.ErrInvalidArgument)
	}
	if footprint && (jsonPatch || unified || sideBySide || markdown) {
		return fmt.Errorf("%w: --footprint cannot be combined with --json-patch, --unified, --side-by-side or --markdown", lens.ErrInvalidArgument)
	}
	return nil
}

// runFootprintDiff decodes both operands and reports the set difference
// between the Soroban ledger footprints they declare.
// errBreakingWASM is returned by --wasm when the new module breaks the old one's interface.
var errBreakingWASM = errors.New("breaking WASM interface changes found")

// readWASMOperand loads WASM bytes from a raw .wasm file, or decodes base64
// ContractCodeEntry XDR (inline or from a file) and extracts the module.
func readWASMOperand(arg string) ([]byte, error) {
	if b, err := os.ReadFile(arg); err == nil {
		if bytes.HasPrefix(b, []byte{0x00, 'a', 's', 'm'}) {
			return b, nil
		}
		arg = strings.TrimSpace(string(b))
	}
	v, err := lens.Decode(arg)
	if err != nil {
		return nil, fmt.Errorf("decoding operand: %w", err)
	}
	wasm, err := lens.ExtractWASMFromXDR(v)
	if err != nil {
		return nil, fmt.Errorf("operand (%s) holds no WASM: %w", v.Type, err)
	}
	return wasm, nil
}

// runWASMDiff reports added, removed and changed exports between two modules.
// Breaking changes make the command fail so CI can gate an upgrade on it.
func runWASMDiff(stdout io.Writer, oldArg, newArg string, asJSON, quietMode bool) error {
	oldWASM, err := readWASMOperand(oldArg)
	if err != nil {
		return fmt.Errorf("first value: %w", err)
	}
	newWASM, err := readWASMOperand(newArg)
	if err != nil {
		return fmt.Errorf("second value: %w", err)
	}
	diff, err := lens.DiffWASM(oldWASM, newWASM)
	if err != nil {
		return err
	}
	switch {
	case quietMode:
	case asJSON:
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(diff); err != nil {
			return fmt.Errorf("encoding WASM diff: %w", err)
		}
	default:
		if len(diff.Changes) == 0 {
			fmt.Fprintln(stdout, "No interface changes.")
		}
		for _, c := range diff.Changes {
			tag := map[string]string{"added": "+", "removed": "-", "changed": "~"}[c.Kind]
			line := fmt.Sprintf("%s %s %s", tag, c.ExportKind, c.Name)
			switch c.Kind {
			case "added":
				line += " " + c.New
			case "removed":
				line += " " + c.Old
			default:
				line += fmt.Sprintf(" %s -> %s", c.Old, c.New)
			}
			if c.Breaking {
				line += "   BREAKING"
			}
			fmt.Fprintln(stdout, line)
		}
	}
	if diff.HasBreaking() {
		return errBreakingWASM
	}
	return nil
}

func runFootprintDiff(stdout io.Writer, left, right string, asJSON, quietMode, exitDiff bool) error {
	leftValue, err := lens.Decode(left)
	if err != nil {
		return fmt.Errorf("decoding first value: %w", err)
	}
	rightValue, err := lens.Decode(right)
	if err != nil {
		return fmt.Errorf("decoding second value: %w", err)
	}
	leftFootprint, ok := lens.FootprintFromValue(leftValue)
	if !ok {
		return fmt.Errorf("first value (%s) declares no Soroban footprint", leftValue.Type)
	}
	rightFootprint, ok := lens.FootprintFromValue(rightValue)
	if !ok {
		return fmt.Errorf("second value (%s) declares no Soroban footprint", rightValue.Type)
	}
	result, err := lens.DiffFootprints(leftFootprint, rightFootprint)
	if err != nil {
		return err
	}

	switch {
	case quietMode:
		// Print nothing.
	case asJSON:
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(result); err != nil {
			return fmt.Errorf("encoding footprint diff: %w", err)
		}
	default:
		if err := writeFootprintDiff(stdout, result); err != nil {
			return err
		}
	}

	if (exitDiff || quietMode) && !result.Equal() {
		return errValuesDiffer
	}
	return nil
}

// writeFootprintDiff renders a footprint set difference as a deterministic
// two-section report.
func writeFootprintDiff(w io.Writer, diff *lens.FootprintDiff) error {
	var b strings.Builder
	b.WriteString("read-only: " + diff.ReadOnly.Summary() + "\n")
	writeKeySet(&b, diff.ReadOnly)
	b.WriteString("read-write: " + diff.ReadWrite.Summary() + "\n")
	writeKeySet(&b, diff.ReadWrite)
	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("writing footprint diff: %w", err)
	}
	return nil
}

func writeKeySet(b *strings.Builder, set lens.FootprintKeySetDiff) {
	for _, key := range set.Removed {
		fmt.Fprintf(b, "  - %s\n", key)
	}
	for _, key := range set.Added {
		fmt.Fprintf(b, "  + %s\n", key)
	}
	if !set.Equal() {
		fmt.Fprintf(b, "  key bytes: +%d -%d (net %+d)\n", set.AddedBytes, set.RemovedBytes, set.NetBytes())
	}
}

func runTimeSeriesDiff(stdout io.Writer, args []string, typeName string, asJSON, quietMode, exitDiff bool, includePaths, excludePaths, maskPaths, redact, redactFields []string, diffThreshold float64, alignLists, alignOps, semantic, unorderedSigners bool, normalizeVersions []string, stdin io.Reader) error {
	if diffThreshold < 0 {
		return fmt.Errorf("%w: --diff-threshold must be non-negative", lens.ErrInvalidArgument)
	}
	if len(args) < 2 {
		return fmt.Errorf("%w: --time-series needs at least two values", lens.ErrInvalidArgument)
	}
	payloads := make([]string, 0, len(args))
	stdinUsed := false
	for _, arg := range args {
		if arg == stdinMarker {
			if stdinUsed {
				return fmt.Errorf("%w: stdin can only be read once", lens.ErrInvalidArgument)
			}
			stdinUsed = true
		}
		payload, err := readOperand(arg, stdin)
		if err != nil {
			return err
		}
		payloads = append(payloads, payload)
	}

	filter, err := lens.NewPathFilter(includePaths, excludePaths)
	if err != nil {
		return err
	}
	maskFilter, err := lens.NewPathFilter(maskPaths, nil)
	if err != nil {
		return err
	}
	redaction, err := lens.RedactionPolicyFromNames(redact)
	if err != nil {
		return err
	}
	for _, fields := range redactFields {
		for _, field := range strings.Split(fields, ",") {
			if field = strings.TrimSpace(field); field != "" {
				redaction.Fields = append(redaction.Fields, field)
			}
		}
	}
	result, err := lens.DiffTimeSeriesBase64(payloads, typeName, lens.DiffOptions{
		AlignLists:        alignLists,
		AlignOps:          alignOps,
		Semantic:          semantic,
		UnorderedSigners:  unorderedSigners,
		Filter:            filter,
		Mask:              maskFilter,
		Threshold:         diffThreshold,
		Redaction:         redaction,
		NormalizeVersions: len(normalizeVersions) > 0,
	})
	if err != nil {
		return err
	}

	switch {
	case quietMode:
		// Print nothing; the exit code carries the answer.
	case asJSON:
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(result); err != nil {
			return fmt.Errorf("encoding time-series diff: %w", err)
		}
	default:
		if _, err := io.WriteString(stdout, result.String()); err != nil {
			return fmt.Errorf("writing time-series diff: %w", err)
		}
	}
	if (exitDiff || quietMode) && !result.Equal() {
		return errValuesDiffer
	}
	return nil
}

// errValuesDiffer now lives in exitcodes.go with the strict exit-code policy:
// a detected difference is a "diff found" condition, not a generic error, so
// it exits with ExitDiffFound (2).

// readOperandPair resolves both diff operands. When both are "-", stdin is read
// once and must hold exactly two non-empty lines.
func readOperandPair(a, b diffOperand, stdin io.Reader, maxInputSize ...int64) (left, right string, err error) {
	if a.value == stdinMarker && b.value == stdinMarker {
		all, err := a.read(stdin, maxInputSize...)
		if err != nil {
			return "", "", err
		}
		var records []string
		for _, line := range strings.Split(all, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				records = append(records, line)
			}
		}
		if len(records) != 2 {
			return "", "", fmt.Errorf("%w: \"- -\" needs exactly two newline-separated payloads on stdin, got %d",
				lens.ErrInvalidArgument, len(records))
		}
		return records[0], records[1], nil
	}
	if left, err = a.read(stdin, maxInputSize...); err != nil {
		return "", "", fmt.Errorf("reading first value: %w", err)
	}
	if right, err = b.read(stdin, maxInputSize...); err != nil {
		return "", "", fmt.Errorf("reading second value: %w", err)
	}
	return left, right, nil
}

// readOperand resolves a diff operand: "-" for stdin, "@path" to force a file,
// then an existing file path, and otherwise base64 XDR.
func readOperand(arg string, stdin io.Reader, maxInputSize ...int64) (string, error) {
	limit := inputSizeLimit(maxInputSize)
	if arg == stdinMarker {
		b, err := readAllLimited(stdin, limit)
		if err != nil {
			return "", fmt.Errorf("reading stdin: %w", err)
		}
		return strings.TrimSpace(string(b)), nil
	}
	if path, ok := strings.CutPrefix(arg, "@"); ok {
		f, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("reading %s: %w", path, err)
		}
		defer f.Close()
		b, err := readAllLimited(f, limit)
		if err != nil {
			return "", fmt.Errorf("reading %s: %w", path, err)
		}
		return strings.TrimSpace(string(b)), nil
	}
	// Prefer an existing file, so a path is never mistaken for base64.
	if info, err := os.Stat(arg); err == nil && !info.IsDir() {
		f, err := os.Open(arg)
		if err != nil {
			return "", fmt.Errorf("reading %s: %w", arg, err)
		}
		defer f.Close()
		b, err := readAllLimited(f, limit)
		if err != nil {
			return "", fmt.Errorf("reading %s: %w", arg, err)
		}
		return strings.TrimSpace(string(b)), nil
	}
	if int64(len(arg)) > limit {
		return "", fmt.Errorf("input exceeds maximum size of %d bytes", limit)
	}
	return strings.TrimSpace(arg), nil
}
