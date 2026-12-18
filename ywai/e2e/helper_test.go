package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const buildTimeout = 30 * time.Second

// buildBinary compiles the ywai binary and returns its path.
// It includes timeout protection and proper error handling.
func buildBinary(t *testing.T) string {
	t.Helper()
	binName := "ywai-test"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}

	repoRoot := repoRoot(t)
	binPath := filepath.Join(t.TempDir(), binName)

	// Set up build command with timeout
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "go", "build", "-o", binPath, "./cmd/ywai")
	cmd.Dir = repoRoot
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	// Check if go command exists
	if _, err := exec.LookPath("go"); err != nil {
		t.Fatalf("go compiler not found: %v", err)
	}

	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			t.Fatalf("build timed out after %s", buildTimeout)
		}
		t.Fatalf("failed to build binary: %v", err)
	}

	// Verify the binary was created
	if _, err := os.Stat(binPath); err != nil {
		t.Fatalf("binary not found after build: %v", err)
	}

	return binPath
}

// repoRoot finds the repository root by looking for go.mod file.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	maxDepth := 10 // Prevent infinite loops
	depth := 0

	for depth < maxDepth {
		modPath := filepath.Join(dir, "go.mod")
		if _, err := os.Stat(modPath); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
		depth++
	}

	t.Fatal("could not find repo root (go.mod) within reasonable depth")
	return ""
}

// sandboxHomes memoizes one throwaway HOME per test (keyed by the *testing.T
// pointer), so a test can prepare fixtures in it and every ywai run of that
// test sees them.
var sandboxHomes sync.Map // *testing.T -> string

// sandboxHome returns the test's throwaway HOME, creating it on first use.
func sandboxHome(t *testing.T) string {
	t.Helper()
	if v, ok := sandboxHomes.Load(t); ok {
		return v.(string)
	}
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".config", "opencode"), 0o755); err != nil {
		t.Fatal(err)
	}
	sandboxHomes.Store(t, home)
	return home
}

// ywaiCommand builds the ywai process for a test. Every run gets a throwaway
// HOME and loses the host's OpenCode/XDG overrides, so no test — whatever
// flags it passes — can write into the developer's real agent configs. A
// bare `ywai install` once did exactly that from this suite.
func ywaiCommand(t *testing.T, bin string, args ...string) *exec.Cmd {
	t.Helper()
	home := sandboxHome(t)
	cmd := exec.Command(bin, args...)
	cmd.Dir = repoRoot(t)
	env := []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"XDG_CONFIG_HOME=",
		"OPENCODE_CONFIG_DIR=",
		"YWAI_TOKENBANK_URL=",
		"YWAI_TOKENBANK_KEY=",
	}
	for _, kv := range os.Environ() {
		switch {
		case strings.HasPrefix(kv, "HOME="), strings.HasPrefix(kv, "USERPROFILE="),
			strings.HasPrefix(kv, "XDG_CONFIG_HOME="), strings.HasPrefix(kv, "OPENCODE_CONFIG_DIR="),
			strings.HasPrefix(kv, "YWAI_TOKENBANK_URL="), strings.HasPrefix(kv, "YWAI_TOKENBANK_KEY="):
		default:
			env = append(env, kv)
		}
	}
	cmd.Env = env
	return cmd
}

// runYwai executes ywai command and returns its output.
// It fails the test if the command returns an error.
func runYwai(t *testing.T, bin string, args ...string) string {
	t.Helper()
	cmd := ywaiCommand(t, bin, args...)

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Logf("Command failed: %s %v", bin, args)
		t.Logf("Exit code: %v", err)
		t.Logf("Output: %s", out)
		t.Fatalf("ywai %s failed: %v\noutput: %s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// runYwaiAllowFail executes ywai command and returns both output and error.
// It does not fail the test if the command returns an error.
func runYwaiAllowFail(t *testing.T, bin string, args ...string) (string, error) {
	t.Helper()
	cmd := ywaiCommand(t, bin, args...)

	out, err := cmd.CombinedOutput()
	return string(out), err
}

// runYwaiWithError executes ywai and returns its output and error, without
// failing the test.
func runYwaiWithError(t *testing.T, bin string, args ...string) (string, error) {
	t.Helper()
	cmd := ywaiCommand(t, bin, args...)
	output, err := cmd.CombinedOutput()
	return string(output), err
}
