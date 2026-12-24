package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	assets "github.com/kaotypr/context-circuit-source"
)

// runAs runs a command as another CLI version.
func (w *world) runAs(version string, args ...string) (string, string, int) {
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &Env{Dir: w.ws, Out: &out, Err: &errb, Version: version, ForgeExec: w.forge.exec, Getenv: os.Getenv})
	return out.String(), errb.String(), code
}

// A release candidate pins itself. Pinning 3.0.0 from it would send people to
// install a version that does not exist yet.
func TestTemplatePinsTheRunningCLI(t *testing.T) {
	for version, want := range map[string]string{
		"3.0.0-rc.1":      "3.0.0-rc.1",
		"3.0.0":           "3.0.0",
		"3.1.2-sicepat.4": "3.1.2-sicepat.4",
		"3.0.0-dev":       "3.0.0", // a source build is no release
	} {
		files, err := assets.V3Files(version)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{".context-circuit/CLI_VERSION", ".context-circuit/CLI_VERSION"} {
			if got := strings.TrimSpace(string(files[p])); got != want {
				t.Errorf("CLI %s writes %s %q, want %q", version, p, got, want)
			}
		}
	}
}

func TestInitAndMigratePinTheCandidate(t *testing.T) {
	w := newWorld(t)
	dir := t.TempDir()
	var out, errb bytes.Buffer
	args := []string{"--workspace", dir, "init", "--name", "n", "--purpose", "p", "--member", "maya", "--member-name", "Maya"}
	if code := Run(context.Background(), args, &Env{Dir: dir, Out: &out, Err: &errb, Version: "3.0.0-rc.1", ForgeExec: w.forge.exec}); code != 0 {
		t.Fatal(errb.String())
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".context-circuit", "CLI_VERSION")); strings.TrimSpace(string(b)) != "3.0.0-rc.1" {
		t.Errorf("init by a candidate pins %q", b)
	}

	old := t.TempDir()
	writeFile(t, filepath.Join(old, "workspace.yaml"), "version: 3\nname: n\npurpose: p\nrepositories: {}\n")
	writeFile(t, filepath.Join(old, "members.yaml"), "members:\n  maya:\n    name: Maya\n    band: 1\n")
	out.Reset()
	errb.Reset()
	if code := Run(context.Background(), []string{"--workspace", old, "migrate", "--confirm", "--author", "maya"}, &Env{Dir: old, Out: &out, Err: &errb, Version: "3.0.0-rc.1", ForgeExec: w.forge.exec}); code != 0 {
		t.Fatal(errb.String())
	}
	if b, _ := os.ReadFile(filepath.Join(old, ".context-circuit", "CLI_VERSION")); strings.TrimSpace(string(b)) != "3.0.0-rc.1" {
		t.Errorf("migrate by a candidate pins %q", b)
	}
	if !strings.Contains(out.String(), "moves to 3.0.0-rc.1") || strings.Contains(out.String(), "names 3.0.0 to install") {
		t.Errorf("migrate names the pin it writes:\n%s", out.String())
	}
}

func TestPinNote(t *testing.T) {
	w := newWorld(t)
	writeFile(t, filepath.Join(w.ws, ".context-circuit", "CLI_VERSION"), "3.0.0-rc.1\n")
	if _, errs, code := w.runAs("3.0.0-rc.2", "repo", "list"); code != 0 || !strings.Contains(errs, "pins CLI 3.0.0-rc.1 but 3.0.0-rc.2 is running") || !strings.Contains(errs, "sh .context-circuit/cli") {
		t.Errorf("another version names the pin and the launcher: %d %s", code, errs)
	}
	for _, v := range []string{"3.0.0-rc.1", "3.0.0-dev"} {
		if _, errs, _ := w.runAs(v, "repo", "list"); errs != "" {
			t.Errorf("%s says nothing: %s", v, errs)
		}
	}
}

func TestTemplateExport(t *testing.T) {
	w := newWorld(t)
	dir := filepath.Join(t.TempDir(), "seed")
	if _, errs, code := w.runAs("3.0.0-rc.1", "template", "export", "--path", dir); code != 0 {
		t.Fatal(errs)
	}
	for p, want := range map[string]string{".context-circuit/CLI_VERSION": "3.0.0-rc.1", ".cursor/skills/cc-task/SKILL.md": ".agents/skills/cc-task", "workspace.yaml": "version: 4", ".claude/skills/cc-task/SKILL.md": ".agents/skills/cc-task"} {
		if b, err := os.ReadFile(filepath.Join(dir, p)); err != nil || !strings.Contains(string(b), want) {
			t.Errorf("%s: %v %q", p, err, b)
		}
	}
	if st, err := os.Stat(filepath.Join(dir, ".context-circuit", "cli")); err != nil || st.Mode()&0o100 == 0 && os.PathSeparator == '/' {
		t.Errorf("the launcher is runnable: %v", err)
	}
	if _, errs, code := w.runAs("3.0.0-rc.1", "template", "export", "--path", dir); code == 0 || !strings.Contains(errs, "not empty") {
		t.Errorf("a folder with files is refused: %s", errs)
	}
}

func TestInitKeepsTheRegistry(t *testing.T) {
	w := newWorld(t)
	dir := t.TempDir()
	if _, errs, code := w.runAs("3.0.0", "template", "export", "--path", filepath.Join(dir, "ws")); code != 0 {
		t.Fatal(errs)
	}
	root := filepath.Join(dir, "ws")
	b, _ := os.ReadFile(filepath.Join(root, "workspace.yaml"))
	writeFile(t, filepath.Join(root, "workspace.yaml"), string(b)+"cli_registry:\n  source: gitlab\n  repository: group/cli\n")
	if _, errs, code := w.runAs("3.0.0", "--workspace", root, "init", "--name", "n", "--purpose", "p", "--member", "maya", "--member-name", "Maya"); code != 0 {
		t.Fatal(errs)
	}
	b, _ = os.ReadFile(filepath.Join(root, "workspace.yaml"))
	if !strings.Contains(string(b), "group/cli") {
		t.Errorf("init drops where the CLI is published:\n%s", b)
	}
}
