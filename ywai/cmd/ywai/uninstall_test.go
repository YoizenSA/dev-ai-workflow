package main

import (
	"reflect"
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

// Uninstall removes only MCP servers ywai owns: the ones it wires, its
// default/opt-in/retired ids, and catalog ids the user selected through ywai.
func TestUninstallMCPIDsOnlyYwaiOwned(t *testing.T) {
	installed := []string{"context7", "engram", "github", "my-own", "postgres", "trail"}
	cfg := &config.UserConfig{MCP: []string{"context7", "postgres"}}
	got := uninstallMCPIDs(installed, cfg)
	want := []string{"context7", "engram", "postgres", "trail"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
