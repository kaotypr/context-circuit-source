package app

import (
	"path/filepath"
	"testing"
)

// A staging difference read from old refs looks absent; clean keeps it when
// what is online was not read fresh.
func TestCleanKeepsADifferenceWhenTheRepositoryWasNotRead(t *testing.T) {
	w := newWorld(t)
	w.ok("env", "add", "staging", "--branch", "staging")
	wt := w.readyTask("maya/limit", "shop", "services/api/**")
	w.commit(wt, "maya/limit", "services/api/limit.txt", "5M\n")
	w.ok("task", "report", "--task", "maya/limit", "--state", "ready", "--text", "done")
	w.ok("task", "deliver", "--task", "maya/limit", "--env", "staging")
	before := git(t, w.server, "rev-parse", "origin/staging")
	w.merge(branchOf(t, wt), "staging", "merge")
	w.fetchRepo()
	w.ok("task", "land", "--task", "maya/limit", "--env", "staging")
	copyPath := filepath.Join(w.ws, "knowledge", "staging", "maya--limit.md")
	// This machine's copy of staging is older than the merge.
	git(t, w.repo, "update-ref", "refs/remotes/origin/staging", before)
	has(t, w.ok("clean", "--offline", "--confirm"), "Kept the difference copy knowledge/staging/maya--limit.md", "while offline")
	if !fileExists(copyPath) {
		t.Fatal("clean removed a difference it could not check")
	}
}
