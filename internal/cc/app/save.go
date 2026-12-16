package app

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

// localTaskOf names the task a workspace path belongs to (its folder, or one
// of its difference files under knowledge/<env>/), when that task is kept
// local.
func (c *ctx) localTaskOf(p string) (ws.TaskName, bool) {
	p = strings.TrimSuffix(path.Clean(p), "/")
	var name string
	parts := strings.Split(p, "/")
	switch {
	case len(parts) >= 3 && parts[0] == "tasks" && parts[1] == "_archive" && len(parts) >= 4:
		name = parts[2] + "/" + parts[3]
	case len(parts) >= 3 && parts[0] == "tasks":
		name = parts[1] + "/" + parts[2]
	case len(parts) == 3 && parts[0] == "knowledge" && parts[1] != "production" && strings.HasSuffix(parts[2], ".md"):
		m, slug, ok := strings.Cut(strings.TrimSuffix(parts[2], ".md"), "--")
		if !ok {
			return ws.TaskName{}, false
		}
		name = m + "/" + slug
	default:
		return ws.TaskName{}, false
	}
	n, err := ws.ParseTaskName(name)
	if err != nil {
		return ws.TaskName{}, false
	}
	t, err := c.w.LoadTask(n)
	if err != nil || !t.Intent.Local {
		return ws.TaskName{}, false
	}
	return n, true
}

// splitLocal separates the paths of tasks kept local from the rest.
func (c *ctx) splitLocal(paths []string) (share []string, kept []ws.TaskName) {
	seen := map[ws.TaskName]bool{}
	for _, p := range paths {
		if n, ok := c.localTaskOf(p); ok {
			if !seen[n] {
				seen[n] = true
				kept = append(kept, n)
			}
			continue
		}
		share = append(share, p)
	}
	return share, kept
}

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
	paths, kept := c.splitLocal(paths)
	for _, n := range kept {
		r.Say("Kept on this machine only: %s is a local task, so its records are not committed or shared (task share --task %s shares it).", n, n)
	}
	if len(paths) == 0 {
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
		first := false
		if _, err := gitx.Run(root, "fetch", "--quiet", "origin", branch); err != nil {
			// A branch origin does not have yet is a first push. Anything else,
			// such as no network, stops here.
			if there, lsErr := gitx.Run(root, "ls-remote", "--heads", "origin", "refs/heads/"+branch); lsErr != nil || there != "" {
				return SaveResult{Committed: true, Err: err}
			}
			first = true
		}
		upstream := "refs/remotes/origin/" + branch
		if !first && gitx.Resolve(root, upstream) != "" && !gitx.IsAncestor(root, upstream, "HEAD") {
			// Uncommitted edits stay in the checkout: they are set aside for the
			// replay and put back. Where main changed the same file, putting them
			// back could conflict, so nothing moves and the commit waits here.
			if both := editedOnBoth(root, upstream); len(both) > 0 {
				return SaveResult{Committed: true, Err: fmt.Errorf("main also changed %s, which has uncommitted edits here; commit or put them aside, then save again", strings.Join(both, ", "))}
			}
			if _, err := gitx.Run(root, "rebase", "--quiet", "--autostash", upstream); err != nil {
				// Only a replay that stopped on unmerged files is a conflict. A
				// replay that did not start leaves the commit on this branch.
				unmerged, _ := gitx.Run(root, "ls-files", "--unmerged")
				_, _ = gitx.Run(root, "rebase", "--abort")
				if unmerged == "" {
					return SaveResult{Committed: true, Err: err}
				}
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

// editedOnBoth lists tracked files with uncommitted edits that upstream also
// changed since this branch left it.
func editedOnBoth(root, upstream string) []string {
	local, _ := gitx.Run(root, "diff", "--name-only", "--no-renames", "HEAD")
	if local == "" {
		return nil
	}
	theirs, _ := gitx.Run(root, "diff", "--name-only", "--no-renames", "HEAD..."+upstream)
	changed := map[string]bool{}
	for _, f := range gitx.Lines(theirs) {
		changed[f] = true
	}
	var both []string
	for _, f := range gitx.Lines(local) {
		if changed[f] {
			both = append(both, f)
		}
	}
	return both
}
