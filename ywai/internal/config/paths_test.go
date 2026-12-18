package config

import (
	"os"
	"path/filepath"
	"testing"
)

// The repo marker used to be a skills subdirectory name, which any machine with
// a personal ~/skills folder satisfies. One did: $HOME was identified as the
// checkout, so a server started from home read the user's unrelated ~/skills and
// the UI reported "No skills found" while the CLI, run from the repo, listed 18.
func TestIsOurRepoByPath(t *testing.T) {
	t.Run("a checkout is identified by its module path", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "go.mod"), "module github.com/Yoizen/dev-ai-workflow/ywai\n")
		if !IsOurRepoByPath(dir) {
			t.Error("the repo root must be recognized")
		}
	})

	t.Run("also one level down, where the module actually lives", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "ywai"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, "ywai", "go.mod"), "module github.com/Yoizen/dev-ai-workflow/ywai\n")
		if !IsOurRepoByPath(dir) {
			t.Error("the parent of the module dir must be recognized")
		}
	})

	t.Run("a home directory with a skills folder is not the repo", func(t *testing.T) {
		home := t.TempDir()
		for _, name := range []string{"_shared", "angular", "react-19"} {
			if err := os.MkdirAll(filepath.Join(home, "skills", name), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if IsOurRepoByPath(home) {
			t.Error("a personal skills folder must not be mistaken for the checkout — it redirects where skills, agents and workflows are read from")
		}
	})

	t.Run("another Go project is not the repo", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/someone/else\n")
		if IsOurRepoByPath(dir) {
			t.Error("an unrelated module must not match")
		}
	})

	t.Run("empty and missing paths", func(t *testing.T) {
		if IsOurRepoByPath("") || IsOurRepoByPath(filepath.Join(t.TempDir(), "absent")) {
			t.Error("nothing to identify means not our repo")
		}
	})
}

func TestOpenCodeConfigDirHonorsEnvironmentOverride(t *testing.T) {
	override := filepath.Join(t.TempDir(), "opencode")
	t.Setenv("OPENCODE_CONFIG_DIR", override)

	if got := OpenCodeConfigDir(); got != override {
		t.Fatalf("OpenCodeConfigDir() = %q, want %q", got, override)
	}
}

func TestAgentsSkillsDirIsCanonicalGlobally(t *testing.T) {
	t.Setenv("YWAI_PROFILE", "")
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	got := AgentsSkillsDir()
	if filepath.Base(filepath.Dir(got)) != ".agents" || filepath.Base(got) != "skills" {
		t.Fatalf("AgentsSkillsDir() = %q, want ~/.agents/skills", got)
	}
}

func TestAgentsSkillsDirStaysInsideProfileSandbox(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("YWAI_PROFILE", "dev")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("OPENCODE_CONFIG_DIR", "")

	want := filepath.Join(xdg, "opencode", "skills")
	if got := AgentsSkillsDir(); got != want {
		t.Fatalf("AgentsSkillsDir() = %q, want %q", got, want)
	}
}

func TestClaudeSkillsDirIsPersonalSkillsDir(t *testing.T) {
	got := ClaudeSkillsDir()
	if filepath.Base(got) != "skills" || filepath.Base(filepath.Dir(got)) != ".claude" {
		t.Fatalf("ClaudeSkillsDir() = %q, want ~/.claude/skills", got)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestClaudePathsHonorClaudeConfigDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if got, want := ClaudeSettingsPath(), filepath.Join(home, ".claude", "settings.json"); got != want {
		t.Errorf("settings = %s, want %s", got, want)
	}
	if got, want := ClaudeJSONPath(), filepath.Join(home, ".claude.json"); got != want {
		t.Errorf(".claude.json = %s, want %s", got, want)
	}
	custom := filepath.Join(home, "cc")
	t.Setenv("CLAUDE_CONFIG_DIR", custom)
	if got, want := ClaudeSettingsPath(), filepath.Join(custom, "settings.json"); got != want {
		t.Errorf("settings = %s, want %s", got, want)
	}
	if got, want := ClaudeJSONPath(), filepath.Join(custom, ".claude.json"); got != want {
		t.Errorf(".claude.json = %s, want %s", got, want)
	}
	if got, want := ClaudeAgentsDir(), filepath.Join(custom, "agents"); got != want {
		t.Errorf("agents = %s, want %s", got, want)
	}
}

// Removing every MCP is a choice: an explicit empty selection must survive a
// save/load round trip instead of falling back to the defaults.
func TestMCPSelectionEmptyIsExplicit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := SaveConfig(&UserConfig{MCP: []string{}}); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.EffectiveMCP(); len(got) != 0 {
		t.Errorf("EffectiveMCP = %v, want explicit empty", got)
	}
	if err := SaveConfig(&UserConfig{}); err != nil {
		t.Fatal(err)
	}
	cfg, _ = LoadConfig()
	if got := cfg.EffectiveMCP(); len(got) != len(DefaultMCPs) {
		t.Errorf("unset selection = %v, want defaults", got)
	}
}

func TestDefaultModelPersists(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	if err := SaveConfig(&UserConfig{DefaultModel: "glm-5"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultModel != "glm-5" {
		t.Errorf("DefaultModel = %q", cfg.DefaultModel)
	}
}
