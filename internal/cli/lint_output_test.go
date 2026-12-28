package cli_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/internal/cli"
)

func TestLintCommandJSON(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "lint", "--json", fixture(t, "tx_lint_issues.env"))
	if code, _ := cli.ExitCode(err); code != cli.ExitDiffFound {
		t.Errorf("exit code = %d, want %d (err=%v)", code, cli.ExitDiffFound, err)
	}

	var envelope struct {
		SchemaVersion int              `json:"schemaVersion"`
		Issues        []map[string]any `json:"issues"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("--json output is not valid JSON: %v\n%s", err, stdout)
	}
	if envelope.SchemaVersion != 1 {
		t.Errorf("--json schemaVersion = %d, want 1", envelope.SchemaVersion)
	}
	findings := envelope.Issues
	if len(findings) == 0 {
		t.Fatal("--json output has no findings for the lint fixture")
	}
	for i, finding := range findings {
		for _, key := range []string{"rule", "severity", "path", "message", "hint"} {
			if _, ok := finding[key]; !ok {
				t.Errorf("finding %d is missing key %q: %v", i, key, finding)
			}
		}
	}

	clean, _, err := run(t, "", "lint", "--json", lintTestEnvelope(t, 100, true))
	if err != nil {
		t.Fatalf("clean --json returned error: %v", err)
	}
	var cleanDoc struct {
		SchemaVersion int              `json:"schemaVersion"`
		Issues        []map[string]any `json:"issues"`
	}
	if err := json.Unmarshal([]byte(clean), &cleanDoc); err != nil {
		t.Fatalf("clean --json is not valid JSON: %v\n%s", err, clean)
	}
	if cleanDoc.SchemaVersion != 1 || len(cleanDoc.Issues) != 0 {
		t.Errorf("clean --json = %s, want schemaVersion 1 with no issues", strings.TrimSpace(clean))
	}
}

func TestLintCommandSARIF(t *testing.T) {
	t.Parallel()

	stdout, _, err := run(t, "", "lint", "--format", "sarif", fixture(t, "tx_lint_issues.env"))
	if code, _ := cli.ExitCode(err); code != cli.ExitDiffFound {
		t.Errorf("exit code = %d, want %d (err=%v)", code, cli.ExitDiffFound, err)
	}

	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("--format sarif output is not valid JSON: %v\n%s", err, stdout)
	}
	if doc["version"] != "2.1.0" {
		t.Errorf("SARIF version = %v, want 2.1.0", doc["version"])
	}
	runs, ok := doc["runs"].([]any)
	if !ok || len(runs) == 0 {
		t.Fatalf("SARIF runs missing: %v", doc["runs"])
	}
	run := runs[0].(map[string]any)
	driver := run["tool"].(map[string]any)["driver"].(map[string]any)
	if driver["name"] != "lens" {
		t.Errorf("tool.driver.name = %v, want lens", driver["name"])
	}
	rules, ok := driver["rules"].([]any)
	if !ok || len(rules) == 0 {
		t.Fatalf("SARIF driver.rules missing: %v", driver["rules"])
	}
	results, ok := run["results"].([]any)
	if !ok || len(results) == 0 {
		t.Fatalf("SARIF results missing: %v", run["results"])
	}
	for i, raw := range results {
		result := raw.(map[string]any)
		for _, key := range []string{"ruleId", "level", "message", "locations"} {
			if _, ok := result[key]; !ok {
				t.Errorf("result %d is missing %q: %v", i, key, result)
			}
		}
	}
}

func TestLintCommandFormatJSONMatchesFlag(t *testing.T) {
	t.Parallel()

	viaFlag, _, _ := run(t, "", "lint", "--json", fixture(t, "tx_lint_issues.env"))
	viaFormat, _, _ := run(t, "", "lint", "--format", "json", fixture(t, "tx_lint_issues.env"))
	if viaFlag != viaFormat {
		t.Errorf("--json and --format json differ:\n%s\nvs\n%s", viaFlag, viaFormat)
	}
}

func TestLintCommandRejectsBadOutputFormat(t *testing.T) {
	t.Parallel()

	_, _, err := run(t, "", "lint", "--format", "xml", fixture(t, "tx_lint_issues.env"))
	if code, _ := cli.ExitCode(err); code != cli.ExitError {
		t.Errorf("unsupported --format exit code = %d, want %d (err=%v)", code, cli.ExitError, err)
	}
	_, _, err = run(t, "", "lint", "--json", "--format", "sarif", fixture(t, "tx_lint_issues.env"))
	if code, _ := cli.ExitCode(err); code != cli.ExitError {
		t.Errorf("conflicting --json/--format exit code = %d, want %d (err=%v)", code, cli.ExitError, err)
	}
}

func TestLintCommandConfigFlags(t *testing.T) {
	t.Parallel()

	t.Run("base fee raises threshold", func(t *testing.T) {
		t.Parallel()
		payload := lintTestEnvelope(t, 150, true)
		if _, _, err := run(t, "", "lint", payload); err != nil {
			t.Fatalf("default base fee flagged fee 150: %v", err)
		}
		stdout, _, err := run(t, "", "lint", "--base-fee", "200", payload)
		if code, _ := cli.ExitCode(err); code != cli.ExitDiffFound {
			t.Errorf("--base-fee 200 exit code = %d, want %d", code, cli.ExitDiffFound)
		}
		if !strings.Contains(stdout, "fee-below-minimum") || !strings.Contains(stdout, "200 stroop") {
			t.Errorf("--base-fee output does not report the custom threshold:\n%s", stdout)
		}
	})

	t.Run("disable rules suppresses findings", func(t *testing.T) {
		t.Parallel()
		payload := lintTestEnvelope(t, 0, false)
		stdout, _, err := run(t, "", "lint", "--disable-rules", "zero-fee-bid", payload)
		if code, _ := cli.ExitCode(err); code != cli.ExitDiffFound {
			t.Errorf("exit code = %d, want %d", code, cli.ExitDiffFound)
		}
		if strings.Contains(stdout, "zero-fee-bid") {
			t.Errorf("disabled rule still appeared:\n%s", stdout)
		}
		if !strings.Contains(stdout, "missing-signatures") {
			t.Errorf("remaining finding disappeared:\n%s", stdout)
		}
	})

	t.Run("rules selects only named rules", func(t *testing.T) {
		t.Parallel()
		payload := lintTestEnvelope(t, 0, false)
		stdout, _, err := run(t, "", "lint", "--rules", "missing-signatures", payload)
		if code, _ := cli.ExitCode(err); code != cli.ExitDiffFound {
			t.Errorf("exit code = %d, want %d", code, cli.ExitDiffFound)
		}
		if strings.Contains(stdout, "zero-fee-bid") || !strings.Contains(stdout, "missing-signatures") {
			t.Errorf("--rules did not select only missing-signatures:\n%s", stdout)
		}
	})

	t.Run("severity override changes level", func(t *testing.T) {
		t.Parallel()
		payload := lintTestEnvelope(t, 0, true)
		stdout, _, err := run(t, "", "lint", "--severity", "zero-fee-bid=WARN", "--json", payload)
		if code, _ := cli.ExitCode(err); code != cli.ExitDiffFound {
			t.Errorf("exit code = %d, want %d", code, cli.ExitDiffFound)
		}
		var envelope struct {
			SchemaVersion int              `json:"schemaVersion"`
			Issues        []map[string]any `json:"issues"`
		}
		if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, stdout)
		}
		findings := envelope.Issues
		found := false
		for _, finding := range findings {
			if finding["rule"] == "zero-fee-bid" {
				found = true
				if finding["severity"] != "WARN" {
					t.Errorf("severity = %v, want WARN", finding["severity"])
				}
			}
		}
		if !found {
			t.Errorf("zero-fee-bid finding missing: %v", findings)
		}
	})

	t.Run("unknown rule is rejected", func(t *testing.T) {
		t.Parallel()
		payload := lintTestEnvelope(t, 100, true)
		_, _, err := run(t, "", "lint", "--disable-rules", "not-a-rule", payload)
		if code, _ := cli.ExitCode(err); code != cli.ExitError {
			t.Errorf("unknown rule exit code = %d, want %d (err=%v)", code, cli.ExitError, err)
		}
	})
}

func TestLintSeverityThresholds(t *testing.T) {
	t.Parallel()

	payload := lintTestEnvelope(t, 0, true)
	baseArgs := []string{"lint", "--rules", "zero-fee-bid", "--severity", "zero-fee-bid=WARN"}

	t.Run("fail-on-warning exits 2 on warning-only findings", func(t *testing.T) {
		t.Parallel()
		args := append(append([]string{}, baseArgs...), "--fail-on-warning", payload)
		_, _, err := run(t, "", args...)
		if code, _ := cli.ExitCode(err); code != cli.ExitDiffFound {
			t.Errorf("exit code = %d, want %d (err=%v)", code, cli.ExitDiffFound, err)
		}
	})

	t.Run("min-severity error exits 0 when only warnings are present", func(t *testing.T) {
		t.Parallel()
		args := append(append([]string{}, baseArgs...), "--min-severity", "error", payload)
		stdout, _, err := run(t, "", args...)
		if err != nil {
			t.Fatalf("expected nil error for warning-only with --min-severity=error, got %v", err)
		}
		if !strings.Contains(stdout, "zero-fee-bid") {
			t.Errorf("expected warning to still be printed, got:\n%s", stdout)
		}
	})

	t.Run("min-severity warning exits 2 on warning-only findings", func(t *testing.T) {
		t.Parallel()
		args := append(append([]string{}, baseArgs...), "--min-severity", "warning", payload)
		_, _, err := run(t, "", args...)
		if code, _ := cli.ExitCode(err); code != cli.ExitDiffFound {
			t.Errorf("exit code = %d, want %d (err=%v)", code, cli.ExitDiffFound, err)
		}
	})

	t.Run("conflicting or invalid min-severity is rejected", func(t *testing.T) {
		t.Parallel()
		_, _, err := run(t, "", "lint", "--fail-on-warning", "--min-severity", "error", payload)
		if code, _ := cli.ExitCode(err); code != cli.ExitError {
			t.Errorf("conflict exit code = %d, want %d (err=%v)", code, cli.ExitError, err)
		}
		_, _, err = run(t, "", "lint", "--min-severity", "bogus", payload)
		if code, _ := cli.ExitCode(err); code != cli.ExitError {
			t.Errorf("invalid exit code = %d, want %d (err=%v)", code, cli.ExitError, err)
		}
	})
}
