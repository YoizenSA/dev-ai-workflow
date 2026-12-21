package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/tokenbank"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/gentlai"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/selfupdate"
)

// Daily `ywai update --auto`: self-update on the install's own channel and
// re-apply managed state only when the version or TokenBank MCP list changed.
// Never restarts OpenCode, never prompts; output goes to ~/.ywai/auto-update.log.

const (
	schedLabel   = "com.yoizen.ywai-update"
	schedTask    = "ywai-update"
	cronMarker   = "# ywai-auto-update"
	autoChildEnv = "YWAI_AUTO_CHILD"
	autoLogLines = 200
)

func autoUpdateLogPath() string   { return filepath.Join(config.DataDir(), "auto-update.log") }
func autoUpdateStatePath() string { return filepath.Join(config.DataDir(), "auto-update.json") }
func autoUpdateLockPath() string  { return filepath.Join(config.DataDir(), "auto-update.lock") }

type autoUpdateState struct {
	LastRun       time.Time `json:"last_run"`
	Version       string    `json:"version"`
	TokenBankMCPs []string  `json:"tokenbank_mcps,omitempty"`
}

func loadAutoUpdateState() autoUpdateState {
	var s autoUpdateState
	if data, err := os.ReadFile(autoUpdateStatePath()); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

func saveAutoUpdateState(s autoUpdateState) {
	data, _ := json.MarshalIndent(s, "", "  ")
	_ = os.WriteFile(autoUpdateStatePath(), data, 0o600)
}

// autoUpdateBeta keeps the channel the install is on: the channel lives in the
// installed version, not in config, so a beta can never be pulled to stable.
func autoUpdateBeta(v string) bool { return selfupdate.IsPrerelease(v) }

func autoApplyOpts(agentName string) applyOpts {
	return applyOpts{
		Mode:            applyUpdate,
		Opts:            gentlai.InstallOptions{AgentName: agentName},
		OverwriteAgents: true,
		RestartOpenCode: false, // never kill a running session
	}
}

// needsApply: nil mcps means the list was unavailable, which counts as unchanged.
func needsApply(prev autoUpdateState, version string, mcps []string) bool {
	if prev.Version != version {
		return true
	}
	return mcps != nil && !slices.Equal(prev.TokenBankMCPs, mcps)
}

var errLocked = errors.New("another auto-update is running")

// acquireLock takes an exclusive lock file; one older than stale is a crashed
// run and is taken over.
func acquireLock(path string, stale time.Duration) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if os.IsExist(err) {
		if fi, e := os.Stat(path); e == nil && time.Since(fi.ModTime()) > stale {
			_ = os.Remove(path)
			f, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		}
	}
	if err != nil {
		if os.IsExist(err) {
			return nil, errLocked
		}
		return nil, err
	}
	fmt.Fprintf(f, "%d\n", os.Getpid())
	f.Close()
	return func() { _ = os.Remove(path) }, nil
}

func truncateLog(path string, keep int) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.SplitAfter(string(data), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) <= keep {
		return
	}
	_ = os.WriteFile(path, []byte(strings.Join(lines[len(lines)-keep:], "")), 0o600)
}

// runAutoUpdate is `ywai update --auto`. The first process takes the lock and
// re-runs itself with output to the log, so the re-exec after a self-update
// keeps logging and stays under the same lock.
func runAutoUpdate(agentName string) int {
	if os.Getenv(autoChildEnv) == "" {
		if cfg, err := config.LoadConfig(); err == nil && !cfg.AutoUpdateEnabled() {
			return 0
		}
		if err := config.EnsureDataDir(); err != nil {
			return 1
		}
		release, err := acquireLock(autoUpdateLockPath(), 2*time.Hour)
		if err != nil {
			return 0
		}
		defer release()
		truncateLog(autoUpdateLogPath(), autoLogLines)
		logf, err := os.OpenFile(autoUpdateLogPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return 1
		}
		defer logf.Close()
		fmt.Fprintf(logf, "\n=== auto-update %s ===\n", time.Now().Format(time.RFC3339))
		exe, err := os.Executable()
		if err != nil {
			return 1
		}
		c := exec.Command(exe, os.Args[1:]...)
		c.Env = append(os.Environ(), autoChildEnv+"=1")
		c.Stdout, c.Stderr = logf, logf
		// ponytail: on Windows reexecSelf detaches the new binary, so the lock
		// is released before it finishes; harmless for a daily job.
		if err := c.Run(); err != nil {
			return 1
		}
		return 0
	}

	if !strings.HasPrefix(strings.TrimPrefix(version, "v"), "dev") {
		// No `go install @latest` fallback here: it would move a beta to stable.
		run := selfupdate.Run
		if autoUpdateBeta(version) {
			run = selfupdate.RunBeta
		}
		nv, err := run(version)
		if err != nil {
			fmt.Printf("self-update failed: %v\n", err)
		} else if nv != "" {
			fmt.Printf("updated %s -> %s\n", version, nv)
			if exe, err := selfupdate.ResolvedExecutable(); err == nil {
				reexecSelf(exe)
			}
		}
	}

	cfg, err := config.LoadConfig()
	if err != nil {
		fmt.Printf("config: %v\n", err)
		return 1
	}
	var mcps []string
	if cfg.TokenBankURL != "" && cfg.TokenBankAPIKey != "" {
		if served := fetchTokenBankMCPs(cfg.TokenBankURL, cfg.TokenBankAPIKey); served != nil {
			mcps = tokenBankMCPKeys(served)
		}
	}
	prev := loadAutoUpdateState()
	next := autoUpdateState{LastRun: time.Now(), Version: version, TokenBankMCPs: mcps}
	if mcps == nil {
		next.TokenBankMCPs = prev.TokenBankMCPs
	}
	if !needsApply(prev, version, mcps) {
		// Skills sync on their own revisions; it only downloads what changed.
		if cfg.TokenBankURL != "" && cfg.TokenBankAPIKey != "" {
			if err := syncTokenBankSkills(cfg, detectAgentsForUI()); err != nil {
				fmt.Printf("skills: %v\n", err)
			}
		}
		fmt.Printf("up to date (%s)\n", version)
		saveAutoUpdateState(next)
		return 0
	}
	r := applyManaged(autoApplyOpts(agentName))
	if r.Fatal != nil {
		return 1 // state untouched: retried next run
	}
	saveAutoUpdateState(next)
	return r.exitCode()
}

// ── scheduler ────────────────────────────────────────────────────────────

// schedRun runs an external command; tests replace it.
var schedRun = func(stdin, name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	if stdin != "" {
		c.Stdin = strings.NewReader(stdin)
	}
	out, err := c.Output()
	return string(out), err
}

func autoCmdLine(exe string) string { return `"` + exe + `" update --auto` }

func systemdService(exe string) string {
	return "[Unit]\nDescription=Keep ywai up to date\n\n[Service]\nType=oneshot\nExecStart=" + autoCmdLine(exe) + "\n"
}

func systemdTimer() string {
	return "[Unit]\nDescription=Daily ywai auto-update\n\n[Timer]\nOnCalendar=daily\nPersistent=true\nRandomizedDelaySec=1h\n\n[Install]\nWantedBy=timers.target\n"
}

func launchdPlist(exe string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + schedLabel + `</string>
	<key>ProgramArguments</key>
	<array><string>` + exe + `</string><string>update</string><string>--auto</string></array>
	<key>StartInterval</key><integer>86400</integer>
	<key>RunAtLoad</key><true/>
</dict>
</plist>
`
}

func cronLine(exe string) string {
	return "17 12 * * * " + autoCmdLine(exe) + " >/dev/null 2>&1 " + cronMarker
}

func systemdDir(home string) string { return filepath.Join(home, ".config", "systemd", "user") }
func plistPath(home string) string {
	return filepath.Join(home, "Library", "LaunchAgents", schedLabel+".plist")
}

func withoutCron(tab string) string {
	var keep []string
	for _, l := range strings.Split(strings.TrimRight(tab, "\n"), "\n") {
		if l != "" && !strings.Contains(l, cronMarker) {
			keep = append(keep, l)
		}
	}
	if len(keep) == 0 {
		return ""
	}
	return strings.Join(keep, "\n") + "\n"
}

// installScheduler registers the daily job; safe to call on every setup/update.
func installScheduler(home, goos, exe string) error {
	switch goos {
	case "linux":
		if _, err := schedRun("", "systemctl", "--user", "show-environment"); err == nil {
			dir := systemdDir(home)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dir, "ywai-update.service"), []byte(systemdService(exe)), 0o644); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dir, "ywai-update.timer"), []byte(systemdTimer()), 0o644); err != nil {
				return err
			}
			_, _ = schedRun("", "systemctl", "--user", "daemon-reload")
			_, err := schedRun("", "systemctl", "--user", "enable", "--now", "ywai-update.timer")
			return err
		}
		tab, _ := schedRun("", "crontab", "-l")
		_, err := schedRun(withoutCron(tab)+cronLine(exe)+"\n", "crontab", "-")
		return err
	case "darwin":
		p := plistPath(home)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(launchdPlist(exe)), 0o644); err != nil {
			return err
		}
		_, _ = schedRun("", "launchctl", "unload", p)
		_, err := schedRun("", "launchctl", "load", "-w", p)
		return err
	case "windows":
		_, err := schedRun("", "schtasks", "/Create", "/F", "/SC", "DAILY", "/TN", schedTask, "/TR", autoCmdLine(exe))
		return err
	}
	return nil
}

// removeScheduler drops the job wherever it may live; missing entries are fine.
func removeScheduler(home, goos string) error {
	switch goos {
	case "linux":
		dir := systemdDir(home)
		if _, err := os.Stat(filepath.Join(dir, "ywai-update.timer")); err == nil {
			_, _ = schedRun("", "systemctl", "--user", "disable", "--now", "ywai-update.timer")
			_ = os.Remove(filepath.Join(dir, "ywai-update.timer"))
			_ = os.Remove(filepath.Join(dir, "ywai-update.service"))
			_, _ = schedRun("", "systemctl", "--user", "daemon-reload")
		}
		if tab, err := schedRun("", "crontab", "-l"); err == nil && strings.Contains(tab, cronMarker) {
			_, err := schedRun(withoutCron(tab), "crontab", "-")
			return err
		}
	case "darwin":
		p := plistPath(home)
		if _, err := os.Stat(p); err == nil {
			_, _ = schedRun("", "launchctl", "unload", "-w", p)
			return os.Remove(p)
		}
	case "windows":
		_, _ = schedRun("", "schtasks", "/Delete", "/F", "/TN", schedTask)
	}
	return nil
}

// syncScheduler installs or removes the job to match the config.
func syncScheduler(home, goos, exe string, cfg *config.UserConfig, dryRun bool) {
	if !cfg.AutoUpdateEnabled() {
		if dryRun {
			fmt.Println("  Would remove the daily auto-update job")
			return
		}
		if err := removeScheduler(home, goos); err != nil {
			fmt.Printf("  Warning: remove auto-update job: %v\n", err)
		}
		fmt.Println("  auto-update off")
		return
	}
	if dryRun {
		fmt.Printf("  Would schedule a daily auto-update (%s):\n", goos)
		switch goos {
		case "linux":
			fmt.Printf("--- %s/ywai-update.service\n%s--- ywai-update.timer\n%s--- cron fallback\n%s\n",
				systemdDir(home), systemdService(exe), systemdTimer(), cronLine(exe))
		case "darwin":
			fmt.Printf("--- %s\n%s", plistPath(home), launchdPlist(exe))
		case "windows":
			fmt.Printf("  schtasks /Create /F /SC DAILY /TN %s /TR %s\n", schedTask, autoCmdLine(exe))
		}
		return
	}
	if err := installScheduler(home, goos, exe); err != nil {
		fmt.Printf("  Warning: schedule auto-update: %v\n", err)
		return
	}
	fmt.Println("  ✓ daily auto-update scheduled")
}

// applyScheduler is the applyManaged/UI/uninstall entry point.
func applyScheduler(cfg *config.UserConfig, dryRun bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	exe, err := selfupdate.ResolvedExecutable()
	if err != nil {
		return
	}
	syncScheduler(home, runtime.GOOS, exe, cfg, dryRun)
}

// tokenBankMCPKeys fingerprints every served row (remote, local and builtin
// policy), so any change TokenBank makes to the list triggers a re-apply.
func tokenBankMCPKeys(served []tokenbank.InternalMCP) []string {
	keys := []string{}
	for _, m := range served {
		if m.ID == "" {
			continue
		}
		env := make([]string, 0, len(m.Env))
		for _, e := range m.Env {
			env = append(env, e.Name)
		}
		keys = append(keys, strings.Join([]string{m.ID, m.Type, m.Install, m.URL,
			strings.Join(m.Command, " "), strings.Join(env, ",")}, "|"))
	}
	slices.Sort(keys)
	return keys
}
