package skills

import (
	"strings"
	"testing"
)

func TestSkillsShArgsMapsAndDedupesAgents(t *testing.T) {
	got := strings.Join(SkillsShArgs("mattpocock/skills", []string{"grilling", "tdd"}, []string{"vscode-copilot", "opencode", "omp", "opencode"}), " ")
	want := "-y skills add mattpocock/skills -g -y --no-telemetry -a github-copilot opencode -s grilling tdd"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestSkillsShArgsNilWithoutSupportedAgents(t *testing.T) {
	if args := SkillsShArgs("mattpocock/skills", []string{"tdd"}, []string{"omp"}); args != nil {
		t.Fatalf("want nil, got %v", args)
	}
}

func TestInstallSkillsShRejectsUnsafeSource(t *testing.T) {
	err := InstallSkillsSh([]CatalogSkill{{ID: "tdd", Source: "--evil; rm"}}, []string{"opencode"})
	if err == nil || !strings.Contains(err.Error(), "invalid skills.sh link") {
		t.Fatalf("want invalid link error, got %v", err)
	}
}
