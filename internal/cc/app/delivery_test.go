package app

import (
	"os"
	"strings"
	"testing"
)

// deliverToStaging takes a task through staging until it runs there.
func deliverToStaging(w *world, task, file string) (wt, merge string) {
	wt = w.readyTask(task, "shop", "services/**")
	tip := w.commit(wt, task, file, "changed by "+task+"\n")
	w.ok("task", "report", "--task", task, "--state", "ready", "--text", "tests pass")
	w.ok("task", "deliver", "--task", task, "--env", "staging")
	merge = w.merge("cc/"+task+"--p1", "staging", "merge")
	w.forge.addPull(len(w.forge.requests)+1, "cc/"+task+"--p1", "staging", tip, merge, true, false)
	w.forge.deploy("staging", "deploy-staging", merge, "success")
	w.fetchRepo()
	w.tick(2 * 60e9)
	return wt, merge
}

func TestProductionGateFollowsConfirmation(t *testing.T) {
	w := stagingWorld(t)
	wt, _ := deliverToStaging(w, "maya/gate", "services/api/limit.txt")
	if s := w.state("maya/gate", "staging", ""); s.State != "running" {
		t.Fatalf("%+v", s)
	}
	if e := w.fail("task", "deliver", "--task", "maya/gate", "--env", "production"); !strings.Contains(e, "needs a current confirmation in staging") {
		t.Fatalf("%s", e)
	}
	// "ok" never records a check.
	if e := w.fail("task", "confirm", "--task", "maya/gate", "--env", "staging", "--text", "ok"); !strings.Contains(e, "no suggested answer") {
		t.Fatalf("%s", e)
	}
	out := w.ok("task", "confirm", "--task", "maya/gate", "--env", "staging", "--text", "works, a 4M refund went through")
	if !strings.Contains(out, "Keep it in staging for now") || !strings.Contains(out, "suggested: 1") {
		t.Fatalf("keep in staging is suggested, production never automatic:\n%s", out)
	}
	if s := w.state("maya/gate", "staging", ""); s.State != "confirmed" {
		t.Fatalf("%+v", s)
	}
	where := w.ok("task", "where", "--task", "maya/gate")
	if !strings.Contains(where, "Deliver to production") || !strings.Contains(where, "Keep it where it is") {
		t.Fatalf("production open, not suggested:\n%s", where)
	}
	// A commit lands on the confirmed branch: production closes.
	w.commit(wt, "maya/gate", "services/api/limit.txt", "review fix\n")
	if e := w.fail("task", "deliver", "--task", "maya/gate", "--env", "production"); !strings.Contains(e, "needs a current confirmation") && !strings.Contains(e, "earlier build") {
		t.Fatalf("%s", e)
	}
	s := w.state("maya/gate", "staging", "")
	if s.Stale == nil || s.Stale.Added != 1 {
		d, _ := os.ReadFile(w.ws + "/tasks/maya/gate/log.md")
		t.Fatalf("stale confirmation: %+v %+v\n%s", s, s.Stale, d)
	}
	// Redeliver, deploy, confirm again: production opens again.
	m := w.merge("cc/maya/gate--p1", "staging", "merge")
	w.forge.deploy("staging", "deploy-staging", m, "success")
	w.tick(2 * 60e9)
	w.ok("task", "confirm", "--task", "maya/gate", "--env", "staging", "--text", "works again after the fix")
	out = w.ok("task", "deliver", "--task", "maya/gate", "--env", "production")
	if !strings.Contains(out, "a person merges") {
		t.Fatalf("%s", out)
	}
}

func TestReleaseListAndHandOff(t *testing.T) {
	w := stagingWorld(t)
	w.ok("member", "add", "--id", "rina", "--name", "Rina", "--tone", "non-technical")
	w.ok("join", "rina")
	deliverToStaging(w, "rina/cut", "services/api/limit.txt")
	out := w.ok("task", "confirm", "--task", "rina/cut", "--env", "staging", "--text", "works, booking at 14:30 got today")
	if !strings.Contains(out, "not on the list") || !strings.Contains(out, "Hand it to someone who can release") {
		t.Fatalf("%s", out)
	}
	where := w.ok("task", "where", "--task", "rina/cut")
	if !strings.Contains(where, "production is closed: you are not on the list") {
		t.Fatalf("%s", where)
	}
	w.ok("task", "drive", "--task", "rina/cut", "--to", "maya")
	w.ok("join", "maya")
	if out := w.ok("task", "where", "--task", "rina/cut"); !strings.Contains(out, "Deliver to production") {
		t.Fatalf("maintainer may release:\n%s", out)
	}
}

func TestOutsideTheCodeOwedInProductionAgain(t *testing.T) {
	w := stagingWorld(t)
	w.ok("task", "new", "--task", "maya/o", "--title", "O")
	w.write("tasks/maya/o/intent.md", w.front("maya/o")+"# O\n\n## Goal\n\nLimit.\n")
	w.ok("task", "approve", "--task", "maya/o", "--text", "go", "--proceed", "execute")
	spec := w.dir + "/o.yaml"
	writeFile(t, spec, "plans:\n  - plan: p\n    repo: shop\n    outside:\n      - id: cfg\n        what: set LIMIT=3\n        owner: person\n")
	w.ok("task", "plan", "--task", "maya/o", "--spec", spec)
	w.writeSteps("maya/o")
	w.ok("task", "start", "--task", "maya/o")
	w.commit(w.ws+"/.worktrees/maya/o/shop--p", "maya/o", "a.txt", "a\n")
	if e := w.fail("task", "deliver", "--task", "maya/o", "--env", "staging"); !strings.Contains(e, "set LIMIT=3") {
		t.Fatalf("%s", e)
	}
	w.ok("task", "decide", "--task", "maya/o", "--outside", "cfg", "--done", "--text", "set in staging", "--env", "staging")
	w.ok("task", "deliver", "--task", "maya/o", "--env", "staging")
}

func TestCancelAndUndo(t *testing.T) {
	w := stagingWorld(t)
	deliverToStaging(w, "maya/pilot", "services/web/page.txt")
	out := w.ok("task", "cancel", "--task", "maya/pilot")
	if !strings.Contains(out, "open a revert") {
		t.Fatalf("%s", out)
	}
	// Live in production: cancel is refused with undo offered.
	w2 := newWorld(t)
	wt := w2.readyTask("maya/live", "shop", "x/**")
	w2.commit(wt, "maya/live", "x/a.txt", "a\n")
	w2.ok("task", "deliver", "--task", "maya/live", "--env", "production")
	w2.merge("cc/maya/live--p1", "main", "merge")
	w2.fetchRepo()
	out = w2.ok("task", "cancel", "--task", "maya/live")
	if !strings.Contains(out, "cannot be cancelled") || !strings.Contains(out, "undo") {
		t.Fatalf("%s", out)
	}
	out = w2.ok("task", "undo", "--task", "maya/live")
	if !strings.Contains(out, "maya/live-undo") {
		t.Fatalf("%s", out)
	}
}

func TestOnlyProductionIsLike26(t *testing.T) {
	w := newWorld(t)
	wt := w.readyTask("maya/csv", "shop", "x/**")
	w.commit(wt, "maya/csv", "x/a.txt", "a\n")
	out := w.ok("task", "report", "--task", "maya/csv", "--state", "ready", "--text", "38 tests passed")
	if !strings.Contains(out, "Deliver to production") || !strings.Contains(out, "suggested: 1") {
		t.Fatalf("production only: offered and suggested\n%s", out)
	}
}
