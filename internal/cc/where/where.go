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

// Cell is one plan in one environment.
type Cell struct {
	Plan     string `json:"plan"`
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
	// DeployJob is set where this environment names a deploy job.
	DeployJob bool `json:"has_deploy_job,omitempty"`
	// Stale is set when a confirmation exists for an earlier build.
	Stale    *Stale `json:"confirmed_earlier,omitempty"`
	Comments int    `json:"unresolved_comments,omitempty"`
	// CommentsUnknown is set when a request's comments could not be read.
	CommentsUnknown bool     `json:"unresolved_comments_unknown,omitempty"`
	Missing         []string `json:"missing,omitempty"`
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
	// Summary is the lowest plan and the breakdown in words.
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
	cells    map[string]Cell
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
	for _, env := range r.W.Config.Envs() {
		ea := EnvAnswer{Env: env.Name}
		for _, p := range t.Plans {
			ea.Cells = append(ea.Cells, r.Cell(t, p, env.Name))
		}
		ea.State, ea.Summary = summarize(ea.Cells)
		a.Envs = append(a.Envs, ea)
	}
	a.Stage = Stage(r.W, t, a)
	return a
}

func summarize(cells []Cell) (string, string) {
	if len(cells) == 0 {
		return Absent, "no plan yet"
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
		parts = append(parts, fmt.Sprintf("%s: %s", c.Plan, c.State))
	}
	if same {
		return low.State, fmt.Sprintf("%s in all %d plans", low.State, len(cells))
	}
	return low.State, strings.Join(parts, ", ")
}

// PlanTip is the newest tip of a plan's branch, or "" while the branch holds
// no work of its own: a branch cut from where work starts, or from an earlier
// plan, is not a change yet.
func PlanTip(w *ws.Workspace, t *ws.Task, p *ws.Plan) string {
	u := ws.ParseUnit(p.Unit)
	dir := w.RepoPath(u.Repo)
	if dir == "" || !gitx.IsRepo(dir) {
		return ""
	}
	tip := gitx.BranchTip(dir, t.PlanBranch(p))
	if tip == "" || len(planCommits(dir, t, p, tip)) > 0 {
		return tip
	}
	if p.Branch == "" && t.SharesRepo(p) {
		return ""
	}
	if start := gitx.BranchRef(dir, w.Config.StartBranch(u)); start == "" || gitx.IsAncestor(dir, tip, start) {
		return ""
	}
	return tip
}

// planCommits are the commits reachable from ref that belong to the plan.
// Commits that name no plan count for the first plan in the repository.
func planCommits(dir string, t *ws.Task, p *ws.Plan, ref string) []string {
	if p.Branch != "" || !t.SharesRepo(p) {
		return gitx.TrailerCommits(dir, ref, t.Name.String())
	}
	first := true
	for _, q := range t.Plans {
		if q == p {
			break
		}
		if q.Repo() == p.Repo() {
			first = false
		}
	}
	return gitx.PlanCommits(dir, ref, t.Name.String(), p.Slug, first)
}

// Replay is what a stacked plan needs when an earlier plan in its repository
// landed as a squash: Git then no longer sees that the plan builds on it, and
// merging the plan's branch could silently drop part of it.
type Replay struct {
	// Needed is set when an earlier plan landed on the branch as a squash.
	Needed bool
	// Own are the plan's own commits, oldest first.
	Own []string
}

// ReplayOf reads whether p must be replayed onto envRef.
func ReplayOf(w *ws.Workspace, t *ws.Task, p *ws.Plan, dir, envRef, tip string) Replay {
	var res Replay
	stack := t.StacksOn(w.Config, p)
	if len(stack) == 0 || tip == "" {
		return res
	}
	args := []string{"--no-merges", "--reverse", tip}
	if start := gitx.BranchRef(dir, w.Config.StartBranch(ws.ParseUnit(p.Unit))); start != "" {
		args = append(args, "^"+start)
	}
	for _, q := range stack {
		qt := gitx.BranchTip(dir, t.PlanBranch(q))
		if qt == "" || t.PlanBranch(q) == t.PlanBranch(p) {
			continue
		}
		args = append(args, "^"+qt)
		if !gitx.IsAncestor(dir, qt, envRef) {
			res.Needed = true
		}
	}
	res.Own = gitx.RevList(dir, args...)
	return res
}

// Cell answers one plan in one environment.
func (r *Reader) Cell(t *ws.Task, p *ws.Plan, env string) Cell {
	key := t.Name.String() + " " + p.Slug + " " + env
	if c, ok := r.cells[key]; ok {
		return c
	}
	u := ws.ParseUnit(p.Unit)
	c := r.cell(t, p, env)
	c.Plan = p.Slug
	defer func() {
		if r.cells == nil {
			r.cells = map[string]Cell{}
		}
		r.cells[key] = c
	}()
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

func (r *Reader) cell(t *ws.Task, p *ws.Plan, env string) Cell {
	u := ws.ParseUnit(p.Unit)
	c := Cell{Plan: p.Slug, Unit: u.String(), Env: env, Running: "unknown"}
	target, ok := r.W.Config.Resolve(env, u)
	if !ok {
		c.State, c.Evidence = Unreachable, "workspace.yaml gives this repository no branch here"
		return c
	}
	c.Branch, c.DeployJob = target.Branch, target.Deploy != ""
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
	branch := t.PlanBranch(p)
	tip := PlanTip(r.W, t, p)
	start := gitx.BranchRef(dir, r.W.Config.StartBranch(u))
	c.Tip = tip
	toEnv := ""
	replay := ReplayOf(r.W, t, p, dir, envRef, tip)
	if env != ws.Production || len(t.StacksOn(r.W.Config, p)) > 0 {
		toEnv = gitx.BranchTip(dir, t.PlanEnvBranch(p, env))
	}
	// Does the --to-env branch hold the latest work, merged in or replayed?
	covers := toEnv != "" && (tip == "" || gitx.IsAncestor(dir, tip, toEnv) || gitx.Replayed(dir, replay.Own, toEnv))
	// heads are the tips that stand for the latest work here. A plan whose
	// earlier plan was squashed is not judged by its own tip: one that undoes
	// the earlier plan would read as "changes nothing" before it is here.
	var heads []string
	if tip != "" && (!replay.Needed || toEnv == "") {
		heads = append(heads, tip)
	}
	if covers {
		heads = append(heads, toEnv)
	}

	// Forge: requests from the plan's branch and its --to-env branch.
	var reqs []forge.Request
	var forgeErr error
	proj, perr := r.project(u.Repo)
	if perr != nil {
		forgeErr = perr
	} else {
		for _, src := range []string{branch, t.PlanEnvBranch(p, env)} {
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
		point, how = gitx.MergePoint(dir, tip, envRef), "the plan's branch tip is on "+target.Branch
	case toEnv != "" && gitx.IsAncestor(dir, toEnv, envRef):
		point, how, older = gitx.MergePoint(dir, toEnv, envRef), "the --to-"+env+" branch is on "+target.Branch, !covers
	}
	if point == "" {
		// A trailer on env's branch: a squash, a cherry-pick, or an older
		// version of the branch.
		if commits := planCommits(dir, t, p, envRef); len(commits) > 0 {
			newest := commits[0]
			point, how = newest, "a commit on "+target.Branch+" carries Task: "+t.Name.String()
			if tip != "" && !gitx.IsAncestor(dir, tip, envRef) {
				// Is the squash the latest version? Same tree as a trial
				// merge, or a merged request whose head is the tip.
				latest := replay.Needed && gitx.Replayed(dir, replay.Own, envRef)
				for _, rq := range reqs {
					if rq.State == forge.Merged && rq.Target == target.Branch && (rq.Head == tip || covers && rq.Head == toEnv) {
						latest = true
					}
				}
				for _, head := range heads {
					// Against the branch now, or as it was when this landed: a
					// later plan may have changed the same lines since.
					for _, at := range []string{envRef, newest} {
						if same, err := gitx.TrialMergeChangesNothing(dir, at, head); err == nil && same {
							latest = true
							break
						}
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
				if tip != "" && rq.Head != "" && rq.Head != tip && !(covers && rq.Head == toEnv) {
					older = true
				}
				break
			}
		}
	}
	if point == "" && tip != "" && start != "" && tip != gitx.Resolve(dir, start) {
		// An older tip that is on the branch: some commit of the plan (not
		// of where it started) is reachable while the tip is not.
		own := gitx.RevList(dir, tip, "^"+start)
		if p.Branch == "" && t.SharesRepo(p) {
			own = planCommits(dir, t, p, tip)
		}
		for _, cm := range own {
			if gitx.IsAncestor(dir, cm, envRef) {
				point, how, older = gitx.MergePoint(dir, cm, envRef), "an earlier tip of the plan's branch is on "+target.Branch, true
				break
			}
		}
	}
	if point == "" && !replay.Needed && tip != "" && (start == "" || tip != gitx.Resolve(dir, start)) {
		if same, err := gitx.TrialMergeChangesNothing(dir, envRef, tip); err == nil && same {
			point, how = gitx.Resolve(dir, envRef), "a trial merge of the plan's branch into "+target.Branch+" changes nothing"
		}
	}

	for _, rq := range reqs {
		if rq.Target == target.Branch {
			c.Comments += rq.Unresolved
			c.CommentsUnknown = c.CommentsUnknown || rq.UnresolvedUnknown
		}
	}
	if point == "" {
		for _, rq := range reqs {
			if rq.State == forge.Open && rq.Target == target.Branch {
				c.State, c.Evidence, c.Request = Requested, fmt.Sprintf("request !%d into %s is open", rq.Number, target.Branch), rq.URL
				return c
			}
		}
		c.State, c.Evidence = Absent, "no commit of the plan is reachable from "+target.Branch
		if tip == "" {
			c.Evidence = "the plan has no branch in " + u.Repo + " yet"
			if gitx.BranchTip(dir, branch) != "" {
				c.Evidence = "branch " + branch + " has no commit of this plan yet"
				if t.SharesRepo(p) {
					c.Evidence += " (its commits carry \"Plan: " + p.Slug + "\")"
				}
			}
		}
		if forgeErr != nil {
			c.Missing = append(c.Missing, "forge: "+forgeErr.Error())
		}
		return c
	}
	c.Point = point
	// The requests whose merge brought point here: a later or earlier request
	// of the same plan brought other work.
	var brought []int
	for _, rq := range reqs {
		if rq.State == forge.Merged && rq.MergeCommit != "" && (rq.MergeCommit == point || gitx.IsAncestor(dir, point, rq.MergeCommit)) {
			brought = append(brought, rq.Number)
		}
	}
	rv, err := gitx.RevertedBy(dir, point, envRef, brought...)
	if err != nil {
		// Not knowing is not the same as standing.
		c.State, c.Evidence = Unknown, how+", but Git could not say whether it was reverted"
		c.Missing = append(c.Missing, err.Error())
		return c
	}
	if rv != "" {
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
		jobs, older, err := r.Forge.Jobs(proj, ref, target.Deploy)
		if err != nil {
			c.Running = "unknown"
			c.Missing = append(c.Missing, "forge: "+err.Error())
			c.Evidence += "; the pipeline could not be read, so running is unknown"
		} else {
			readJobs(&c, dir, point, jobs, older)
		}
	}
	r.confirmation(t, &c, env, dir)
	return c
}

// readJobs tells from the deploy job's recent runs, newest first, whether point
// is running. The newest run that finished decides: one that is still going,
// was skipped or was cancelled replaced nothing, so an earlier success stands.
// When none decides and older runs were not read, running is unknown, unless
// the oldest one read is from before point: the runs before it are too.
func readJobs(c *Cell, dir, point string, jobs []forge.Job, older bool) {
	c.Running = "no"
	var newer *forge.Job // the newest run that did not finish
	going, decided := false, false
	for i, j := range jobs {
		if gitx.Resolve(dir, j.SHA) == "" || !gitx.IsAncestor(dir, point, j.SHA) {
			continue
		}
		switch {
		case j.Status == forge.Success:
			c.State, c.Running = RunningS, "yes"
			c.Evidence += fmt.Sprintf("; deploy job %s succeeded on %s", j.Name, short(j.SHA))
		case j.Status == forge.Failed && !going:
			c.State = DeployFail
			c.Evidence += fmt.Sprintf("; deploy job %s failed on %s", j.Name, short(j.SHA))
		case j.Status == forge.Failed:
			// A new run is under way after the failure: not failed, not running.
		default:
			if newer == nil {
				newer = &jobs[i]
			}
			going = going || j.Status == forge.Running
			continue
		}
		decided = true
		if c.State != Merged {
			c.Job, c.JobURL = j.Name, j.URL
		}
		break
	}
	switch {
	case newer == nil:
	case c.Job == "":
		c.Job, c.JobURL = newer.Name, newer.URL
		c.Evidence += fmt.Sprintf("; deploy job %s is %s", newer.Name, newer.Status)
	default:
		c.Evidence += fmt.Sprintf("; its newer run on %s is %s", short(newer.SHA), newer.Status)
	}
	if decided || !older {
		return
	}
	if n := len(jobs); n > 0 {
		if sha := jobs[n-1].SHA; gitx.Resolve(dir, sha) != "" && !gitx.IsAncestor(dir, point, sha) {
			return
		}
	}
	c.Running = "unknown"
	c.Evidence += "; no finished deploy of it is among the runs read and older ones exist, so running is unknown"
}

// confirmation upgrades a cell to confirmed when a person confirmed this
// exact tip here, or marks an earlier build's confirmation.
func (r *Reader) confirmation(t *ws.Task, c *Cell, env, dir string) {
	ev := t.Log.Last("confirmed", env)
	if ev == nil {
		return
	}
	stored := ev.Tips[c.Plan]
	if stored == "" {
		stored = ev.Tips[c.Unit] // recorded before plans had their own files
	}
	if stored != "" && stored == c.Tip {
		if c.State == RunningS || (c.State == Merged && c.Running != "no") {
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
	if best == "" {
		for _, ea := range a.Envs {
			n := 0
			for _, c := range ea.Cells {
				if Rank(c.State) >= Rank(Merged) {
					n++
				}
			}
			if n > 0 {
				return fmt.Sprintf("%d of %d plans in %s", n, len(ea.Cells), ea.Env)
			}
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
	if len(t.Plans) == 0 {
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
	for _, p := range t.Plans {
		if dir := w.RepoPath(p.Repo()); dir != "" && gitx.BranchRef(dir, t.PlanBranch(p)) != "" {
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
