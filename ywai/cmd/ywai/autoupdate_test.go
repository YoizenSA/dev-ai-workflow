package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

type fakeRun struct {
	calls   []string
	fail    map[string]bool // command prefix -> fail
	outputs map[string]string
}

func (f *fakeRun) run(stdin, name string, args ...string) (string, error) {
	line := strings.TrimSpace(name + " " + strings.Join(args, " "))
	if stdin != "" {
		line += " <<" + stdin
	}
	f.calls = append(f.calls, line)
	for p := range f.fail {
		if strings.HasPrefix(line, p) {
			return "", os.ErrNotExist
		}
	}
	return f.outputs[name+" "+strings.Join(args, " ")], nil
}

func (f *fakeRun) ran(prefix string) bool {
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func withRunner(t *testing.T, f *fakeRun) {
	t.Helper()
	old := schedRun
	schedRun = f.run
	t.Cleanup(func() { schedRun = old })
}

func TestSchedulerContent(t *testing.T) {
	exe := "/opt/ywai/bin/ywai"
	svc := systemdService(exe)
	if !strings.Contains(svc, `ExecStart="/opt/ywai/bin/ywai" update --auto`) || !strings.Contains(svc, "Type=oneshot") {
		t.Fatalf("service:\n%s", svc)
	}
	tm := systemdTimer()
	for _, want := range []string{"OnCalendar=daily", "Persistent=true", "RandomizedDelaySec=1h", "WantedBy=timers.target"} {
		if !strings.Contains(tm, want) {
			t.Fatalf("timer missing %q:\n%s", want, tm)
		}
	}
	pl := launchdPlist(exe)
	for _, want := range []string{"<string>" + schedLabel + "</string>", "<string>" + exe + "</string>", "<string>--auto</string>", "<integer>86400</integer>", "<key>RunAtLoad</key>"} {
		if !strings.Contains(pl, want) {
			t.Fatalf("plist missing %q:\n%s", want, pl)
		}
	}
	if cl := cronLine(exe); !strings.HasSuffix(cl, cronMarker) || !strings.Contains(cl, `"/opt/ywai/bin/ywai" update --auto`) {
		t.Fatalf("cron: %s", cl)
	}
}

func TestInstallRemoveScheduler_SystemdUser(t *testing.T) {
	home := t.TempDir()
	f := &fakeRun{}
	withRunner(t, f)
	if err := installScheduler(home, "linux", "/x/ywai"); err != nil {
		t.Fatal(err)
	}
	unit := filepath.Join(home, ".config", "systemd", "user", "ywai-update.timer")
	if _, err := os.Stat(unit); err != nil {
		t.Fatalf("timer not written: %v", err)
	}
	if !f.ran("systemctl --user enable --now ywai-update.timer") {
		t.Fatalf("timer not enabled: %v", f.calls)
	}
	if f.ran("crontab") {
		t.Fatalf("cron used although systemd is available: %v", f.calls)
	}
	if err := removeScheduler(home, "linux"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(unit); !os.IsNotExist(err) {
		t.Fatal("timer still present after remove")
	}
	if !f.ran("systemctl --user disable --now ywai-update.timer") {
		t.Fatalf("timer not disabled: %v", f.calls)
	}
}

func TestInstallScheduler_CronFallbackIsIdempotent(t *testing.T) {
	home := t.TempDir()
	f := &fakeRun{fail: map[string]bool{"systemctl": true}, outputs: map[string]string{
		"crontab -l": "0 1 * * * backup\n" + cronLine("/old/ywai") + "\n",
	}}
	withRunner(t, f)
	if err := installScheduler(home, "linux", "/x/ywai"); err != nil {
		t.Fatal(err)
	}
	last := f.calls[len(f.calls)-1]
	if !strings.HasPrefix(last, "crontab - <<") || strings.Count(last, cronMarker) != 1 ||
		!strings.Contains(last, "backup") || strings.Contains(last, "/old/ywai") {
		t.Fatalf("crontab write: %q", last)
	}
	if err := removeScheduler(home, "linux"); err != nil {
		t.Fatal(err)
	}
	last = f.calls[len(f.calls)-1]
	if strings.Contains(last, cronMarker) || !strings.Contains(last, "backup") {
		t.Fatalf("cron remove: %q", last)
	}
}

func TestInstallRemoveScheduler_Darwin(t *testing.T) {
	home := t.TempDir()
	f := &fakeRun{}
	withRunner(t, f)
	if err := installScheduler(home, "darwin", "/x/ywai"); err != nil {
		t.Fatal(err)
	}
	pl := filepath.Join(home, "Library", "LaunchAgents", schedLabel+".plist")
	if _, err := os.Stat(pl); err != nil || !f.ran("launchctl load -w "+pl) {
		t.Fatalf("plist not loaded: %v %v", err, f.calls)
	}
	_ = removeScheduler(home, "darwin")
	if _, err := os.Stat(pl); !os.IsNotExist(err) {
		t.Fatal("plist still present")
	}
}

func TestInstallRemoveScheduler_Windows(t *testing.T) {
	f := &fakeRun{}
	withRunner(t, f)
	_ = installScheduler(t.TempDir(), "windows", `C:\ywai\ywai.exe`)
	if !f.ran(`schtasks /Create /F /SC DAILY /TN ywai-update /TR "C:\ywai\ywai.exe" update --auto`) {
		t.Fatalf("schtasks create: %v", f.calls)
	}
	_ = removeScheduler(t.TempDir(), "windows")
	if !f.ran("schtasks /Delete /F /TN ywai-update") {
		t.Fatalf("schtasks delete: %v", f.calls)
	}
}

func TestSyncScheduler_OptOutRemoves(t *testing.T) {
	home := t.TempDir()
	f := &fakeRun{}
	withRunner(t, f)
	syncScheduler(home, "linux", "/x/ywai", &config.UserConfig{}, false)
	if !f.ran("systemctl --user enable --now ywai-update.timer") {
		t.Fatalf("default must install, got %v", f.calls)
	}
	f.calls = nil
	off := false
	syncScheduler(home, "linux", "/x/ywai", &config.UserConfig{AutoUpdate: &off}, false)
	if f.ran("systemctl --user enable") || !f.ran("systemctl --user disable --now ywai-update.timer") {
		t.Fatalf("opt-out must remove, got %v", f.calls)
	}
}

func TestAutoUpdateLock(t *testing.T) {
	p := filepath.Join(t.TempDir(), "auto-update.lock")
	release, err := acquireLock(p, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireLock(p, time.Hour); err == nil {
		t.Fatal("second run must not get the lock")
	}
	release()
	r2, err := acquireLock(p, time.Hour)
	if err != nil {
		t.Fatal("lock not released")
	}
	r2()
	// A stale lock (crashed run) is taken over.
	_ = os.WriteFile(p, nil, 0o600)
	old := time.Now().Add(-3 * time.Hour)
	_ = os.Chtimes(p, old, old)
	if r3, err := acquireLock(p, 2*time.Hour); err != nil {
		t.Fatal("stale lock must be taken over")
	} else {
		r3()
	}
}

func TestAutoUpdateKeepsChannel(t *testing.T) {
	if !autoUpdateBeta("8.26.0-beta.17") || !autoUpdateBeta("v8.26.0-beta.1") {
		t.Fatal("beta install must stay on beta")
	}
	if autoUpdateBeta("8.24.8") {
		t.Fatal("stable install must stay on stable")
	}
}

func TestAutoApplyNeverRestartsOpenCode(t *testing.T) {
	o := autoApplyOpts("")
	if o.RestartOpenCode || o.Mode != applyUpdate {
		t.Fatalf("auto apply opts: %+v", o)
	}
}

func TestAutoUpdateNeedsApply(t *testing.T) {
	prev := autoUpdateState{Version: "1.0.0", TokenBankMCPs: []string{"a", "b"}}
	if needsApply(prev, "1.0.0", []string{"a", "b"}) {
		t.Fatal("same version + same MCPs is a no-op")
	}
	if needsApply(prev, "1.0.0", nil) {
		t.Fatal("unavailable MCP list counts as unchanged")
	}
	if !needsApply(prev, "1.0.1", []string{"a", "b"}) || !needsApply(prev, "1.0.0", []string{"a"}) {
		t.Fatal("version or MCP change must re-apply")
	}
}

func TestTruncateLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log")
	var b strings.Builder
	for i := 0; i < 300; i++ {
		b.WriteString("line\n")
	}
	_ = os.WriteFile(p, []byte(b.String()), 0o600)
	truncateLog(p, 200)
	data, _ := os.ReadFile(p)
	if n := strings.Count(string(data), "\n"); n != 200 {
		t.Fatalf("got %d lines", n)
	}
}

func TestAutoUpdateConfigDefault(t *testing.T) {
	if !(&config.UserConfig{}).AutoUpdateEnabled() {
		t.Fatal("auto update defaults on")
	}
	off := false
	if (&config.UserConfig{AutoUpdate: &off}).AutoUpdateEnabled() {
		t.Fatal("auto_update: false opts out")
	}
}
