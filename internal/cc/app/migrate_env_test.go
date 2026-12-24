package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stagedWorkspace is a 2.6 workspace whose work landed on staging: iam has
// only a scaffold on main, web names staging as its default branch, and docs
// has no staging branch. iam is bound outside the workspace.
func stagedWorkspace(t *testing.T) (dir string, run func(args ...string) (string, int)) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com"} {
		t.Setenv(k, v)
	}
	base := t.TempDir()
	dir = filepath.Join(base, "ws")
	put := func(root string, files map[string]string) {
		for p, body := range files {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, p), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	repo := func(at string, live, staged map[string]string) {
		put(at, live)
		git(t, at, "init", "--quiet", "-b", "main")
		git(t, at, "add", "-A")
		git(t, at, "commit", "--quiet", "-m", "live")
		if staged != nil {
			git(t, at, "switch", "--quiet", "-c", "staging")
			put(at, staged)
			git(t, at, "add", "-A")
			git(t, at, "commit", "--quiet", "-m", "staged")
		}
	}
	repo(filepath.Join(base, "iam"), map[string]string{"auth.go": "v1\n", "limit.go": "2M\n"}, map[string]string{"outbox/send.go": "x\n", "limit.go": "5M\n"})
	repo(filepath.Join(dir, "repositories", "web"), map[string]string{"app.ts": "1\n"}, map[string]string{"app.ts": "2\n"})
	repo(filepath.Join(dir, "repositories", "docs"), map[string]string{"a.md": "1\n"}, nil)
	put(dir, map[string]string{
		".gitignore":              "/repositories/\n/repositories.local.yaml\n",
		"workspace.yaml":          "version: 3\nname: iam\npurpose: IAM\nrepositories:\n  iam:\n    default_branch: main\n  web:\n    default_branch: staging\n  docs:\n    default_branch: main\nrelationships: []\n",
		"members.yaml":            "members:\n  maya:\n    name: Maya\n    band: 1\n",
		"repositories.local.yaml": "bindings:\n  iam:\n    path: ../iam\n",
		"context/INDEX.md":        "# Index\n\n- [Outbox](flows/outbox.md) {iam} — how events are sent · outbox · reviewed 2099-01-01\n- [Auth](flows/auth.md) {iam} — how a login works · login · reviewed 2099-01-01\n",
		"context/flows/outbox.md": "# Outbox\n\n`iam@outbox/` sends, after [auth](auth.md) and [limits](limits.md#max).\n",
		"context/flows/auth.md":   "# Auth\n\nThe login in `iam@auth.go`; see [outbox](outbox.md).\n",
		"context/flows/limits.md": "# Limits\n\nThe limit is 5M, in `iam@limit.go`.\n",
		"context/glossary.md":     "# Glossary\n",
	})
	git(t, dir, "init", "--quiet", "-b", "main")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "--quiet", "-m", "2.6")
	return dir, func(args ...string) (string, int) {
		var out, errb bytes.Buffer
		code := Run(context.Background(), args, &Env{Dir: dir, Out: &out, Err: &errb, Now: time.Now, ForgeExec: (&fakeForge{}).exec})
		return out.String() + errb.String(), code
	}
}

func TestMigrateAsksWhichEnvironmentTheNotesDescribe(t *testing.T) {
	dir, run := stagedWorkspace(t)
	out, code := run("migrate")
	if code != 0 {
		t.Fatalf("%s", out)
	}
	has(t, out, "branch staging, as last fetched in iam", "--production-branch web=main", "--test-env staging", "--production-only")
	// Nothing moves on a guess, under either name of the command.
	for _, args := range [][]string{
		{"migrate", "--confirm"},
		{"upgrade", "--confirm"},
		{"migrate", "--confirm", "--production-only"}, // web still names staging as live
		{"migrate", "--confirm", "--test-env", "staging", "--production-branch", "web=main"}, // notes not placed
	} {
		if out, code := run(args...); code == 0 || !strings.Contains(out, "nothing was moved") {
			t.Fatalf("%v: %s", args, out)
		}
	}
	if b := git(t, dir, "branch", "--show-current"); b != "main" || git(t, dir, "status", "--porcelain") != "" {
		t.Fatalf("a refusal must change nothing; on %s", b)
	}
	out, _ = run("migrate", "--test-env", "staging", "--production-branch", "web=main")
	has(t, out, "branch staging in iam, web; left out", "preview again if there is one): docs",
		"context/flows/outbox.md: only staging has iam@outbox", "context/flows/limits.md: staging changed iam@limit.go")
	hasNot(t, out, "context/flows/auth.md:", "context/glossary.md:")
}

func TestMigratePlacesNotesByEnvironment(t *testing.T) {
	dir, run := stagedWorkspace(t)
	out, code := run("upgrade", "--confirm", "--test-env", "staging", "--production-branch", "web=main",
		"--note", "flows/outbox.md=staging", "--note", "context/flows/limits.md=staging")
	if code != 0 {
		t.Fatalf("%s", out)
	}
	has(t, out, "move to knowledge/staging/ instead: flows/limits.md, flows/outbox.md", "env set production --after staging")
	read := func(p string) string {
		b, err := os.ReadFile(filepath.Join(dir, p))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	iam := filepath.Join(filepath.Dir(dir), "iam")
	outbox, auth := read("knowledge/staging/flows/outbox.md"), read("knowledge/production/flows/auth.md")
	has(t, outbox, "title: Outbox", "iam: "+git(t, iam, "rev-parse", "staging"), "[auth](../../production/flows/auth.md)", "[limits](limits.md#max)")
	has(t, auth, "iam: "+git(t, iam, "rev-parse", "main"), "[outbox](../../staging/flows/outbox.md)")
	read("knowledge/production/glossary.md")
	if _, err := os.Stat(filepath.Join(dir, "knowledge/production/flows/outbox.md")); err == nil {
		t.Error("a staging note must not also read as live")
	}
	cfg := read("workspace.yaml")
	has(t, cfg, "branch: staging", "- docs")
	hasNot(t, cfg, "default_branch: staging")

	// Each environment answers with its own notes.
	out, _ = run("--offline", "ask", "--env", "staging", "--query", "outbox")
	has(t, out, "Notes of staging", "knowledge/staging/flows/outbox.md")
	hasNot(t, out, "staging equals production")
	out, _ = run("--offline", "ask", "--query", "outbox events")
	has(t, out, "Not live, described for staging only:")
}

func TestMigrateContextDescribedOneEnvironment(t *testing.T) {
	dir, run := stagedWorkspace(t)
	out, code := run("migrate", "--confirm", "--test-env", "staging", "--production-branch", "web=main", "--context", "staging", "--note", "glossary.md=production")
	if code != 0 {
		t.Fatalf("%s", out)
	}
	for _, p := range []string{"knowledge/staging/flows/auth.md", "knowledge/staging/flows/outbox.md", "knowledge/production/glossary.md"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("missing %s", p)
		}
	}
}

func TestMigrateRefusesAWrongChoice(t *testing.T) {
	_, run := stagedWorkspace(t)
	for want, args := range map[string][]string{
		"not both":                   {"--test-env", "staging", "--production-only"},
		"no branch gone":             {"--production-branch", "web=gone"},
		"unknown repository":         {"--production-branch", "nope=main"},
		"no repository has a branch": {"--test-env", "uat"},
		"is not an environment":      {"--test-env", "staging", "--note", "glossary.md=qa"},
		"there is no note":           {"--test-env", "staging", "--note", "nope.md=staging"},
		"takes a new NAME":           {"--test-env", "production=staging"},
	} {
		if out, code := run(append([]string{"migrate"}, args...)...); code == 0 || !strings.Contains(out, want) {
			t.Errorf("%v: want %q, got %s", args, want, out)
		}
	}
}
