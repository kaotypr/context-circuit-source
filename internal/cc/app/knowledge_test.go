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

// A test environment's own note stands in for the production note at the same
// path, until gathering replaces it with what is live.
func TestEnvironmentNotes(t *testing.T) {
	w := stagingWorld(t)
	w.ok("member", "share", "--yes")
	w.write("knowledge/production/refunds.md", "---\ntitle: Refunds\n---\nThe refund limit is 2M.\n")
	w.write("knowledge/staging/refunds.md", "---\ntitle: Refunds in staging\n---\nThe refund limit is 5M, in `shop@limit.txt`.\n")
	w.readyTask("maya/x", "shop", "x/**")
	w.write("knowledge/staging/maya--x.md", "---\ntask: maya/x\ntitle: \"x\"\n---\n- refund\n")
	// Closed in 2.6 and still waiting for production: only this file says so.
	w.write("knowledge/staging/maya--old.md", "---\ntask: maya/old\ntitle: Old work\n---\nA refund needs a passkey.\n")
	out := w.ok("knowledge", "gather", "--env", "staging", "--repo", "shop")
	has(t, out, "What staging holds", "branch staging")
	w.ok("knowledge", "gather", "--env", "staging", "--repo", "shop", "--note", "knowledge/staging/refunds.md")
	data, _ := os.ReadFile(filepath.Join(w.ws, "knowledge/staging/refunds.md"))
	has(t, string(data), "shop: "+git(t, w.repo, "rev-parse", "origin/staging"))

	out = w.ok("ask", "--env", "staging", "--query", "refund")
	has(t, out, "knowledge/staging/refunds.md — Refunds in staging", "maya--old.md — Old work")
	hasNot(t, out, "knowledge/production/refunds.md", "maya--x.md")
	out = w.ok("ask", "--query", "refund")
	has(t, out, "knowledge/production/refunds.md", "Not live, described for staging only:")

	// Once production has the code, check says the note may be live.
	hasNot(t, w.ok("check"), "production now has the code")
	git(t, w.server, "fetch", "--quiet", "origin")
	git(t, w.server, "checkout", "--quiet", "-B", "staging", "origin/staging")
	if err := os.WriteFile(filepath.Join(w.server, "limit.txt"), []byte("5M\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, w.server, "add", "-A")
	git(t, w.server, "commit", "--quiet", "-m", "limit")
	git(t, w.server, "push", "--quiet", "origin", "staging")
	w.fetchRepo()
	hasNot(t, w.ok("check"), "production now has the code")
	git(t, w.server, "push", "--quiet", "origin", "staging:main")
	w.fetchRepo()
	has(t, w.ok("check"), "production now has the code")

	for _, args := range [][]string{
		{"--env", "staging", "--note", "knowledge/production/refunds.md"},
		{"--env", "staging", "--note", "knowledge/staging/maya--x.md"},
		{"--drop", "knowledge/staging/refunds.md"},
		{"--note", "knowledge/production/refunds.md", "--drop", "knowledge/production/refunds.md"},
		{"--note", "knowledge/production/refunds.md", "--drop", "knowledge/staging/maya--x.md"},
	} {
		w.fail(append([]string{"knowledge", "gather", "--repo", "shop"}, args...)...)
	}
	w.write("knowledge/production/refunds.md", "---\ntitle: Refunds\n---\nThe refund limit is 5M.\n")
	w.ok("knowledge", "gather", "--repo", "shop", "--note", "knowledge/production/refunds.md", "--drop", "knowledge/staging/refunds.md")
	if _, err := os.Stat(filepath.Join(w.ws, "knowledge/staging/refunds.md")); err == nil {
		t.Fatal("the staging note is replaced by the production one")
	}
	if s := git(t, w.ws, "status", "--porcelain", "knowledge/production", "knowledge/staging/refunds.md"); s != "" {
		t.Fatalf("both changes are in the one commit: %s", s)
	}
}
