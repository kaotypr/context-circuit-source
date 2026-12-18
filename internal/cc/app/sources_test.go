package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A knowledge note states facts; it never points into sources/, which is
// passive and may be moved or archived with its task.
func TestCheckFlagsNotesNamingSources(t *testing.T) {
	w := stagingWorld(t)
	w.write("knowledge/production/refunds.md", "---\ntitle: Refunds\nanswers: how big a refund can be\nterms: [refund]\n---\n# Refunds\n\nThe refund limit is 2M. Shared resources/ and datasources/ are not sources.\n")
	if out := w.ok("check"); strings.Contains(out, "names sources/") || strings.Contains(out, "/sources/;") {
		t.Fatalf("a note without a sources path was flagged:\n%s", out)
	}
	w.write("knowledge/production/refunds.md", "---\ntitle: Refunds\nanswers: how big a refund can be\nterms: [refund]\n---\n# Refunds\n\nThe refund limit is 2M, as sources/system-design/refunds/limits.md says.\n")
	w.write("knowledge/staging/maya--limit.md", "- Refund limit: 5M, from `tasks/maya/limit/sources/prd.pdf`\n")
	out := w.ok("check")
	for _, want := range []string{
		"knowledge/production/refunds.md: the note names sources/",
		"knowledge/staging/maya--limit.md: the note names tasks/maya/limit/sources/",
		"state the fact in the note instead of pointing at the source",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("check is missing %q:\n%s", want, out)
		}
	}
}

// The shipped .ignore keeps the workspace's sources/ and every task's
// sources/ out of search tools, archived tasks included.
func TestIgnoreHidesEverySourcesFolder(t *testing.T) {
	w := newWorld(t)
	b, err := os.ReadFile(filepath.Join(w.ws, ".ignore"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/sources/", "/tasks/*/*/sources/", "/tasks/_archive/*/*/sources/"} {
		found := false
		for _, line := range strings.Split(string(b), "\n") {
			if strings.TrimSpace(line) == want {
				found = true
			}
		}
		if !found {
			t.Fatalf(".ignore has no %q line:\n%s", want, b)
		}
	}
}
