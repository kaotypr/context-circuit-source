package app

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	assets "github.com/kaotypr/context-circuit-source"
)

// runAsOut runs a command as another CLI version.
func (w *world) runVersion(version string, args ...string) (string, int) {
	w.t.Helper()
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &Env{Dir: w.ws, Out: &out, Err: &errb, Version: version, ForgeExec: w.forge.exec, Getenv: os.Getenv})
	return out.String() + errb.String(), code
}

// age makes the workspace look as an earlier release left it: its pin, and one
// shipped file whose text and recorded hash are older.
func (w *world) age(pin string, older map[string]string) {
	w.t.Helper()
	b, err := os.ReadFile(filepath.Join(w.ws, assets.V3Manifest))
	if err != nil {
		w.t.Fatal(err)
	}
	m := string(b)
	was := readManifest(b)
	for p, text := range older {
		w.write(p, text)
		if h, ok := was[p]; ok {
			m = strings.Replace(m, h+"  "+p, assets.V3Hash([]byte(text))+"  "+p, 1)
		} else {
			m += assets.V3Hash([]byte(text)) + "  " + p + "\n"
		}
	}
	w.write(assets.V3Manifest, m)
	w.write(".cc/CLI_VERSION", pin+"\n")
	w.write(".context-circuit/CLI_VERSION", pin+"\n")
	git(w.t, w.ws, "add", "-A")
	git(w.t, w.ws, "commit", "--quiet", "-m", "aged")
}

func TestUpgrade(t *testing.T) {
	w := newWorld(t)
	w.age("3.0.0", map[string]string{
		"AGENTS.md":                    "old rules\n",
		".cc/docs/how-it-works.md":     "old docs\n",
		".cc/skills/cc-old/SKILL.md":   "gone in the new one\n",
		".cc/skills/cc-ask/SKILL.md":   "old ask\n",
		".cc/skills/cc-mine2/SKILL.md": "shipped once\n",
	})
	w.write("AGENTS.md", "old rules\nand our own line\n")
	w.write(".cc/skills/cc-mine2/SKILL.md", "shipped once, then ours\n")
	w.write(".gitignore", ".local/\nrepositories/\n.worktrees/\nours.log\n")
	git(t, w.ws, "add", "-A")
	git(t, w.ws, "commit", "--quiet", "-m", "ours")
	head := git(t, w.ws, "rev-parse", "HEAD")

	out, code := w.runVersion("3.1.0", "upgrade")
	if code != 0 {
		t.Fatal(out)
	}
	has(t, out, "from CLI 3.0.0 to 3.1.0", "write .cc/docs/how-it-works.md", "remove .cc/skills/cc-old/SKILL.md", "Kept as they are", "  AGENTS.md", "cc-upgrade-3.1.0")
	if git(t, w.ws, "status", "--porcelain") != "" || git(t, w.ws, "rev-parse", "HEAD") != head {
		t.Fatal("the preview changed the workspace")
	}

	w.write("draft.txt", "x")
	if out, code = w.runVersion("3.1.0", "upgrade", "--confirm"); code == 0 {
		t.Fatal("upgraded over uncommitted work")
	}
	os.Remove(filepath.Join(w.ws, "draft.txt"))
	if out, code = w.runVersion("3.1.0", "upgrade", "--confirm"); code != 0 {
		t.Fatal(out)
	}
	if b := git(t, w.ws, "branch", "--show-current"); b != "cc-upgrade-3.1.0" {
		t.Fatalf("branch %s", b)
	}
	if git(t, w.ws, "rev-parse", "main") != head || git(t, w.ws, "status", "--porcelain") != "" {
		t.Fatal("main moved, or something was left uncommitted")
	}
	read := func(p string) string {
		b, _ := os.ReadFile(filepath.Join(w.ws, p))
		return string(b)
	}
	has(t, read("AGENTS.md"), "our own line")
	has(t, read(".cc/skills/cc-mine2/SKILL.md"), "then ours")
	hasNot(t, read(".cc/docs/how-it-works.md"), "old docs")
	hasNot(t, read(".cc/skills/cc-ask/SKILL.md"), "old ask")
	if fileExists(filepath.Join(w.ws, ".cc/skills/cc-old")) {
		t.Fatal("a file the new version dropped stayed")
	}
	has(t, read(".gitignore"), "ours.log", "/.claude/agents/cc-*.md")
	for _, p := range []string{".cc/CLI_VERSION", ".context-circuit/CLI_VERSION"} {
		if strings.TrimSpace(read(p)) != "3.1.0" {
			t.Fatalf("%s is %s", p, read(p))
		}
	}
	// Tasks, settings and members are the workspace's own.
	has(t, read("workspace.yaml"), "shop")

	// A second run has nothing to write, and still names what was kept.
	out, code = w.runVersion("3.1.0", "upgrade")
	if code != 0 {
		t.Fatal(out)
	}
	has(t, out, "already on 3.1.0")
	out, code = w.runVersion("3.0.0", "upgrade")
	if code == 0 {
		t.Fatal("downgraded")
	}
	has(t, out, "newer than 3.0.0")
}

func TestUpgradeWithoutARecordReplacesAndSaysSo(t *testing.T) {
	w := newWorld(t)
	w.write("AGENTS.md", "edited\n")
	os.Remove(filepath.Join(w.ws, assets.V3Manifest))
	git(t, w.ws, "add", "-A")
	git(t, w.ws, "commit", "--quiet", "-m", "early 3.0")
	out, code := w.runVersion("3.0.0-rc.2", "upgrade", "--confirm")
	_ = code
	has(t, out, "newer than 3.0.0-rc.2") // the source build's pin is 3.0.0
	out, code = w.runVersion("3.0.1", "upgrade", "--confirm")
	if code != 0 {
		t.Fatal(out)
	}
	has(t, out, "no record of the files", "write AGENTS.md")
}

// Only the new version holds its own template, so --to hands over to it.
func TestUpgradeToAnotherVersion(t *testing.T) {
	w := newWorld(t)
	oldInstalled, oldHandOff := installedCLI, handOff
	defer func() { installedCLI, handOff = oldInstalled, oldHandOff }()
	installedCLI = func(version, _ string) string { return "" }
	out, code := w.runVersion("3.0.0", "upgrade", "--to", "3.1.0", "--confirm")
	if code == 0 {
		t.Fatal(out)
	}
	has(t, out, ".cc/install.sh --version 3.1.0")
	for _, bad := range []string{"2.6.0", "../../x", "3.1.0/../../evil", "latest"} {
		if out, code = w.runVersion("3.0.0", "upgrade", "--to", bad); code != 2 {
			t.Fatalf("--to %s: %d %s", bad, code, out)
		}
	}
	var got []string
	installedCLI = func(version, _ string) string { return "/store/" + version }
	handOff = func(target string, args []string, running string, _, _ io.Writer) (int, error) {
		got = append([]string{target}, args...)
		return 0, nil
	}
	if out, code = w.runVersion("3.0.0", "upgrade", "--to", "v3.1.0", "--confirm"); code != 0 {
		t.Fatal(out)
	}
	if s := strings.Join(got, " "); !strings.HasPrefix(s, "/store/3.1.0 --workspace ") || !strings.HasSuffix(s, " upgrade --to v3.1.0 --confirm") {
		t.Fatalf("handed over %s", s)
	}
}

func TestVersionOrder(t *testing.T) {
	order := []string{"2.6.0", "3.0.0-beta.2", "3.0.0-rc.1", "3.0.0-rc.2", "3.0.0-rc.10", "3.0.0", "3.0.0-acme.1", "3.0.0-acme.2", "3.0.1", "3.1.0-rc.1", "3.1.0", "3.10.0"}
	for i := range order {
		for j := range order {
			if versionLess(order[i], order[j]) != (i < j) {
				t.Errorf("versionLess(%s, %s) is %v", order[i], order[j], i >= j)
			}
		}
	}
}
