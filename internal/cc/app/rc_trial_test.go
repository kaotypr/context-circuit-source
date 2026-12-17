package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kaotypr/context-circuit-source/internal/cc/vault"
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

// A rekey reads the team's member list, not this machine's old copy: a member
// who just added a key elsewhere is let in.
func TestRekeyReachesAKeyAddedElsewhere(t *testing.T) {
	w := newWorld(t)
	t.Setenv("CC_VAULT_IDENTITY", filepath.Join(w.dir, "maya.key"))
	w.ok("env", "add", "staging", "--branch", "staging")
	w.ok("vault", "declare", "staging", "api", "--kind", "token", "--for", "the staging API")
	w.ok("vault", "key")
	if out, errs, code := w.runIn("tok-1234567\n", "vault", "set", "staging", "api"); code != 0 {
		t.Fatal(out + errs)
	}
	team := teamOrigin(t, w)
	lee, _, err := vault.EnsureIdentity(filepath.Join(w.dir, "lee.key"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(team, "members", "lee.yaml"), []byte("name: Lee\nvault_key: "+lee.Recipient().String()+"\n"), 0o644)
	git(t, team, "add", "members/lee.yaml")
	git(t, team, "commit", "--quiet", "-m", "lee's key")
	git(t, team, "push", "--quiet", "origin", "main")
	has(t, w.ok("vault", "rekey"), "2 member key(s)")
	if _, err := vault.Open(filepath.Join(w.ws, "vault", "staging.age"), lee); err != nil {
		t.Fatalf("lee still cannot open it: %v", err)
	}
	// A list that cannot be brought up to date is refused, not encrypted to.
	git(t, team, "pull", "--quiet", "--ff-only")
	git(t, team, "commit", "--quiet", "--allow-empty", "-m", "more")
	git(t, team, "push", "--quiet", "origin", "main")
	git(t, w.ws, "commit", "--quiet", "--allow-empty", "-m", "diverged")
	has(t, w.fail("vault", "rekey"), "nothing was re-encrypted", "sync")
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
