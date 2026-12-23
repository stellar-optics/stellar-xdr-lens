package cli_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/internal/cli"
	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

const lintTestAccount = "GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ"

func lintTestEnvelope(t *testing.T, fee uint32, signed bool) string {
	t.Helper()
	env := xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{
			Tx: xdr.Transaction{
				SourceAccount: xdr.MustMuxedAddress(lintTestAccount),
				Fee:           xdr.Uint32(fee),
				SeqNum:        xdr.SequenceNumber(1),
				Cond:          xdr.Preconditions{Type: xdr.PreconditionTypePrecondNone},
				Memo:          xdr.Memo{Type: xdr.MemoTypeMemoNone},
				Operations: []xdr.Operation{{
					Body: xdr.OperationBody{
						Type:           xdr.OperationTypeBumpSequence,
						BumpSequenceOp: &xdr.BumpSequenceOp{BumpTo: xdr.SequenceNumber(2)},
					},
				}},
				Ext: xdr.TransactionExt{V: 0},
			},
		},
	}
	if signed {
		env.V1.Signatures = []xdr.DecoratedSignature{{
			Hint:      xdr.SignatureHint{1, 2, 3, 4},
			Signature: []byte{0xde, 0xad, 0xbe, 0xef},
		}}
	}
	payload, err := xdr.MarshalBase64(env)
	if err != nil {
		t.Fatalf("MarshalBase64() error = %v", err)
	}
	return payload
}

func TestLintCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		payload     string
		wantCode    int
		wantContain []string
	}{
		{
			name:        "clean envelope",
			payload:     lintTestEnvelope(t, 100, true),
			wantCode:    0,
			wantContain: []string{"no lint issues found"},
		},
		{
			name:        "fee below minimum warns",
			payload:     lintTestEnvelope(t, 50, true),
			wantCode:    2,
			wantContain: []string{"fee-below-minimum", "WARN", "hint:"},
		},
		{
			name:        "zero fee and missing signature are errors",
			payload:     lintTestEnvelope(t, 0, false),
			wantCode:    2,
			wantContain: []string{"zero-fee-bid", "missing-signatures", "ERROR"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stdout, _, err := run(t, "", "lint", tc.payload)
			if code, _ := cli.ExitCode(err); code != tc.wantCode {
				t.Errorf("exit code = %d, want %d (err=%v)", code, tc.wantCode, err)
			}
			for _, want := range tc.wantContain {
				if !strings.Contains(stdout, want) {
					t.Errorf("output does not contain %q:\n%s", want, stdout)
				}
			}
		})
	}
}

func TestLintCommandQuiet(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "lint", "--quiet", lintTestEnvelope(t, 50, true))
	if stdout != "" {
		t.Errorf("--quiet printed output:\n%s", stdout)
	}
	if code, _ := cli.ExitCode(err); code != cli.ExitDiffFound {
		t.Errorf("exit code = %d, want %d", code, cli.ExitDiffFound)
	}
}

func TestLintCommandRejectsNonEnvelope(t *testing.T) {
	t.Parallel()

	_, _, err := run(t, "", "lint", fixture(t, "asset_native"))
	if err == nil {
		t.Fatal("lint accepted an Asset payload")
	}
}

func TestRedactAddressesOutputStreamsToFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "decoded.txt")
	stdout, _, err := run(t, "", "--redact-addresses", "--output", path, "decode", fixture(t, "tx_failed.env"))
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if stdout != "" {
		t.Errorf("--output also wrote to stdout:\n%s", stdout)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading output file: %v", err)
	}
	if strings.Contains(string(data), streamingRedactionAddress) {
		t.Errorf("output file still contains the full address:\n%s", data)
	}
	if !strings.Contains(string(data), "GAPB...WYXZ") {
		t.Errorf("output file does not contain the masked address:\n%s", data)
	}
}

func TestRedactAddressesFlag(t *testing.T) {
	t.Parallel()

	full := "GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ"
	masked := "GAPB...WYXZ"

	tests := []struct {
		name string
		args []string
	}{
		{name: "tree", args: []string{"decode", fixture(t, "tx_failed.env")}},
		{name: "json", args: []string{"decode", "--json", fixture(t, "tx_failed.env")}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stdout, _, err := run(t, "", append([]string{"--redact-addresses"}, tc.args...)...)
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			if strings.Contains(stdout, full) {
				t.Errorf("output still contains the full address:\n%s", stdout)
			}
			if !strings.Contains(stdout, masked) {
				t.Errorf("output does not contain the masked address %q:\n%s", masked, stdout)
			}
		})
	}

	t.Run("disabled by default", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := run(t, "", "decode", fixture(t, "tx_failed.env"))
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if !strings.Contains(stdout, full) {
			t.Errorf("default output lost the plain address:\n%s", stdout)
		}
	})
}

// streamingRedactionAddress is a valid account address used by the streaming
// redaction tests below.
const streamingRedactionAddress = "GAPB7YMUQ6MPQ23PTFDNBZP7HGGTZPI2DT5JJURUOIXNPLGHW2O3WYXZ"

func TestRedactingWriterAddressSplitAcrossWrites(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	w := lens.NewRedactingWriter(&out)
	parts := []string{
		"account=",
		streamingRedactionAddress[:10],
		streamingRedactionAddress[10:30],
		streamingRedactionAddress[30:],
	}
	for _, part := range parts {
		if _, err := w.Write([]byte(part)); err != nil {
			t.Fatalf("Write(%q) error = %v", part, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if strings.Contains(out.String(), streamingRedactionAddress) {
		t.Errorf("output still contains the full address: %s", out.String())
	}
	if want := "account=GAPB...WYXZ"; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
}

func TestRedactingWriterMatchesWholeStringRedaction(t *testing.T) {
	t.Parallel()

	input := strings.Join([]string{
		"source=" + streamingRedactionAddress,
		"contract=CBGSBKYMYO6OMGHQXXNOBRGVUDFUDVC2XLC3SXON5R2SNXILR7XCKKY3",
		"hex=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		"signature=" + strings.Repeat("ab", 64),
		"short=GABC",
		"final=" + streamingRedactionAddress,
	}, "\n")
	want := lens.RedactAddresses(input)
	for _, size := range []int{1, 2, 3, 5, 7, 11, 16, 31, 64, 257, 4096} {
		var out bytes.Buffer
		writer := lens.NewRedactingWriter(&out)
		for start := 0; start < len(input); start += size {
			end := start + size
			if end > len(input) {
				end = len(input)
			}
			if _, err := writer.Write([]byte(input[start:end])); err != nil {
				t.Fatalf("Write() at boundary %d, size %d error = %v", start, size, err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		if out.String() != want {
			t.Errorf("size %d output differs from whole-string redaction: got %q want %q", size, out.String(), want)
		}
	}
}

func TestRedactingWriterMultipleLinesAndStreams(t *testing.T) {
	t.Parallel()

	secondAddress := "CBGSBKYMYO6OMGHQXXNOBRGVUDFUDVC2XLC3SXON5R2SNXILR7XCKKY3"
	var first, second bytes.Buffer
	firstWriter := lens.NewRedactingWriter(&first)
	secondWriter := lens.NewRedactingWriter(&second)

	if _, err := firstWriter.Write([]byte("one " + streamingRedactionAddress + "\ntwo " + streamingRedactionAddress + "\n")); err != nil {
		t.Fatalf("first Write() error = %v", err)
	}
	if _, err := secondWriter.Write([]byte("stream " + secondAddress + "\n")); err != nil {
		t.Fatalf("second Write() error = %v", err)
	}
	if err := firstWriter.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	if err := secondWriter.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}

	if strings.Contains(first.String(), streamingRedactionAddress) || strings.Contains(second.String(), secondAddress) {
		t.Fatalf("a stream kept a full address:\nfirst=%s\nsecond=%s", first.String(), second.String())
	}
	if got, want := strings.Count(first.String(), "GAPB...WYXZ"), 2; got != want {
		t.Errorf("first stream masked %d addresses, want %d:\n%s", got, want, first.String())
	}
	if got, want := strings.Count(second.String(), "CBGS...KKY3"), 1; got != want {
		t.Errorf("second stream masked %d addresses, want %d:\n%s", got, want, second.String())
	}
	if strings.Contains(second.String(), "GAPB") {
		t.Errorf("second stream leaked the first stream's address: %s", second.String())
	}
}

func TestRedactingWriterFinalLineWithoutNewline(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	w := lens.NewRedactingWriter(&out)
	if _, err := w.Write([]byte("first line\nfinal " + streamingRedactionAddress)); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	want := "first line\nfinal GAPB...WYXZ"
	if out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
	if out.String() != want {
		t.Errorf("second Close changed output: %q", out.String())
	}
}

func TestRedactingWriterLargeInputStaysLineBounded(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	w := lens.NewRedactingWriter(&out)
	line := []byte("{\"account\":\"" + streamingRedactionAddress + "\",\"value\":123456789}\n")
	const lines = 20000
	for i := 0; i < lines; i++ {
		if _, err := w.Write(line); err != nil {
			t.Fatalf("Write() error = %v", err)
		}
		if pending := w.PendingBytes(); pending != 0 {
			t.Fatalf("PendingBytes() = %d after a complete line, want 0", pending)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if strings.Contains(out.String(), streamingRedactionAddress) {
		t.Fatal("large output still contains the full address")
	}
	if got, want := strings.Count(out.String(), "GAPB...WYXZ"), lines; got != want {
		t.Errorf("masked %d addresses, want %d", got, want)
	}

	// A partial line is retained, but never more than the line itself.
	partial := lens.NewRedactingWriter(io.Discard)
	if _, err := partial.Write([]byte("partial " + streamingRedactionAddress)); err != nil {
		t.Fatalf("partial Write() error = %v", err)
	}
	if pending := partial.PendingBytes(); pending != len("partial ")+len(streamingRedactionAddress) {
		t.Errorf("PendingBytes() = %d, want one line", pending)
	}
	if err := partial.Close(); err != nil {
		t.Fatalf("partial Close() error = %v", err)
	}
}

func TestRedactingWriterPartialAndFailingWriters(t *testing.T) {
	t.Parallel()

	t.Run("short writes are completed", func(t *testing.T) {
		t.Parallel()

		dst := &shortWriter{limit: 3}
		w := lens.NewRedactingWriter(dst)
		if _, err := w.Write([]byte("prefix " + streamingRedactionAddress + "\n")); err != nil {
			t.Fatalf("Write() error = %v", err)
		}
		if err := w.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		if got := dst.buf.String(); got != "prefix GAPB...WYXZ\n" {
			t.Errorf("output = %q", got)
		}
	})

	t.Run("write errors propagate", func(t *testing.T) {
		t.Parallel()

		w := lens.NewRedactingWriter(&failingWriter{remaining: 4})
		if _, err := w.Write([]byte("prefix " + streamingRedactionAddress + "\n")); err == nil {
			t.Fatal("Write() returned nil error for a failing writer")
		}
	})

	t.Run("close errors propagate", func(t *testing.T) {
		t.Parallel()

		w := lens.NewRedactingWriter(&failingWriter{remaining: 0})
		if _, err := w.Write([]byte("final " + streamingRedactionAddress)); err != nil {
			t.Fatalf("Write() error = %v", err)
		}
		if err := w.Close(); err == nil {
			t.Fatal("Close() returned nil error for a failing writer")
		}
	})
}

type shortWriter struct {
	buf   bytes.Buffer
	limit int
}

func (w *shortWriter) Write(p []byte) (int, error) {
	if len(p) > w.limit {
		p = p[:w.limit]
	}
	return w.buf.Write(p)
}

type failingWriter struct {
	remaining int
}

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.remaining <= 0 {
		return 0, errors.New("synthetic write failure")
	}
	if len(p) > w.remaining {
		n := w.remaining
		w.remaining = 0
		return n, errors.New("synthetic write failure")
	}
	w.remaining -= len(p)
	return len(p), nil
}

// streamingBenchmarkLine is a representative NDJSON record. It carries a
// strkey address and a 32-byte hex key so both redaction paths are exercised.
var streamingBenchmarkLine = []byte("{\"account\":\"" + streamingRedactionAddress +
	"\",\"key\":\"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef\",\"value\":123456789}\n")

const streamingBenchmarkBytes = 100 << 20

// discardWriter exposes only Write, so io.Copy does not take a ReaderFrom
// shortcut that would skip the writer under test.
type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

// repeatReader produces total bytes by repeating line. It keeps the 100MB
// stream incremental: the benchmark never holds the complete output in memory.
type repeatReader struct {
	line      []byte
	remaining int64
	offset    int
}

func (r *repeatReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	n := 0
	for n < len(p) && r.remaining > 0 {
		copied := copy(p[n:], r.line[r.offset:])
		n += copied
		r.offset += copied
		r.remaining -= int64(copied)
		if r.offset >= len(r.line) {
			r.offset = 0
		}
	}
	return n, nil
}

// benchmarkStream copies a 100MB NDJSON stream through the writer under test.
// io.Copy supplies realistic 32KB buffers, so both variants stream rather than
// buffering the whole output.
func benchmarkStream(b *testing.B, redact bool) {
	b.Helper()
	b.SetBytes(streamingBenchmarkBytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var dst io.Writer = discardWriter{}
		var closer io.Closer
		if redact {
			writer := lens.NewRedactingWriter(dst)
			dst, closer = writer, writer
		}
		reader := &repeatReader{line: streamingBenchmarkLine, remaining: streamingBenchmarkBytes}
		if _, err := io.Copy(dst, reader); err != nil {
			b.Fatalf("io.Copy() error = %v", err)
		}
		if closer != nil {
			if err := closer.Close(); err != nil {
				b.Fatalf("Close() error = %v", err)
			}
		}
	}
}

func BenchmarkRedactingWriter100MB(b *testing.B) {
	benchmarkStream(b, true)
}

func BenchmarkPlainWriter100MB(b *testing.B) {
	benchmarkStream(b, false)
}
