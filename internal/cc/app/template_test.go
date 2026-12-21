package app

import (
	"os"
	"path/filepath"
	"slices"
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
		if strings.HasPrefix(p, ".agents/skills/") && strings.HasSuffix(p, "/SKILL.md") && strings.Count(p, "/") == 3 {
			got++
		}
	}
	if got != len(want) {
		t.Errorf("%d skills, want %d", got, len(want))
	}
	for _, s := range want {
		if !strings.HasPrefix(string(files[".agents/skills/"+s+"/SKILL.md"]), "---\nname: "+s+"\n") {
			t.Errorf("the skill %s itself is not in .agents/skills/", s)
		}
		for _, host := range assets.PointerHosts {
			if !strings.Contains(string(files[host+"/skills/"+s+"/SKILL.md"]), ".agents/skills/"+s+"/SKILL.md") {
				t.Errorf("%s has no pointer to %s", host, s)
			}
		}
	}
	for _, p := range []string{"CLAUDE.md", "GEMINI.md"} {
		if strings.TrimSpace(string(files[p])) != "@AGENTS.md" {
			t.Errorf("%s must import AGENTS.md", p)
		}
	}
	if strings.TrimSpace(string(files[".context-circuit/CLI_VERSION"])) != "3.0.0" {
		t.Error("the pin is 3.0.0 in .context-circuit/CLI_VERSION, which a 2.6 CLI reads too and so refuses")
	}
	for p := range files {
		if strings.HasPrefix(p, ".cc/") {
			t.Errorf("%s: the template keeps its files under .context-circuit/, not .cc/", p)
		}
	}
	for _, host := range []string{".claude", ".cursor", ".gemini"} {
		if !slices.Contains(assets.PointerHosts, host) {
			t.Errorf("%s gets no skill pointers", host)
		}
	}
	if string(files[".context-circuit/docs/commands.md"]) != Help() {
		t.Error("product/v3/docs/commands.md is out of date: regenerate it with `go run ./cmd/context-circuit help`")
	}
	if _, err := ParseConfigBytes(files["workspace.yaml"]); err != nil {
		t.Errorf("template workspace.yaml: %v", err)
	}
}

func TestInitWritesTheTemplate(t *testing.T) {
	w := newWorld(t)
	for _, p := range []string{"AGENTS.md", "GEMINI.md", ".context-circuit/cli", ".agents/skills/cc-task/SKILL.md", ".claude/skills/cc-task/SKILL.md", ".gitignore"} {
		if _, err := os.Stat(filepath.Join(w.ws, p)); err != nil {
			t.Errorf("init did not write %s", p)
		}
	}
}
