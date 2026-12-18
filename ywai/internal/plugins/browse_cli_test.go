package plugins

import (
	"reflect"
	"slices"
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

func TestBrowseInstallArgs_MapsYwaiAgentNames(t *testing.T) {
	got := browseInstallArgs([]string{"opencode", "claude-code", "pi", "codex", "cursor", "omp"})
	want := []string{"install", "-a", "opencode", "claude", "codex", "cursor", "--no-open", "--no-wait"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %v, want %v", got, want)
	}
}

func TestBrowseInstallArgs_NoSupportedAgents(t *testing.T) {
	if got := browseInstallArgs([]string{"pi", "omp"}); got != nil {
		t.Fatalf("args = %v, want nil", got)
	}
}

func TestBrowseIsYwaiOwnedDefaultMCP(t *testing.T) {
	if !slices.Contains(config.DefaultMCPs, "browse") {
		t.Fatal("browse must be a default MCP")
	}
	if !slices.Contains(YwaiMCPIDs(), "browse") {
		t.Fatal("browse must be cleaned up as ywai-wired")
	}
}
