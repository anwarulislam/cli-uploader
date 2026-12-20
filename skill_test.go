package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSkillInstall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	run := func(want int, flags ...string) {
		t.Helper()
		var out bytes.Buffer
		if got := execute(append([]string{"skill", "install", "--json"}, flags...), &out, io.Discard); got != want {
			t.Fatalf("%v exited %d: %s", flags, got, out.String())
		}
	}
	run(1, "--agent", "invalid")
	run(0)
	run(0)
	run(0, "--agent", "claude")
	for _, folder := range []string{".agents", ".claude"} {
		for _, name := range []string{"SKILL.md", "agents/openai.yaml"} {
			got, err := os.ReadFile(filepath.Join(home, folder, "skills", "cli-uploader", name))
			want, _ := skillFiles.ReadFile("skills/cli-uploader/" + name)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("%s %s: %v", folder, name, err)
			}
		}
	}
	path := filepath.Join(home, ".agents", "skills", "cli-uploader", "SKILL.md")
	if err := os.WriteFile(path, []byte("custom"), 0644); err != nil {
		t.Fatal(err)
	}
	run(1)
	if data, _ := os.ReadFile(path); string(data) != "custom" {
		t.Fatal("overwrote customized skill")
	}
	run(0, "--force")
	run(0)
}
