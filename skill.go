package main

import (
	"bytes"
	"embed"
	"errors"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

//go:embed skills/cli-uploader
var skillFiles embed.FS

func (a *app) skillCommand() *cobra.Command {
	var agent string
	var force bool
	parent := &cobra.Command{Use: "skill", Short: "Set up a local AI agent"}
	install := &cobra.Command{Use: "install", Short: "Install the bundled upload skill offline", Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			base := filepath.Join(home, ".agents")
			switch agent {
			case "codex":
				// Keep existing installations in place to avoid duplicate skills.
				legacy := os.Getenv("CODEX_HOME")
				if legacy == "" {
					legacy = filepath.Join(home, ".codex")
				}
				if _, err := os.Stat(filepath.Join(legacy, "skills", "cli-uploader", "SKILL.md")); err == nil {
					base = legacy
				}
			case "claude":
				base = filepath.Join(home, ".claude")
			default:
				return fail("USAGE", "Choose --agent codex or --agent claude")
			}
			dest := filepath.Join(base, "skills", "cli-uploader")
			if err := installSkill(dest, force); err != nil {
				return err
			}
			a.data = object{"agent": agent, "path": dest, "version": version}
			return nil
		},
	}
	install.Flags().StringVar(&agent, "agent", "codex", "Target agent (codex or claude)")
	install.Flags().BoolVar(&force, "force", false, "Replace modified bundled skill files")
	parent.AddCommand(install)
	return parent
}

func installSkill(dest string, force bool) error {
	if err := os.MkdirAll(dest, 0755); err != nil {
		return err
	}
	dir, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer dir.Close()
	// Check every conflict before writing anything. Preserve unrelated user files.
	pending := map[string][]byte{}
	for _, name := range []string{"SKILL.md", "agents/openai.yaml"} {
		data, err := skillFiles.ReadFile("skills/cli-uploader/" + name)
		if err != nil {
			return err
		}
		current, err := dir.ReadFile(name)
		if err == nil {
			if bytes.Equal(current, data) {
				continue
			}
			if !force {
				return fail("EXISTS", "Local "+name+" differs. Use --force to replace bundled files.")
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		pending[name] = data
	}
	if err := dir.MkdirAll("agents", 0755); err != nil {
		return err
	}
	for name, data := range pending {
		if err := dir.WriteFile(name, data, 0644); err != nil {
			return err
		}
	}
	return nil
}
