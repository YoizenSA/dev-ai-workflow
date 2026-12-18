package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	bin := buildBinary(t)
	out := runYwai(t, bin, "--version")
	if !strings.Contains(out, "ywai version") {
		t.Fatalf("expected version output, got: %s", out)
	}
}

func TestVersionWithErrorHandling(t *testing.T) {
	// Test version command with a non-existent binary
	_, err := runYwaiWithError(t, "non-existent-binary", "--version")
	if err == nil {
		t.Error("expected error for non-existent binary, got nil")
	}
}

func TestHelp(t *testing.T) {
	bin := buildBinary(t)
	out := runYwai(t, bin, "--help")

	expected := []string{"install", "update", "skills"}
	for _, cmd := range expected {
		if !strings.Contains(out, cmd) {
			t.Errorf("expected %q in help output, got: %s", cmd, out)
		}
	}
}

func TestHelpEmptyBinary(t *testing.T) {
	// Test help with empty binary name
	_, err := runYwaiWithError(t, "", "--help")
	if err == nil {
		t.Error("expected error for empty binary name, got nil")
	}
}

func TestInstallHelp(t *testing.T) {
	bin := buildBinary(t)
	out := runYwai(t, bin, "install", "--help")

	requiredFlags := []string{"--agent", "--dry-run"}
	for _, flag := range requiredFlags {
		if !strings.Contains(out, flag) {
			t.Errorf("expected flag %q in install help, got: %s", flag, out)
		}
	}
}

func TestInstallHelpWithErrorHandling(t *testing.T) {
	bin := buildBinary(t)
	out, err := runYwaiAllowFail(t, bin, "install", "--help", "--unknown-flag")
	if !strings.Contains(out, "--agent") {
		t.Errorf("help output should still contain --agent, got: %s, err: %v", out, err)
	}
}

func TestCrossPlatformPathHandling(t *testing.T) {
	bin := buildBinary(t)

	absBin, err := filepath.Abs(bin)
	if err == nil {
		out, err := runYwaiWithError(t, absBin, "--version")
		if err != nil && !strings.Contains(out, "ywai version") {
			t.Errorf("expected version output with absolute path, got: %s (error: %v)", out, err)
		}
	}
}

func TestMultipleFlagCombinations(t *testing.T) {
	bin := buildBinary(t)
	out, _ := runYwaiAllowFail(t, bin, "--version", "--help")
	if !strings.Contains(out, "version") && !strings.Contains(out, "help") && !strings.Contains(out, "Usage") {
		t.Error("expected some output when mixing version and help flags")
	}
}

// clearTokenBankEnv makes the non-interactive guard deterministic: inherited
// credentials would count as an explicit opt-in and let setup proceed.
func clearTokenBankEnv(t *testing.T) {
	t.Helper()
	t.Setenv("YWAI_TOKENBANK_URL", "")
	t.Setenv("YWAI_TOKENBANK_KEY", "")
}

func TestBinaryExitCodeHandling(t *testing.T) {
	bin := buildBinary(t)
	clearTokenBankEnv(t)

	// Test invalid command
	_, err := runYwaiWithError(t, bin, "invalid-command")
	if err == nil {
		t.Error("expected error for invalid command")
	}

	// A bare non-interactive setup must refuse instead of installing on
	// whatever machine runs the tests.
	out, err := runYwaiWithError(t, bin, "install")
	if err == nil {
		t.Fatalf("expected non-interactive `ywai install` to fail, got: %s", out)
	}
	if !strings.Contains(out, "stdin is not a terminal") {
		t.Errorf("expected the non-interactive guard message, got: %s", out)
	}
	if strings.Contains(out, "=== ywai setup ===") {
		t.Errorf("the guard must fire before the pipeline starts, got: %s", out)
	}
}

// The guard is the only thing between a test harness and a real install: an
// explicit opt-in (--dry-run) is what makes a non-interactive run proceed.
func TestNonInteractiveSetupRequiresExplicitOptIn(t *testing.T) {
	withFakeAgent(t)
	bin := buildBinary(t)
	clearTokenBankEnv(t)

	for _, args := range [][]string{
		{"setup"},
		{"tokenbank", "setup"},
	} {
		out, err := runYwaiWithError(t, bin, args...)
		if err == nil {
			t.Errorf("ywai %s must fail non-interactively, got: %s", strings.Join(args, " "), out)
		}
		if !strings.Contains(out, "stdin is not a terminal") {
			t.Errorf("ywai %s: expected guard message, got: %s", strings.Join(args, " "), out)
		}
	}

	out := runYwai(t, bin, "setup", "--dry-run")
	if !strings.Contains(out, "=== ywai setup ===") {
		t.Errorf("--dry-run must be allowed non-interactively, got: %s", out)
	}
}

// Groups were removed (Q1). The help output must not advertise them anymore,
// and the command itself must be gone.
func TestGroupsCommandRemoved(t *testing.T) {
	bin := buildBinary(t)

	helpOut := runYwai(t, bin, "--help")
	if strings.Contains(helpOut, "\n  groups") {
		t.Errorf("groups subcommand should be removed, got: %s", helpOut)
	}

	_, err := runYwaiWithError(t, bin, "groups")
	if err == nil {
		t.Error("expected `ywai groups` to be an unknown command")
	}
}

func TestInstallHelpShowsSetupFlags(t *testing.T) {
	bin := buildBinary(t)
	out := runYwai(t, bin, "install", "--help")

	for _, flag := range []string{"--url", "--key", "--dry-run", "--agent"} {
		if !strings.Contains(out, flag) {
			t.Errorf("expected %q flag in install --help output, got: %s", flag, out)
		}
	}
	// Deprecated flags stay accepted for one release but are hidden.
	for _, flag := range []string{"--group", "--all-groups"} {
		if strings.Contains(out, flag) {
			t.Errorf("deprecated flag %q must not show in help output", flag)
		}
	}
}

func TestInstallDryRunWithGroup(t *testing.T) {
	withFakeAgent(t)
	bin := buildBinary(t)
	out := runYwai(t, bin, "install", "--dry-run", "--group", "core")

	// Should not crash with FATAL errors
	if strings.Contains(out, "FATAL") {
		t.Errorf("install --dry-run --group core should not produce FATAL errors, got: %s", out)
	}
	// Should complete the dry-run flow
	if !strings.Contains(out, "=== Done! ===") {
		t.Errorf("expected dry-run to complete, got: %s", out)
	}
	// Should mention the group-related flag in its output (the command parsed it without error)
	if strings.Contains(out, "unknown flag") {
		t.Errorf("--group flag should be recognised, got: %s", out)
	}
}
