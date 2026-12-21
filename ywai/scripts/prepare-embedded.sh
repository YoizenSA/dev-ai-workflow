#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
EMBED_DIR="$REPO_ROOT/cmd/ywai/embedded_data"

rm -rf "$EMBED_DIR"
mkdir -p "$EMBED_DIR/agents"
cp -a "$REPO_ROOT/agents/." "$EMBED_DIR/agents/"

agent_count=$(find "$EMBED_DIR/agents" -name "AGENT.md" | wc -l)
echo "Prepared embedded data: $agent_count agent profile(s)"
