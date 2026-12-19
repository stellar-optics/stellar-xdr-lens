package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"math/rand"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func convertAll(t *testing.T, in io.Reader, from, to string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := streamConvert(in, &out, from, to, true)
	return out.String(), err
}

func TestStreamConvertLargeRoundTripOneByteAtATime(t *testing.T) {
	t.Parallel()

	payload := make([]byte, 300_000)
	rand.New(rand.NewSource(1)).Read(payload)
	b64 := base64.StdEncoding.EncodeToString(payload)

	got, err := convertAll(t, iotest.OneByteReader(strings.NewReader(b64)), convertBase64, convertHex)
	if err != nil {
		t.Fatalf("base64 to hex: %v", err)
	}
	if want := hex.EncodeToString(payload) + "\n"; got != want {
		t.Fatal("base64 to hex output differs from reference")
	}

	got, err = convertAll(t, strings.NewReader(got), convertHex, convertBase64)
	if err != nil {
		t.Fatalf("hex to base64: %v", err)
	}
	if got != b64+"\n" {
		t.Fatal("hex to base64 did not round-trip")
	}

	got, err = convertAll(t, bytes.NewReader(payload), convertRaw, convertRaw)
	if err != nil || got != string(payload) {
		t.Fatalf("raw to raw: err=%v equal=%v", err, got == string(payload))
	}
}

// eofTracker records whether the reader was drained when the first write
// happened.
type eofTracker struct {
	r       io.Reader
	atEOF   bool
	atFirst *bool
}

func (e *eofTracker) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil {
		e.atEOF = true
	}
	return n, err
}

type firstWrite struct {
	tracker *eofTracker
	seen    bool
	eofThen bool
}

func (f *firstWrite) Write(p []byte) (int, error) {
	if !f.seen {
		f.seen = true
		f.eofThen = f.tracker.atEOF
	}
	return len(p), nil
}

func TestStreamConvertWritesBeforeInputEnds(t *testing.T) {
	t.Parallel()

	in := &eofTracker{r: strings.NewReader(strings.Repeat("AAAA", 200_000))}
	out := &firstWrite{tracker: in}
	if err := streamConvert(in, out, convertBase64, convertHex, true); err != nil {
		t.Fatalf("streamConvert: %v", err)
	}
	if !out.seen {
		t.Fatal("nothing was written")
	}
	if out.eofThen {
		t.Error("output started only after the whole input was read; conversion is not streaming")
	}
}

func TestStreamConvertErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, in, from string
		want           string
		is             error
	}{
		{"padding in the middle", "AA=A", convertBase64, "invalid base64 padding at line 1, column 4 (byte offset 3)", lens.ErrInvalidBase64},
		{"data after padding", "AAAA====", convertBase64, "invalid base64 padding at line 1, column 5 (byte offset 4)", lens.ErrInvalidBase64},
		{"single stray equals", "A===", convertBase64, "invalid base64 padding at line 1, column 2 (byte offset 1)", lens.ErrInvalidBase64},
		{"missing second equals", "AAA", convertBase64, "invalid base64 padding at line 1, column 3 (byte offset 2)", lens.ErrInvalidBase64},
		{"illegal character past first chunk", strings.Repeat("A", convertChunk+8) + "\n#AAA", convertBase64, "illegal character \"#\" in base64 at line 2, column 1", lens.ErrInvalidBase64},
		{"illegal hex after prefix", "0xzz", convertHex, "illegal character \"z\" at line 1, column 3 (byte offset 2)", lens.ErrInvalidHex},
		{"odd hex", "0x123", convertHex, "odd number of hex digits at line 1, column 5 (byte offset 4)", lens.ErrOddLengthHex},
		{"empty stdin", " \n", convertBase64, "no input", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := convertAll(t, strings.NewReader(tt.in), tt.from, convertRaw)
			if err == nil {
				t.Fatal("want an error")
			}
			if tt.is != nil && !errors.Is(err, tt.is) {
				t.Errorf("error %v does not wrap %v", err, tt.is)
			}
			if tt.is == nil && !errors.Is(err, errNoInput) {
				t.Errorf("error %v is not errNoInput", err)
			}
			if tt.is != nil && !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}

func TestStreamConvertHexLeadingZeroIsNotAPrefix(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{"00ff": "AP8=\n", "0": "", "0X0a": "Cg==\n"} {
		got, err := convertAll(t, strings.NewReader(in), convertHex, convertBase64)
		if in == "0" {
			if !errors.Is(err, lens.ErrOddLengthHex) {
				t.Errorf("%q: err = %v, want odd length", in, err)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestStreamConvertWriteFailure(t *testing.T) {
	t.Parallel()

	err := streamConvert(strings.NewReader("AAAA"), failingWriter{}, convertBase64, convertHex, true)
	if err == nil || !strings.Contains(err.Error(), "writing converted payload") {
		t.Fatalf("err = %v", err)
	}
}
