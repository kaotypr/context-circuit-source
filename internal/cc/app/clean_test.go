package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBorrow(t *testing.T) {
	w := newWorld(t)
	src := filepath.Join(w.dir, "rules")
	os.MkdirAll(src, 0o755)
	git(t, src, "init", "--quiet", "-b", "trunk")
	writeFile(t, filepath.Join(src, "index.md"), "# Rules\n\nA zonked parcel is refunded.\n")
	git(t, src, "add", ".")
	git(t, src, "commit", "--quiet", "-m", "one")
	url := "file://" + src

	has(t, w.ok("borrow", "list"), "borrows no knowledge")
	w.ok("borrow", "add", "--id", "rules", "--url", url)
	has(t, w.ok("borrow", "list"), "rules: branch trunk (repositories/rules)", "index index.md")
	dir := filepath.Join(w.ws, "repositories", "rules")
	if got := git(t, dir, "remote", "get-url", "--push", "origin"); got != noPush {
		t.Fatalf("push URL %s", got)
	}
	has(t, w.ok("ask", "--query", "zonked"), "rules:index.md")

	// A link out of the checkout is never read.
	writeFile(t, filepath.Join(w.dir, "outside.md"), "quibbling secret\n")
	if os.Symlink(filepath.Join(w.dir, "outside.md"), filepath.Join(dir, "link.md")) == nil {
		hasNot(t, w.ok("ask", "--query", "quibbling"), "link.md")
		os.Remove(filepath.Join(dir, "link.md"))
	}

	// sync follows the source, but never over work somebody left in it.
	writeFile(t, filepath.Join(src, "index.md"), "# Rules\n\nA glorped parcel is refunded.\n")
	git(t, src, "commit", "--quiet", "-am", "two")
	w.ok("sync")
	has(t, w.ok("ask", "--query", "glorped"), "rules:index.md")

	// Another machine has the record and no checkout.
	os.Rename(dir, filepath.Join(w.dir, "moved"))
	has(t, w.ok("borrow", "list"), "borrow clone --id rules")
	w.ok("borrow", "clone", "--id", "rules")
	has(t, w.ok("borrow", "list"), "(repositories/rules)")

	has(t, w.fail("borrow", "add", "--id", "rules", "--url", url), "already borrowed")
	has(t, w.fail("borrow", "add", "--id", "shop", "--url", url), "where work happens")
	w.fail("borrow", "add", "--id", "leak", "--url", "https://me:secret@example.com/x.git")
	w.fail("borrow", "add", "--id", "opt", "--url", "--upload-pack=touch x")
	has(t, w.ok("borrow", "remove", "--id", "rules"), "left at repositories/rules")
	if !fileExists(dir) {
		t.Fatal("borrow remove deleted the checkout")
	}
	has(t, w.ok("borrow", "list"), "borrows no knowledge")
}

func TestWorktrees(t *testing.T) {
	w := newWorld(t)
	has(t, w.ok("worktree", "list"), "No working copies")
	// The checkout's ignored .env comes along, so checks run in the copy.
	writeFile(t, filepath.Join(w.repo, ".git", "info", "exclude"), ".env\n")
	writeFile(t, filepath.Join(w.repo, ".env"), "LOCAL=1\n")
	wt := w.readyTask("maya/limit", "shop", "services/api/**")
	if !fileExists(filepath.Join(wt, ".env")) {
		t.Fatal("task start did not bring the .env")
	}
	writeFile(t, filepath.Join(wt, "new.txt"), "x\n")
	has(t, w.ok("worktree", "list"), "maya/limit p1", "1 uncommitted file")
	git(t, wt, "add", ".")
	git(t, wt, "commit", "--quiet", "-m", "new")
	has(t, w.ok("worktree", "list"), "1 commit not online yet")

	// A folder deleted by hand comes back on the same branch, work included.
	tip := git(t, wt, "rev-parse", "HEAD")
	os.RemoveAll(wt)
	w.ok("worktree", "prepare", "--task", "maya/limit", "--plan", "p1")
	if got := git(t, wt, "rev-parse", "HEAD"); got != tip {
		t.Fatalf("prepared at %s, want %s", got, tip)
	}
	has(t, w.ok("worktree", "prepare", "--task", "maya/limit", "--plan", "p1"), "already at")
	w.fail("worktree", "prepare", "--task", "maya/limit", "--plan", "nope")
	w.fail("worktree", "prepare", "--task", "maya/limit", "--plan", "p1", "--copy-mode", "sometimes")

	// Moving the workspace breaks the links between the two; repair mends them.
	moved := w.ws + "-moved"
	if err := os.Rename(w.ws, moved); err != nil {
		t.Fatal(err)
	}
	w.ws, w.repo = moved, filepath.Join(moved, "repositories", "shop")
	has(t, w.ok("worktree", "repair"), "is connected to shop")
	has(t, w.ok("worktree", "list"), "maya/limit p1")
}

func TestCleanKeepsWorkThatIsNotOnline(t *testing.T) {
	w := newWorld(t)
	wt := w.readyTask("maya/limit", "shop", "services/api/**")
	branch := branchOf(t, wt)
	has(t, w.ok("clean"), "Nothing to clean")
	has(t, w.fail("clean", "--task", "maya/limit"), "still open")
	writeFile(t, filepath.Join(wt, "draft.txt"), "x\n")
	w.ok("task", "drop", "--task", "maya/limit")

	has(t, w.ok("clean", "--confirm"), "1 file not committed", "Nothing to clean")
	git(t, wt, "add", ".")
	git(t, wt, "commit", "--quiet", "-m", "draft")
	has(t, w.ok("clean", "--confirm"), "1 commit not online")
	if !fileExists(wt) {
		t.Fatal("clean removed work that exists nowhere else")
	}
	git(t, wt, "push", "--quiet", "origin", branch)
	has(t, w.fail("clean", "--offline", "--confirm", "--task", "nope/x"), "")
	has(t, w.ok("clean", "--offline", "--confirm"), "while offline")

	// Archived tasks are cleaned too. A preview removes nothing.
	w.ok("task", "archive", "--task", "maya/limit")
	has(t, w.ok("clean"), "Remove the working copy", "Nothing is removed yet", "clean --confirm")
	if !fileExists(wt) {
		t.Fatal("the preview removed something")
	}
	has(t, w.ok("clean", "--confirm"), "Removed maya/limit p1")
	if fileExists(wt) || fileExists(filepath.Join(w.ws, ".worktrees", "maya")) {
		t.Fatal("the working copy is still there")
	}
	if git(t, w.repo, "branch", "--list", branch) != "" {
		t.Fatal("the local branch is still there")
	}
	if git(t, w.repo, "ls-remote", "origin", "refs/heads/"+branch) == "" {
		t.Fatal("clean touched the online branch")
	}
	has(t, w.ok("clean"), "Nothing to clean")
}

// After a squash merge the forge deletes the branch, so its own commits are
// online nowhere; production having the change is what makes it safe.
func TestCleanAfterASquash(t *testing.T) {
	w := newWorld(t)
	wt := w.readyTask("maya/limit", "shop", "services/api/**")
	branch := branchOf(t, wt)
	w.commit(wt, "maya/limit", "services/api/limit.txt", "5M\n")
	w.ok("task", "report", "--task", "maya/limit", "--state", "ready", "--text", "done")
	w.ok("task", "deliver", "--task", "maya/limit", "--env", "production")
	w.merge(branch, "main", "squash-trailer")
	git(t, w.server, "push", "--quiet", "origin", "--delete", branch)
	w.fetchRepo()
	w.ok("task", "fold", "--task", "maya/limit")
	w.ok("task", "close", "--task", "maya/limit")
	has(t, w.ok("clean", "--confirm"), "Removed maya/limit p1")
	if fileExists(wt) {
		t.Fatal("the working copy is still there")
	}
}

func TestCleanRemovesOnlyStaleDifferenceCopies(t *testing.T) {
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
	has(t, w.ok("clean", "--confirm"), "Nothing to clean")
	if !fileExists(copyPath) {
		t.Fatal("clean removed a difference that is still true")
	}
	// Staging is rebuilt without it.
	git(t, w.server, "push", "--quiet", "--force", "origin", before+":refs/heads/staging")
	has(t, w.ok("clean"), "stale difference copy knowledge/staging/maya--limit.md")
	w.ok("clean", "--confirm")
	if fileExists(copyPath) {
		t.Fatal("the stale copy is still there")
	}
	if !fileExists(wt) {
		t.Fatal("clean removed an open task's working copy")
	}
}
