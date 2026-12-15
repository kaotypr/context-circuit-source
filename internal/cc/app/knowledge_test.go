package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKnowledgePerEnvironment(t *testing.T) {
	w := stagingWorld(t)
	w.write("knowledge/production/refunds.md", "---\ntitle: Refunds\nanswers: how big a refund can be\nterms: [refund]\n---\n# Refunds\n\nThe refund limit is 2M.\n")
	wt := w.readyTask("maya/limit", "shop", "services/api/**")
	w.write("tasks/maya/limit/knowledge.md", "---\ntask: maya/limit\n---\n## refunds.md\n\n- Refund limit: 5M (production: 2M)\n")
	w.commit(wt, "maya/limit", "services/api/limit.txt", "5M\n")
	w.ok("task", "knowledge", "--task", "maya/limit")
	out := w.ok("ask", "--env", "staging", "--query", "refund limit")
	if !strings.Contains(out, "No task is in staging") {
		t.Fatalf("before landing:\n%s", out)
	}
	m := w.merge("cc/maya/limit--p1", "staging", "merge")
	w.forge.deploy("staging", "deploy-staging", m, "success")
	w.fetchRepo()
	w.tick(2 * 60e9)
	w.ok("task", "land", "--task", "maya/limit", "--env", "staging")
	if _, err := os.Stat(filepath.Join(w.ws, "knowledge/staging/maya--limit.md")); err != nil {
		t.Fatal(err)
	}
	out = w.ok("ask", "--env", "staging", "--query", "refund limit")
	if !strings.Contains(out, "Refund limit: 5M (production: 2M)") || !strings.Contains(out, "running in staging") {
		t.Fatalf("after landing:\n%s", out)
	}
	if out := w.ok("ask", "--query", "refund"); strings.Contains(out, "5M") {
		t.Fatalf("production answer must not include staging work:\n%s", out)
	}
	// A staging reset drops it from answers at once; check names the stale copy.
	git(t, w.server, "push", "--quiet", "--force", "origin", "main:staging")
	w.fetchRepo()
	w.tick(2 * 60e9)
	out = w.ok("ask", "--env", "staging", "--query", "refund limit")
	if strings.Contains(out, "5M") {
		t.Fatalf("after reset:\n%s", out)
	}
	if out := w.ok("check"); !strings.Contains(out, "stale copy") {
		t.Fatalf("check:\n%s", out)
	}
}

func TestFoldExactlyOnce(t *testing.T) {
	w := newWorld(t)
	w.write("knowledge/production/refunds.md", "---\ntitle: Refunds\n---\nThe refund limit is 2M.\n")
	wt := w.readyTask("maya/f", "shop", "x/**")
	w.write("tasks/maya/f/knowledge.md", "---\ntask: maya/f\n---\n## refunds.md\n\n- Refund limit: 5M (production: 2M)\n")
	w.commit(wt, "maya/f", "x/a.txt", "a\n")
	if e := w.fail("task", "fold", "--task", "maya/f"); !strings.Contains(e, "once the task") {
		t.Fatalf("%s", e)
	}
	w.ok("task", "deliver", "--task", "maya/f", "--env", "production")
	w.merge("cc/maya/f--p1", "main", "merge")
	w.fetchRepo()
	w.tick(2 * 60e9)
	// Live and unfolded: production answers already include it.
	if out := w.ok("ask", "--query", "refund"); !strings.Contains(out, "not yet folded") {
		t.Fatalf("%s", out)
	}
	if out := w.ok("check"); !strings.Contains(out, "fold due") {
		t.Fatalf("%s", out)
	}
	w.write("knowledge/production/refunds.md", "---\ntitle: Refunds\n---\nThe refund limit is 5M.\n")
	w.ok("task", "fold", "--task", "maya/f", "--note", "knowledge/production/refunds.md")
	if e := w.fail("task", "fold", "--task", "maya/f"); !strings.Contains(e, "exactly once") {
		t.Fatalf("%s", e)
	}
	data, _ := os.ReadFile(filepath.Join(w.ws, "knowledge/production/refunds.md"))
	if !strings.Contains(string(data), "confirmed:") {
		t.Fatalf("note stamped:\n%s", data)
	}
	w.ok("task", "close", "--task", "maya/f")
	w.ok("task", "archive", "--task", "maya/f")
}
