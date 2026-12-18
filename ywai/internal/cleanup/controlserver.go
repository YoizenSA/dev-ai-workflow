package cleanup

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
)

// The control server is gone from ywai, but an install that set it up keeps a
// `ywai serve` process running and brings it back on every login through a
// service manager. This pass retires it: disable + stop through the manager,
// stop a process started with `serve --background`, and remove what ywai
// wrote. Only the names ywai itself used are touched.
const (
	legacySystemdUnit  = "ywai-server.service"
	legacyLaunchdPlist = "com.ywai.server.plist"
	legacyLaunchdLabel = "com.ywai.server"
	legacyWindowsTask  = "ywai-server"
)

// Service-manager calls, indirected so tests never reach the real ones.
var (
	runSystemctl = func(args ...string) error { return runTool("systemctl", args...) }
	runLaunchctl = func(args ...string) error { return runTool("launchctl", args...) }
	runSchtasks  = func(args ...string) error { return runTool("schtasks", args...) }
)

// runTool runs a service-manager command. A missing tool is not an error
// worth reporting: the platform simply does not have that manager.
func runTool(name string, args ...string) error {
	if _, err := exec.LookPath(name); err != nil {
		return err
	}
	return exec.Command(name, args...).Run()
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func (c *collector) cleanLegacyControlServer(home string) {
	unitDir := filepath.Join(home, ".config", "systemd", "user")
	unit := filepath.Join(unitDir, legacySystemdUnit)
	want := filepath.Join(unitDir, "default.target.wants", legacySystemdUnit)
	plist := filepath.Join(home, "Library", "LaunchAgents", legacyLaunchdPlist)
	pidFile := filepath.Join(home, ".ywai", "serve.pid")

	// systemd user unit: disable --now stops the running server and removes
	// the wants link; daemon-reload forgets the unit.
	if fileExists(unit) || fileExists(want) {
		if c.opts.Apply {
			if err := runSystemctl("--user", "disable", "--now", legacySystemdUnit); err != nil {
				fmt.Printf("  Warning: could not disable %s (%v); stop it with `systemctl --user stop %s`\n", legacySystemdUnit, err, legacySystemdUnit)
			} else {
				c.logf("stopped and disabled %s", legacySystemdUnit)
			}
			_ = runSystemctl("--user", "daemon-reload")
		} else {
			c.logf("would stop and disable %s", legacySystemdUnit)
		}
		c.removePath(want, "legacy control server autostart link")
		c.removePath(unit, "legacy control server unit")
	}

	// launchd agent (macOS).
	if fileExists(plist) {
		if c.opts.Apply {
			if err := runLaunchctl("bootout", "gui/"+strconv.Itoa(os.Getuid())+"/"+legacyLaunchdLabel); err != nil {
				_ = runLaunchctl("unload", plist)
			}
			c.logf("stopped and unloaded %s", legacyLaunchdLabel)
		} else {
			c.logf("would stop and unload %s", legacyLaunchdLabel)
		}
		c.removePath(plist, "legacy control server agent")
	}

	// Logon scheduled task (Windows). The query is the dry run; delete only
	// on apply. A task that does not exist makes both fail, which is fine.
	if runtime.GOOS == "windows" {
		if c.opts.Apply {
			if err := runSchtasks("/delete", "/tn", legacyWindowsTask, "/f"); err == nil {
				c.logf("removed scheduled task %s", legacyWindowsTask)
			}
		}
	}

	// `ywai serve --background` wrote a pid file next to the data dir.
	if data, err := os.ReadFile(pidFile); err == nil {
		// Never ourselves: `ywai serve` runs this pass on its way out.
		if pid := legacyServerPID(data); pid > 0 && pid != os.Getpid() && isYwaiServeProcess(pid) {
			if c.opts.Apply {
				if err := stopProcess(pid); err != nil {
					fmt.Printf("  Warning: could not stop the legacy ywai server (PID %d): %v\n", pid, err)
				} else {
					c.logf("stopped legacy ywai server (PID %d)", pid)
				}
			} else {
				c.logf("would stop legacy ywai server (PID %d)", pid)
			}
		}
		c.removePath(pidFile, "legacy control server pid file")
	}
}

// legacyServerPID reads the first positive integer in a pid file.
func legacyServerPID(data []byte) int {
	s := string(data)
	for _, f := range fields(s) {
		if n, err := strconv.Atoi(f); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func fields(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			if cur != "" {
				out = append(out, cur)
				cur = ""
			}
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}
