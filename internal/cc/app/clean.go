package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/where"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
	"github.com/kaotypr/context-circuit-source/internal/workspace"
)

func init() {
	register(
		command{name: "worktree list", usage: "[--task TASK]", summary: "every working copy on this machine: its task and plan, uncommitted files, and commits not online yet", run: worktreeList},
		command{name: "worktree prepare", usage: "--task TASK --plan PLAN [--copy-mode auto|off]", summary: "make a started plan's working copy again, or on another machine; its branch is never reset", run: worktreePrepare},
		command{name: "worktree repair", summary: "reconnect working copies after the workspace or a repository was moved", run: worktreeRepair},
		command{name: "clean", usage: "[--task TASK] [--confirm]", summary: "preview, then remove finished tasks' working copies and local branches whose work is safe online, and stale difference copies", run: clean},
	)
}

// Copy is one plan's working copy, or a branch of it that has none.
type Copy struct {
	Task   string `json:"task"`
	Plan   string `json:"plan"`
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	Path   string `json:"path,omitempty"`
	// Changed counts uncommitted files, and Unpushed commits no remote
	// branch has.
	Changed  int  `json:"uncommitted"`
	Unpushed int  `json:"not_online"`
	Finished bool `json:"finished"`
	repoDir  string
	// tip is the commit the branch held when its state was read; clean removes
	// the branch only while it still holds it.
	tip string
	// unread is why its state could not be read; such a copy is never removed.
	unread error
}

// taskCopies are the local branches and working copies of a task's plans,
// including the branches made for one environment.
func taskCopies(c *ctx, t *ws.Task) []Copy {
	var out []Copy
	seen := map[string]bool{}
	for _, p := range t.Plans {
		dir := c.w.RepoPath(p.Repo())
		if dir == "" || !gitx.IsRepo(dir) {
			continue
		}
		branches := []string{t.PlanBranch(p)}
		for _, e := range c.w.Config.Envs() {
			branches = append(branches, t.PlanEnvBranch(p, e.Name))
		}
		for _, b := range branches {
			tip := gitx.Resolve(dir, "refs/heads/"+b)
			if tip == "" || seen[dir+" "+b] {
				continue
			}
			seen[dir+" "+b] = true
			cp := Copy{Task: t.Name.String(), Plan: p.Slug, Repo: p.Repo(), Branch: b, Path: gitx.WorktreeOf(dir, b), Finished: t.Closed() || t.Cancelled(), repoDir: dir, tip: tip}
			if cp.Path != "" {
				// Untracked files count whatever the person's Git is set to show.
				st, err := gitx.Run(cp.Path, "status", "--porcelain", "--untracked-files=normal")
				cp.Changed, cp.unread = len(gitx.Lines(st)), err
			}
			// Only origin is fetched, so only what origin has counts as online.
			left, err := gitx.Run(dir, "rev-list", tip, "--not", "--remotes=origin")
			cp.Unpushed = len(gitx.Lines(left))
			if err != nil {
				cp.unread = err
			}
			out = append(out, cp)
		}
	}
	return out
}

func worktreeList(c *ctx, args []string) (*Result, error) {
	fs := c.flags("worktree list")
	task := fs.String("task", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	tasks, err := selectTasks(c, *task)
	if err != nil {
		return nil, err
	}
	rows := []Copy{}
	known := map[string]bool{}
	r := &Result{}
	for _, t := range tasks {
		for _, cp := range taskCopies(c, t) {
			if cp.Path == "" {
				continue
			}
			rows = append(rows, cp)
			known[canonical(cp.Path)] = true
			line := fmt.Sprintf("%s %s: %s", cp.Task, cp.Plan, rel(c, cp.Path))
			if cp.Changed > 0 {
				line += ", " + count(cp.Changed, "uncommitted file")
			}
			if cp.Unpushed > 0 {
				line += ", " + count(cp.Unpushed, "commit") + " not online yet"
			}
			if cp.Finished {
				line += "; the task is finished, so clean can remove it"
			}
			r.Say("%s", line)
		}
	}
	if *task == "" {
		folders, _ := filepath.Glob(c.w.Path(".worktrees", "*", "*", "*"))
		for _, f := range folders {
			if !known[canonical(f)] {
				r.Say("%s belongs to no task here; it is left alone. worktree repair may reconnect it.", rel(c, f))
			}
		}
	}
	r.Data = rows
	if len(r.Lines) == 0 {
		r.Say("No working copies on this machine.")
	}
	return r, nil
}

func canonical(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// selectTasks is one task, or every task, archived ones included.
func selectTasks(c *ctx, name string) ([]*ws.Task, error) {
	if name != "" {
		t, err := c.loadTask(name)
		if err != nil {
			return nil, err
		}
		return []*ws.Task{t}, nil
	}
	names, err := c.w.ListTasks(true)
	if err != nil {
		return nil, err
	}
	var out []*ws.Task
	for _, n := range names {
		// A task that does not load is check's to report.
		if t, err := c.w.LoadTask(n); err == nil {
			out = append(out, t)
		}
	}
	return out, nil
}

func worktreePrepare(c *ctx, args []string) (*Result, error) {
	fs := c.flags("worktree prepare")
	task := fs.String("task", "", "")
	plan := fs.String("plan", "", "")
	mode := fs.String("copy-mode", "auto", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	t, err := c.loadTask(*task)
	if err != nil {
		return nil, err
	}
	p := t.Plan(*plan)
	if p == nil {
		return nil, fmt.Errorf("%s has no plan %q", t.Name, *plan)
	}
	if t.Closed() || t.Cancelled() {
		return nil, fmt.Errorf("%s is closed", t.Name)
	}
	if err := (workspace.ReuseOptions{Mode: *mode}).Validate(); err != nil {
		return nil, usage("%v", err)
	}
	dir := c.w.RepoPath(p.Repo())
	if dir == "" {
		return nil, fmt.Errorf("%s is not checked out on this machine; clone it with repo clone --id %s", p.Repo(), p.Repo())
	}
	if gitx.HasOrigin(dir) && !c.offline {
		if err := gitx.Fetch(dir); err != nil {
			return nil, fmt.Errorf("fetching %s: %v", p.Repo(), err)
		}
	}
	branch := t.PlanBranch(p)
	if gitx.BranchRef(dir, branch) == "" {
		return nil, fmt.Errorf("plan %s has no branch yet; task start makes it", p.Slug)
	}
	r := &Result{}
	// A folder someone deleted by hand is still written down as the branch's
	// working copy; prune forgets only those whose folder is gone.
	if _, err := gitx.Run(dir, "worktree", "prune"); err != nil {
		return nil, err
	}
	if at := gitx.WorktreeOf(dir, branch); at != "" {
		r.Say("It is already at %s, on %s.", rel(c, at), branch)
		r.Data = map[string]string{"path": at, "branch": branch}
		return r, nil
	}
	wt, err := ensureWorktree(dir, c.w.Path(".worktrees", t.Name.Member, t.Name.Slug, p.Repo()+"--"+p.Slug), branch, branch)
	if err != nil {
		return nil, err
	}
	r.Data = map[string]string{"path": wt, "branch": branch}
	r.Say("Working copy %s, on %s.", rel(c, wt), branch)
	reuseRuntime(c, r, dir, wt, *mode)
	return r, nil
}

// reuseRuntime copies the repository checkout's ignored dependencies and .env
// files into a new working copy, so checks run there. What cannot be copied is
// said, and never stops the work.
func reuseRuntime(c *ctx, r *Result, from, to, mode string) {
	entries, err := workspace.ReuseEnvironment(c.Context, from, to, workspace.ReuseOptions{Mode: mode})
	var done []string
	for _, e := range entries {
		if e.Status == "reused" {
			done = append(done, e.Path)
		}
	}
	if len(done) > 0 {
		r.Say("  copied from your checkout, not committed: %s", strings.Join(done, ", "))
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		r.Say("  some dependencies were not copied: %v", err)
	}
}

func worktreeRepair(c *ctx, args []string) (*Result, error) {
	if err := parse(c.flags("worktree repair"), args); err != nil {
		return nil, err
	}
	r := &Result{}
	folders, _ := filepath.Glob(c.w.Path(".worktrees", "*", "*", "*"))
	of := map[string][]string{}
	for _, f := range folders {
		repo, _, ok := strings.Cut(filepath.Base(f), "--")
		if ok && c.w.RepoPath(repo) != "" && fileExists(filepath.Join(f, ".git")) {
			of[repo] = append(of[repo], f)
		}
	}
	for _, id := range keys(of) {
		dir := c.w.RepoPath(id)
		if _, err := gitx.Run(dir, append([]string{"worktree", "repair"}, of[id]...)...); err != nil {
			r.Say("%s: %v", id, err)
		}
		for _, f := range of[id] {
			if gitx.IsRepo(f) {
				r.Say("%s is connected to %s.", rel(c, f), id)
			} else {
				r.Say("%s could not be connected to %s; its files are left as they are.", rel(c, f), id)
			}
		}
	}
	if len(r.Lines) == 0 {
		r.Say("No working copies to repair.")
	}
	return r, nil
}

// removal is one thing clean removes, or keeps and why.
type removal struct {
	Copy
	File    string   `json:"file,omitempty"`
	Keep    string   `json:"kept_because,omitempty"`
	Ignored []string `json:"also_removes,omitempty"`
}

func clean(c *ctx, args []string) (*Result, error) {
	fs := c.flags("clean")
	task := fs.String("task", "", "")
	confirm := fs.Bool("confirm", false, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	tasks, err := selectTasks(c, *task)
	if err != nil {
		return nil, err
	}
	if *task != "" && !tasks[0].Closed() && !tasks[0].Cancelled() {
		return nil, fmt.Errorf("%s is still open; close, drop or cancel it first", tasks[0].Name)
	}
	// What is online is read fresh, or nothing in that repository is removed.
	stale := map[string]string{}
	for _, id := range keys(c.w.Config.Repositories) {
		dir := c.w.RepoPath(id)
		switch {
		case dir == "" || !gitx.IsRepo(dir):
		case !gitx.HasOrigin(dir):
			stale[id] = "the repository has no online copy"
		case c.offline:
			stale[id] = "what is online cannot be read while offline"
		default:
			if err := gitx.Fetch(dir); err != nil {
				stale[id] = "what is online could not be read: " + err.Error()
			}
		}
	}
	gitx.Forget()
	var plan []removal
	for _, t := range tasks {
		if !t.Closed() && !t.Cancelled() {
			continue
		}
		for _, cp := range taskCopies(c, t) {
			rm := removal{Copy: cp, Keep: stale[cp.Repo]}
			if rm.Keep == "" {
				rm.Keep = keepReason(c, t, cp)
			}
			if rm.Keep == "" && cp.Path != "" {
				out, _ := gitx.Run(cp.Path, "status", "--porcelain", "--ignored", "--untracked-files=normal")
				for _, l := range gitx.Lines(out) {
					if p, ok := strings.CutPrefix(l, "!! "); ok {
						rm.Ignored = append(rm.Ignored, p)
					}
				}
			}
			plan = append(plan, rm)
		}
	}
	plan = append(plan, staleCopies(c, tasks, stale)...)
	r := &Result{Data: plan}
	var del []removal
	for _, rm := range plan {
		name := rm.Task + " " + rm.Plan
		switch {
		case rm.Keep != "" && rm.File != "":
			r.Say("Kept the difference copy %s: %s.", rm.File, rm.Keep)
		case rm.Keep != "":
			r.Say("Kept: %s (%s): %s.", name, rm.Branch, rm.Keep)
		case rm.File != "":
			del = append(del, rm)
			r.Say("Remove the stale difference copy %s: Git no longer finds %s there.", rm.File, rm.Task)
		case rm.Path != "":
			del = append(del, rm)
			r.Say("Remove the working copy %s and the local branch %s: the work is online.", rel(c, rm.Path), rm.Branch)
			if len(rm.Ignored) > 0 {
				r.Say("  it also holds files Git ignores, which go with it: %s", strings.Join(rm.Ignored, ", "))
			}
		default:
			del = append(del, rm)
			r.Say("Remove the local branch %s in %s: the work is online.", rm.Branch, rm.Repo)
		}
	}
	if len(del) == 0 {
		r.Say("Nothing to clean.")
		return r, nil
	}
	if !*confirm {
		covers := "clean --confirm"
		if *task != "" {
			covers = "clean --task " + *task + " --confirm"
		}
		r.Say("Nothing is removed yet.")
		r.Next = &Next{Offer: "Remove these from this machine?", Options: []Option{{Label: "Yes", Covers: covers}, {Label: "Not now"}}, Why: "every commit in them is online"}
		return r, nil
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	r.Lines = nil
	var files []string
	for _, rm := range del {
		if rm.File != "" {
			if err := os.Remove(c.w.Path(filepath.FromSlash(rm.File))); err != nil {
				return nil, err
			}
			files = append(files, rm.File)
			r.Say("Removed %s.", rm.File)
			continue
		}
		if err := removeCopy(c, rm); err != nil {
			r.Say("Kept %s: %v.", rm.Branch, err)
			r.Exit = 1
			continue
		}
		r.Say("Removed %s %s from this machine (%s).", rm.Task, rm.Plan, rm.Branch)
	}
	if len(files) > 0 {
		save(c, r, "The clean-up", "knowledge: remove stale difference copies", files)
	}
	return r, nil
}

// removeCopy removes one working copy and its branch. Git itself refuses a
// working copy that changed since the preview, and the branch goes only while
// it still points at the commit that was checked.
func removeCopy(c *ctx, rm removal) error {
	now, err := gitx.Run(rm.repoDir, "rev-parse", "--verify", "refs/heads/"+rm.Branch)
	if err != nil {
		return err
	}
	if now != rm.tip {
		return fmt.Errorf("the branch has a commit made after it was checked; clean again")
	}
	if rm.Path != "" {
		rm.Path = canonical(rm.Path)
		// Git refuses a working copy with untracked files only when it is set
		// to see them.
		if _, err := gitx.Run(rm.repoDir, "-c", "status.showUntrackedFiles=normal", "worktree", "remove", rm.Path); err != nil {
			return err
		}
		top := canonical(c.w.Path(".worktrees"))
		for dir := filepath.Dir(rm.Path); strings.HasPrefix(dir, top+string(filepath.Separator)); dir = filepath.Dir(dir) {
			if os.Remove(dir) != nil {
				break // another working copy is in it
			}
		}
	}
	_, err = gitx.Run(rm.repoDir, "update-ref", "-d", "refs/heads/"+rm.Branch, rm.tip)
	return err
}

// keepReason says why a finished task's copy may not be removed, or "".
func keepReason(c *ctx, t *ws.Task, cp Copy) string {
	if cp.unread != nil {
		return "its state could not be read: " + cp.unread.Error()
	}
	if cp.Changed > 0 {
		return count(cp.Changed, "file") + " not committed"
	}
	if cp.Path != "" && !strings.HasPrefix(canonical(cp.Path), canonical(c.w.Path(".worktrees"))+string(filepath.Separator)) {
		return "it is checked out at " + cp.Path + ", which is not one of this workspace's working copies"
	}
	if cp.Unpushed == 0 {
		return ""
	}
	// A squash leaves the branch's own commits nowhere once the forge deletes
	// the branch, so what counts is whether production already has the change.
	for _, p := range t.Plans {
		if p.Slug != cp.Plan || t.Cancelled() {
			continue
		}
		tg, ok := c.w.Config.Resolve(ws.Production, ws.ParseUnit(p.Unit))
		if !ok {
			break
		}
		ref := "refs/remotes/origin/" + tg.Branch
		if gitx.Resolve(cp.repoDir, ref) == "" {
			break
		}
		if same, err := gitx.TrialMergeChangesNothing(cp.repoDir, ref, cp.Branch); err == nil && same {
			return ""
		}
	}
	return count(cp.Unpushed, "commit") + " not online; push the branch to keep them, then clean again"
}

// staleCopies are difference files of tasks Git no longer finds in that
// environment. One whose place cannot be read is left alone, and so is every
// difference file of a task with a repository whose online state was not read
// fresh: old refs would show the change as absent.
func staleCopies(c *ctx, tasks []*ws.Task, stale map[string]string) []removal {
	var out []removal
	rd := c.reader()
	for _, t := range tasks {
		var envs []string
		for _, e := range c.w.Config.TestEnvs() {
			if fileExists(diffPath(c, e.Name, t.Name)) {
				envs = append(envs, e.Name)
			}
		}
		if len(envs) == 0 {
			continue
		}
		sort.Strings(envs)
		if why := staleRepo(t, stale); why != "" {
			for _, e := range envs {
				out = append(out, removal{Copy: Copy{Task: t.Name.String()}, File: rel(c, diffPath(c, e, t.Name)), Keep: why})
			}
			continue
		}
		for _, e := range rd.Task(t).Envs {
			if !slices.Contains(envs, e.Env) || present(e) || len(e.Cells) == 0 || anyState(e, where.Unknown) {
				continue
			}
			gone := true
			for _, cell := range e.Cells {
				if cell.State != where.Absent && cell.State != where.Reverted && cell.State != where.Requested {
					gone = false
				}
			}
			if gone {
				out = append(out, removal{Copy: Copy{Task: t.Name.String()}, File: rel(c, diffPath(c, e.Env, t.Name))})
			}
		}
	}
	return out
}

// staleRepo is why one of a task's repositories was not read fresh, or "".
func staleRepo(t *ws.Task, stale map[string]string) string {
	for _, p := range t.Plans {
		if why := stale[p.Repo()]; why != "" {
			return p.Repo() + ": " + why
		}
	}
	return ""
}
