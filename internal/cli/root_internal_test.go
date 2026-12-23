package cli

import (
	"runtime/debug"
	"testing"
)

func TestBuildInfoFromInjectedBuildInfo(t *testing.T) {
	t.Parallel()

	bi := &debug.BuildInfo{
		Main: debug.Module{Path: "github.com/stellar-optics/stellar-xdr-lens", Version: "v0.2.1"},
		Deps: []*debug.Module{
			{Path: "github.com/stellar/go-stellar-sdk", Version: "v0.7.3"},
			{Path: "github.com/stellar/go-xdr", Version: "v0.0.0-20260806060815-dc590f17552a"},
		},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "abc123def456"},
			{Key: "vcs.modified", Value: "true"},
			{Key: "vcs.time", Value: "2026-12-22T10:00:00Z"},
		},
	}

	got := buildInfoFrom(bi, "dev", "", "", "go1.25.0")
	if got.Version != "v0.2.1" {
		t.Errorf("Version = %q, want v0.2.1", got.Version)
	}
	if got.Commit != "abc123def456" {
		t.Errorf("Commit = %q, want abc123def456", got.Commit)
	}
	if !got.Dirty {
		t.Error("Dirty = false, want true for vcs.modified=true")
	}
	if got.Date != "2026-12-22T10:00:00Z" {
		t.Errorf("Date = %q, want 2026-12-22T10:00:00Z", got.Date)
	}
	if got.GoVersion != "go1.25.0" || got.GoVersionLegacy != "go1.25.0" {
		t.Errorf("GoVersion = %q, go_version = %q, want go1.25.0", got.GoVersion, got.GoVersionLegacy)
	}
	if got.SDKVersion != "v0.7.3" {
		t.Errorf("SDKVersion = %q, want v0.7.3", got.SDKVersion)
	}
	if got.XDRVersion != "v0.0.0-20260806060815-dc590f17552a" {
		t.Errorf("XDRVersion = %q, want go-xdr version", got.XDRVersion)
	}
}

func TestBuildInfoFromLdflagsOverride(t *testing.T) {
	t.Parallel()

	bi := &debug.BuildInfo{
		Main: debug.Module{Version: "v0.2.1"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "abc123"},
			{Key: "vcs.modified", Value: "false"},
		},
	}

	got := buildInfoFrom(bi, "v9.9.9", "deadbeef", "2026-01-01T00:00:00Z", "go1.25.0")
	if got.Version != "v9.9.9" || got.Commit != "deadbeef" || got.Date != "2026-01-01T00:00:00Z" {
		t.Errorf("ldflags values were overridden: %+v", got)
	}
	if got.Dirty {
		t.Error("Dirty = true, want false for vcs.modified=false")
	}
}

func TestBuildInfoFromNilFallsBackToDev(t *testing.T) {
	t.Parallel()

	got := buildInfoFrom(nil, "", "", "", "")
	if got.Version != "dev" || got.Commit != "unknown" || got.Date != "unknown" {
		t.Errorf("unexpected fallback build info: %+v", got)
	}
}
