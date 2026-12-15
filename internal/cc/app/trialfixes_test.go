package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every command an agent runs is a new process: the host's conversation id,
// not a process id, says which conversation holds a task.
func TestHostSessionIDKeepsTheClaim(t *testing.T) {
	w := newWorld(t)
	t.Setenv("CC_SESSION", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "conv-a")
	w.readyTask("maya/s", "shop", "x/**")
	w.ok("task", "report", "--task", "maya/s", "--state", "progress", "--text", "halfway")
	w.ok("task", "decide", "--task", "maya/s", "--text", "keep the old label")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "conv-b")
	if e := w.fail("task", "report", "--task", "maya/s", "--state", "progress", "--text", "x"); !strings.Contains(e, "busy in another conversation") {
		t.Fatalf("another conversation: %s", e)
	}
	// No id from the host: the machine counts as one conversation.
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	out := w.ok("task", "claim", "--task", "maya/s", "--take-over")
	if !strings.Contains(out, "no conversation id") {
		t.Fatalf("%s", out)
	}
	w.ok("task", "report", "--task", "maya/s", "--state", "progress", "--text", "one")
	w.ok("task", "report", "--task", "maya/s", "--state", "progress", "--text", "two")
}

func sharedWorld(t *testing.T) (*world, string) {
	w := newWorld(t)
	w.ok("member", "share", "--yes")
	hub := filepath.Join(w.dir, "ws.git")
	git(t, w.dir, "init", "--quiet", "--bare", "-b", "main", hub)
	git(t, w.ws, "remote", "add", "origin", hub)
	git(t, w.ws, "add", "-A")
	git(t, w.ws, "commit", "--quiet", "-m", "setup", "--allow-empty")
	git(t, w.ws, "push", "--quiet", "origin", "main")
	return w, hub
}

func onHub(t *testing.T, hub, path string) bool {
	out := git(t, hub, "ls-tree", "-r", "--name-only", "main")
	return strings.Contains(out, path)
}

func TestLocalTaskIsNeverShared(t *testing.T) {
	w, hub := sharedWorld(t)
	out := w.ok("task", "new", "--task", "maya/l", "--title", "L", "--local")
	if !strings.Contains(out, "Kept on this machine only") {
		t.Fatalf("%s", out)
	}
	w.ok("task", "new", "--task", "maya/s", "--title", "S")
	if onHub(t, hub, "tasks/maya/l/") || !onHub(t, hub, "tasks/maya/s/") {
		t.Fatalf("hub: %s", git(t, hub, "ls-tree", "-r", "--name-only", "main"))
	}
	if st := w.ok("status"); !strings.Contains(st, "maya/l") || !strings.Contains(st, "kept local") {
		t.Fatalf("%s", st)
	}
	if l := w.ok("task", "list"); !strings.Contains(l, "(maya/l): waiting for your review, waiting on your review of the write-up; kept local") {
		t.Fatalf("%s", l)
	}
	// sync shares the member's records, never a local task's.
	w.write("tasks/maya/s/notes.md", "x\n")
	if out := w.ok("sync"); !strings.Contains(out, "maya/l is a local task") {
		t.Fatalf("%s", out)
	}
	if onHub(t, hub, "tasks/maya/l/") {
		t.Fatal("sync pushed a local task")
	}
	// Nothing about the local task was committed either.
	if log := git(t, w.ws, "log", "--format=%s"); strings.Contains(log, "maya/l") {
		t.Fatalf("local task committed:\n%s", log)
	}
	out = w.ok("task", "share", "--task", "maya/l")
	if !strings.Contains(out, "Shared with the team") || !onHub(t, hub, "tasks/maya/l/intent.md") {
		t.Fatalf("%s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(w.ws, "tasks/maya/l/intent.md")); strings.Contains(string(b), "local: true") {
		t.Fatalf("still local:\n%s", b)
	}
}

func TestRequestBodyCarriesTheTask(t *testing.T) {
	w := newWorld(t)
	wt := w.readyTask("maya/b", "shop", "x/**")
	w.commit(wt, "maya/b", "x/a.txt", "a\n")
	var reqs []Request
	w.jsonOf(&reqs, "task", "deliver", "--task", "maya/b", "--env", "production")
	if len(reqs) != 1 {
		t.Fatalf("%+v", reqs)
	}
	body := reqs[0].Body
	for _, want := range []string{"## Goal", "Refunds up to 5M go through.", "## Success criteria", "A 4M refund is accepted", "Task: maya/b"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "intent.md") || strings.Contains(body, "<!--") {
		t.Errorf("body links workspace files or keeps template comments:\n%s", body)
	}
}

func TestWhereSaysWhenAFetchFailed(t *testing.T) {
	w := newWorld(t)
	w.readyTask("maya/f", "shop", "x/**")
	git(t, w.repo, "remote", "set-url", "origin", filepath.Join(w.dir, "gone.git"))
	w.tick(5 * 60e9)
	out := w.ok("task", "where", "--task", "maya/f")
	if !strings.Contains(out, "could not fetch shop") || !strings.Contains(out, "not necessarily current") {
		t.Fatalf("%s", out)
	}
	js := w.ok("task", "where", "--task", "maya/f", "--json")
	if !strings.Contains(js, `"fetch_error"`) || !strings.Contains(js, `"data_as_of"`) {
		t.Fatalf("%s", js)
	}
}

func TestPersonAcceptsTheAgentsTest(t *testing.T) {
	w := stagingWorld(t)
	wt, _ := deliverToStaging(w, "maya/ev", "services/api/limit.txt")
	if e := w.fail("task", "confirm", "--task", "maya/ev", "--env", "staging", "--accept-evidence", "--text", "I accept your test"); !strings.Contains(e, "no test") {
		t.Fatalf("no evidence yet: %s", e)
	}
	out := w.ok("task", "evidence", "--task", "maya/ev", "--env", "staging", "--text", "submitted a 4M refund on staging; it was accepted and the log shows it")
	if !strings.Contains(out, "Accept the agent's test") || !strings.Contains(out, "no suggested answer") {
		t.Fatalf("%s", out)
	}
	if where := w.ok("task", "where", "--task", "maya/ev"); !strings.Contains(where, "Does it work?") || !strings.Contains(where, "Accept the agent's test") {
		t.Fatalf("%s", where)
	}
	if e := w.fail("task", "confirm", "--task", "maya/ev", "--env", "staging", "--accept-evidence", "--text", "yes"); !strings.Contains(e, "own words") {
		t.Fatalf("bare yes: %s", e)
	}
	w.ok("task", "confirm", "--task", "maya/ev", "--env", "staging", "--accept-evidence", "--text", "I accept your test")
	s := w.state("maya/ev", "staging", "")
	if s.State != "confirmed" || !strings.Contains(s.Evidence, "agent-checked, accepted by maya") {
		t.Fatalf("%+v", s)
	}
	if out := w.ok("task", "deliver", "--task", "maya/ev", "--env", "production"); !strings.Contains(out, "a person merges") {
		t.Fatalf("the gate opens: %s", out)
	}
	// A new commit makes the agent's test stale: it cannot be accepted.
	w2 := stagingWorld(t)
	wt2, _ := deliverToStaging(w2, "maya/old", "services/api/limit.txt")
	w2.ok("task", "evidence", "--task", "maya/old", "--env", "staging", "--text", "submitted a 4M refund; accepted")
	w2.commit(wt2, "maya/old", "services/api/limit.txt", "fix\n")
	m := w2.merge("cc/maya/old--p1", "staging", "merge")
	w2.forge.deploy("staging", "deploy-staging", m, "success")
	w2.fetchRepo()
	w2.tick(2 * 60e9)
	if e := w2.fail("task", "confirm", "--task", "maya/old", "--env", "staging", "--accept-evidence", "--text", "I accept your test"); !strings.Contains(e, "earlier commits") {
		t.Fatalf("stale evidence: %s", e)
	}
	_ = wt
}
