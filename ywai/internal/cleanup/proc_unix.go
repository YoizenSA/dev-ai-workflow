//go:build !windows

package cleanup

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// processArgs returns a live process's argv, or nil when it cannot be read.
func processArgs(pid int) []string {
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil {
		return strings.Split(strings.TrimRight(string(data), "\x00"), "\x00")
	}
	// No /proc (macOS): ask ps for the command line.
	out, err := exec.Command("ps", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return nil
	}
	return strings.Fields(string(out))
}

// isYwaiServeProcess reports whether pid is a `ywai serve` process: the
// program's base name starts with "ywai" and an argument is exactly "serve".
// A stale or reused pid never matches, so nothing else gets signalled.
func isYwaiServeProcess(pid int) bool {
	args := processArgs(pid)
	if len(args) < 2 {
		return false
	}
	if !strings.HasPrefix(filepath.Base(args[0]), "ywai") {
		return false
	}
	for _, a := range args[1:] {
		if a == "serve" {
			return true
		}
	}
	return false
}

func stopProcess(pid int) error {
	return syscall.Kill(pid, syscall.SIGTERM)
}
