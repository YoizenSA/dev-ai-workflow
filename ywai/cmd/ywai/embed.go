//go:build embedded

package main

import (
	"embed"
	"io/fs"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

//go:embed all:embedded_data/agents
var embeddedFS embed.FS

func init() {
	agentsFS := func() fs.FS {
		sub, _ := fs.Sub(embeddedFS, "embedded_data/agents")
		return sub
	}

	config.RegisterEmbeddedAgents(agentsFS)
}
