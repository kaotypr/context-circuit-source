package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// planOnlyTask approves maya/o for planning only and saves plan p, with its
// steps written unless skeleton.
func planOnlyTask(t *testing.T, w *world, skeleton bool) {
	t.Helper()
	w.ok("task", "new", "--task", "maya/o", "--title", "O")
	w.write("tasks/maya/o/intent.md", w.front("maya/o")+"# O\n\n## Goal\n\nLimit.\n")
	w.ok("task", "approve", "--task", "maya/o", "--text", "plan it", "--proceed", "plan")
	spec := filepath.Join(w.dir, "o.yaml")
	writeFile(t, spec, "plans:\n  - plan: p\n    repo: shop\n")
	w.ok("task", "plan", "--task", "maya/o", "--spec", spec)
	if !skeleton {
		p := filepath.Join(w.ws, "tasks/maya/o/plans/01-shop--p.md")
		b, _ := os.ReadFile(p)
		writeFile(t, p, string(b)+"\nSet the limit in limit.txt.\n")
	}
}

func cut(w *world) bool {
	_, err := os.Stat(filepath.Join(w.ws, ".worktrees/maya/o/shop--p"))
	return err == nil
}

func TestStartRefusesPlanOnlyUntilTheYesIsRecorded(t *testing.T) {
	w := stagingWorld(t)
	planOnlyTask(t, w, false)
	if out := w.fail("task", "start", "--task", "maya/o"); !strings.Contains(out, "approved planning only") {
		t.Fatalf("%s", out)
	}
	if cut(w) {
		t.Fatal("a working copy was cut after a plan-only approval")
	}
	w.ok("task", "approve", "--task", "maya/o", "--text", "yes, start", "--proceed", "execute")
	if out := w.ok("task", "start", "--task", "maya/o"); !strings.Contains(out, "Started") {
		t.Fatalf("%s", out)
	}
	if log, _ := os.ReadFile(filepath.Join(w.ws, "tasks/maya/o/log.md")); !strings.Contains(string(log), "yes, start") {
		t.Fatalf("the start yes is not in the log:\n%s", log)
	}
}

func TestStartRefusesASkeletonPlan(t *testing.T) {
	w := stagingWorld(t)
	planOnlyTask(t, w, true)
	w.ok("task", "approve", "--task", "maya/o", "--text", "start", "--proceed", "execute")
	if out := w.fail("task", "start", "--task", "maya/o"); !strings.Contains(out, "plan p still has the empty skeleton") {
		t.Fatalf("%s", out)
	}
	if cut(w) {
		t.Fatal("a working copy was cut for a skeleton plan")
	}
}

// Moving a plan-only approval to execute keeps the suggestions the person
// accepted, so the start yes needs no second round of questions.
func TestStartYesKeepsAcceptedSuggestions(t *testing.T) {
	w := stagingWorld(t)
	w.ok("task", "new", "--task", "maya/q", "--title", "Q")
	w.write("tasks/maya/q/intent.md", w.front("maya/q")+"# Q\n\n## Goal\n\nLimit.\n\n## Questions\n\n1. All shops?\n   - Yes\n   - Only Jakarta\n   Suggested: Yes\n")
	w.ok("task", "approve", "--task", "maya/q", "--text", "plan it", "--proceed", "plan", "--accept-all")
	w.ok("task", "approve", "--task", "maya/q", "--text", "start", "--proceed", "execute")
}
