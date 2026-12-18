package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAgentDetectionWithFakeBinary(t *testing.T) {
	tempDir := t.TempDir()
	binaryPath := filepath.Join(tempDir, "claude")
	if runtime.GOOS == "windows" {
		binaryPath += ".exe"
	}

	if err := os.WriteFile(binaryPath, []byte("#!/bin/sh"), 0o755); err != nil {
		t.Fatalf("Failed to create fake binary: %v", err)
	}

	t.Setenv("PATH", tempDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	bin := buildBinary(t)
	out := runYwai(t, bin, "install", "--dry-run")
	if !strings.Contains(out, "claude-code") {
		t.Errorf("expected claude-code in detected agents, got: %s", out)
	}
}

// With no binary on PATH, detection falls back to agent config dirs. Both
// outcomes are pinned, each in a sandboxed HOME so the result never depends
// on the machine running the tests.
func TestAgentErrorHandling(t *testing.T) {
	bin := buildBinary(t)

	t.Run("no agent anywhere", func(t *testing.T) {
		t.Setenv("PATH", "")
		out, err := runYwaiAllowFail(t, bin, "install", "--dry-run")
		if err == nil {
			t.Errorf("expected error with empty PATH and no config dir, got: %s", out)
		}
		if !strings.Contains(out, "no supported agents detected") {
			t.Errorf("expected 'no supported agents detected', got: %s", out)
		}
	})

	t.Run("detected by config dir", func(t *testing.T) {
		// omp is detected from ~/.omp/agent/models.yml even without a binary,
		// and it is a host setup installs for.
		home := sandboxHome(t)
		if err := os.MkdirAll(filepath.Join(home, ".omp", "agent"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, ".omp", "agent", "models.yml"), []byte("providers: {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", "")
		out, err := runYwaiAllowFail(t, bin, "install", "--dry-run")
		if err != nil {
			t.Fatalf("expected no error when an agent is detected by config dir, got: %v\noutput: %s", err, out)
		}
		if !strings.Contains(out, "Found: omp") {
			t.Errorf("expected omp detected by config dir, got: %s", out)
		}
	})
}

func TestBinarySearch(t *testing.T) {
	t.Run("find go binary", func(t *testing.T) {
		path, err := exec.LookPath("go")
		if err != nil {
			t.Skip("go not found in PATH")
		}
		if path == "" {
			t.Error("expected non-empty path for go")
		}
	})

	t.Run("find non-existent binary", func(t *testing.T) {
		_, err := exec.LookPath("binary-that-does-not-exist-12345")
		if err == nil {
			t.Error("expected error for non-existent binary")
		}
	})
}
