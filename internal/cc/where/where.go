// Package where answers, per task, unit and environment, where a change is.
// It reads Git and the forge every time and writes nothing but the forge read
// cache, so a reset, a revert or a release changes the next answer by itself.
package where

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kaotypr/context-circuit-source/internal/cc/forge"
	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

// The ladder.
const (
	Unreachable = "cannot reach"
	Unknown     = "unknown"
	Absent      = "absent"
	Requested   = "requested"
	Older       = "older version"
	Reverted    = "reverted"
	Merged      = "merged"
	WaitRelease = "waiting for release"
	DeployFail  = "deploy failed"
	RunningS    = "running"
	Confirmed   = "confirmed"
)

var rank = map[string]int{
	Unknown: -1, Absent: 0, Reverted: 0, Requested: 1, Older: 2, DeployFail: 3,
	Merged: 4, WaitRelease: 4, RunningS: 5, Confirmed: 6,
}

// Rank orders states from least to most delivered.
func Rank(s string) int { return rank[s] }

// Cell is one task in one unit and environment.
type Cell struct {
	Unit     string `json:"unit"`
	Env      string `json:"env"`
	State    string `json:"state"`
	Evidence string `json:"evidence"`
	Branch   string `json:"branch,omitempty"`
	Tip      string `json:"tip,omitempty"`
	Point    string `json:"merged_at_commit,omitempty"`
	Job      string `json:"job,omitempty"`
	JobURL   string `json:"job_url,omitempty"`
	Tag      string `json:"tag,omitempty"`
	Request  string `json:"request,omitempty"`
	// Running is yes, no or unknown; unknown where no deploy job is set.
	Running string `json:"running"`
	// Stale is set when a confirmation exists for an earlier build.
	Stale    *Stale   `json:"confirmed_earlier,omitempty"`
	Comments int      `json:"unresolved_comments,omitempty"`
	Missing  []string `json:"missing,omitempty"`
	// FetchError is set when the repository could not be fetched, so the
	// cell describes what this machine last fetched (DataAsOf).
	FetchError string `json:"fetch_error,omitempty"`
	DataAsOf   string `json:"data_as_of,omitempty"`
}

// Stale describes a confirmation for an earlier build.
type Stale struct {
	By    string `json:"by"`
	At    string `json:"at"`
	Added int    `json:"commits_added"`
}

// EnvAnswer is one environment for one task.
type EnvAnswer struct {
	Env   string `json:"env"`
	State string `json:"state"`
	Cells []Cell `json:"units"`
	// Summary is the lowest unit and the breakdown in words.
	Summary string `json:"summary"`
}

// Answer is where for one task.
type Answer struct {
	Task   string      `json:"task"`
	Title  string      `json:"title"`
	Stage  string      `json:"stage"`
	Envs   []EnvAnswer `json:"environments"`
	ReadAt string      `json:"read_at"`
}

// Reader computes answers. It holds the forge client and fetch memory.
type Reader struct {
	W       *ws.Workspace
	Forge   *forge.Client
	Offline bool
	// Fetch fetches each repository before reading it (at most once a minute).
	Fetch    bool
	fetched  map[string]bool
	fetchErr map[string]error
	prodTip  map[string]string
}

// FetchFailure reports why a repository could not be fetched in this read.
func (r *Reader) FetchFailure(dir string) error { return r.fetchErr[dir] }

func (r *Reader) noteFetch(dir string, err error) {
	if err == nil {
		return
	}
	if r.fetchErr == nil {
		r.fetchErr = map[string]error{}
	}
	r.fetchErr[dir] = err
}

// lastFetch is when the repository was last fetched, from FETCH_HEAD.
func lastFetch(dir string) string {
	p, err := gitx.Run(dir, "rev-parse", "--git-path", "FETCH_HEAD")
	if err != nil {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	st, err := os.Stat(p)
	if err != nil {
		return "never"
	}
	return st.ModTime().UTC().Format(time.RFC3339)
}

func (r *Reader) fetch(dir string) {
	if !r.Fetch || r.Offline || r.fetched[dir] {
		return
	}
	if r.fetched == nil {
		r.fetched = map[string]bool{}
	}
	r.fetched[dir] = true
	if r.Forge != nil && r.Forge.Cache != nil {
		key := "fetch " + dir
		now := time.Now()
		if r.Forge.Now != nil {
			now = r.Forge.Now()
		}
		if _, at, ok := r.Forge.Cache.Get(key); ok && now.Sub(at) < time.Minute {
			return
		}
		if gitx.HasOrigin(dir) {
			err := gitx.Fetch(dir)
			if err == nil {
				r.Forge.Cache.Put(key, []byte("true"), now)
			}
			r.noteFetch(dir, err)
		}
		return
	}
	if gitx.HasOrigin(dir) {
		r.noteFetch(dir, gitx.Fetch(dir))
	}
}

// project returns the forge project of a repository, or an error saying why
// the forge cannot be read.
func (r *Reader) project(repo string) (forge.Project, error) {
	if r.Forge == nil {
		return forge.Project{}, errors.New("no forge reader")
	}
	rc := r.W.Config.Repositories[repo]
	u := rc.URL
	if u == "" {
		if dir := r.W.RepoPath(repo); dir != "" {
			u = gitx.RemoteURL(dir)
		}
	}
	if u == "" {
		return forge.Project{}, fmt.Errorf("%s has no remote URL", repo)
	}
	return forge.ParseProject(r.W.Config.ForgeOf(repo), u)
}

// Task answers where for one task across every environment.
func (r *Reader) Task(t *ws.Task) Answer {
	a := Answer{Task: t.Name.String(), Title: t.Intent.Title, ReadAt: r.W.Stamp()}
	units := r.taskUnits(t)
	for _, env := range r.W.Config.Envs() {
		ea := EnvAnswer{Env: env.Name}
		for _, u := range units {
			ea.Cells = append(ea.Cells, r.Cell(t, u, env.Name))
		}
		ea.State, ea.Summary = summarize(ea.Cells)
		a.Envs = append(a.Envs, ea)
	}
	a.Stage = Stage(r.W, t, a)
	return a
}

func (r *Reader) taskUnits(t *ws.Task) []ws.Unit {
	if t.Plan != nil && len(t.Plan.Parts) > 0 {
		return t.Plan.Units()
	}
	return nil
}

func summarize(cells []Cell) (string, string) {
	if len(cells) == 0 {
		return Absent, "no repository in the plan yet"
	}
	low := cells[0]
	for _, c := range cells[1:] {
		if Rank(c.State) < Rank(low.State) {
			low = c
		}
	}
	if len(cells) == 1 {
		return low.State, fmt.Sprintf("%s in %s", low.State, low.Unit)
	}
	var parts []string
	same := true
	for _, c := range cells {
		if c.State != low.State {
			same = false
		}
		parts = append(parts, fmt.Sprintf("%s in %s", c.State, c.Unit))
	}
	if same {
		return low.State, fmt.Sprintf("%s in all %d", low.State, len(cells))
	}
	return low.State, strings.Join(parts, ", ")
}

// Cell answers one unit in one environment.
func (r *Reader) Cell(t *ws.Task, u ws.Unit, env string) Cell {
	c := r.cell(t, u, env)
	if dir := r.W.RepoPath(u.Repo); dir != "" {
		if err := r.fetchErr[dir]; err != nil {
			msg := strings.TrimSpace(err.Error())
			if i := strings.IndexByte(msg, '\n'); i > 0 {
				msg = msg[:i]
			}
			c.FetchError, c.DataAsOf = msg, lastFetch(dir)
			c.Evidence += fmt.Sprintf("; could not fetch %s (%s), so this is what this machine last fetched (%s), not necessarily current", u.Repo, msg, c.DataAsOf)
		}
	}
	return c
}

func (r *Reader) cell(t *ws.Task, u ws.Unit, env string) Cell {
	c := Cell{Unit: u.String(), Env: env, Running: "unknown"}
	target, ok := r.W.Config.Resolve(env, u)
	if !ok {
		c.State, c.Evidence = Unreachable, "workspace.yaml gives this repository no branch here"
		return c
	}
	c.Branch = target.Branch
	dir := r.W.RepoPath(u.Repo)
	if dir == "" || !gitx.IsRepo(dir) {
		c.State, c.Evidence = Unknown, u.Repo+" is not checked out on this machine"
		c.Missing = append(c.Missing, "a checkout of "+u.Repo)
		return c
	}
	r.fetch(dir)
	envRef := gitx.BranchRef(dir, target.Branch)
	if envRef == "" {
		c.State, c.Evidence = Unknown, fmt.Sprintf("branch %s not found in %s", target.Branch, u.Repo)
		c.Missing = append(c.Missing, "branch "+target.Branch)
		return c
	}
	branch := t.Name.Branch()
	tip := resolveTip(dir, branch)
	start := gitx.BranchRef(dir, r.W.Config.StartBranch(u))
	// A branch with no work of its own yet is not "on" anything: every
	// task commit carries the Task: trailer, and a carried-over branch at
	// least differs from where work starts.
	if tip != "" && len(gitx.TrailerCommits(dir, tip, t.Name.String())) == 0 && (start == "" || gitx.IsAncestor(dir, tip, start)) {
		tip = ""
	}
	c.Tip = tip
	toEnv := ""
	if env != ws.Production {
		toEnv = resolveTip(dir, t.Name.EnvBranch(env))
	}
	prodRef := ""
	if pt, ok := r.W.Config.Resolve(ws.Production, u); ok {
		prodRef = gitx.BranchRef(dir, pt.Branch)
	}

	// Forge: requests from the task branch and its --to-env branch.
	var reqs []forge.Request
	var forgeErr error
	proj, perr := r.project(u.Repo)
	if perr != nil {
		forgeErr = perr
	} else {
		for _, src := range []string{branch, t.Name.EnvBranch(env)} {
			list, err := r.Forge.Requests(proj, src)
			if err != nil {
				forgeErr = err
				break
			}
			reqs = append(reqs, list...)
		}
	}

	point, how, older := "", "", false
	switch {
	case tip != "" && gitx.IsAncestor(dir, tip, envRef):
		point, how = gitx.MergePoint(dir, tip, envRef), "the task branch tip is on "+target.Branch
	case toEnv != "" && gitx.IsAncestor(dir, toEnv, envRef):
		point, how = gitx.MergePoint(dir, toEnv, envRef), "the --to-"+env+" branch is on "+target.Branch
	}
	if point == "" {
		// A trailer on env's branch: a squash, a cherry-pick, or an older
		// version of the branch.
		exclude := []string{}
		if env != ws.Production && prodRef != "" {
			// Commits already in production are not this environment's news,
			// but a task can be in both; keep the walk complete.
		}
		if commits := gitx.TrailerCommits(dir, envRef, t.Name.String(), exclude...); len(commits) > 0 {
			newest := commits[0]
			point, how = newest, "a commit on "+target.Branch+" carries Task: "+t.Name.String()
			if tip != "" && !gitx.IsAncestor(dir, tip, envRef) {
				// Is the squash the latest version? Same tree as a trial
				// merge, or a merged request whose head is the tip.
				latest := false
				for _, rq := range reqs {
					if rq.State == forge.Merged && rq.Target == target.Branch && rq.Head == tip {
						latest = true
					}
				}
				if !latest {
					if same, err := gitx.TrialMergeChangesNothing(dir, envRef, tip); err == nil && same {
						latest = true
					}
				}
				if !latest {
					older = true
				}
			}
		}
	}
	if point == "" {
		for _, rq := range reqs {
			if rq.State == forge.Merged && rq.Target == target.Branch && rq.MergeCommit != "" &&
				gitx.Resolve(dir, rq.MergeCommit) != "" && gitx.IsAncestor(dir, rq.MergeCommit, envRef) {
				point, how = rq.MergeCommit, fmt.Sprintf("request !%d merged into %s", rq.Number, target.Branch)
				if tip != "" && rq.Head != "" && rq.Head != tip {
					older = true
				}
				break
			}
		}
	}
	if point == "" && tip != "" && start != "" && tip != gitx.Resolve(dir, start) {
		// An older tip that is on the branch: some commit of the task (not
		// of its start) is reachable while the tip is not.
		for _, cm := range gitx.RevList(dir, tip, "^"+start) {
			if gitx.IsAncestor(dir, cm, envRef) {
				point, how, older = gitx.MergePoint(dir, cm, envRef), "an earlier tip of the task branch is on "+target.Branch, true
				break
			}
		}
	}
	if point == "" && tip != "" && (start == "" || tip != gitx.Resolve(dir, start)) {
		if same, err := gitx.TrialMergeChangesNothing(dir, envRef, tip); err == nil && same {
			point, how = gitx.Resolve(dir, envRef), "a trial merge of the task branch into "+target.Branch+" changes nothing"
		}
	}

	for _, rq := range reqs {
		if rq.Target == target.Branch {
			c.Comments += rq.Unresolved
		}
	}
	if point == "" {
		for _, rq := range reqs {
			if rq.State == forge.Open && rq.Target == target.Branch {
				c.State, c.Evidence, c.Request = Requested, fmt.Sprintf("request !%d into %s is open", rq.Number, target.Branch), rq.URL
				return c
			}
		}
		c.State, c.Evidence = Absent, "no commit of the task is reachable from "+target.Branch
		if tip == "" {
			c.Evidence = "the task has no branch in " + u.Repo + " yet"
		}
		if forgeErr != nil {
			c.Missing = append(c.Missing, "forge: "+forgeErr.Error())
		}
		return c
	}
	c.Point = point
	if rv := gitx.RevertedBy(dir, point, envRef); rv != "" {
		c.State, c.Evidence = Reverted, fmt.Sprintf("commit %s on %s reverts it", short(rv), target.Branch)
		return c
	}
	if older {
		c.State, c.Evidence = Older, how+", but not the latest tip"
		r.confirmation(t, &c, env, dir)
		return c
	}
	c.State, c.Evidence = Merged, how

	ref := target.Branch
	if target.Release != "" {
		tags := gitx.TagsContaining(dir, point, target.Release)
		if len(tags) == 0 {
			c.State, c.Evidence = WaitRelease, fmt.Sprintf("%s; no tag matching %s contains it", how, target.Release)
			r.confirmation(t, &c, env, dir)
			return c
		}
		c.Tag = tags[0]
		ref = tags[0]
		c.Evidence = fmt.Sprintf("%s; released in tag %s", how, c.Tag)
	}
	if target.Deploy == "" {
		c.Running = "unknown"
		c.Evidence += "; no deploy job is set, so running is unknown"
	} else if perr != nil || forgeErr != nil {
		c.Running = "unknown"
		if forgeErr == nil {
			forgeErr = perr
		}
		c.Missing = append(c.Missing, "forge: "+forgeErr.Error())
		c.Evidence += "; the pipeline could not be read, so running is unknown"
	} else {
		jobs, err := r.Forge.Jobs(proj, ref, target.Deploy)
		if err != nil {
			c.Missing = append(c.Missing, "forge: "+err.Error())
			c.Evidence += "; the pipeline could not be read, so running is unknown"
		} else {
			c.Running = "no"
			for _, j := range jobs {
				if gitx.Resolve(dir, j.SHA) == "" || !gitx.IsAncestor(dir, point, j.SHA) {
					continue
				}
				c.Job, c.JobURL = j.Name, j.URL
				switch j.Status {
				case forge.Success:
					c.State, c.Running = RunningS, "yes"
					c.Evidence += fmt.Sprintf("; deploy job %s succeeded on %s", j.Name, short(j.SHA))
				case forge.Failed:
					c.State = DeployFail
					c.Evidence += fmt.Sprintf("; deploy job %s failed on %s", j.Name, short(j.SHA))
				default:
					c.Evidence += fmt.Sprintf("; deploy job %s is %s", j.Name, j.Status)
				}
				break
			}
		}
	}
	r.confirmation(t, &c, env, dir)
	return c
}

// confirmation upgrades a cell to confirmed when a person confirmed this
// exact tip here, or marks an earlier build's confirmation.
func (r *Reader) confirmation(t *ws.Task, c *Cell, env, dir string) {
	ev := t.Log.Last("confirmed", env)
	if ev == nil {
		return
	}
	stored := ev.Tips[c.Unit]
	if stored != "" && stored == c.Tip {
		if c.State == RunningS || (c.State == Merged && c.Running != "no") || c.State == WaitRelease && env == ws.Production {
			c.State = Confirmed
			if ev.Basis == "agent-checked" {
				c.Evidence += fmt.Sprintf("; confirmed (agent-checked, accepted by %s)", ev.By)
			} else {
				c.Evidence += fmt.Sprintf("; %s confirmed it here", ev.By)
			}
		}
		return
	}
	added := 0
	if stored != "" && c.Tip != "" {
		added = len(gitx.RevList(dir, c.Tip, "^"+stored))
	}
	c.Stale = &Stale{By: ev.By, At: ev.At, Added: added}
}

func resolveTip(dir, branch string) string { return gitx.BranchTip(dir, branch) }

func short(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

// Stage is the plain-words stage of a task.
func Stage(w *ws.Workspace, t *ws.Task, a Answer) string {
	if t.Cancelled() {
		return "cancelled"
	}
	if t.Closed() {
		return "closed"
	}
	for _, ea := range a.Envs {
		if ea.Env == ws.Production && Rank(ea.State) >= Rank(RunningS) {
			return "live in production"
		}
	}
	best := ""
	for _, ea := range a.Envs {
		if ea.State == Absent || ea.State == Unknown || ea.State == Unreachable {
			continue
		}
		if best == "" {
			best = ea.State + " in " + ea.Env
		}
	}
	if best != "" {
		return best
	}
	return PreStage(w, t)
}

// PreStage is the stage before anything is delivered, from files and
// branches.
func PreStage(w *ws.Workspace, t *ws.Task) string {
	switch {
	case t.Closed():
		return "closed"
	case t.Cancelled():
		return "cancelled"
	}
	if t.Intent.Approval == nil {
		return "waiting for your review"
	}
	if !t.ApprovalCurrent() {
		return "changed since approval, waiting for your review"
	}
	if t.Plan == nil || len(t.Plan.Parts) == 0 {
		return "approved"
	}
	if rep := t.Log.Last("report", ""); rep != nil {
		switch rep.State {
		case "stopped":
			return "stopped with a problem"
		case "ready":
			return "ready to deliver"
		}
	}
	if t.Log.Last("started", "") != nil || anyBranch(w, t) {
		return "working"
	}
	return "planned"
}

func anyBranch(w *ws.Workspace, t *ws.Task) bool {
	for _, u := range t.Plan.Units() {
		if dir := w.RepoPath(u.Repo); dir != "" && gitx.BranchRef(dir, t.Name.Branch()) != "" {
			return true
		}
	}
	return false
}

// Unowned counts commits on env's branch that are in neither production nor
// any task branch, nor carry a known task's trailer: code no task owns.
type Unowned struct {
	Unit    string   `json:"unit"`
	Env     string   `json:"env"`
	Count   int      `json:"count"`
	Commits []string `json:"commits,omitempty"`
	Unknown string   `json:"unknown,omitempty"`
}

// UnownedCode reads code no task owns for one environment.
func (r *Reader) UnownedCode(env string) []Unowned {
	if env == ws.Production {
		return nil
	}
	var res []Unowned
	for _, u := range r.W.Config.Units() {
		target, ok := r.W.Config.Resolve(env, u)
		if !ok {
			continue
		}
		out := Unowned{Unit: u.String(), Env: env}
		dir := r.W.RepoPath(u.Repo)
		if dir == "" || !gitx.IsRepo(dir) {
			out.Unknown = u.Repo + " is not checked out on this machine"
			res = append(res, out)
			continue
		}
		r.fetch(dir)
		envRef := gitx.BranchRef(dir, target.Branch)
		pt, _ := r.W.Config.Resolve(ws.Production, u)
		prodRef := gitx.BranchRef(dir, pt.Branch)
		if envRef == "" || prodRef == "" {
			out.Unknown = "branch not found"
			res = append(res, out)
			continue
		}
		args := []string{"--no-merges", "--format=%H%x1f%B%x1e", envRef, "^" + prodRef,
			"--not", "--remotes=origin/cc/*", "--branches=cc/*"}
		if u.Service != "" {
			svc := r.W.Config.Repositories[u.Repo].Services[u.Service]
			args = append(args, "--", svc.Path)
		}
		logOut, err := gitx.Run(dir, append([]string{"log"}, args...)...)
		if err != nil {
			out.Unknown = err.Error()
			res = append(res, out)
			continue
		}
		for _, rec := range strings.Split(logOut, "\x1e") {
			parts := strings.SplitN(strings.TrimSpace(rec), "\x1f", 2)
			if len(parts) != 2 {
				continue
			}
			if strings.Contains(parts[1], "\nTask: ") || strings.HasPrefix(parts[1], "Task: ") || strings.Contains(parts[1], "This reverts commit ") {
				continue
			}
			out.Commits = append(out.Commits, parts[0])
		}
		out.Count = len(out.Commits)
		res = append(res, out)
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Unit < res[j].Unit })
	return res
}
