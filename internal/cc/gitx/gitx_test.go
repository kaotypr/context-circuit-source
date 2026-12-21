package gitx

import (
	"os"
	"path/filepath"
	"testing"
)

// Remembered answers must not outlive a command that can move a ref.
func TestReadsAreForgottenWhenARefMoves(t *testing.T) {
	for k, v := range map[string]string{"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com"} {
		t.Setenv(k, v)
	}
	dir := filepath.Join(t.TempDir(), "r")
	if IsRepo(dir) {
		t.Fatal("not a repository yet")
	}
	os.MkdirAll(dir, 0o755)
	for _, a := range [][]string{{"init", "--quiet", "-b", "main"}, {"commit", "--quiet", "--allow-empty", "-m", "one"}} {
		if _, err := Run(dir, a...); err != nil {
			t.Fatal(err)
		}
	}
	if !IsRepo(dir) {
		t.Fatal("a repository now")
	}
	one := BranchTip(dir, "main")
	if _, err := Run(dir, "commit", "--quiet", "--allow-empty", "-m", "two"); err != nil {
		t.Fatal(err)
	}
	if two := BranchTip(dir, "main"); one == "" || two == one {
		t.Fatalf("stale tip: %s then %s", one, two)
	}
}
