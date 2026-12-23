package lens

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMultiStreamDecoderCanonicalFixtures(t *testing.T) {
	testdataDir := filepath.Join("..", "..", "testdata")

	fixtures := []string{
		"tx_success.env.txt",
		"tx_failed.env.txt",
		"tx_feebump.env.txt",
		"tx_soroban.env.txt",
	}

	var sb strings.Builder
	for i, f := range fixtures {
		content, err := os.ReadFile(filepath.Join(testdataDir, f))
		if err != nil {
			t.Fatalf("reading %s: %v", f, err)
		}
		trimmed := strings.TrimSpace(string(content))
		if i == 1 {
			// Write as hex to test mixed formats
			hexStr, err := Base64ToHex(trimmed)
			if err != nil {
				t.Fatalf("converting to hex: %v", err)
			}
			sb.WriteString("# Comment before hex record\n")
			sb.WriteString("0x" + hexStr + "\r\n\n")
		} else {
			sb.WriteString("// Comment before base64 record\n")
			sb.WriteString(trimmed + "\n\n")
		}
	}

	streamContent := sb.String()

	// Decode all using NewMultiStreamDecoder
	decoder := NewMultiStreamDecoder(strings.NewReader(streamContent),
		WithMultiStreamStopOnError(true),
		WithMultiStreamComments("#", "//"),
		WithMultiStreamHex(true),
		WithMultiStreamMaxBuffer(1024*1024),
	)

	records, err := decoder.DecodeAll()
	if err != nil {
		t.Fatalf("DecodeAll failed: %v", err)
	}

	if len(records) != len(fixtures) {
		t.Fatalf("expected %d records, got %d", len(fixtures), len(records))
	}

	for i, rec := range records {
		if rec.Index != i {
			t.Errorf("record %d index = %d, want %d", i, rec.Index, i)
		}
		if rec.Value == nil {
			t.Errorf("record %d has nil Value", i)
		}
		if rec.Value.Type != "TransactionEnvelope" {
			t.Errorf("record %d type = %s, want TransactionEnvelope", i, rec.Value.Type)
		}
	}

	// Test DecodeMultiStream convenience function
	values, err := DecodeMultiStreamString(streamContent, WithMultiStreamType("TransactionEnvelope"))
	if err != nil {
		t.Fatalf("DecodeMultiStreamString failed: %v", err)
	}
	if len(values) != len(fixtures) {
		t.Fatalf("expected %d values, got %d", len(fixtures), len(values))
	}

	// Test WriteMultiStream
	var outB64 bytes.Buffer
	if err := WriteMultiStream(&outB64, values); err != nil {
		t.Fatalf("WriteMultiStream failed: %v", err)
	}
	reDecoded, err := DecodeMultiStream(&outB64)
	if err != nil {
		t.Fatalf("DecodeMultiStream from WriteMultiStream output failed: %v", err)
	}
	if len(reDecoded) != len(values) {
		t.Fatalf("expected %d re-decoded values, got %d", len(values), len(reDecoded))
	}

	// Test WriteMultiStreamHex
	var outHex bytes.Buffer
	if err := WriteMultiStreamHex(&outHex, values); err != nil {
		t.Fatalf("WriteMultiStreamHex failed: %v", err)
	}
	reDecodedHex, err := DecodeMultiStream(&outHex)
	if err != nil {
		t.Fatalf("DecodeMultiStream from WriteMultiStreamHex output failed: %v", err)
	}
	if len(reDecodedHex) != len(values) {
		t.Fatalf("expected %d re-decoded hex values, got %d", len(values), len(reDecodedHex))
	}
}

func TestMultiStreamMaxBufferHandlesLargeLine(t *testing.T) {
	t.Parallel()

	line := strings.Repeat("A", 70*1024)

	decoder := NewMultiStreamDecoder(strings.NewReader(line+"\n"),
		WithMultiStreamStopOnError(false),
		WithMultiStreamMaxBuffer(1024*1024),
	)
	rec, err := decoder.Next()
	if err != nil {
		t.Fatalf("Next failed on a large line with a custom buffer: %v", err)
	}
	if len(rec.RawLine) != len(line) {
		t.Errorf("raw line length = %d, want %d", len(rec.RawLine), len(line))
	}
	if _, err := decoder.Next(); !errors.Is(err, io.EOF) {
		t.Errorf("second Next error = %v, want io.EOF", err)
	}

	// A max smaller than the line must still fail, proving the custom limit is applied.
	limited := NewMultiStreamDecoder(strings.NewReader(line+"\n"),
		WithMultiStreamMaxBuffer(1024),
	)
	if _, err := limited.Next(); err == nil {
		t.Fatal("Next succeeded on a 70 KiB line with a 1 KiB max buffer")
	}
}

func TestMultiStreamErrorsAndEdgeCases(t *testing.T) {
	// Empty stream
	emptyDecoder := NewMultiStreamDecoder(strings.NewReader("   \n\n  # only comments\n// another comment\n"))
	_, err := emptyDecoder.DecodeAll()
	if !errors.Is(err, ErrEmptyMultiStream) {
		t.Errorf("expected ErrEmptyMultiStream, got %v", err)
	}

	// Malformed stream with stopOnError=true
	malformedStream := "invalid_base64_or_hex_payload\n"
	strictDecoder := NewMultiStreamDecoder(strings.NewReader(malformedStream), WithMultiStreamStopOnError(true))
	_, err = strictDecoder.DecodeAll()
	if !errors.Is(err, ErrCorruptMultiStreamRecord) {
		t.Errorf("expected ErrCorruptMultiStreamRecord, got %v", err)
	}

	// Malformed stream with stopOnError=false
	lenientDecoder := NewMultiStreamDecoder(strings.NewReader(malformedStream), WithMultiStreamStopOnError(false))
	records, err := lenientDecoder.DecodeAll()
	if err != nil {
		t.Fatalf("unexpected error on lenient decode: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	if records[0].Err == nil {
		t.Errorf("expected record[0].Err to be non-nil")
	}

	// DecodeMultiStream when record has error
	_, err = DecodeMultiStream(strings.NewReader(malformedStream), WithMultiStreamStopOnError(false))
	if err == nil {
		t.Errorf("DecodeMultiStream expected error from corrupt record, got nil")
	}

	// WriteMultiStream with nil value
	if err := WriteMultiStream(&bytes.Buffer{}, []*Value{nil}); err == nil {
		t.Errorf("WriteMultiStream(nil) expected error, got nil")
	}
	if err := WriteMultiStreamHex(&bytes.Buffer{}, []*Value{nil}); err == nil {
		t.Errorf("WriteMultiStreamHex(nil) expected error, got nil")
	}

	// SafeMarshalBase64 panic recovery
	// xdr.MarshalBase64 will try to marshal or panic on unsupported unexported pointer/channels or mock
	_, _ = SafeMarshalBase64(make(chan int))

	// Decode line with explicit type name and hex input without 0x
	rawBytes := []byte{0, 0, 0, 0}
	hexVal := BytesToHex(rawBytes)
	dec := NewMultiStreamDecoder(strings.NewReader(hexVal+"\n"), WithMultiStreamType("Memo"), WithMultiStreamHex(true))
	rec, err := dec.Next()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.Value.Type != "Memo" {
		t.Errorf("expected Memo, got %s", rec.Value.Type)
	}
}

func streamFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name+".txt"))
	if err != nil {
		t.Fatalf("reading fixture %s: %v", name, err)
	}
	return strings.TrimSpace(string(b))
}

func TestMultiStreamErrorRecoveryAlternatingRecords(t *testing.T) {
	t.Parallel()

	valid1 := streamFixture(t, "tx_success.env")
	valid2 := streamFixture(t, "tx_failed.env")
	valid3 := streamFixture(t, "tx_feebump.env")
	valid4 := streamFixture(t, "tx_soroban.env")
	badBase64 := "not-valid-base64!!!"
	badXDR := "AAAA"

	lines := []string{
		"# header comment",
		valid1,
		"",
		badBase64,
		"// another comment",
		valid2,
		badXDR,
		valid3,
		valid4,
	}
	expectedLines := []int{2, 4, 6, 7, 8, 9}
	wantValid := []string{valid1, valid2, valid3, valid4}
	wantErr := []error{ErrInvalidBase64, ErrInvalidXDR}

	decoder := NewMultiStreamDecoder(strings.NewReader(strings.Join(lines, "\n")+"\n"),
		WithMultiStreamStopOnError(false),
	)

	var got []*MultiStreamRecord
	for {
		rec, err := decoder.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Next() error = %v, want nil with StopOnError(false)", err)
		}
		got = append(got, rec)
	}

	if len(got) != len(expectedLines) {
		t.Fatalf("got %d records, want %d", len(got), len(expectedLines))
	}

	validIdx := 0
	errIdx := 0
	for i, rec := range got {
		if rec.Index != i {
			t.Errorf("record %d Index = %d, want %d", i, rec.Index, i)
		}
		if rec.LineNumber != expectedLines[i] {
			t.Errorf("record %d LineNumber = %d, want %d", i, rec.LineNumber, expectedLines[i])
		}
		switch i {
		case 1, 3:
			if rec.Value != nil {
				t.Errorf("record %d Value = %v, want nil for failed record", i, rec.Value)
			}
			if !errors.Is(rec.Err, wantErr[errIdx]) {
				t.Errorf("record %d Err = %v, want %v", i, rec.Err, wantErr[errIdx])
			}
			errIdx++
		default:
			if rec.Err != nil {
				t.Errorf("record %d Err = %v, want nil", i, rec.Err)
			}
			if rec.Value == nil {
				t.Errorf("record %d Value = nil, want a decoded value", i)
				continue
			}
			if rec.Value.Type != "TransactionEnvelope" {
				t.Errorf("record %d Type = %q, want TransactionEnvelope", i, rec.Value.Type)
			}
			if rec.RawLine != wantValid[validIdx] {
				t.Errorf("record %d RawLine does not match fixture %d", i, validIdx)
			}
			validIdx++
		}
	}
	if validIdx != len(wantValid) || errIdx != len(wantErr) {
		t.Errorf("decoded %d valid and %d failed records, want %d and %d",
			validIdx, errIdx, len(wantValid), len(wantErr))
	}
}

func TestMultiStreamErrorRecoveryInvalidFirst(t *testing.T) {
	t.Parallel()

	bad := "!!!invalid!!!"
	valid1 := streamFixture(t, "tx_success.env")
	valid2 := streamFixture(t, "tx_failed.env")
	stream := strings.Join([]string{bad, valid1, valid2}, "\n") + "\n"

	records, err := NewMultiStreamDecoder(strings.NewReader(stream),
		WithMultiStreamStopOnError(false),
	).DecodeAll()
	if err != nil {
		t.Fatalf("DecodeAll() error = %v, want nil with StopOnError(false)", err)
	}
	if len(records) != 3 {
		t.Fatalf("got %d records, want 3", len(records))
	}
	if records[0].Value != nil || !errors.Is(records[0].Err, ErrInvalidBase64) {
		t.Errorf("record 0 = (Value=%v, Err=%v), want ErrInvalidBase64", records[0].Value, records[0].Err)
	}
	for i := 1; i < len(records); i++ {
		if records[i].Err != nil || records[i].Value == nil || records[i].Value.Type != "TransactionEnvelope" {
			t.Errorf("record %d = (Value=%v, Err=%v), want a decoded TransactionEnvelope",
				i, records[i].Value, records[i].Err)
		}
		if records[i].Index != i {
			t.Errorf("record %d Index = %d, want %d", i, records[i].Index, i)
		}
	}

	if _, err := NewMultiStreamDecoder(strings.NewReader(stream),
		WithMultiStreamStopOnError(true),
	).DecodeAll(); !errors.Is(err, ErrCorruptMultiStreamRecord) {
		t.Errorf("strict DecodeAll() error = %v, want ErrCorruptMultiStreamRecord", err)
	}
	if _, err := DecodeMultiStream(strings.NewReader(stream),
		WithMultiStreamStopOnError(false),
	); !errors.Is(err, ErrInvalidBase64) {
		t.Errorf("DecodeMultiStream() error = %v, want ErrInvalidBase64", err)
	}
}

func TestMultiStreamErrorRecoveryTypeEnforcement(t *testing.T) {
	t.Parallel()

	env1 := streamFixture(t, "tx_success.env")
	wrongType := streamFixture(t, "ledger_header")
	env2 := streamFixture(t, "tx_failed.env")
	hexEnv, err := Base64ToHex(env1)
	if err != nil {
		t.Fatalf("Base64ToHex() error = %v", err)
	}
	bad := "%%%not-base64%%%"

	stream := strings.Join([]string{env1, wrongType, env2, "0x" + hexEnv, bad, env1}, "\n") + "\n"
	records, err := NewMultiStreamDecoder(strings.NewReader(stream),
		WithMultiStreamType("TransactionEnvelope"),
		WithMultiStreamStopOnError(false),
	).DecodeAll()
	if err != nil {
		t.Fatalf("DecodeAll() error = %v, want nil with StopOnError(false)", err)
	}
	if len(records) != 6 {
		t.Fatalf("got %d records, want 6", len(records))
	}

	failed := map[int]error{1: ErrInvalidXDR, 4: ErrInvalidBase64}
	for i, rec := range records {
		if rec.Index != i {
			t.Errorf("record %d Index = %d, want %d", i, rec.Index, i)
		}
		if want, ok := failed[i]; ok {
			if rec.Value != nil {
				t.Errorf("record %d Value = %v, want nil", i, rec.Value)
			}
			if !errors.Is(rec.Err, want) {
				t.Errorf("record %d Err = %v, want %v", i, rec.Err, want)
			}
			continue
		}
		if rec.Err != nil {
			t.Errorf("record %d Err = %v, want nil", i, rec.Err)
		}
		if rec.Value == nil || rec.Value.Type != "TransactionEnvelope" {
			t.Errorf("record %d Value = %v, want TransactionEnvelope", i, rec.Value)
		}
	}
}
