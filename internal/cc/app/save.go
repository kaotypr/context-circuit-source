package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
)

// save commits exactly the given workspace paths to main and pushes them, when
// the active member said yes to sharing at join. The commit is replayed on the
// latest main before the push, up to three times. A replay that conflicts (two
// people changed the same setting) is never forced: the local commit is kept
// on a branch and the agent re-applies the change on the new text.
func save(c *ctx, r *Result, what, message string, paths []string) {
	root := c.w.Root
	if !gitx.IsRepo(root) {
		return
	}
	m, err := c.w.Active()
	if err != nil {
		r.Say("Not shared: %v.", err)
		return
	}
	if m.Save == nil || !*m.Save {
		r.Say("Saved here only. %s is not shared with the team yet (sharing was not turned on at join).", what)
		return
	}
	res := Save(root, m.ID, message, paths)
	switch {
	case res.Err != nil:
		r.Say("Saved here, but not shared: %v.", res.Err)
	case res.Conflict != "":
		r.Say("A teammate changed the same lines first. Your change is kept on branch %s; re-apply it on the new text and save again.", res.Conflict)
	case res.Pushed:
		r.Say("Shared with the team on main.")
	case res.Committed:
		r.Say("Committed on main. The workspace has no origin, so nothing was pushed.")
	}
}

// SaveResult reports what a save did.
type SaveResult struct {
	Committed bool
	Pushed    bool
	Conflict  string
	Err       error
}

// Save is the record save, usable by tests.
func Save(root, member, message string, paths []string) SaveResult {
	var existing []string
	for _, p := range paths {
		existing = append(existing, p)
	}
	if _, err := gitx.Run(root, append([]string{"add", "-A", "--"}, existing...)...); err != nil {
		return SaveResult{Err: err}
	}
	staged, _ := gitx.Run(root, append([]string{"diff", "--cached", "--name-only", "--"}, existing...)...)
	if strings.TrimSpace(staged) == "" {
		return SaveResult{}
	}
	msg := message + "\n\nMember: " + member + "\n"
	if _, err := gitx.Run(root, append([]string{"commit", "--quiet", "--no-verify", "-m", msg, "--"}, existing...)...); err != nil {
		return SaveResult{Err: err}
	}
	if !gitx.HasOrigin(root) {
		return SaveResult{Committed: true}
	}
	branch := gitx.CurrentBranch(root)
	if branch == "" {
		branch = "main"
	}
	for attempt := 0; attempt < 3; attempt++ {
		if _, err := gitx.Run(root, "fetch", "--quiet", "origin", branch); err != nil {
			return SaveResult{Committed: true, Err: err}
		}
		upstream := "refs/remotes/origin/" + branch
		if gitx.Resolve(root, upstream) != "" && !gitx.IsAncestor(root, upstream, "HEAD") {
			if _, err := gitx.Run(root, "rebase", "--quiet", upstream); err != nil {
				_, _ = gitx.Run(root, "rebase", "--abort")
				keep := fmt.Sprintf("cc-unsaved/%s-%d", member, time.Now().Unix())
				_, _ = gitx.Run(root, "branch", keep, "HEAD")
				if _, err := gitx.Run(root, "reset", "--quiet", "--keep", upstream); err != nil {
					return SaveResult{Committed: true, Err: fmt.Errorf("replay conflicted and the checkout could not move to the new main: %v", err)}
				}
				return SaveResult{Committed: true, Conflict: keep}
			}
		}
		if _, err := gitx.Run(root, "push", "--quiet", "origin", "HEAD:refs/heads/"+branch); err == nil {
			return SaveResult{Committed: true, Pushed: true}
		}
	}
	return SaveResult{Committed: true, Err: fmt.Errorf("push to %s was rejected three times", branch)}
}
