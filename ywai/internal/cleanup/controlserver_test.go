package cleanup

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// stubSupervisors replaces the service-manager calls with recorders and
// returns the recorded commands (cleaned up with the test).
func stubSupervisors(t *testing.T) *[]string {
	t.Helper()
	var calls []string
	rec := func(name string) func(args ...string) error {
		return func(args ...string) error {
			calls = append(calls, name+" "+strings.Join(args, " "))
			return nil
		}
	}
	prevSys, prevLaunch, prevTask := runSystemctl, runLaunchctl, runSchtasks
	runSystemctl, runLaunchctl, runSchtasks = rec("systemctl"), rec("launchctl"), rec("schtasks")
	t.Cleanup(func() { runSystemctl, runLaunchctl, runSchtasks = prevSys, prevLaunch, prevTask })
	return &calls
}

// The control server and its autostart were removed from ywai, but an install
// that set them up keeps a `ywai serve` running and brings it back on every
// login. The sweep retires it: disable + stop through the service manager,
// then remove what ywai wrote.
func TestCleanRetiresLegacyControlServer(t *testing.T) {
	home := t.TempDir()
	calls := stubSupervisors(t)

	unitDir := filepath.Join(home, ".config", "systemd", "user")
	unit := filepath.Join(unitDir, "ywai-server.service")
	want := filepath.Join(unitDir, "default.target.wants", "ywai-server.service")
	plist := filepath.Join(home, "Library", "LaunchAgents", "com.ywai.server.plist")
	pidFile := filepath.Join(home, ".ywai", "serve.pid")
	for p, body := range map[string]string{
		unit:    "[Service]\nExecStart=/usr/local/bin/ywai serve\n",
		want:    "/dev/null",
		plist:   "<?xml version=\"1.0\"?><plist></plist>",
		pidFile: "999999\n",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Dry run: reports, runs no service-manager command, changes nothing.
	dry := Run(Options{Home: home, Repo: t.TempDir(), Apply: false})
	joined := strings.Join(dry, "\n")
	for _, want := range []string{"ywai-server.service", "com.ywai.server.plist", "serve.pid"} {
		if !strings.Contains(joined, want) {
			t.Errorf("dry run should report %s, got:\n%s", want, joined)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("dry run must not talk to service managers, got %v", *calls)
	}
	for _, p := range []string{unit, want, plist, pidFile} {
		if !exists(p) {
			t.Errorf("dry run removed %s", p)
		}
	}

	Run(Options{Home: home, Repo: t.TempDir(), Apply: true})
	for _, p := range []string{unit, want, plist, pidFile} {
		if exists(p) {
			t.Errorf("apply should remove %s", p)
		}
	}
	ran := strings.Join(*calls, ";")
	for _, want := range []string{
		"systemctl --user disable --now ywai-server.service",
		"systemctl --user daemon-reload",
	} {
		if !strings.Contains(ran, want) {
			t.Errorf("apply should run %q, got:\n%s", want, ran)
		}
	}
}

// A pid file naming a process that is not `ywai serve` is stale or reused:
// the file goes, the process stays.
func TestCleanLegacyServerDoesNotKillForeignProcess(t *testing.T) {
	stubSupervisors(t)
	home := t.TempDir()
	pidFile := filepath.Join(home, ".ywai", "serve.pid")
	if err := os.MkdirAll(filepath.Dir(pidFile), 0o755); err != nil {
		t.Fatal(err)
	}
	// This test process is alive and is not `ywai serve`.
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	Run(Options{Home: home, Repo: t.TempDir(), Apply: true})

	if exists(pidFile) {
		t.Error("stale serve.pid should be removed")
	}
	if os.Getpid() == 0 {
		t.Fatal("unreachable")
	}
}
