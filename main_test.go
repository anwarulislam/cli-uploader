package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDryRun(t *testing.T) {
	state := filepath.Join(t.TempDir(), "absent")
	t.Setenv("CLI_UPLOADER_HOME", state)
	t.Setenv("PATH", "")
	var buf bytes.Buffer
	status := execute([]string{"upload", sample, "--metadata", "examples/cartoon.json", "--title", "new", "--made-for-kids", "false", "--dry-run", "--json"}, &buf, &buf)
	var response struct {
		OK   bool
		Data plan
	}
	if e := json.Unmarshal(buf.Bytes(), &response); e != nil || status != 0 || !response.OK {
		t.Fatal(buf.String(), e)
	}
	p := response.Data
	if !p.DryRun || p.Video.Width != 90 || p.Meta.Title != "new" || p.Meta.Kids == nil || *p.Meta.Kids || p.Meta.Visibility != "private" {
		t.Fatal(p)
	}
	if _, e := os.Stat(state); !os.IsNotExist(e) {
		t.Fatal("dry run wrote state")
	}
}
func TestCommandErrors(t *testing.T) {
	for _, args := range [][]string{
		{"upload", sample, "--platform", "unknown", "--title", "test", "--dry-run"}, {"upload", sample, "--unknown"}, {"upload", sample, "--title", "<x>"}, {"upload", sample, "--schedule", "tomorrow", "--title", "x"}, {"upload", sample, "--title", "x", "--dry-run", "--expect-sha256", "wrong"}, {"upload", sample, "--made-for-kids", "nope"},
	} {
		var buf bytes.Buffer
		if execute(append(args, "--json"), &buf, &buf) == 0 || !json.Valid(buf.Bytes()) || !bytes.Contains(buf.Bytes(), []byte(`"ok":false`)) {
			t.Fatalf("%s: %s", args, buf.String())
		}
	}
}
