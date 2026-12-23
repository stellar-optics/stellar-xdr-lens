package cli

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/hex"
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

func newDecodeCmd(g *globalFlags, stdout io.Writer, stdin io.Reader) *cobra.Command {
	var (
		asJSON        bool
		asYAML        bool
		isHex         bool
		isMulti       bool
		inspectWASM   bool
		asSummary     bool
		asTxRep       bool
		asCSV         bool
		csvRaw        bool
		interactive   bool
		specPath      string
		formatName    string
		network       string
		typeName      string
		maxDepth      int
		showTypes     bool
		annotate      bool
		listCands     bool
		detectAll     bool
		compactOut    bool
		stream        bool
		canonical     bool
		validateOnly  bool
		batchPattern  string
		outputDir     string
		selectPath    string
		rawOutput     bool
		rawFormat     string
		accountFilter string
		opTypeFilter  string
		fieldsExpr    string
		columnsExpr   string
	)

	cmd := &cobra.Command{
		Use:   "decode [base64]",
		Short: "Decode XDR and print it as a tree, JSON, summary, txrep, or CSV",
		Long: `Decode base64-encoded XDR.

The XDR type is detected automatically by trying each known type and keeping
the ones that decode cleanly. Detection is reliable for transaction-sized
payloads, but short values are genuinely ambiguous — an empty Memo and a
native Asset are both "AAAAAA==" — so use --type when you need certainty and
--candidates to see what else matched.

Use --summary for single-line output suited for grep and shell pipelines.
Use --txrep for SEP-0011 human-readable representation of transaction envelopes.
Use --csv for a flat, RFC 4180 row of the high-level transaction fields, which
is what batch exports concatenate (see pkg/lens/format for the batch API).
Use --spec to supply a contract WASM, or the JSON spec export printed by
'stellar contract info interface --output json', so Soroban values render with
the contract's struct field names, union cases and enum variants; values the
spec does not describe keep their wire shape.
Use --validate-only to check syntax without building or rendering the tree,
which is the fast path for ingestion pipelines.
Use --interactive (or 'lens explore') for an interactive terminal tree viewer.`,
		Example: `  lens decode "$XDR"
  lens decode --hex "$HEX"
  lens decode --multi -f envelopes.txt
  lens decode --multi --type TransactionEnvelope < archive.xdr
  lens decode --yaml "$XDR"
  lens decode --wasm "$WASM_OR_ENVELOPE"
  lens decode --json "$XDR" | jq '.value.V1.Tx.Fee'
  lens decode --summary "$XDR"
  lens decode --txrep "$XDR"
  lens decode --csv "$XDR" >> envelopes.csv
  lens decode --format latex "$XDR" > table.tex
  lens decode --format dot "$XDR" | dot -Tsvg > graph.svg
  lens decode --spec contract.wasm "$XDR"
  lens decode --spec contract.json --type ScVal "$SCVAL"
  lens decode --interactive "$XDR"
  lens decode --type TransactionResult "$XDR"
  lens decode --candidates "AAAAAA=="
  lens decode --stream --file records.xdr
  lens decode --canonical "$XDR"
  lens decode --validate-only "$XDR"
  echo "$XDR" | lens decode --validate-only -q || exit 1
  echo "$XDR" | lens decode --depth 3`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if validateOnly && interactive {
				return fmt.Errorf("%w: --validate-only cannot be combined with --interactive", lens.ErrInvalidArgument)
			}
			if outputDir != "" {
				if g.output != "" && g.output != stdinMarker {
					return fmt.Errorf("%w: --output-dir cannot be combined with --output", lens.ErrInvalidArgument)
				}
				if interactive {
					return fmt.Errorf("%w: --output-dir cannot be combined with --interactive", lens.ErrInvalidArgument)
				}
			}

			var dirSink *DirectoryOutputSink
			if outputDir != "" {
				dirSink = NewDirectoryOutputSink(outputDir, resolveOutputExt(asJSON, asYAML, asSummary, asTxRep, asCSV, formatName))
			}

			if batchPattern != "" {
				if stream || isMulti {
					return fmt.Errorf("%w: --batch cannot be combined with --stream or --multi", lens.ErrInvalidArgument)
				}
				if interactive {
					return fmt.Errorf("%w: --batch cannot be combined with --interactive", lens.ErrInvalidArgument)
				}
				if g.file != "" {
					return fmt.Errorf("%w: --batch reads files itself; do not also pass --file", lens.ErrInvalidArgument)
				}
				if firstArg(args) != "" {
					return fmt.Errorf("%w: --batch takes its own file pattern or directory; do not also pass a payload", lens.ErrInvalidArgument)
				}
			}

			if stream {
				return runStream(stdout, g, firstArg(args), stdin, typeName, formatName, fieldsExpr, columnsExpr, asJSON, compactOut, annotate, maxDepth, showTypes, canonical, explorerBaseURL(network))
			}

			if isMulti && outputDir == "" {
				var r io.Reader
				if g.file != "" {
					f, err := os.Open(g.file)
					if err != nil {
						return fmt.Errorf("opening %s: %w", g.file, err)
					}
					defer f.Close()
					r = f
				} else if firstArg(args) != "" && firstArg(args) != stdinMarker {
					r = strings.NewReader(firstArg(args))
				} else {
					r = stdin
				}

				return runMultiStream(r, stdout, g, typeName, formatName, fieldsExpr, columnsExpr, isHex, asJSON, asYAML, compactOut, annotate, maxDepth, showTypes, explorerBaseURL(network))
			}

			if formatName == "table" && batchPattern == "" && !listCands && !inspectWASM && selectPath == "" && !rawOutput && !interactive {
				return runTableInput(stdout, firstArg(args), g.file, stdin, typeName, isHex, columnsExpr)
			}

			// Helper to check if output format is tree (default)
			isTreeFormat := !asJSON && formatName != "json" && !asYAML && formatName != "yaml" && !asCSV && formatName != "csv" && !asTxRep && formatName != "txrep" && !asSummary && formatName != "summary" && formatName != "html" && formatName != "html-interactive" && formatName != "mermaid" && formatName != "junit" && formatName != "table"

			render := func(w io.Writer, payload string) (string, error) {
				if isHex || strings.HasPrefix(payload, "0x") || strings.HasPrefix(payload, "0X") {
					b64, convErr := lens.HexToBase64(payload)
					if convErr == nil {
						payload = b64
					} else if isHex {
						return "", fmt.Errorf("decoding hex input: %w", convErr)
					}
				}

				if validateOnly {
					result, valErr := lens.Validate(payload, typeName)
					if valErr != nil {
						return "", valErr
					}
					if canonical {
						raw, decErr := base64.StdEncoding.DecodeString(payload)
						if decErr != nil {
							return "", fmt.Errorf("decoding base64: %w", decErr)
						}
						if typeName != "" {
							if err := lens.ValidateTypeCanonicalXDR(raw, typeName); err != nil {
								return "", fmt.Errorf("canonical validation failed: %w", err)
							}
						} else if err := lens.ValidateCanonicalXDR(raw); err != nil {
							return "", fmt.Errorf("canonical validation failed: %w", err)
						}
					}
					if _, err := fmt.Fprintf(w, "valid XDR: %s (%d bytes)\n", result.Type, result.Bytes); err != nil {
						return "", err
					}
					return result.Type, nil
				}

				if canonical {
					raw, decErr := base64.StdEncoding.DecodeString(payload)
					if decErr != nil {
						return "", fmt.Errorf("decoding base64: %w", decErr)
					}
					if typeName != "" {
						if err := lens.ValidateTypeCanonicalXDR(raw, typeName); err != nil {
							return "", fmt.Errorf("canonical validation failed: %w", err)
						}
					} else {
						if err := lens.ValidateCanonicalXDR(raw); err != nil {
							return "", fmt.Errorf("canonical validation failed: %w", err)
						}
					}
				}

				if detectAll {
					return "detect-all", runDetectAll(w, payload)
				}

				if listCands {
					return "candidates", runCandidates(w, payload)
				}

				value, err := decodeValue(payload, typeName)
				if err != nil {
					if inspectWASM {
						// Attempt direct WASM decode from payload
						return "wasm", runDirectWASM(w, payload, asJSON)
					}
					return "", err
				}

				if inspectWASM {
					return value.Type, runInspectWASM(w, value, payload, asJSON)
				}

				// Apply --select / --query path selection
				var selectedNode *lens.Node
				if selectPath != "" {
					selectedNode = value.Node.QueryPath(selectPath)
					if selectedNode == nil {
						return "", fmt.Errorf("path %q not found in decoded tree", selectPath)
					}
					// Create a new value with just the selected node
					value = &lens.Value{
						Type: value.Type,
						Node: selectedNode,
						Raw:  value.Raw,
					}
				}

				// Handle --raw output (must come before scalar node check)
				if rawOutput {
					return value.Type, handleRawOutput(w, value, selectedNode, rawFormat)
				}

				// If a scalar node was selected and we're using tree format, print it directly
				if selectPath != "" && value.Node.Kind == lens.KindScalar && isTreeFormat {
					palette, err := paletteForOutput(w, g.color)
					if err != nil {
						return "", err
					}
					return value.Type, writeScalarNode(w, value.Node, palette)
				}

				// Apply --account filter
				if accountFilter != "" {
					value.Node = lens.FilterByAccount(value.Node, accountFilter)
					if value.Node == nil || (value.Node.Kind == lens.KindStruct && len(value.Node.Children) == 0) {
						return "", fmt.Errorf("no nodes found matching account %q", accountFilter)
					}
				}

				// Apply --op-type filter
				if opTypeFilter != "" {
					value.Node = lens.FilterByOpType(value.Node, opTypeFilter)
					if value.Node == nil || (value.Node.Kind == lens.KindStruct && len(value.Node.Children) == 0) {
						return "", fmt.Errorf("no operations found matching type %q", opTypeFilter)
					}
				}

				if specPath != "" {
					spec, err := lens.LoadContractSpecFile(specPath)
					if err != nil {
						return "", fmt.Errorf("loading contract spec: %w", err)
					}
					spec.ApplyToValue(value)
				}

				if interactive {
					palette, err := paletteForOutput(w, g.color)
					if err != nil {
						return "", err
					}
					tui := NewTUITree(value, stdin, w, palette)
					return value.Type, tui.Run()
				}

				if asYAML {
					yamlBytes, err := lens.ValueToYAML(value, annotate)
					if err != nil {
						return "", fmt.Errorf("formatting YAML: %w", err)
					}
					_, err = w.Write(yamlBytes)
					return value.Type, err
				}

				if formatName == "html" {
					if asSummary {
						s, err := lens.Explain(value)
						if err != nil {
							return "", fmt.Errorf("explaining value: %w", err)
						}
						return value.Type, format.NewHTMLFormatter().FormatSummary(w, s)
					}
					return value.Type, format.NewHTMLFormatter().Format(w, value)
				}

				if formatName == "yaml" {
					f := format.NewYAMLFormatter(format.WithYAMLAnnotations(annotate))
					return f.Format(w, value)
				}

				if asSummary || formatName == "summary" {
					palette, err := paletteForOutput(w, g.color)
					if err != nil {
						return "", err
					}
					f := format.NewCompactFormatter(
						format.WithCompactPalette(palette),
					)
					return value.Type, f.Format(w, value)
				}

				if asTxRep || formatName == "txrep" {
					palette, err := paletteForOutput(w, g.color)
					if err != nil {
						return "", err
					}
					f := format.NewTxRepFormatter(
						format.WithTxRepPalette(palette),
						format.WithTxRepNetwork(network),
					)
					return value.Type, f.Format(w, value)
				}

				if asCSV || formatName == "csv" {
					return value.Type, format.NewCSVFormatter(format.WithCSVRaw(csvRaw)).Format(w, value)
				}

				if formatName == "table" {
					f := format.NewTableFormatter(format.WithTableColumnsExpr(columnsExpr))
					return f.Format(w, value)
				}

				if formatName == "html" {
					return value.Type, format.NewHTMLFormatter().Format(w, value)
				}

				if formatName == "html-interactive" {
					return format.NewInteractiveHTMLFormatter().Format(w, value)
				}

				if formatName == "mermaid" {
					return value.Type, format.NewMermaidFormatter().Format(w, value)
				}

				if formatName == "junit" {
					return value.Type, format.NewJUnitFormatter().Format(w, value)
				}

				if formatName == "latex" {
					return value.Type, format.NewLaTeXFormatter().Format(w, value)
				}

				if formatName == "dot" {
					return value.Type, format.NewDOTFormatter().Format(w, value)
				}

				if asJSON || formatName == "json" {
					indent := "  "
					if compactOut {
						indent = ""
					}
					f := format.NewJSONFormatter(
						format.WithIndent(indent),
						format.WithAnnotations(annotate),
						format.WithFieldExpr(fieldsExpr),
					)
					return value.Type, f.Format(w, value)
				}

				palette, err := paletteForOutput(w, g.color)
				if err != nil {
					return "", err
				}
				f := format.NewTreeFormatter(
					format.WithPalette(palette),
					format.WithMaxDepth(maxDepth),
					format.WithTypeNames(showTypes),
					format.WithHyperlinks(explorerBaseURL(network)),
				)
				return value.Type, f.Format(w, value)
			}

			if outputDir != "" {
				sink := NewDirectoryOutputSink(outputDir,
					outputExtension(asJSON, asYAML, asCSV, asTxRep, asSummary, formatName))
				emit := func(index int, payload string) error {
					var buf bytes.Buffer
					typName, err := render(&buf, payload)
					if err != nil {
						return err
					}
					data := buf.Bytes()
					if g.redactAddresses {
						data = []byte(lens.RedactAddresses(string(data)))
					}
					path, err := sink.WriteElement(index, typName, data)
					if err != nil {
						return err
					}
					_, err = fmt.Fprintf(stdout, "wrote %s\n", path)
					return err
				}
				switch {
				case batchPattern != "":
					return runBatchDecode(stdout, batchPattern, sink, render)
				case isMulti:
					return runMultiToDir(g, firstArg(args), stdin, typeName, isHex, emit)
				case stream:
					// Stream records are raw bytes, which emit receives as base64.
					isHex = false
					return runStreamToDir(g, firstArg(args), stdin, emit)
				default:
					payload, err := resolveInput(firstArg(args), g.file, stdin)
					if err != nil {
						return err
					}
					return emit(0, payload)
				}
			}

			if batchPattern != "" {
				return runBatchDecode(stdout, batchPattern, dirSink, render)
			}

			payload, err := resolveInput(firstArg(args), g.file, stdin)
			if err != nil {
				return err
			}
			if dirSink != nil {
				var buf bytes.Buffer
				decodedType, err := render(&buf, payload)
				if err != nil {
					return err
				}
				_, err = dirSink.WriteElement(0, decodedType, buf.Bytes())
				return err
			}
			_, err = render(stdout, payload)
			return err
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "emit stable JSON instead of a tree")
	cmd.Flags().BoolVar(&asYAML, "yaml", false, "emit formatted YAML instead of a tree")
	cmd.Flags().BoolVar(&isHex, "hex", false, "parse input as hexadecimal XDR instead of base64")
	cmd.Flags().BoolVar(&isMulti, "multi", false, "decode newline-separated payloads or raw concatenated XDR frames")
	cmd.Flags().BoolVar(&inspectWASM, "wasm", false, "extract and inspect embedded WebAssembly bytecode")
	cmd.Flags().BoolVar(&compactOut, "compact", false, "with --json, emit a single line")
	cmd.Flags().BoolVar(&asSummary, "summary", false, "emit a terse single-line summary suitable for grep and pipelines")
	cmd.Flags().BoolVar(&asTxRep, "txrep", false, "emit SEP-0011 TxRep format for transaction envelopes")
	cmd.Flags().BoolVar(&csvRaw, "csv-raw", false, "with --csv, do not escape cells that spreadsheets would run as formulas")
	cmd.Flags().BoolVar(&asCSV, "csv", false, "emit a flat CSV row of the high-level transaction fields")
	cmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "explore the decoded tree interactively")
	cmd.Flags().StringVar(&specPath, "spec", "", "path to contract WASM or ScSpecEntry file for spec-aware decoding")
	cmd.Flags().StringVar(&formatName, "format", "", `output format: "tree", "json", "yaml", "summary", "txrep", "csv", "table", "html", "html-interactive", "mermaid", or "junit"`)
	cmd.Flags().StringVar(&fieldsExpr, "fields", "", `comma-separated field paths to select for JSON output (e.g., "Tx.Operations[*].Body.Type,Tx.Fee")`)
	cmd.Flags().StringVar(&columnsExpr, "columns", "", `comma-separated columns for table format (e.g., "type,source,fee,ops,memo")`)
	cmd.Flags().StringVar(&network, "network", "",
		`network name or passphrase: "mainnet/public/pubnet", "testnet", "futurenet", "local/standalone"`)
	cmd.Flags().StringVarP(&typeName, "type", "t", "",
		"decode as this XDR type instead of detecting it (see `lens types`)")
	cmd.Flags().IntVar(&maxDepth, "depth", 0, "limit tree depth (0 means unlimited)")
	cmd.Flags().BoolVar(&showTypes, "show-types", false, "annotate tree nodes with their XDR type")
	cmd.Flags().BoolVar(&listCands, "candidates", false,
		"list every XDR type the input decodes as, best first")
	cmd.Flags().BoolVar(&detectAll, "detect-all", false,
		"list every matching XDR type with its score, priority and node count")
	cmd.Flags().BoolVar(&stream, "stream", false, "stream and decode framed XDR chunks (RFC 5531 or length-prefixed)")
	cmd.Flags().BoolVar(&canonical, "canonical", false, "verify that input adheres strictly to canonical XDR serialization")
	cmd.Flags().BoolVar(&validateOnly, "validate-only", false,
		"check that the payload is valid XDR without building or rendering the tree")
	cmd.Flags().StringVar(&batchPattern, "batch", "",
		"decode every file in a directory or matching a glob pattern, with per-file headers and a failure summary")
	cmd.Flags().StringVar(&outputDir, "output-dir", "",
		"write each decoded element (--batch file, --multi record or --stream chunk) to <dir>/<index>_<type>.<format> instead of stdout")
	cmd.Flags().StringVar(&selectPath, "select", "", "select a subtree by dotted path (e.g., Tx.Fee, Signatures[0].Hint)")
	cmd.Flags().StringVar(&selectPath, "query", "", "alias for --select")
	cmd.Flags().BoolVar(&rawOutput, "raw", false, "emit raw bytes or base64 of the selected node (requires --select)")
	cmd.Flags().StringVar(&rawFormat, "raw-format", "auto", `raw output format: "auto", "base64", "hex", or "raw" (raw bytes)`)
	cmd.Flags().StringVar(&accountFilter, "account", "", "filter tree to only show nodes involving this account strkey (G...)")
	cmd.Flags().StringVar(&opTypeFilter, "op-type", "", "filter operations by type (e.g., payment, invoke_host_function)")

	return cmd
}

func resolveOutputExt(asJSON, asYAML, asSummary, asTxRep, asCSV bool, formatName string) string {
	switch {
	case asYAML:
		return "yaml"
	case asSummary || formatName == "summary":
		return "summary"
	case asTxRep || formatName == "txrep":
		return "txrep"
	case asCSV || formatName == "csv":
		return "csv"
	case formatName == "html":
		return "html"
	case formatName == "mermaid":
		return "mermaid"
	case formatName == "junit":
		return "junit"
	case asJSON || formatName == "json":
		return "json"
	default:
		return "txt"
	}
}

func newExploreCmd(g *globalFlags, stdout io.Writer, stdin io.Reader) *cobra.Command {
	var (
		typeName string
		specPath string
	)

	cmd := &cobra.Command{
		Use:     "explore [base64]",
		Aliases: []string{"tui"},
		Short:   "Interactively explore an XDR structure as an expandable tree",
		Long: `Interactively explore an XDR structure in an expandable terminal tree viewer.

Use arrow keys or j/k to navigate, Enter or Space to toggle node expansion,
'e' to expand all, 'c' to collapse all, and 'q' to quit.`,
		Example: `  lens explore "$XDR"
  lens tui --file tx.env.txt
  lens explore --spec contract.wasm "$XDR"`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			payload, err := resolveInput(firstArg(args), g.file, stdin)
			if err != nil {
				return err
			}

			value, err := decodeValue(payload, typeName)
			if err != nil {
				return err
			}

			if specPath != "" {
				spec, err := lens.LoadContractSpecFile(specPath)
				if err != nil {
					return fmt.Errorf("loading contract spec: %w", err)
				}
				spec.ApplyToValue(value)
			}

			palette, err := paletteForOutput(stdout, g.color)
			if err != nil {
				return err
			}
			tui := NewTUITree(value, stdin, stdout, palette)
			return tui.Run()
		},
	}

	cmd.Flags().StringVarP(&typeName, "type", "t", "",
		"decode as this XDR type instead of detecting it")
	cmd.Flags().StringVar(&specPath, "spec", "",
		"path to a contract WASM, JSON spec export or ScSpecEntry file for spec-aware decoding")

	return cmd
}

// openRecordSource picks the reader for --multi and --stream: --file, then the
// positional payload, then stdin. The returned function releases the source.
func openRecordSource(g *globalFlags, arg string, stdin io.Reader) (io.Reader, func(), error) {
	switch {
	case g.file != "":
		f, err := os.Open(g.file)
		if err != nil {
			return nil, nil, fmt.Errorf("opening %s: %w", g.file, err)
		}
		return f, func() { _ = f.Close() }, nil
	case arg != "" && arg != stdinMarker:
		return strings.NewReader(arg), func() {}, nil
	default:
		return stdin, func() {}, nil
	}
}

// runMultiToDir hands every record of a --multi source to emit, which writes
// it to the --output-dir directory. The record's own text is passed on, so
// --hex and 0x prefixes behave exactly as they do for a single payload.
func runMultiToDir(g *globalFlags, arg string, stdin io.Reader, typeName string, isHex bool, emit func(index int, payload string) error) error {
	r, release, err := openRecordSource(g, arg, stdin)
	if err != nil {
		return err
	}
	defer release()

	opts := []lens.MultiStreamOption{
		lens.WithMultiStreamHex(isHex),
		lens.WithMultiStreamStopOnError(true),
	}
	if typeName != "" {
		opts = append(opts, lens.WithMultiStreamType(typeName))
	}
	records, err := lens.NewMultiStreamDecoder(r, opts...).DecodeAll()
	if err != nil {
		return err
	}
	for _, rec := range records {
		if err := emit(rec.Index, rec.RawLine); err != nil {
			return fmt.Errorf("record %d (line %d): %w", rec.Index, rec.LineNumber, err)
		}
	}
	return nil
}

// runStreamToDir hands every framed chunk of a --stream source to emit as
// base64, which writes it to the --output-dir directory.
func runStreamToDir(g *globalFlags, arg string, stdin io.Reader, emit func(index int, payload string) error) error {
	r, release, err := openRecordSource(g, arg, stdin)
	if err != nil {
		return err
	}
	defer release()

	parser := lens.NewStreamParser(r)
	for {
		raw, err := parser.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		index := int(parser.ChunkIndex() - 1)
		if err := emit(index, base64.StdEncoding.EncodeToString(raw)); err != nil {
			return fmt.Errorf("chunk [%d]: %w", index, err)
		}
	}
}

// runBatchDecode processes files sequentially, buffering each file's output so
// a failure cannot leave a half-written report under a filename header. Every
// file gets a header; failures are listed both in place and in an aggregated
// summary returned as an error. When dirSink is non-nil, each decoded element
// is written to its own file inside the target directory.
func runBatchDecode(stdout io.Writer, pattern string, dirSink *DirectoryOutputSink, render func(io.Writer, string) (string, error)) error {
	files, err := resolveBatchFiles(pattern)
	if err != nil {
		return err
	}
	if dirSink != nil {
		if err := dirSink.EnsureDir(); err != nil {
			return err
		}
	}

	failures := make([]batchFailure, 0)
	succeeded := 0
	for i, path := range files {
		if dirSink == nil {
			if _, err := fmt.Fprintf(stdout, "=== %s ===\n", path); err != nil {
				return fmt.Errorf("writing batch header: %w", err)
			}
		}

		data, readErr := os.ReadFile(path)
		payload := strings.TrimSpace(string(data))
		if readErr == nil && payload == "" {
			readErr = fmt.Errorf("file is empty")
		}
		if readErr != nil {
			failures = append(failures, batchFailure{path: path, err: readErr})
			if _, err := fmt.Fprintf(stdout, "error: %v\n\n", readErr); err != nil {
				return fmt.Errorf("writing batch error: %w", err)
			}
			continue
		}

		var buf bytes.Buffer
		decodedType, err := render(&buf, payload)
		if err != nil {
			failures = append(failures, batchFailure{path: path, err: err})
			if _, err := fmt.Fprintf(stdout, "error: %v\n\n", err); err != nil {
				return fmt.Errorf("writing batch error: %w", err)
			}
			continue
		}

		body := buf.Bytes()
		if dirSink != nil {
			path, err := dirSink.WriteElement(i, decodedType, body)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintln(stdout, path); err != nil {
				return fmt.Errorf("writing output path: %w", err)
			}
			succeeded++
			continue
		}

		if _, err := stdout.Write(body); err != nil {
			return fmt.Errorf("writing batch output: %w", err)
		}
		if len(body) > 0 && body[len(body)-1] != '\n' {
			if _, err := fmt.Fprintln(stdout); err != nil {
				return fmt.Errorf("writing batch output: %w", err)
			}
		}
		if _, err := fmt.Fprintln(stdout); err != nil {
			return fmt.Errorf("writing batch output: %w", err)
		}
		succeeded++
	}

	if len(failures) > 0 {
		if _, err := fmt.Fprintf(stdout, "Batch summary: %d file(s) processed, %d succeeded, %d failed\n",
			len(files), succeeded, len(failures)); err != nil {
			return fmt.Errorf("writing batch summary: %w", err)
		}
		for _, failure := range failures {
			if _, err := fmt.Fprintf(stdout, "  %s: %v\n", failure.path, failure.err); err != nil {
				return fmt.Errorf("writing batch summary: %w", err)
			}
		}
		return newBatchError(len(files), failures)
	}
	if _, err := fmt.Fprintf(stdout, "Batch summary: %d file(s) processed, all succeeded\n", len(files)); err != nil {
		return fmt.Errorf("writing batch summary: %w", err)
	}
	return nil
}

func runStream(stdout io.Writer, g *globalFlags, arg string, stdin io.Reader, typeName, formatName, fieldsExpr, columnsExpr string, asJSON, compactOut, annotate bool, maxDepth int, showTypes, canonical bool, hyperlinks string) error {
	var r io.Reader
	if g.file != "" {
		f, err := os.Open(g.file)
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
	} else if arg != "" && arg != stdinMarker {
		r = strings.NewReader(arg)
	} else {
		r = stdin
	}

	if dirSink != nil {
		if err := dirSink.EnsureDir(); err != nil {
			return err
		}
	}

	parser := lens.NewStreamParser(r)
	var tableValues []*lens.Value
	for {
		raw, err := parser.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				if formatName == "table" {
					f := format.NewTableFormatter(format.WithTableColumnsExpr(columnsExpr))
					return f.FormatAll(stdout, tableValues)
				}
				return nil
			}
			return err
		}

		idx := int(parser.ChunkIndex() - 1)
		if canonical {
			if typeName != "" {
				if err := lens.ValidateTypeCanonicalXDR(raw, typeName); err != nil {
					return fmt.Errorf("chunk [%d] canonical error: %w", idx, err)
				}
			} else {
				if err := lens.ValidateCanonicalXDR(raw); err != nil {
					return fmt.Errorf("chunk [%d] canonical error: %w", idx, err)
				}
			}
		}

		b64 := base64.StdEncoding.EncodeToString(raw)
		val, err := decodeValue(b64, typeName)
		if err != nil {
			return fmt.Errorf("chunk [%d]: %w", idx, err)
		}

		var buf bytes.Buffer
		target := stdout
		if dirSink != nil {
			target = &buf
		}

		if formatName == "table" {
			tableValues = append(tableValues, val)
			continue
		}

		if formatName == "yaml" {
			if parser.ChunkIndex() > 1 {
				if _, err := fmt.Fprintln(stdout, "---"); err != nil {
					return err
				}
			}
			f := format.NewYAMLFormatter(format.WithYAMLAnnotations(annotate))
			if err := f.Format(stdout, val); err != nil {
				return err
			}
			continue
		}

		if asJSON || formatName == "json" {
			indent := "  "
			if compactOut {
				indent = ""
			}
			f := format.NewJSONFormatter(
				format.WithIndent(indent),
				format.WithAnnotations(annotate),
				format.WithFieldExpr(fieldsExpr),
			)
			if err := f.Format(target, val); err != nil {
				return err
			}
		} else {
			f := format.NewTreeFormatter(
				format.WithPalette(format.PaletteFor(target, g.color)),
				format.WithMaxDepth(maxDepth),
				format.WithTypeNames(showTypes),
			)
			if err := f.Format(target, val); err != nil {
				return err
			}
		}

		if dirSink != nil {
			if _, err := dirSink.WriteElement(idx, val.Type, buf.Bytes()); err != nil {
				return err
			}
		}
	}
}

// looksLikeRawXDR reports whether data is binary rather than text lines, so
// --multi can choose between concatenated raw frames and newline-delimited
// base64 or hex payloads.
func looksLikeRawXDR(data []byte) bool {
	for _, b := range data {
		if b == '\n' || b == '\r' || b == '\t' {
			continue
		}
		if b < 0x20 || b > 0x7e {
			return true
		}
	}
	return false
}

// decodeValue decodes a payload, honouring an explicit type when given.
func decodeValue(payload, typeName string) (*lens.Value, error) {
	if typeName != "" {
		v, err := lens.DecodeAs(payload, typeName)
		if err != nil {
			return nil, err
		}
		return v, nil
	}
	v, err := lens.Decode(payload)
	if err != nil {
		return nil, err
	}
	return v, nil
}

// runMultiStream decodes and formats multiple concatenated records.
func runMultiStream(r io.Reader, stdout io.Writer, g *globalFlags, typeName, formatName, fieldsExpr, columnsExpr string, isHex, asJSON, asYAML, compactOut, annotate bool, maxDepth int, showTypes bool, hyperlinks string) error {
	opts := []lens.MultiStreamOption{
		lens.WithMultiStreamHex(isHex),
		lens.WithMultiStreamStopOnError(true),
	}
	if len(data) == 0 {
		return lens.ErrEmptyInput
	}

	var records []*lens.MultiStreamRecord
	if looksLikeRawXDR(data) {
		values, decErr := lens.DecodeMulti(string(data), typeName)
		if decErr != nil {
			return decErr
		}
		records = make([]*lens.MultiStreamRecord, len(values))
		for i, v := range values {
			records[i] = &lens.MultiStreamRecord{Index: i, Value: v}
		}
	} else {
		opts := []lens.MultiStreamOption{
			lens.WithMultiStreamHex(isHex),
			lens.WithMultiStreamStopOnError(true),
		}
		if typeName != "" {
			opts = append(opts, lens.WithMultiStreamType(typeName))
		}
		decoder := lens.NewMultiStreamDecoder(bytes.NewReader(data), opts...)
		records, err = decoder.DecodeAll()
		if err != nil {
			return err
		}
	}

	if dirSink != nil {
		if err := dirSink.EnsureDir(); err != nil {
			return err
		}
		for _, rec := range records {
			var buf bytes.Buffer
			switch {
			case asYAML:
				y, err := lens.ValueToYAML(rec.Value, annotate)
				if err != nil {
					return err
				}
				if _, err := buf.Write(y); err != nil {
					return err
				}
			case asJSON:
				indent := "  "
				if compactOut {
					indent = ""
				}
				f := format.NewJSONFormatter(format.WithIndent(indent), format.WithAnnotations(annotate))
				if err := f.Format(&buf, rec.Value); err != nil {
					return err
				}
			default:
				tf := format.NewTreeFormatter(
					format.WithPalette(format.PaletteFor(&buf, g.color)),
					format.WithMaxDepth(maxDepth),
					format.WithTypeNames(showTypes),
				)
				if err := tf.Format(&buf, rec.Value); err != nil {
					return err
				}
			}
			if _, err := dirSink.WriteElement(rec.Index, rec.Value.Type, buf.Bytes()); err != nil {
				return err
			}
		}
		return nil
	}

	if formatName == "table" {
		values := make([]*lens.Value, 0, len(records))
		for _, rec := range records {
			values = append(values, rec.Value)
		}
		f := format.NewTableFormatter(format.WithTableColumnsExpr(columnsExpr))
		return f.FormatAll(stdout, values)
	}

	if formatName == "yaml" {
		values := make([]*lens.Value, 0, len(records))
		for _, rec := range records {
			values = append(values, rec.Value)
		}
		f := format.NewYAMLFormatter(format.WithYAMLAnnotations(annotate))
		return f.FormatAll(stdout, values)
	}

	if asYAML {
		for i, rec := range records {
			if i > 0 {
				if _, err := fmt.Fprintln(stdout, "---"); err != nil {
					return err
				}
			}
			y, err := lens.ValueToYAML(rec.Value, annotate)
			if err != nil {
				return err
			}
			if _, err := stdout.Write(y); err != nil {
				return err
			}
		}
		return nil
	}

	if asJSON || formatName == "json" {
		if compactOut || fieldsExpr != "" {
			// NDJSON emission
			for _, rec := range records {
				var buf bytes.Buffer
				f := format.NewJSONFormatter(
					format.WithIndent(""),
					format.WithAnnotations(annotate),
					format.WithFieldExpr(fieldsExpr),
				)
				if err := f.Format(&buf, rec.Value); err != nil {
					return err
				}
				if _, err := fmt.Fprintf(stdout, "%s\n", strings.TrimSpace(buf.String())); err != nil {
					return err
				}
			}
			return nil
		}

		type multiJSONItem struct {
			Index      int    `json:"index"`
			LineNumber int    `json:"line_number"`
			Type       string `json:"type"`
			Value      any    `json:"value"`
		}
		items := make([]multiJSONItem, len(records))
		for i, rec := range records {
			items[i] = multiJSONItem{
				Index:      rec.Index,
				LineNumber: rec.LineNumber,
				Type:       rec.Value.Type,
				Value:      lens.NodeToGeneric(rec.Value.Node, annotate),
			}
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(items)
	}

	tf := format.NewTreeFormatter(
		format.WithPalette(format.PaletteFor(stdout, g.color)),
		format.WithMaxDepth(maxDepth),
		format.WithTypeNames(showTypes),
		format.WithHyperlinks(""),
	)

	for _, rec := range records {
		if _, err := fmt.Fprintf(stdout, "=== Record %d (line %d) Type: %s ===\n", rec.Index, rec.LineNumber, rec.Value.Type); err != nil {
			return err
		}
		if err := tf.Format(stdout, rec.Value); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(stdout); err != nil {
			return err
		}
	}

	return nil
}

// runTableInput reads one or more XDR records (plain base64/hex lines or
// NDJSON objects containing an xdr/envelope/result/payload/data field) and
// renders them as an aligned table with one row per decoded value.
func runTableInput(stdout io.Writer, arg, file string, stdin io.Reader, typeName string, isHex bool, columnsExpr string) error {
	var r io.Reader
	if file != "" {
		f, err := os.Open(file)
		if err != nil {
			return fmt.Errorf("opening %s: %w", file, err)
		}
		defer f.Close()
		r = f
	} else if arg != "" && arg != stdinMarker {
		r = strings.NewReader(arg)
	} else {
		r = stdin
	}

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), lens.DefaultMaxRecordBuffer)

	var values []*lens.Value
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}

		payload, rowType := extractTableRecord(line, typeName)
		if isHex || strings.HasPrefix(payload, "0x") || strings.HasPrefix(payload, "0X") {
			if b64, err := lens.HexToBase64(payload); err == nil {
				payload = b64
			} else if isHex {
				return fmt.Errorf("line %d: decoding hex input: %w", lineNum, err)
			}
		}

		val, err := decodeValue(payload, rowType)
		if err != nil {
			return fmt.Errorf("line %d: %w", lineNum, err)
		}
		values = append(values, val)
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("reading input: %w", err)
	}
	if len(values) == 0 {
		return fmt.Errorf("%w: no XDR input provided", lens.ErrInvalidArgument)
	}

	f := format.NewTableFormatter(format.WithTableColumnsExpr(columnsExpr))
	return f.FormatAll(stdout, values)
}

// extractTableRecord extracts an XDR payload and optional type name from an
// NDJSON line (JSON object or JSON string) or returns the raw line directly.
func extractTableRecord(line, defaultType string) (string, string) {
	if strings.HasPrefix(line, "{") {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err == nil {
			rowType := defaultType
			if rowType == "" {
				if t, ok := obj["type"].(string); ok && t != "" {
					rowType = t
				}
			}
			for _, key := range []string{"xdr", "envelope", "result", "payload", "data", "base64", "raw"} {
				if v, ok := obj[key].(string); ok && strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v), rowType
				}
			}
		}
	}
	if strings.HasPrefix(line, "\"") {
		var s string
		if err := json.Unmarshal([]byte(line), &s); err == nil && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s), defaultType
		}
	}
	return line, defaultType
}

// runInspectWASM extracts and disassembles WebAssembly bytecode.
func runInspectWASM(stdout io.Writer, val *lens.Value, payload string, asJSON bool) error {
	wasmBytes, err := lens.ExtractWASMFromXDR(val)
	if err != nil {
		return runDirectWASM(stdout, payload, asJSON)
	}

	mod, err := lens.ParseWASM(wasmBytes)
	if err != nil {
		return fmt.Errorf("parsing extracted WebAssembly: %w", err)
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(mod)
	}

	_, err = fmt.Fprint(stdout, mod.Inspect())
	return err
}

// runDirectWASM attempts to parse a raw/hex/base64 payload directly as WASM.
func runDirectWASM(stdout io.Writer, payload string, asJSON bool) error {
	var wasmBytes []byte
	if lens.IsHexString(payload) {
		b, err := lens.HexToBytes(payload)
		if err == nil {
			wasmBytes = b
		}
	}
	if len(wasmBytes) == 0 {
		b, err := base64.StdEncoding.DecodeString(payload)
		if err == nil {
			wasmBytes = b
		} else {
			wasmBytes = []byte(payload)
		}
	}

	mod, err := lens.ParseWASM(wasmBytes)
	if err != nil {
		return fmt.Errorf("decoding WebAssembly payload: %w", err)
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(mod)
	}

	_, err = fmt.Fprint(stdout, mod.Inspect())
	return err
}

// runCandidates prints every type the payload decodes as, which is the honest
// answer for ambiguous input.
func runCandidates(stdout io.Writer, payload string) error {
	cands, err := lens.Detect(payload)
	if err != nil {
		return err
	}
	for i, c := range cands {
		marker := " "
		if i == 0 {
			marker = "*"
		}
		if _, err := fmt.Fprintf(stdout, "%s %s\n", marker, c.Type); err != nil {
			return fmt.Errorf("writing candidates: %w", err)
		}
	}
	if len(cands) > 1 {
		if _, err := fmt.Fprintf(stdout,
			"\n%d types matched; the starred one is used by default. Use --type to choose.\n",
			len(cands)); err != nil {
			return fmt.Errorf("writing candidates: %w", err)
		}
	}
	return nil
}

// runDetectAll prints every candidate type with the score details that rank
// them, which explains an ambiguous detection instead of hiding it.
func runDetectAll(stdout io.Writer, payload string) error {
	cands, err := lens.DetectAll(payload)
	if err != nil {
		return err
	}
	label := "matches"
	if len(cands) == 1 {
		label = "match"
	}
	if _, err := fmt.Fprintf(stdout, "Candidates (%d %s):\n", len(cands), label); err != nil {
		return fmt.Errorf("writing candidates: %w", err)
	}
	for i, c := range cands {
		if _, err := fmt.Fprintf(stdout, "  %d. %-24s score=%d  (priority=%d, nodes=%d)\n",
			i+1, c.Type, c.Score, c.Priority, c.Nodes); err != nil {
			return fmt.Errorf("writing candidates: %w", err)
		}
	}
	return nil
}

// handleRawOutput emits raw bytes or base64 of the selected node.
func handleRawOutput(w io.Writer, value *lens.Value, selectedNode *lens.Node, rawFormat string) error {
	if selectedNode == nil {
		return fmt.Errorf("--raw requires --select to specify a path")
	}

	var rawBytes []byte
	var err error

	// Extract from the selected node directly
	rawBytes, _, err = lens.ExtractRawBytesFromNode(selectedNode)

	if err != nil || rawBytes == nil {
		return fmt.Errorf("could not extract raw bytes from selected node: %w", err)
	}

	// Determine output format
	switch rawFormat {
	case "auto":
		// Default to base64 for binary data, raw bytes for text
		if isPrintableASCII(rawBytes) {
			_, err = w.Write(rawBytes)
		} else {
			// Default to base64 for non-text
			encoded := base64.StdEncoding.EncodeToString(rawBytes)
			_, err = w.Write([]byte(encoded))
		}
	case "base64":
		encoded := base64.StdEncoding.EncodeToString(rawBytes)
		_, err = w.Write([]byte(encoded))
	case "hex":
		encoded := hex.EncodeToString(rawBytes)
		_, err = w.Write([]byte(encoded))
	case "raw":
		_, err = w.Write(rawBytes)
	default:
		return fmt.Errorf("invalid --raw-format: %q (valid: auto, base64, hex, raw)", rawFormat)
	}

	// Don't add trailing newline in raw mode
	return err
}

func isPrintableASCII(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

// writeScalarNode writes a scalar node directly to the output in tree format.
func writeScalarNode(w io.Writer, n *lens.Node, palette format.Palette) error {
	if n == nil {
		return nil
	}
	// For a selected scalar, just print its value with its note if available
	var output string
	if n.Value != nil {
		output = fmt.Sprintf("%v", n.Value)
	}
	if n.Note != "" {
		if output != "" {
			output += " (" + n.Note + ")"
		} else {
			output = n.Note
		}
	}
	if output == "" {
		output = "<empty>"
	}
	_, err := fmt.Fprintf(w, "%s%s\n", palette.Key, output)
	return err
}

func newTypesCmd(stdout io.Writer) *cobra.Command {
	var asJSON bool
	var category string

	cmd := &cobra.Command{
		Use:   "types",
		Short: "List the XDR types lens can decode",
		Long: `List every XDR type lens can decode.

With --json the command emits the introspection index: the name, category,
one-line description, detection priority and minimum encoded size of each type.
The shape is stable and intended for scripts.

Use --category to filter by one of the well-known category names:
  transaction, ledger, history, overlay, consensus, soroban,
  state-archival, ledger-entry, primitive`,
		Example: `  lens types
  lens types --json | jq '.[] | select(.category == "overlay") | .name'
  lens types --category soroban
  lens types --category transaction --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if category != "" {
				infos := lens.TypesByCategory(category)
				if len(infos) == 0 {
					return fmt.Errorf("no types found for category %q (known: transaction, ledger, history, overlay, consensus, soroban, state-archival, ledger-entry, primitive)", category)
				}
				if asJSON {
					enc := json.NewEncoder(stdout)
					enc.SetIndent("", "  ")
					if err := enc.Encode(infos); err != nil {
						return fmt.Errorf("encoding type index: %w", err)
					}
					return nil
				}
				names := make([]string, 0, len(infos))
				for _, info := range infos {
					names = append(names, info.Name)
				}
				_, err := fmt.Fprintln(stdout, strings.Join(names, "\n"))
				return err
			}
			if asJSON {
				enc := json.NewEncoder(stdout)
				enc.SetIndent("", "  ")
				if err := enc.Encode(lens.RegistryIndex()); err != nil {
					return fmt.Errorf("encoding type index: %w", err)
				}
				return nil
			}
			_, err := fmt.Fprintln(stdout, strings.Join(lens.TypeNames(), "\n"))
			return err
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "emit the introspection index as JSON")
	cmd.Flags().StringVar(&category, "category", "", "filter to types in this category (e.g. soroban, transaction, overlay)")

	return cmd
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}
