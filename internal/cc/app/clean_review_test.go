package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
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

// Untracked files count even when the person's Git hides them.
func TestCleanSeesUntrackedFilesGitHides(t *testing.T) {
	w := newWorld(t)
	wt := w.readyTask("maya/limit", "shop", "services/api/**")
	git(t, w.repo, "config", "status.showUntrackedFiles", "no")
	writeFile(t, filepath.Join(wt, "draft.txt"), "x\n")
	w.ok("task", "drop", "--task", "maya/limit")
	has(t, w.ok("clean", "--confirm"), "1 file not committed")
	if !fileExists(filepath.Join(wt, "draft.txt")) {
		t.Fatal("clean removed an untracked file")
	}
}

// A commit made after clean checked the branch keeps the branch and its
// working copy.
func TestCleanKeepsACommitMadeAfterTheCheck(t *testing.T) {
	w := newWorld(t)
	wt := w.readyTask("maya/limit", "shop", "services/api/**")
	branch := branchOf(t, wt)
	checked := git(t, w.repo, "rev-parse", "refs/heads/"+branch)
	w.commit(wt, "maya/limit", "services/api/limit.txt", "5M\n")
	late := git(t, w.repo, "rev-parse", "refs/heads/"+branch)
	wsp, err := ws.Open(w.ws)
	if err != nil {
		t.Fatal(err)
	}
	c := &ctx{Context: context.Background(), w: wsp}
	rm := removal{Copy: Copy{Task: "maya/limit", Plan: "p1", Repo: "shop", Branch: branch, Path: wt, repoDir: w.repo, tip: checked}}
	err = removeCopy(c, rm)
	if err == nil || !strings.Contains(err.Error(), "after it was checked") {
		t.Fatalf("removeCopy: %v", err)
	}
	if !fileExists(wt) {
		t.Fatal("the working copy went")
	}
	if got := git(t, w.repo, "rev-parse", "refs/heads/"+branch); got != late {
		t.Fatalf("branch at %s, want %s", got, late)
	}
}

// Only origin is fetched, so a commit only another remote has is not online.
func TestCleanCountsOnlyOrigin(t *testing.T) {
	w := newWorld(t)
	wt := w.readyTask("maya/limit", "shop", "services/api/**")
	branch := branchOf(t, wt)
	writeFile(t, filepath.Join(wt, "services", "api", "limit.txt"), "5M\n")
	git(t, wt, "commit", "--quiet", "-am", "limit")
	backup := filepath.Join(w.dir, "backup.git")
	git(t, w.dir, "init", "--quiet", "--bare", backup)
	git(t, w.repo, "remote", "add", "backup", backup)
	git(t, wt, "push", "--quiet", "backup", branch)
	// The branch is deleted there; this machine's copy of it remains.
	git(t, backup, "update-ref", "-d", "refs/heads/"+branch)
	w.ok("task", "drop", "--task", "maya/limit")
	has(t, w.ok("clean", "--confirm"), "1 commit not online")
	if !fileExists(wt) || git(t, w.repo, "branch", "--list", branch) == "" {
		t.Fatal("clean removed work only another remote ever had")
	}
}
