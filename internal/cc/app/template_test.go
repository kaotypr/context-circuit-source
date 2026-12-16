package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	assets "github.com/kaotypr/context-circuit-source"
)

func TestV3Template(t *testing.T) {
	files, err := assets.V3Files("3.0.0-dev")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(files["AGENTS.md"]), "\n"); n > 250 {
		t.Errorf("AGENTS.md has %d lines; the budget is 250", n)
	}
	want := []string{"cc-ask", "cc-task", "cc-work", "cc-deliver", "cc-direct", "cc-writing", "cc-setup", "cc-extend"}
	got := 0
	for p := range files {
		if strings.HasPrefix(p, ".cc/skills/") && strings.HasSuffix(p, "/SKILL.md") && strings.Count(p, "/") == 3 {
			got++
		}
	}
	if got != len(want) {
		t.Errorf("%d skills, want %d", got, len(want))
	}
	for _, s := range want {
		for _, host := range []string{".claude", ".agents", ".cursor"} {
			if !strings.Contains(string(files[host+"/skills/"+s+"/SKILL.md"]), ".cc/skills/"+s+"/SKILL.md") {
				t.Errorf("%s has no pointer to %s", host, s)
			}
		}
	}
	for _, p := range []string{"CLAUDE.md", "GEMINI.md"} {
		if strings.TrimSpace(string(files[p])) != "@AGENTS.md" {
			t.Errorf("%s must import AGENTS.md", p)
		}
	}
	if strings.TrimSpace(string(files[".cc/CLI_VERSION"])) != "3.0.0" || strings.TrimSpace(string(files[".context-circuit/CLI_VERSION"])) != "3.0.0" {
		t.Error("the pin is 3.0.0 in .cc/ and in the 2.x pin file, so a 2.6 CLI refuses")
	}
	if string(files[".cc/docs/commands.md"]) != Help() {
		t.Error("product/v3/docs/commands.md is out of date: regenerate it with `go run ./cmd/context-circuit help`")
	}
	if _, err := ParseConfigBytes(files["workspace.yaml"]); err != nil {
		t.Errorf("template workspace.yaml: %v", err)
	}
}

func TestInitWritesTheTemplate(t *testing.T) {
	w := newWorld(t)
	for _, p := range []string{"AGENTS.md", "GEMINI.md", ".cc/cli", ".cc/skills/cc-task/SKILL.md", ".claude/skills/cc-task/SKILL.md", ".gitignore"} {
		if _, err := os.Stat(filepath.Join(w.ws, p)); err != nil {
			t.Errorf("init did not write %s", p)
		}
	}
}
