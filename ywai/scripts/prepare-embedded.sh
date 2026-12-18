#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
EMBED_DIR="$REPO_ROOT/cmd/ywai/embedded_data"
VB_DIR="$REPO_ROOT/plugins/vision-bridge"
VB_BUNDLE="$VB_DIR/dist/vision-bridge.js"
GB_DIR="$REPO_ROOT/plugins/trail-build"
GB_BUNDLE="$GB_DIR/dist/trail-build.js"

# Build the opencode plugins into single self-contained bundles. opencode
# loads them from disk, so they must inline every dependency (peers included)
# — drop --external flags or they will fail to resolve at load.
# Buscar bun en paths no estándar (CI, shells no interactivos, etc.)
if ! command -v bun >/dev/null 2>&1; then
    for candidate in "$HOME/.bun/bin/bun" "/opt/homebrew/bin/bun" "/usr/local/bin/bun"; do
        if [ -x "$candidate" ]; then
            export PATH="$(dirname "$candidate"):$PATH"
            break
        fi
    done
fi
if command -v bun >/dev/null 2>&1; then
    echo "Building vision-bridge plugin (bun bundle)…"
    bun build "$VB_DIR/src/index.ts" \
        --outfile "$VB_BUNDLE" --target node
    echo "Building trail-build plugin (bun bundle)…"
    # Node builtins only — no @opencode-ai/plugin import, so no bun install.
    bun build "$GB_DIR/src/index.ts" \
        --outfile "$GB_BUNDLE" --target node
elif [ -f "$VB_BUNDLE" ]; then
    echo "bun not found — using existing plugin bundles as-is"
    if [ ! -f "$GB_BUNDLE" ]; then
        echo "WARNING: trail-build bundle missing (optional when bun unavailable)"
    fi
else
    echo "WARNING: bun not found and no prebuilt vision-bridge bundle; the plugin will not ship."
fi

rm -rf "$EMBED_DIR"
mkdir -p "$EMBED_DIR/skills"
mkdir -p "$EMBED_DIR/agents"
mkdir -p "$EMBED_DIR/plugins"

cp -a "$REPO_ROOT/skills/." "$EMBED_DIR/skills/"

# Official Astro MDX lives in the repo docs/ site. Bundle a copy inside
# learn-ywai so /learn-ywai can teach without the website or a checkout.
# The tour is blind without these pages, so a missing bundle is a hard error
# — never ship a binary whose /learn-ywai cannot read a single .mdx.
DOCS_SRC="$REPO_ROOT/../docs/src/content/docs"
LEARN_DOCS="$EMBED_DIR/skills/learn-ywai/references/docs"
if [ ! -d "$DOCS_SRC" ]; then
    echo "ERROR: official docs not found at $DOCS_SRC; /learn-ywai would ship blind." >&2
    exit 1
fi
if [ ! -d "$EMBED_DIR/skills/learn-ywai" ]; then
    echo "ERROR: skill dir $EMBED_DIR/skills/learn-ywai missing; docs have nowhere to go." >&2
    exit 1
fi
mkdir -p "$LEARN_DOCS"
cp -a "$DOCS_SRC/." "$LEARN_DOCS/"
echo "Bundled official docs into learn-ywai"

cp -a "$REPO_ROOT/agents/." "$EMBED_DIR/agents/"

if [ -f "$VB_BUNDLE" ]; then
    cp -a "$VB_BUNDLE" "$EMBED_DIR/plugins/vision-bridge.js"
fi
if [ -f "$GB_BUNDLE" ]; then
    cp -a "$GB_BUNDLE" "$EMBED_DIR/plugins/trail-build.js"
fi
# Orca status bridge TUI plugin (plain .tsx source — no build step).
if [ -d "$REPO_ROOT/plugins/tui" ]; then
    mkdir -p "$EMBED_DIR/plugins/tui"
    cp -a "$REPO_ROOT/plugins/tui/." "$EMBED_DIR/plugins/tui/"
fi

skill_count=$(ls -d "$EMBED_DIR/skills"/*/ 2>/dev/null | wc -l)
agent_count=$(find "$EMBED_DIR/agents" -name "AGENT.md" | wc -l)
plugin_count=$(ls "$EMBED_DIR/plugins"/*.js 2>/dev/null | wc -l || echo 0)
echo "Prepared embedded data: $skill_count skills, $agent_count agent profile(s), $plugin_count plugins"
