package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Old autostart units still run `ywai serve` at login. Without a terminal the
// alias retires the legacy control server and exits: no listener, no browser.
func TestServeWithoutTTYRetiresLegacyServerAndExits(t *testing.T) {
	pidFile := filepath.Join(homeDirForCleanup(), ".ywai", "serve.pid")
	if err := os.MkdirAll(filepath.Dir(pidFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pidFile, []byte("not-a-pid\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opened := false
	orig := openBrowser
	openBrowser = func(string) { opened = true }
	t.Cleanup(func() { openBrowser = orig })

	if err := serveCmd.RunE(serveCmd, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
		t.Error("legacy pid file not removed")
	}
	if opened {
		t.Error("browser opened without a terminal")
	}
}

func TestServeAndUIKeepShorthands(t *testing.T) {
	for _, c := range []string{"port", "background"} {
		if serveCmd.Flags().Lookup(c) == nil {
			t.Fatalf("serve lost --%s", c)
		}
	}
	if f := serveCmd.Flags().ShorthandLookup("p"); f == nil || f.Name != "port" {
		t.Error("serve -p missing")
	}
	if f := serveCmd.Flags().ShorthandLookup("b"); f == nil || f.Name != "background" {
		t.Error("serve -b missing")
	}
	if f := uiCmd.Flags().ShorthandLookup("p"); f == nil || f.Name != "port" {
		t.Error("ui -p missing")
	}
}
