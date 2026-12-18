//go:build windows

package cleanup

import (
	"fmt"
	"os/exec"
	"strings"
)

// isYwaiServeProcess reports whether the task list shows pid as a ywai
// process. The image name is the only thing tasklist exposes.
func isYwaiServeProcess(pid int) bool {
	out, err := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "CSV", "/NH").Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), "ywai")
}

func stopProcess(pid int) error {
	return exec.Command("taskkill", "/PID", fmt.Sprintf("%d", pid), "/F").Run()
}
