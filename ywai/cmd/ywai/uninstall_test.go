package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

// Uninstall removes only MCP servers ywai owns: the ones it wires, its
// default/opt-in/retired ids, and catalog ids the user selected through ywai.
func TestUninstallMCPIDsOnlyYwaiOwned(t *testing.T) {
	// github moved to TokenBank: older ywai wrote it, so it is still ywai's.
	// grafana was installed from TokenBank. my-own belongs to the user.
	installed := []string{"context7", "engram", "github", "grafana", "my-own", "postgres", "trail"}
	cfg := &config.UserConfig{MCP: []string{"context7", "postgres"}, TokenBankMCPs: []string{"grafana"}}
	got := uninstallMCPIDs(installed, cfg)
	want := []string{"context7", "engram", "github", "grafana", "postgres", "trail"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Uninstall never walks the current directory: a repo's .atl stays.
func TestUninstallLeavesCwdAlone(t *testing.T) {
	dir := t.TempDir()
	atl := filepath.Join(dir, "sub", ".atl")
	if err := os.MkdirAll(atl, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	removeYwaiAgents(false)
	if _, err := os.Stat(atl); err != nil {
		t.Errorf("uninstall removed %s from the cwd", atl)
	}
}
