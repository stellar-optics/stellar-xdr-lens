package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// sharedLensBinary is built once in TestMain and reused by every E2E test.
// Tests may run in parallel because the executable is read-only after build.
var sharedLensBinary string

func TestMain(m *testing.M) {
	code, err := runE2ESuite(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e setup:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func runE2ESuite(m *testing.M) (int, error) {
	root, err := repoRootPath()
	if err != nil {
		return 0, err
	}
	bin, cleanup, err := prepareLensBinary(root, os.Getenv("LENS_E2E_BINARY"))
	if err != nil {
		return 0, err
	}
	defer cleanup()
	sharedLensBinary = bin
	return m.Run(), nil
}

func repoRootPath() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..")), nil
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := repoRootPath()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// prepareLensBinary returns the executable for the E2E suite. When override
// (LENS_E2E_BINARY) is set it is used as-is and no build runs. Otherwise the
// binary is built once into a temporary directory; cleanup removes it.
func prepareLensBinary(root, override string) (string, func(), error) {
	if override != "" {
		abs, err := filepath.Abs(override)
		if err != nil {
			return "", nil, fmt.Errorf("resolving LENS_E2E_BINARY: %w", err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", nil, fmt.Errorf("LENS_E2E_BINARY %s: %w", abs, err)
		}
		if info.IsDir() {
			return "", nil, fmt.Errorf("LENS_E2E_BINARY %s is a directory", abs)
		}
		return abs, func() {}, nil
	}

	dir, err := os.MkdirTemp("", "lens-e2e-*")
	if err != nil {
		return "", nil, fmt.Errorf("creating temporary directory: %w", err)
	}
	bin := filepath.Join(dir, "lens"+exeSuffix())
	args := []string{"build"}
	if e2eRaceEnabled {
		args = append(args, "-race")
	}
	args = append(args, "-o", bin, "./cmd/lens")
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, fmt.Errorf("building lens binary: %w\n%s", err, output)
	}
	return bin, func() { _ = os.RemoveAll(dir) }, nil
}

func fixturePath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "testdata", name+".txt")
}

func fixtureValue(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(fixturePath(t, name))
	if err != nil {
		t.Fatalf("reading fixture %s: %v", name, err)
	}
	return strings.TrimSpace(string(b))
}

func lensBinary(t *testing.T) string {
	t.Helper()
	if sharedLensBinary == "" {
		t.Fatal("shared lens binary was not built; TestMain must run first")
	}
	return sharedLensBinary
}

func TestSharedLensBinaryIsReused(t *testing.T) {
	first := lensBinary(t)
	second := lensBinary(t)
	if first != second {
		t.Fatalf("lensBinary returned different paths: %q and %q", first, second)
	}
	if _, err := os.Stat(first); err != nil {
		t.Fatalf("shared lens binary %s is not accessible: %v", first, err)
	}
}

func TestPrepareLensBinaryHonoursOverride(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	bin, cleanup, err := prepareLensBinary("", exe)
	if err != nil {
		t.Fatalf("prepareLensBinary with override: %v", err)
	}
	defer cleanup()
	if bin != exe {
		t.Fatalf("prepareLensBinary with override = %q, want %q", bin, exe)
	}
}

func runLens(t *testing.T, env []string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.Command(lensBinary(t), args...)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func TestDecodeCommandE2E(t *testing.T) {
	t.Parallel()

	stdout, stderr, err := runLens(t, nil, "decode", fixtureValue(t, "tx_success.env"))
	if err != nil {
		t.Fatalf("decode command failed: %v\n%s", err, stderr)
	}
	for _, want := range []string{"TransactionEnvelope", "SourceAccount", "Operations"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("decode output does not contain %q\n%s", want, stdout)
		}
	}
}

func TestDecodeJSONCommandE2E(t *testing.T) {
	t.Parallel()

	stdout, stderr, err := runLens(t, nil, "decode", "--json", fixtureValue(t, "tx_success.env"))
	if err != nil {
		t.Fatalf("decode --json failed: %v\n%s", err, stderr)
	}

	var doc struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("decode --json output is not valid JSON: %v\n%s", err, stdout)
	}
	if doc.Type != "TransactionEnvelope" {
		t.Fatalf("type = %q, want TransactionEnvelope", doc.Type)
	}
	if len(doc.Value) == 0 {
		t.Fatal("json value is empty")
	}
}

func TestExplainCommandE2E(t *testing.T) {
	t.Parallel()

	stdout, stderr, err := runLens(t, nil,
		"explain",
		fixtureValue(t, "tx_failed.env"),
		"--result", fixtureValue(t, "tx_failed.res"),
	)
	if err != nil {
		t.Fatalf("explain command failed: %v\n%s", err, stderr)
	}
	for _, want := range []string{
		"failed at operation 0",
		"invoke_host_function",
		"Outcome",
		"tx_fee_bump_inner_failed",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("explain output does not contain %q\n%s", want, stdout)
		}
	}
}

func TestDiffCommandE2E(t *testing.T) {
	t.Parallel()

	stdout, stderr, err := runLens(t, nil,
		"diff",
		fixturePath(t, "tx_success.env"),
		fixturePath(t, "tx_failed.env"),
	)
	if err != nil {
		t.Fatalf("diff command failed: %v\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "TransactionEnvelope") && !strings.Contains(stdout, "Result") {
		t.Fatalf("diff output missing expected structure\n%s", stdout)
	}
	if !strings.Contains(stdout, "changed") && !strings.Contains(stdout, "~") {
		t.Fatalf("diff output missing changes\n%s", stdout)
	}
}

func TestResultDiffCommandE2E(t *testing.T) {
	t.Parallel()

	stdout, stderr, err := runLens(t, nil,
		"result-diff",
		fixturePath(t, "tx_failed.env"),
		fixturePath(t, "tx_failed.res"),
	)
	if err != nil {
		t.Fatalf("result-diff command failed: %v\n%s", err, stderr)
	}
	for _, want := range []string{"tx_fee_bump_inner_failed", "Operations (1)", "invoke_host_function_trapped"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("result-diff output does not contain %q\n%s", want, stdout)
		}
	}
}

func TestDiffModesCommandE2E(t *testing.T) {
	t.Parallel()

	stats, stderr, err := runLens(t, nil, "diff", "--stats",
		fixturePath(t, "tx_soroban.res"), fixturePath(t, "tx_failed.res"))
	if err != nil {
		t.Fatalf("diff --stats failed: %v\n%s", err, stderr)
	}
	if !strings.Contains(stats, "change(s):") {
		t.Fatalf("diff --stats output missing summary\n%s", stats)
	}

	footprint, stderr, err := runLens(t, nil, "diff", "--footprint",
		fixturePath(t, "tx_soroban.env"), fixturePath(t, "tx_failed.env"))
	if err != nil {
		t.Fatalf("diff --footprint failed: %v\n%s", err, stderr)
	}
	for _, want := range []string{"read-only:", "read-write:"} {
		if !strings.Contains(footprint, want) {
			t.Fatalf("diff --footprint output does not contain %q\n%s", want, footprint)
		}
	}
}

func TestCLIIgnoresProxyEnvironmentE2E(t *testing.T) {
	t.Parallel()

	stdout, stderr, err := runLens(t,
		[]string{
			"HTTP_PROXY=http://proxy.invalid:8080",
			"HTTPS_PROXY=http://proxy.invalid:8080",
			"ALL_PROXY=http://proxy.invalid:8080",
			"NO_PROXY=",
		},
		"decode", fixtureValue(t, "tx_success.env"),
	)
	if err != nil {
		t.Fatalf("decode with proxy env failed: %v\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "TransactionEnvelope") {
		t.Fatalf("proxy-environmented decode output missing expected payload\n%s", stdout)
	}
}
