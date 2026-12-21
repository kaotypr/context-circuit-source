package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApproveNeedsAnswersAndBareOkWorksForSuggestions(t *testing.T) {
	w := newWorld(t)
	w.ok("task", "new", "--task", "maya/q", "--title", "Q")
	front := w.front("maya/q")
	w.write("tasks/maya/q/intent.md", front+"# Q\n\n## Goal\n\nDo it.\n\n## Questions\n\n1. Which cities?\n   - All\n   - Jakarta\n")
	out := w.fail("task", "approve", "--task", "maya/q", "--text", "ok", "--proceed", "plan", "--accept-all")
	if !strings.Contains(out, "question 1 has no answer and no suggestion") {
		t.Fatalf("%s", out)
	}
	show := w.ok("task", "show", "--task", "maya/q")
	if !strings.Contains(show, "NO SUGGESTION") {
		t.Fatalf("show flags it:\n%s", show)
	}
	w.write("tasks/maya/q/intent.md", front+"# Q\n\n## Goal\n\nDo it.\n\n## Questions\n\n1. Which cities?\n   - All\n   - Jakarta\n   Suggested: All\n")
	w.fail("task", "approve", "--task", "maya/q", "--text", "ok", "--proceed", "plan")
	w.ok("task", "approve", "--task", "maya/q", "--text", "ok", "--proceed", "plan", "--accept-all")
	if st := w.ok("task", "list"); !strings.Contains(st, "approved") {
		t.Fatalf("%s", st)
	}
	// Editing the intent after approval asks for approval again.
	w.write("tasks/maya/q/intent.md", w.front("maya/q")+"# Q\n\n## Goal\n\nDo it at 15:30.\n")
	if st := w.ok("task", "list"); !strings.Contains(st, "changed since approval") {
		t.Fatalf("%s", st)
	}
}

func TestTaskNameIsTheAsker(t *testing.T) {
	w := newWorld(t)
	out := w.fail("task", "new", "--task", "budi/x", "--title", "X")
	if !strings.Contains(out, "name it maya/x") {
		t.Fatalf("%s", out)
	}
}

func TestPlanSizeAndOverlap(t *testing.T) {
	w := newWorld(t)
	w.readyTask("maya/a", "shop", "services/api/**")
	w.ok("member", "add", "--id", "rina", "--name", "Rina", "--tone", "non-technical")
	w.ok("join", "rina")
	w.ok("task", "new", "--task", "rina/b", "--title", "B")
	w.write("tasks/rina/b/intent.md", w.front("rina/b")+"# B\n\n## Goal\n\nLater cut-off.\n")
	show := w.ok("task", "show", "--task", "rina/b", "--json")
	if !strings.Contains(show, `"suggested": 0`) {
		t.Fatalf("non-technical suggests plan and execute:\n%s", show)
	}
	w.ok("task", "approve", "--task", "rina/b", "--text", "ok", "--proceed", "execute")
	spec := filepath.Join(w.dir, "b.yaml")
	os.WriteFile(spec, []byte("plans:\n  - plan: api\n    repo: shop\n    paths: [services/api/handlers/**]\n    migration: true\n    outside:\n      - id: cfg\n        what: set CUTOFF=15:00\n        owner: operations\n        envs: [production]\n"), 0o644)
	out := w.ok("task", "plan", "--task", "rina/b", "--spec", spec)
	w.writeSteps("rina/b")
	if !strings.Contains(out, "Overlap: maya/a") || !strings.Contains(out, "combine the two at delivery") {
		t.Fatalf("overlap warning:\n%s", out)
	}
	if !strings.Contains(out, "data migration") {
		t.Fatalf("size:\n%s", out)
	}
	if e := w.fail("task", "start", "--task", "rina/b"); !strings.Contains(e, "size limit") {
		t.Fatalf("%s", e)
	}
	w.ok("task", "start", "--task", "rina/b", "--size-ok")
}

func TestSessionClaims(t *testing.T) {
	w := newWorld(t)
	w.readyTask("maya/c", "shop", "x/**")
	t.Setenv("CC_SESSION", "other")
	out := w.fail("task", "report", "--task", "maya/c", "--state", "progress", "--text", "x")
	if !strings.Contains(out, "busy in another conversation") {
		t.Fatalf("%s", out)
	}
	claim := w.ok("task", "claim", "--task", "maya/c")
	if !strings.Contains(claim, "Look only") {
		t.Fatalf("%s", claim)
	}
	w.ok("task", "claim", "--task", "maya/c", "--take-over")
	w.ok("task", "report", "--task", "maya/c", "--state", "progress", "--text", "x")
}

// Two members in their own clones of one workspace, both sharing as they
// go, work at once with no conflict and no git typed.
func TestTwoMembersShareOnMain(t *testing.T) {
	w := newWorld(t)
	w.ok("member", "share", "--yes")
	w.ok("member", "add", "--id", "budi", "--name", "Budi", "--language", "Bahasa Indonesia")
	hub := filepath.Join(w.dir, "ws.git")
	git(t, w.dir, "init", "--quiet", "--bare", "-b", "main", hub)
	git(t, w.ws, "remote", "add", "origin", hub)
	git(t, w.ws, "add", "-A")
	git(t, w.ws, "commit", "--quiet", "-m", "setup", "--allow-empty")
	git(t, w.ws, "push", "--quiet", "origin", "main")
	// Budi clones and joins in his own checkout.
	budiWS := filepath.Join(w.dir, "budi-ws")
	git(t, w.dir, "clone", "--quiet", hub, budiWS)
	b := &world{t: t, dir: w.dir, ws: budiWS, forge: &fakeForge{login: "budi-gh"}, now: w.now}
	out := b.ok("join", "budi")
	if !strings.Contains(out, "budi-gh") || !strings.Contains(out, "Share your work") {
		t.Fatalf("join:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(budiWS, "repositories", "shop")); err == nil {
		t.Fatal("joining must not clone code repositories")
	}
	b.ok("member", "share", "--yes")
	// Both create tasks at once; each save replays on the other's push.
	w.ok("task", "new", "--task", "maya/one", "--title", "One")
	b.ok("task", "new", "--task", "budi/two", "--title", "Two")
	w.ok("task", "new", "--task", "maya/three", "--title", "Three")
	git(t, budiWS, "pull", "--quiet", "--ff-only")
	for _, p := range []string{"tasks/maya/one/intent.md", "tasks/budi/two/intent.md", "tasks/maya/three/intent.md", "members/budi.yaml"} {
		if _, err := os.Stat(filepath.Join(budiWS, p)); err != nil {
			t.Fatalf("%s missing on main after both saved: %v", p, err)
		}
	}
	st := b.ok("status")
	if !strings.Contains(st, "maya/one") || !strings.Contains(st, "budi/two") {
		t.Fatalf("status shows both:\n%s", st)
	}
	// Same setting changed by both: the second is kept aside, not forced.
	w.ok("env", "add", "staging", "--branch", "staging")
	out = b.ok("env", "add", "uat", "--branch", "uat")
	if !strings.Contains(out, "Shared") && !strings.Contains(out, "re-apply") {
		t.Fatalf("second settings save:\n%s", out)
	}
}

func TestJoinWithoutLogin(t *testing.T) {
	w := newWorld(t)
	w.forge.noLogin = true
	out := w.ok("join", "maya")
	if !strings.Contains(out, "Could not read your github login") {
		t.Fatalf("%s", out)
	}
}
