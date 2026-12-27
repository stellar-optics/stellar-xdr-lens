package cli

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func TestResolveInputUsesInjectedStdinReader(t *testing.T) {
	t.Parallel()

	got, err := resolveInput("", "", bytes.NewBufferString("  AAAA  \n"))
	if err != nil {
		t.Fatalf("resolveInput() error = %v", err)
	}
	if got != "AAAA" {
		t.Errorf("resolveInput() = %q, want %q", got, "AAAA")
	}
}

func TestResolveInputDashMarkerUsesInjectedStdinReader(t *testing.T) {
	t.Parallel()

	got, err := resolveInput(stdinMarker, "", bytes.NewBufferString("AAAA\n"))
	if err != nil {
		t.Fatalf("resolveInput() error = %v", err)
	}
	if got != "AAAA" {
		t.Errorf("resolveInput() = %q, want %q", got, "AAAA")
	}
}

func TestResolveBatchFilesDirectoryIsSortedAndSkipsDirectories(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for _, name := range []string{"b.xdr", "a.xdr", "c.xdr"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := resolveBatchFiles(dir)
	if err != nil {
		t.Fatalf("resolveBatchFiles() error = %v", err)
	}
	want := []string{
		filepath.Join(dir, "a.xdr"),
		filepath.Join(dir, "b.xdr"),
		filepath.Join(dir, "c.xdr"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
}

func TestResolveBatchFilesGlobIsSorted(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for _, name := range []string{"z.env.txt", "a.env.txt", "skip.xdr"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := resolveBatchFiles(filepath.Join(dir, "*.env.txt"))
	if err != nil {
		t.Fatalf("resolveBatchFiles() error = %v", err)
	}
	want := []string{
		filepath.Join(dir, "a.env.txt"),
		filepath.Join(dir, "z.env.txt"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
}

func TestResolveBatchFilesAcceptsForwardSlashGlob(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for _, name := range []string{"a.env.txt", "b.env.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	pattern := filepath.ToSlash(dir) + "/*.env.txt"
	got, err := resolveBatchFiles(pattern)
	if err != nil {
		t.Fatalf("resolveBatchFiles(%q) error = %v", pattern, err)
	}
	want := []string{
		filepath.Join(dir, "a.env.txt"),
		filepath.Join(dir, "b.env.txt"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
}

func TestResolveBatchFilesErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	emptyDir := filepath.Join(dir, "empty")
	if err := os.Mkdir(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []string{
		"",
		filepath.Join(dir, "*.none"),
		filepath.Join(dir, "["),
		emptyDir,
	}
	for _, pattern := range tests {
		if _, err := resolveBatchFiles(pattern); !errors.Is(err, lens.ErrInvalidArgument) {
			t.Errorf("resolveBatchFiles(%q) error = %v, want ErrInvalidArgument", pattern, err)
		}
	}
}

func TestReadFilePayloadDecompressesGzip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "payload.txt.gz")
	writeGzipFile(t, path, []byte("AAAA\n"))

	got, err := readFilePayload(path)
	if err != nil {
		t.Fatalf("readFilePayload() error = %v", err)
	}
	if string(got) != "AAAA\n" {
		t.Errorf("readFilePayload() = %q, want %q", got, "AAAA\n")
	}
}

func TestReadFilePayloadKeepsPlainContent(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "payload.txt")
	if err := os.WriteFile(path, []byte("AAAA"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := readFilePayload(path)
	if err != nil {
		t.Fatalf("readFilePayload() error = %v", err)
	}
	if string(got) != "AAAA" {
		t.Errorf("readFilePayload() = %q, want %q", got, "AAAA")
	}
}

func TestReadFilePayloadMissingFile(t *testing.T) {
	t.Parallel()

	if _, err := readFilePayload(filepath.Join(t.TempDir(), "absent.xdr")); err == nil {
		t.Fatal("readFilePayload() error = nil, want a read error")
	}
}

func TestResolveInputReadsGzippedTextFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "payload.txt.gz")
	writeGzipFile(t, path, []byte("  AAAA  \n"))

	got, err := resolveInput("", path, nil)
	if err != nil {
		t.Fatalf("resolveInput() error = %v", err)
	}
	if got != "AAAA" {
		t.Errorf("resolveInput() = %q, want %q", got, "AAAA")
	}
}

func TestOpenPayloadFileDecompressesGzip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "records.xdr.gz")
	writeGzipFile(t, path, []byte("first\nsecond\n"))

	r, release, err := openPayloadFile(path)
	if err != nil {
		t.Fatalf("openPayloadFile() error = %v", err)
	}
	defer release()

	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("reading payload: %v", err)
	}
	if string(got) != "first\nsecond\n" {
		t.Errorf("payload = %q, want %q", got, "first\nsecond\n")
	}
}

func TestIsGzip(t *testing.T) {
	t.Parallel()

	if isGzip(nil) || isGzip([]byte{0x1f}) || isGzip([]byte("AAAA")) {
		t.Error("isGzip accepted a non-gzip header")
	}
	if !isGzip([]byte{0x1f, 0x8b, 0x08}) {
		t.Error("isGzip rejected a gzip header")
	}
}

func writeGzipFile(t *testing.T, path string, data []byte) {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatalf("compressing payload: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("closing gzip writer: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}
