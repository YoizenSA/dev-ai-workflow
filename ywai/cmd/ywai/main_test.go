package main

import (
	mcppkg "github.com/Yoizen/dev-ai-workflow/ywai/internal/mcp"
	"os"
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/testsandbox"
)

// TestMain points HOME, OPENCODE_CONFIG_DIR and CLAUDE_CONFIG_DIR at a temp
// sandbox: the commands under test write real agent configs.
func TestMain(m *testing.M) {
	home, cleanup := testsandbox.Isolate("ywai-cmd-test-home")
	homeDirForCleanup = func() string { return home }
	// Servers that moved to TokenBank resolve through the fixture.
	mcppkg.SetRemoteEntries(mcppkg.TokenBankFixture())
	code := m.Run()
	cleanup()
	os.Exit(code)
}
