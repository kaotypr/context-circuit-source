package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// teammatePushes commits one file to the workspace's main from another clone.
func teammatePushes(t *testing.T, w *world, hub, file, content string) {
	t.Helper()
	d := filepath.Join(t.TempDir(), "mate")
	git(t, w.dir, "clone", "--quiet", hub, d)
	os.MkdirAll(filepath.Dir(filepath.Join(d, file)), 0o755)
	writeFile(t, filepath.Join(d, file), content)
	git(t, d, "add", "-A")
	git(t, d, "commit", "--quiet", "-m", "teammate")
	git(t, d, "push", "--quiet", "origin", "main")
}

// commitAndPush puts everything in the workspace on the shared main.
func commitAndPush(t *testing.T, w *world) {
	t.Helper()
	git(t, w.ws, "add", "-A")
	git(t, w.ws, "commit", "--quiet", "-m", "base")
	git(t, w.ws, "push", "--quiet", "origin", "main")
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// A save replays on a teammate's push without losing the new records or the
// person's uncommitted edits.
func TestSaveKeepsWorkWhenTheCheckoutIsDirty(t *testing.T) {
	w, hub := sharedWorld(t)
	w.write("sources/README.md", "base\n")
	commitAndPush(t, w)

	teammatePushes(t, w, hub, "other.txt", "x\n")
	w.write("sources/README.md", "my edit\n")
	if out := w.ok("task", "new", "--task", "maya/one", "--title", "One"); !strings.Contains(out, "Shared with the team") {
		t.Fatalf("%s", out)
	}
	w.ok("task", "show", "--task", "maya/one")
	if !onHub(t, hub, "tasks/maya/one/intent.md") {
		t.Fatal("the task did not reach main")
	}
	if got := readFile(t, filepath.Join(w.ws, "sources/README.md")); got != "my edit\n" {
		t.Fatalf("uncommitted edit: %q", got)
	}

	// The teammate changes the very file being edited: nothing moves.
	teammatePushes(t, w, hub, "sources/README.md", "theirs\n")
	out := w.ok("task", "new", "--task", "maya/two", "--title", "Two")
	if !strings.Contains(out, "not shared") || !strings.Contains(out, "sources/README.md") {
		t.Fatalf("%s", out)
	}
	w.ok("task", "show", "--task", "maya/two")
	if got := readFile(t, filepath.Join(w.ws, "sources/README.md")); got != "my edit\n" {
		t.Fatalf("uncommitted edit: %q", got)
	}
	if b := git(t, w.ws, "branch", "--list", "cc-unsaved/*"); b != "" {
		t.Fatalf("no conflict, yet %s", b)
	}
	// Once the edit is put aside, the next save shares both.
	git(t, w.ws, "checkout", "--quiet", "--", "sources/README.md")
	w.ok("task", "new", "--task", "maya/three", "--title", "Three")
	if !onHub(t, hub, "tasks/maya/two/intent.md") || !onHub(t, hub, "tasks/maya/three/intent.md") {
		t.Fatal("the waiting commit was not shared")
	}
}

// A real conflict still goes to a cc-unsaved branch, and leaves unrelated
// uncommitted edits alone.
func TestSaveConflictIsKeptOnABranch(t *testing.T) {
	w, hub := sharedWorld(t)
	w.write("notes.txt", "base\n")
	commitAndPush(t, w)
	teammatePushes(t, w, hub, "shared.txt", "theirs\n")
	w.write("notes.txt", "my edit\n")
	w.write("shared.txt", "mine\n")
	res := Save(w.ws, "maya", "shared", []string{"shared.txt"})
	if res.Conflict == "" || res.Err != nil {
		t.Fatalf("%+v", res)
	}
	if got := git(t, w.ws, "show", res.Conflict+":shared.txt"); got != "mine" {
		t.Fatalf("kept %q", got)
	}
	if readFile(t, filepath.Join(w.ws, "shared.txt")) != "theirs\n" || readFile(t, filepath.Join(w.ws, "notes.txt")) != "my edit\n" {
		t.Fatal("the checkout should hold the new main and the unrelated edit")
	}
}
