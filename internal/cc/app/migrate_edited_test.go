package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	assets "github.com/kaotypr/context-circuit-source"
)

// migrate names the template files the team edited before it replaces or
// removes them.
func TestMigrateNamesEditedTemplateFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com"} {
		t.Setenv(k, v)
	}
	old26, err := assets.Files()
	if err != nil {
		t.Fatal(err)
	}
	edited := []string{"AGENTS.md", ".ignore", ".agents/skills/cc-cli/SKILL.md"}
	for _, p := range append(edited, "CLAUDE.md") {
		if old26[p] == nil {
			t.Fatalf("the 2.6 template has no %s", p)
		}
	}
	for p, b := range old26 {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		os.WriteFile(filepath.Join(dir, p), b, 0o644)
	}
	os.WriteFile(filepath.Join(dir, "workspace.yaml"), []byte("version: 3\nname: shop\npurpose: Sell\nrepositories:\n  shop:\n    url: https://github.com/acme/shop.git\n    default_branch: main\nrelationships: []\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "members.yaml"), []byte("members:\n  maya:\n    name: Maya\n    band: 1\n    roles: [maintainer]\n"), 0o644)
	for _, p := range edited {
		f, err := os.OpenFile(filepath.Join(dir, p), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString("\nOur own line.\n")
		f.Close()
	}
	git(t, dir, "init", "--quiet", "-b", "main")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "--quiet", "-m", "2.6")
	var out, errb bytes.Buffer
	if code := Run(context.Background(), []string{"migrate"}, &Env{Dir: dir, Out: &out, Err: &errb, Now: time.Now, ForgeExec: (&fakeForge{}).exec}); code != 0 {
		t.Fatalf("migrate: %s%s", out.String(), errb.String())
	}
	text := out.String()
	head := "These files differ from the 2.6 template"
	i := strings.Index(text, head)
	if i < 0 {
		t.Fatalf("migrate does not name edited files:\n%s", text)
	}
	list := text[i:]
	if j := strings.Index(list, "\nFiles to review"); j >= 0 {
		list = list[:j]
	}
	for _, p := range edited {
		if !strings.Contains(list, "  "+p+"\n") {
			t.Errorf("%s is not named:\n%s", p, list)
		}
	}
	if strings.Contains(list, "  CLAUDE.md\n") {
		t.Errorf("an unedited file is named:\n%s", list)
	}
}
