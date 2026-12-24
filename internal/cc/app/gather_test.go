package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Production notes gathered from a repository that already exists are read
// at its production commit, stamped with it, and saved in one knowledge
// commit, which check does not flag as written outside a fold.
func TestKnowledgeGather(t *testing.T) {
	w := newWorld(t)
	git(t, w.ws, "add", "-A")
	git(t, w.ws, "commit", "--quiet", "-m", "repo: connect shop")
	live := strings.TrimSpace(git(t, w.repo, "rev-parse", "origin/main"))
	w.fail("knowledge", "gather")
	has(t, w.fail("knowledge", "gather", "--repo", "nope"), "no connected repository")

	out := w.ok("knowledge", "gather", "--repo", "shop")
	has(t, out, "shop: branch main at "+short(live), "repositories/shop", "--note")
	if st := git(t, w.ws, "status", "--porcelain"); st != "" {
		t.Fatalf("the first call wrote something:\n%s", st)
	}

	w.write("knowledge/production/refunds.md", "---\ntitle: Refunds\nanswers: What is the refund limit?\nterms: [refund, limit]\nconfirmed:\n  billing: abc123\n---\nThe refund limit is 2M.\n")
	w.write("knowledge/production/untitled.md", "No header.\n")
	has(t, w.fail("knowledge", "gather", "--repo", "shop", "--note", "knowledge/production/untitled.md"), "no title")
	has(t, w.fail("knowledge", "gather", "--repo", "shop", "--note", "README.md"), "not a production note")
	os.Remove(filepath.Join(w.ws, "knowledge/production/untitled.md"))
	w.ok("member", "share", "--yes")

	w.ok("knowledge", "gather", "--repo", "shop", "--note", "knowledge/production/refunds.md")
	note := readFile(t, filepath.Join(w.ws, "knowledge/production/refunds.md"))
	has(t, note, "shop: "+live, "billing: abc123", "The refund limit is 2M.")
	has(t, git(t, w.ws, "log", "-1", "--format=%s"), "knowledge: gather from shop")
	has(t, git(t, w.ws, "show", "--name-only", "--format=", "HEAD"), "knowledge/production/refunds.md")
	hasNot(t, w.ok("check"), "outside a fold")
}
