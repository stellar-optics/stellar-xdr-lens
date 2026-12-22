package cli

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

const (
	convertBase64 = "base64"
	convertHex    = "hex"
	convertRaw    = "raw"
)

func newConvertCmd(g *globalFlags, stdout io.Writer, stdin io.Reader) *cobra.Command {
	var (
		from     string
		to       string
		toHex    bool
		toBase64 bool
	)

	cmd := &cobra.Command{
		Use:   "convert [input...]",
		Short: "Convert XDR payloads between base64, hex, and raw binary",
		Long: `Convert a payload between the representations Stellar tooling uses.

Base64 is what Horizon and Soroban RPC return, hex is what contract bytecode
and hashes are written in, and raw binary is what files and pipes carry.
Conversion never unmarshals the XDR, so it works on arbitrary bytes and cannot
reject a structurally invalid value. Data is converted in fixed-size chunks, so
a large payload piped through stdin is never held in memory; output for the
bytes before a malformed byte may already have been written when the error is
reported.

Input is read from the positional arguments, --file, or stdin in that order.
Whitespace is ignored in base64 and hex input, so multi-line pastes work.
Malformed input is reported with its line, column and byte offset.`,
		Example: `  lens convert "$XDR"
  lens convert --from hex --to base64 "$HEX"
  lens convert --hex "$XDR"
  lens convert --base64 "$HEX"
  lens convert --from base64 --to raw "$XDR" > payload.bin
  cat payload.bin | lens convert --from raw --hex`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if toHex && toBase64 {
				return fmt.Errorf("%w: --hex and --base64 are mutually exclusive", lens.ErrInvalidArgument)
			}
			if toHex {
				to = convertHex
			}
			if toBase64 {
				to = convertBase64
			}

			fromFormat, err := normaliseConvertFormat(from)
			if err != nil {
				return err
			}
			toFormat, err := normaliseConvertFormat(to)
			if err != nil {
				return err
			}

			src, closeSrc, isStdin, err := openConvertInput(g, args, stdin)
			if err != nil {
				return err
			}
			defer closeSrc()

			return streamConvert(src, stdout, fromFormat, toFormat, isStdin)
		},
	}

	cmd.Flags().StringVar(&from, "from", convertBase64, `input format: "base64", "hex", or "raw"`)
	cmd.Flags().StringVar(&to, "to", convertHex, `output format: "base64", "hex", or "raw"`)
	cmd.Flags().BoolVar(&toHex, "hex", false, "shortcut for --to hex")
	cmd.Flags().BoolVar(&toBase64, "base64", false, "shortcut for --to base64")

	return cmd
}

// normaliseConvertFormat canonicalises the user-facing format names.
func normaliseConvertFormat(name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case convertBase64:
		return convertBase64, nil
	case convertHex:
		return convertHex, nil
	case convertRaw, "binary", "bin":
		return convertRaw, nil
	default:
		return "", fmt.Errorf("%w: unknown conversion format %q (want base64, hex, or raw)",
			lens.ErrInvalidArgument, name)
	}
}

// convertChunk is the size of the buffers used to move data through a
// conversion.
const convertChunk = 32 * 1024

// openConvertInput resolves the payload source from --file, positional
// arguments, or stdin. The returned bool reports whether the source is stdin,
// where an empty payload is an error rather than an empty conversion.
func openConvertInput(g *globalFlags, args []string, stdin io.Reader) (io.Reader, func(), bool, error) {
	if g.file != "" {
		f, err := os.Open(g.file)
		if err != nil {
			return nil, nil, false, fmt.Errorf("reading %s: %w", g.file, err)
		}
		return f, func() { _ = f.Close() }, false, nil
	}
	if len(args) == 1 && args[0] == stdinMarker {
		args = nil
	}
	if len(args) > 0 {
		return strings.NewReader(strings.Join(args, "\n")), func() {}, false, nil
	}
	return stdin, func() {}, true, nil
}

// convertWriter labels write failures so they are not mistaken for bad input.
type convertWriter struct{ w io.Writer }

func (c convertWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if err != nil {
		return n, fmt.Errorf("writing converted payload: %w", err)
	}
	return n, nil
}

// countingConvertReader counts the raw bytes read through it.
type countingConvertReader struct {
	r io.Reader
	n int
}

func (c *countingConvertReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// streamConvert moves a payload from src to dst in chunks, without
// unmarshalling the XDR. Text input is validated as it is read, so a
// malformed byte is reported with its line, column and byte offset without
// buffering the stream. When requireInput is set an empty payload is
// errNoInput.
func streamConvert(src io.Reader, dst io.Writer, from, to string, requireInput bool) error {
	var (
		raw      io.Reader
		consumed func() int
	)
	switch from {
	case convertBase64:
		sc := &convertScanner{src: src}
		raw = base64.NewDecoder(base64.StdEncoding, &base64Validator{sc: sc})
		consumed = func() int { return sc.retained }
	case convertHex:
		sc := &convertScanner{src: src}
		raw = &hexStream{sc: sc}
		consumed = func() int { return sc.retained }
	case convertRaw:
		cr := &countingConvertReader{r: src}
		raw = cr
		consumed = func() int { return cr.n }
	default:
		return fmt.Errorf("%w: unknown input format %q", lens.ErrInvalidArgument, from)
	}

	out := convertWriter{w: dst}
	var (
		sink   io.Writer
		finish = func() error { return nil }
	)
	switch to {
	case convertBase64:
		enc := base64.NewEncoder(base64.StdEncoding, out)
		sink, finish = enc, enc.Close
	case convertHex:
		sink = hex.NewEncoder(out)
	case convertRaw:
		sink = out
	default:
		return fmt.Errorf("%w: unknown output format %q", lens.ErrInvalidArgument, to)
	}

	if _, err := io.CopyBuffer(sink, raw, make([]byte, convertChunk)); err != nil {
		return err
	}
	if requireInput && consumed() == 0 {
		return errNoInput
	}
	if err := finish(); err != nil {
		return err
	}
	if to == convertRaw {
		return nil
	}
	_, err := fmt.Fprintln(out)
	return err
}

// convertPos is a position in the original input.
type convertPos struct{ offset, line, column int }

// String reports a one-based line and column plus the zero-based byte offset.
func (p convertPos) String() string {
	return fmt.Sprintf("line %d, column %d (byte offset %d)", p.line, p.column, p.offset)
}

// convertScanner yields the non-whitespace bytes of src one at a time, along
// with each byte's position in the original input.
type convertScanner struct {
	src      io.Reader
	buf      [convertChunk]byte
	r, w     int
	err      error
	cursor   convertPos // position of the next unread byte
	last     convertPos // position of the last byte returned
	retained int        // number of non-whitespace bytes returned
}

func (s *convertScanner) nextByte() (byte, convertPos, error) {
	for {
		if s.r == s.w {
			if s.err != nil {
				return 0, convertPos{}, s.err
			}
			n, err := s.src.Read(s.buf[:])
			s.r, s.w, s.err = 0, n, err
			continue
		}
		b := s.buf[s.r]
		s.r++
		if s.cursor.line == 0 {
			s.cursor = convertPos{line: 1, column: 1}
		}
		pos := s.cursor
		s.cursor.offset++
		if b == '\n' {
			s.cursor.line++
			s.cursor.column = 1
		} else {
			s.cursor.column++
		}
		switch b {
		case ' ', '\t', '\n', '\r':
			continue
		}
		s.retained++
		s.last = pos
		return b, pos, nil
	}
}

// base64Validator passes through base64 text after checking the alphabet and
// padding grammar, so the standard decoder behind it only sees valid input and
// every failure carries an exact position.
type base64Validator struct {
	sc  *convertScanner
	pad int // 0: none, 1: one '=' seen, second required, 2: padding complete
	err error
}

func (v *base64Validator) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) && v.err == nil {
		b, pos, err := v.sc.nextByte()
		if err != nil {
			v.err = v.endOrFail(err)
			break
		}
		if e := v.check(b, pos); e != nil {
			v.err = e
			break
		}
		p[n] = b
		n++
	}
	if n > 0 {
		return n, nil
	}
	return 0, v.err
}

func (v *base64Validator) endOrFail(err error) error {
	if !errors.Is(err, io.EOF) {
		return fmt.Errorf("reading input: %w", err)
	}
	if v.sc.retained%4 != 0 {
		return convertPaddingError(v.sc.last)
	}
	return io.EOF
}

func convertPaddingError(pos convertPos) error {
	return fmt.Errorf("%w: invalid base64 padding at %s", lens.ErrInvalidBase64, pos)
}

func (v *base64Validator) check(b byte, pos convertPos) error {
	quantum := (v.sc.retained - 1) % 4
	switch {
	case v.pad == 2:
		return convertPaddingError(pos)
	case v.pad == 1:
		if b != '=' {
			return convertPaddingError(pos)
		}
		v.pad = 2
	case b == '=':
		switch quantum {
		case 2:
			v.pad = 1
		case 3:
			v.pad = 2
		default:
			return convertPaddingError(pos)
		}
	case !isBase64Char(b):
		return fmt.Errorf("%w: illegal character %q in base64 at %s",
			lens.ErrInvalidBase64, string(b), pos)
	}
	return nil
}

// hexStream decodes hex text into raw bytes as it is read, accepting an
// optional leading 0x/0X.
type hexStream struct {
	sc      *convertScanner
	queue   []queuedConvertByte
	started bool
	hi      byte
	haveHi  bool
	err     error
}

type queuedConvertByte struct {
	b   byte
	pos convertPos
}

func (h *hexStream) get() (byte, convertPos, error) {
	if len(h.queue) > 0 {
		q := h.queue[0]
		h.queue = h.queue[1:]
		return q.b, q.pos, nil
	}
	return h.sc.nextByte()
}

// skipPrefix drops a leading 0x/0X, pushing back anything it read that was
// not part of one.
func (h *hexStream) skipPrefix() {
	b0, p0, err := h.sc.nextByte()
	if err != nil {
		return // the scanner repeats the error on the next read
	}
	if b0 == '0' {
		b1, p1, err := h.sc.nextByte()
		if err == nil && (b1 == 'x' || b1 == 'X') {
			return
		}
		h.queue = append(h.queue, queuedConvertByte{b0, p0})
		if err == nil {
			h.queue = append(h.queue, queuedConvertByte{b1, p1})
		}
		return
	}
	h.queue = append(h.queue, queuedConvertByte{b0, p0})
}

func (h *hexStream) Read(p []byte) (int, error) {
	if !h.started {
		h.started = true
		h.skipPrefix()
	}
	n := 0
	for n < len(p) && h.err == nil {
		b, pos, err := h.get()
		if err != nil {
			switch {
			case !errors.Is(err, io.EOF):
				h.err = fmt.Errorf("reading input: %w", err)
			case h.haveHi:
				h.err = fmt.Errorf("%w: odd number of hex digits at %s", lens.ErrOddLengthHex, h.sc.last)
			default:
				h.err = io.EOF
			}
			break
		}
		if !isHexDigit(b) {
			h.err = fmt.Errorf("%w: illegal character %q at %s", lens.ErrInvalidHex, string(b), pos)
			break
		}
		if !h.haveHi {
			h.hi, h.haveHi = b, true
			continue
		}
		p[n] = hexNibble(h.hi)<<4 | hexNibble(b)
		n++
		h.haveHi = false
	}
	if n > 0 {
		return n, nil
	}
	return 0, h.err
}

func hexNibble(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	default:
		return c - '0'
	}
}

func isBase64Char(c byte) bool {
	switch {
	case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		return true
	case c == '+', c == '/', c == '=':
		return true
	default:
		return false
	}
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
