package main

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/skills"
	"github.com/spf13/cobra"
)

var skillsAddCmd = &cobra.Command{
	Use:   "add <skill...>",
	Short: "Install optional TokenBank skills (same as ywai install <skill...>)",
	Args:  cobra.MinimumNArgs(1),
	RunE:  func(cmd *cobra.Command, args []string) error { return setSkillOptIn(args, true) },
}

var skillsRemoveCmd = &cobra.Command{
	Use:   "remove <skill...>",
	Short: "Uninstall optional TokenBank skills you added",
	Args:  cobra.MinimumNArgs(1),
	RunE:  func(cmd *cobra.Command, args []string) error { return setSkillOptIn(args, false) },
}

// setSkillOptIn adds or removes optional skills from the user's opt-in list,
// saves it and syncs. Required skills are always installed and cannot be
// toggled; ids outside the user's catalog are rejected.
func setSkillOptIn(ids []string, add bool) error {
	cfg, err := config.LoadConfig()
	if err != nil {
		return err
	}
	if cfg.TokenBankURL == "" || cfg.TokenBankAPIKey == "" {
		return errors.New("no TokenBank credentials; run `ywai install` first")
	}
	catalog, err := skills.Catalog(cfg.TokenBankURL, cfg.TokenBankAPIKey)
	if err != nil {
		return err
	}
	mode := map[string]string{}
	var optional []string
	for _, s := range catalog {
		mode[s.ID] = s.Install
		if s.Install == "optional" {
			optional = append(optional, s.ID)
		}
	}
	sort.Strings(optional)
	chosen := slices.Clone(cfg.TokenBankSkillsOptIn)
	for _, id := range ids {
		switch mode[id] {
		case "optional":
		case "required":
			fmt.Printf("  %s is required for your team; it is always installed.\n", id)
			continue
		default:
			hint := "none"
			if len(optional) > 0 {
				hint = strings.Join(optional, ", ")
			}
			return fmt.Errorf("%s is not an optional skill in your catalog (optional: %s)", id, hint)
		}
		has := slices.Contains(chosen, id)
		switch {
		case add && !has:
			chosen = append(chosen, id)
		case !add && has:
			chosen = slices.DeleteFunc(chosen, func(s string) bool { return s == id })
		}
	}
	sort.Strings(chosen)
	cfg.TokenBankSkillsOptIn = chosen
	if err := config.SaveConfig(cfg); err != nil {
		return err
	}
	if err := syncTokenBankSkills(cfg, detectAgentsForUI()); err != nil {
		return err
	}
	fmt.Println("Skills synced. Restart your assistant to use them.")
	return nil
}
