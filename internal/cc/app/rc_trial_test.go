package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Found in the 3.0 release-candidate trial run.

// A workspace made with init is shared whole by the first save: its glossary,
// tasks and sources pages used to stay untracked on the maintainer's machine.
func TestInitIsSharedWithTheFirstSave(t *testing.T) {
	w := newWorld(t)
	origin := filepath.Join(w.dir, "fresh.git")
	git(t, w.dir, "init", "--quiet", "--bare", "-b", "main", origin)
	w.ws = filepath.Join(w.dir, "fresh")
	git(t, w.dir, "clone", "--quiet", origin, w.ws)
	os.WriteFile(filepath.Join(w.ws, "README.md"), []byte("ours\n"), 0o644)
	git(t, w.ws, "add", "-A")
	git(t, w.ws, "commit", "--quiet", "-m", "start")
	git(t, w.ws, "push", "--quiet", "origin", "main")
	w.ok("init", "--name", "fresh", "--purpose", "Try it", "--member", "maya", "--member-name", "Maya")
	has(t, w.ok("member", "share", "--yes"), "Shared with the team on main")
	shared := git(t, w.ws, "ls-tree", "-r", "--name-only", "origin/main")
	has(t, shared, "workspace.yaml", "members/maya.yaml", "knowledge/production/glossary.md", "tasks/README.md", "sources/README.md", ".gitignore", "AGENTS.md")
	if st := git(t, w.ws, "status", "--porcelain"); st != "" {
		t.Fatalf("init left files behind:\n%s", st)
	}
}

// An untracked file in the workspace does not stop sync from bringing main
// up to date: a fast-forward never touches it.
func TestSyncFastForwardsPastUntrackedFiles(t *testing.T) {
	w := newWorld(t)
	team := teamOrigin(t, w)
	os.WriteFile(filepath.Join(w.ws, "scratch.txt"), []byte("mine\n"), 0o644)
	os.WriteFile(filepath.Join(team, "notes.md"), []byte("theirs\n"), 0o644)
	git(t, team, "add", "notes.md")
	git(t, team, "commit", "--quiet", "-m", "teammate")
	git(t, team, "push", "--quiet", "origin", "main")
	hasNot(t, w.ok("sync"), "uncommitted changes")
	if _, err := os.Stat(filepath.Join(w.ws, "notes.md")); err != nil {
		t.Fatal("sync did not bring main up to date")
	}
}

// A closed task is listed with --archived but never offered to continue.
func TestClosedTasksAreNotOfferedToContinue(t *testing.T) {
	w := newWorld(t)
	w.ok("task", "new", "--task", "maya/old", "--title", "Old work")
	w.ok("task", "drop", "--task", "maya/old")
	out := w.ok("task", "list", "--all", "--archived")
	hasNot(t, out, "Continue Old work")
}

// teamOrigin gives the test workspace a shared origin, turns sharing on, and
// returns a teammate's clone of it.
func teamOrigin(t *testing.T, w *world) string {
	t.Helper()
	origin := filepath.Join(w.dir, "team.git")
	git(t, w.dir, "init", "--quiet", "--bare", "-b", "main", origin)
	git(t, w.ws, "add", "-A")
	git(t, w.ws, "commit", "--quiet", "--allow-empty", "-m", "before sharing")
	git(t, w.ws, "remote", "add", "origin", origin)
	git(t, w.ws, "push", "--quiet", "-u", "origin", "main")
	w.ok("member", "share", "--yes")
	team := filepath.Join(w.dir, "teammate")
	git(t, w.dir, "clone", "--quiet", origin, team)
	return team
}

// A migrated task answers to the 2.6 IDs it keeps as aliases.
func TestMigratedTaskAnswersToItsOldID(t *testing.T) {
	w := newWorld(t)
	w.ok("task", "new", "--task", "maya/csv-export", "--title", "CSV export")
	p := filepath.Join(w.ws, "tasks", "maya", "csv-export", "intent.md")
	b, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(b), "author: maya\n", "author: maya\naliases:\n  - i100\n  - p1000\n", 1)), 0o644)
	has(t, w.ok("task", "show", "--task", "i100"), "maya/csv-export")
	has(t, w.ok("task", "show", "--task", "p1000"), "maya/csv-export")
	has(t, w.fail("task", "show", "--task", "i999"), "member/slug")
}

// A brief for the workspace root says so, instead of "in ..".
func TestDispatchNamesTheWorkspaceRoot(t *testing.T) {
	w := newWorld(t)
	out := w.ok("agent", "dispatch", "--host", "claude-code", "--role", "explorer", "--text", "where is the limit set?")
	has(t, out, "in the workspace root.")
	hasNot(t, out, "in ..")
}

// Gemini CLI gets the same brief, for a plain subagent: GEMINI.md ships, so
// its agent must be able to dispatch too.
func TestGeminiGetsAPlainBrief(t *testing.T) {
	w := newWorld(t)
	out := w.ok("agent", "dispatch", "--host", "gemini", "--role", "explorer", "--text", "where is the limit set?")
	has(t, out, "plain subagent", "where is the limit set?")
	hasNot(t, out, "agent setup", "cc-explorer", "claude")
	var d struct {
		Host      string `json:"host"`
		Installed bool   `json:"definition_installed"`
		Setup     string `json:"setup_required"`
	}
	w.jsonOf(&d, "agent", "dispatch", "--host", "gemini", "--role", "explorer", "--text", "x")
	if d.Host != "gemini" || d.Installed || d.Setup != "" {
		t.Fatalf("%+v", d)
	}
}

// What 3.0.0-rc.1's test-secret vault left behind still opens, and check
// names each piece for removal.
func TestCheckNamesTheOldVault(t *testing.T) {
	w := newWorld(t)
	w.ok("env", "add", "staging", "--branch", "staging")
	cfg := readFile(t, filepath.Join(w.ws, "workspace.yaml"))
	cfg = strings.Replace(cfg, "  staging:\n", "  staging:\n    vault:\n      api:\n        kind: token\n    reveal: allow\n", 1)
	w.write("workspace.yaml", cfg)
	member := readFile(t, filepath.Join(w.ws, "members", "maya.yaml"))
	w.write("members/maya.yaml", member+"vault_key: age1example\n")
	w.write("vault/staging.age", "x")
	out := w.ok("check")
	has(t, out, "staging still declares vault or reveal", "members/maya.yaml", "still holds a vault_key", "vault/", "no longer keeps test secrets")
	hasNot(t, w.ok("help"), "vault")
}
