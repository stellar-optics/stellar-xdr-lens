package cli_test

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// binaryEnvelope decodes a base64 fixture into the raw XDR a checkpoint or a
// stellar-core dump would hold.
func binaryEnvelope(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(fixture(t, name))
	if err != nil {
		t.Fatalf("decoding fixture %s: %v", name, err)
	}
	return raw
}

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	return path
}

func gzipped(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatalf("compressing fixture: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("closing gzip writer: %v", err)
	}
	return buf.Bytes()
}

func lengthPrefixedStream(t *testing.T, records ...[]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	for _, record := range records {
		var header [4]byte
		binary.BigEndian.PutUint32(header[:], uint32(len(record)))
		if _, err := buf.Write(header[:]); err != nil {
			t.Fatalf("writing framed record header: %v", err)
		}
		if _, err := buf.Write(record); err != nil {
			t.Fatalf("writing framed record: %v", err)
		}
	}
	return buf.Bytes()
}

func TestDecodeBinaryFile(t *testing.T) {
	t.Parallel()

	raw := binaryEnvelope(t, "tx_success.env")
	path := writeTemp(t, "envelope.xdr", raw)

	stdout, stderr, err := run(t, "", "decode", "--file", path)
	if err != nil {
		t.Fatalf("decode --file binary: %v (stderr %q)", err, stderr)
	}
	for _, want := range []string{"TransactionEnvelope", "SourceAccount"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output missing %q:\n%s", want, stdout)
		}
	}
}

func TestDecodeGzippedBinaryFile(t *testing.T) {
	t.Parallel()

	raw := binaryEnvelope(t, "tx_success.env")
	path := writeTemp(t, "envelope.xdr.gz", gzipped(t, raw))

	stdout, stderr, err := run(t, "", "decode", "--file", path)
	if err != nil {
		t.Fatalf("decode --file gzipped binary: %v (stderr %q)", err, stderr)
	}
	if !strings.Contains(stdout, "TransactionEnvelope") {
		t.Errorf("output missing TransactionEnvelope:\n%s", stdout)
	}
}

func TestDecodeGzippedTextFile(t *testing.T) {
	t.Parallel()

	text := []byte(fixture(t, "tx_success.env") + "\n")
	path := writeTemp(t, "envelope.env.txt.gz", gzipped(t, text))

	stdout, stderr, err := run(t, "", "decode", "--file", path)
	if err != nil {
		t.Fatalf("decode --file gzipped text: %v (stderr %q)", err, stderr)
	}
	if !strings.Contains(stdout, "TransactionEnvelope") {
		t.Errorf("output missing TransactionEnvelope:\n%s", stdout)
	}
}

func TestDecodeFramedBinaryStream(t *testing.T) {
	t.Parallel()

	raw := binaryEnvelope(t, "tx_success.env")
	tests := []struct {
		name string
		data []byte
	}{
		{"length prefixed", lengthPrefixedStream(t, raw, raw)},
		{"record marking", recordMarkedStream(t, raw, raw)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := writeTemp(t, "records.xdr", tt.data)

			stdout, stderr, err := run(t, "", "decode", "--json", "--compact", "--file", path)
			if err != nil {
				t.Fatalf("decode --file framed stream: %v (stderr %q)", err, stderr)
			}
			lines := nonEmptyLines(stdout)
			if len(lines) != 2 {
				t.Fatalf("decoded %d records, want 2:\n%s", len(lines), stdout)
			}
			for i, line := range lines {
				var record struct {
					Type string `json:"type"`
				}
				if err := json.Unmarshal([]byte(line), &record); err != nil {
					t.Fatalf("record %d is not JSON: %v", i, err)
				}
				if record.Type != "TransactionEnvelope" {
					t.Errorf("record %d type = %q, want TransactionEnvelope", i, record.Type)
				}
			}
		})
	}
}

func TestDecodeGzippedFramedStream(t *testing.T) {
	t.Parallel()

	raw := binaryEnvelope(t, "tx_success.env")
	path := writeTemp(t, "checkpoint.xdr.gz", gzipped(t, lengthPrefixedStream(t, raw)))

	stdout, stderr, err := run(t, "", "decode", "--json", "--compact", "--file", path)
	if err != nil {
		t.Fatalf("decode --file gzipped stream: %v (stderr %q)", err, stderr)
	}
	if got := len(nonEmptyLines(stdout)); got != 1 {
		t.Errorf("decoded %d records, want 1:\n%s", got, stdout)
	}
}

func TestStreamAndMultiReadGzippedFiles(t *testing.T) {
	t.Parallel()

	raw := binaryEnvelope(t, "tx_success.env")
	tests := []struct {
		name string
		data []byte
		args []string
	}{
		{
			name: "stream reads length-prefixed records",
			data: lengthPrefixedStream(t, raw, raw),
			args: []string{"--stream"},
		},
		{
			name: "multi reads concatenated records",
			data: append(append([]byte{}, raw...), raw...),
			args: []string{"--multi", "--type", "TransactionEnvelope"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := writeTemp(t, "records.xdr.gz", gzipped(t, tt.data))

			args := append([]string{"decode"}, tt.args...)
			args = append(args, "--json", "--compact", "--file", path)
			stdout, stderr, err := run(t, "", args...)
			if err != nil {
				t.Fatalf("decode %v --file gzipped: %v (stderr %q)", tt.args, err, stderr)
			}
			if got := len(nonEmptyLines(stdout)); got != 2 {
				t.Errorf("decode %v decoded %d records, want 2:\n%s", tt.args, got, stdout)
			}
		})
	}
}

func TestDecodeBinaryStreamRejectsSingleValueFlags(t *testing.T) {
	t.Parallel()

	raw := binaryEnvelope(t, "tx_success.env")
	path := writeTemp(t, "records.xdr", lengthPrefixedStream(t, raw))

	_, _, err := run(t, "", "decode", "--file", path, "--select", "Tx.Fee")
	if err == nil {
		t.Fatal("decode --file stream --select error = nil, want a flag conflict")
	}
	if !strings.Contains(err.Error(), "--select") {
		t.Errorf("error %q does not name --select", err)
	}
}

func TestDecodeBinaryFileTypeOverride(t *testing.T) {
	t.Parallel()

	raw, err := base64.StdEncoding.DecodeString(fixture(t, "tx_success.res"))
	if err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}
	path := writeTemp(t, "result.xdr", raw)

	stdout, stderr, err := run(t, "", "decode", "--file", path, "--type", "TransactionResult")
	if err != nil {
		t.Fatalf("decode --file --type: %v (stderr %q)", err, stderr)
	}
	if !strings.Contains(stdout, "TransactionResult") {
		t.Errorf("output missing TransactionResult:\n%s", stdout)
	}
}

func recordMarkedStream(t *testing.T, records ...[]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	for _, record := range records {
		if err := lens.WriteRecordMarking(&buf, record, 0); err != nil {
			t.Fatalf("writing record-marked record: %v", err)
		}
	}
	return buf.Bytes()
}

func nonEmptyLines(s string) []string {
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
