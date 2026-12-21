package tokenbank

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// InternalMCP is an MCP server TokenBank serves to authenticated clients.
// The list lives server-side so this public repo never ships internal URLs.
type InternalMCP struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	URL         string   `json:"url"`
	Tools       []string `json:"tools"`
	// Install is "required" or "optional"; anything else (or missing, from
	// an older TokenBank) counts as required.
	Install string `json:"install"`
	// Command is the argv of a local server (Type "local"); URL is empty then.
	Command []string `json:"command,omitempty"`
	// Env lists credentials the user must provide; only names travel, the
	// values stay in the agent config on the user's machine.
	Env []MCPEnv `json:"env,omitempty"`
	// ClientAuth: a remote server whose OAuth sign-in the agent runs itself.
	ClientAuth bool `json:"client_auth,omitempty"`
}

// MCPEnv is one credential a TokenBank-served server needs.
type MCPEnv struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
	Secret      bool   `json:"secret"`
}

// Optional reports whether the user must opt in to this server.
// Builtin reports a policy-only row for a server ywai ships itself.
func (m InternalMCP) Builtin() bool { return m.Type == "builtin" }

func (m InternalMCP) Optional() bool { return m.Install == "optional" }

// FetchMCPs lists the internal MCP servers from GET /api/setup/mcps. Any
// failure (offline, old TokenBank without the endpoint, bad key) yields an
// empty list: these servers are an extra, never a reason to fail.
func FetchMCPs(baseURL, apiKey string) []InternalMCP {
	req, err := http.NewRequest("GET", strings.TrimRight(baseURL, "/")+"/api/setup/mcps", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var body struct {
		MCPs []InternalMCP `json:"mcps"`
	}
	if json.NewDecoder(resp.Body).Decode(&body) != nil {
		return nil
	}
	return body.MCPs
}
