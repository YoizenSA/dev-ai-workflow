package plugins

import (
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/mcp"
	"os"
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/testsandbox"
)

func TestMain(m *testing.M) {
	// Redirect every config path first: these tests reach write paths that
	// would otherwise land in the developer's live OpenCode config.
	_, cleanup := testsandbox.Isolate("ywai-plugins-test-home")
	// Servers that moved to TokenBank resolve through the fixture.
	mcp.SetRemoteEntries(mcp.TokenBankFixture())
	code := m.Run()
	cleanup()
	os.Exit(code)
}
