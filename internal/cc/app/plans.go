package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/where"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

type planSpec struct {
	Plans []ws.Plan `yaml:"plans"`
	// Checks cover the whole result and are kept with the intent.
	Checks []ws.Check `yaml:"checks"`
}

func taskPlan(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task plan")
	task := fs.String("task", "", "")
	spec := fs.String("spec", "", "")
	var remove multi
	fs.Var(&remove, "remove", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	t, err := c.loadTask(*task)
	if err != nil {
		return nil, err
	}
	if err := c.writable(t); err != nil {
		return nil, err
	}
	if !t.ApprovalCurrent() {
		return nil, errors.New("the intent is not approved (or changed since approval); review it with the person first")
	}
	if *spec == "" {
		return nil, usage("--spec names a YAML file with plans, each with plan, repo and after, and checks for the whole result")
	}
	data, err := os.ReadFile(*spec)
	if err != nil {
		return nil, err
	}
	var s planSpec
	if err := yaml.NewDecoder(bytes.NewReader(data), yaml.DisallowUnknownField()).Decode(&s); err != nil {
		return nil, fmt.Errorf("plan spec: %w", err)
	}
	if err := checkSpec(c, &s); err != nil {
		return nil, err
	}
	removing := map[string]bool{}
	for _, x := range remove {
		if t.Plan(x) == nil {
			return nil, fmt.Errorf("%s has no plan %s to remove", t.Name, x)
		}
		removing[x] = true
	}
	var next []*ws.Plan
	inSpec := map[string]bool{}
	for i := range s.Plans {
		p := s.Plans[i]
		if removing[p.Slug] {
			return nil, fmt.Errorf("plan %s is both in the spec and removed", p.Slug)
		}
		inSpec[p.Slug] = true
		old := t.Plan(p.Slug)
		if old == nil {
			p.Body = ws.PlanSkeleton(p.Slug)
		} else {
			if old.Unit != p.Unit && hasBranch(c, t, old) {
				return nil, fmt.Errorf("plan %s already has a branch in %s, so its repository is fixed; add a new plan instead", p.Slug, old.Unit)
			}
			p.Body, p.File, p.Approval, p.Branch, p.Was = old.Body, old.File, old.Approval, old.Branch, old.Was
			if p.Driver == "" {
				p.Driver = old.Driver
			}
		}
		next = append(next, &p)
	}
	for _, old := range t.Plans {
		switch {
		case inSpec[old.Slug]:
		case !removing[old.Slug]:
			return nil, fmt.Errorf("plan %s is not in the spec; keep it there, or take it away with --remove %s", old.Slug, old.Slug)
		case where.PlanTip(c.w, t, old) != "":
			return nil, fmt.Errorf("plan %s already has work on branch %s, so it stays; cancel the task, or add a plan that undoes it", old.Slug, t.PlanBranch(old))
		}
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	for x := range removing {
		if err := t.RemovePlan(x); err != nil {
			return nil, err
		}
	}
	t.Plans = next
	if err := t.SavePlans(); err != nil {
		return nil, err
	}
	t.Intent.Checks = s.Checks
	if err := t.SaveIntent(); err != nil {
		return nil, err
	}
	if err := t.AddEvent(ws.Event{Kind: "planned", At: c.w.Stamp()}, fmt.Sprintf("%d plan(s) saved", len(t.Plans))); err != nil {
		return nil, err
	}
	r := &Result{}
	w, _ := ws.PlanWaves(t.Plans)
	r.Say("Saved %s. %s", count(len(t.Plans), "plan"), shape(w))
	for _, p := range t.Plans {
		r.Say("  %s", rel(c, filepath.Join(t.Dir, "plans", p.File)))
	}
	if big, why := planSize(c, t); big {
		r.Say("Size: %s. Execution waits for a yes.", why)
	}
	ov := overlaps(c, t)
	r.Data = map[string]any{"plans": t.Plans, "waves": w, "overlaps": ov}
	saveTask(c, r, t, "task: plan "+t.Name.String())
	c.agentPoints(r, t, nil, "after plan")
	if len(ov) > 0 {
		for _, o := range ov {
			r.Say("Overlap: %s (%s) also changes %s.", o.Task, o.Who, strings.Join(o.Shared, ", "))
		}
		first := ov[0]
		r.Next = &Next{
			Offer: fmt.Sprintf("%s also changes the same code. How should these go together?", first.Task),
			Options: []Option{
				{Label: "Go ahead, and combine the two at delivery"},
				{Label: "Wait until theirs reaches the first test environment"},
				{Label: "Build on theirs", Covers: "a new task whose branch starts from " + first.Task},
			},
			Why: "nothing is locked, and delivery resolves the overlap in one place",
		}
	} else if t.Intent.Approval != nil && t.Intent.Approval.Proceed == "plan" {
		r.Next = &Next{Offer: "The plans are ready for review. Start once you are happy with them?", Options: []Option{{Label: "Yes, start", Covers: "task approve --proceed execute in their words, then commits on the plans' own branches, pushed online"}, {Label: "Not yet"}}, Suggested: 1, Why: "you chose plan only"}
	}
	return r, nil
}

func count(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func checkSpec(c *ctx, s *planSpec) error {
	if len(s.Plans) == 0 {
		return errors.New("the spec needs at least one plan")
	}
	seen := map[string]bool{}
	outside := map[string]bool{}
	var list []*ws.Plan
	for i := range s.Plans {
		p := &s.Plans[i]
		if err := ws.ValidID("plan", p.Slug); err != nil {
			return err
		}
		if seen[p.Slug] {
			return fmt.Errorf("plan %s is named twice", p.Slug)
		}
		seen[p.Slug] = true
		if p.Approval != nil || p.Was != "" || p.Branch != "" {
			return fmt.Errorf("plan %s: approval, was and branch are written by the CLI, not the spec", p.Slug)
		}
		u := ws.ParseUnit(p.Unit)
		repo, ok := c.w.Config.Repositories[u.Repo]
		if !ok {
			return fmt.Errorf("plan %s names unknown repository %q", p.Slug, u.Repo)
		}
		if u.Service != "" {
			if _, ok := repo.Services[u.Service]; !ok {
				return fmt.Errorf("plan %s names unknown service %q", p.Slug, p.Unit)
			}
		} else if len(repo.Services) > 0 {
			return fmt.Errorf("plan %s: %s has services; name one as %s/<service>", p.Slug, u.Repo, u.Repo)
		}
		if p.Driver != "" {
			if _, err := c.w.Member(p.Driver); err != nil {
				return fmt.Errorf("plan %s: driver: %w", p.Slug, err)
			}
		}
		for _, o := range p.Outside {
			if o.ID == "" || o.What == "" || o.Owner == "" {
				return fmt.Errorf("plan %s: each item of work outside the code needs id, what and owner", p.Slug)
			}
			if outside[o.ID] {
				return fmt.Errorf("work outside the code %s is named twice; ids are unique in the task", o.ID)
			}
			outside[o.ID] = true
			for _, e := range o.Envs {
				if _, ok := c.w.Config.Env(e); !ok {
					return fmt.Errorf("work outside the code %s names unknown environment %q", o.ID, e)
				}
			}
		}
		list = append(list, p)
	}
	for _, p := range list {
		for _, a := range p.After {
			if !seen[a] {
				return fmt.Errorf("plan %s comes after %q, which is not a plan of this task", p.Slug, a)
			}
		}
	}
	_, err := ws.PlanWaves(list)
	return err
}

func hasBranch(c *ctx, t *ws.Task, p *ws.Plan) bool {
	dir := c.w.RepoPath(p.Repo())
	return dir != "" && gitx.BranchTip(dir, t.PlanBranch(p)) != ""
}

func shape(w [][]string) string {
	if len(w) == 1 && len(w[0]) == 1 {
		return "Nothing to order."
	}
	if len(w) == 1 {
		return fmt.Sprintf("All %d can be worked on at the same time.", len(w[0]))
	}
	var parts []string
	for i, wave := range w {
		parts = append(parts, fmt.Sprintf("%02d %s", i+1, strings.Join(wave, " and ")))
	}
	return "In order: " + strings.Join(parts, "; ") + "."
}

func taskOrder(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task order")
	task := fs.String("task", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	t, err := c.loadTask(*task)
	if err != nil {
		return nil, err
	}
	if len(t.Plans) == 0 {
		return nil, errors.New("the task has no plan yet")
	}
	w, err := ws.PlanWaves(t.Plans)
	if err != nil {
		return nil, err
	}
	r := &Result{Data: w}
	for i, wave := range w {
		for _, s := range wave {
			r.Say("%02d %s", i+1, planLine(c, t, t.Plan(s)))
		}
	}
	return r, nil
}

// planLine is one plan in one line.
func planLine(c *ctx, t *ws.Task, p *ws.Plan) string {
	line := fmt.Sprintf("%s in %s", p.Slug, p.Unit)
	if len(p.After) > 0 {
		line += ", after " + strings.Join(p.After, " and ")
	}
	if p.Driver != "" {
		line += ", driven by " + p.Driver
	}
	switch {
	case p.Approved():
		line += ", approved by " + p.Approval.By
	case p.Approval != nil:
		line += ", changed since " + p.Approval.By + " approved it"
	case plansNeedApproval(c):
		line += ", waiting for approval"
	}
	return line
}

func plansNeedApproval(c *ctx) bool { return c.w.Config.PlanApproval == "required" }

// approvePlan records a person's yes to one plan.
func approvePlan(c *ctx, t *ws.Task, slug, text string) (*Result, error) {
	p := t.Plan(slug)
	if p == nil {
		return nil, fmt.Errorf("%s has no plan %s", t.Name, slug)
	}
	if !t.ApprovalCurrent() {
		return nil, errors.New("the intent is not approved (or changed since approval); a plan is approved after it")
	}
	if p.IsSkeleton() {
		return nil, fmt.Errorf("plan %s still has the empty skeleton; write it before asking for approval", slug)
	}
	me, err := c.w.Active()
	if err != nil {
		return nil, err
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	p.Approve(me.ID, c.w.Stamp(), text)
	if err := t.SavePlans(); err != nil {
		return nil, err
	}
	if err := t.AddEvent(ws.Event{Kind: "plan-approved", At: c.w.Stamp(), By: me.ID, Item: slug, Text: text}, fmt.Sprintf("plan %s approved by %s: %q", slug, me.ID, text)); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("Plan %s is approved by %s.", slug, me.ID)
	saveTask(c, r, t, "task: approve plan "+slug+" of "+t.Name.String())
	return r, nil
}

// Prepared is one plan's branch and working copy.
type Prepared struct {
	Plan     string `json:"plan"`
	Unit     string `json:"unit"`
	Repo     string `json:"repo_path"`
	Branch   string `json:"branch"`
	Start    string `json:"start"`
	Worktree string `json:"worktree"`
	Round    int    `json:"round"`
}

// Held is a plan task start did not prepare, and why.
type Held struct {
	Plan string `json:"plan"`
	Why  string `json:"why"`
}

func taskStart(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task start")
	task := fs.String("task", "", "")
	only := fs.String("plan", "", "")
	sizeOK := fs.Bool("size-ok", false, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	t, err := c.loadTask(*task)
	if err != nil {
		return nil, err
	}
	if err := c.writable(t); err != nil {
		return nil, err
	}
	if t.Cancelled() || t.Closed() {
		return nil, fmt.Errorf("%s is closed", t.Name)
	}
	if !t.ApprovalCurrent() {
		return nil, errors.New("the intent is not approved, or changed since approval")
	}
	if t.Intent.Approval.Proceed == "plan" {
		return nil, errors.New("the person approved planning only; show the plans, ask whether to start, and record their yes with task approve --proceed execute before starting")
	}
	if len(t.Plans) == 0 {
		return nil, errors.New("start needs at least one plan; save them with task plan")
	}
	if *only != "" && t.Plan(*only) == nil {
		return nil, fmt.Errorf("%s has no plan %s", t.Name, *only)
	}
	// Checked before any branch is cut, so a refusal leaves nothing behind.
	for _, p := range t.Plans {
		if *only != "" && p.Slug != *only || plansNeedApproval(c) && !p.Approved() {
			continue
		}
		if p.IsSkeleton() {
			return nil, fmt.Errorf("plan %s still has the empty skeleton; write its steps before starting", p.Slug)
		}
	}
	if big, why := planSize(c, t); big && !*sizeOK && t.Log.Last("started", "") == nil {
		return nil, fmt.Errorf("the work is above the size limit (%s); start only after the person's yes, with --size-ok", why)
	}
	w, err := ws.PlanWaves(t.Plans)
	if err != nil {
		return nil, err
	}
	round := map[string]int{}
	for i, wave := range w {
		for _, s := range wave {
			round[s] = i + 1
		}
	}
	var predecessor *ws.Task
	if t.Intent.BuildsOn != "" {
		bn, _ := ws.ParseTaskName(t.Intent.BuildsOn)
		predecessor, _ = c.w.LoadTask(bn)
	}
	fetched := map[string]bool{}
	var prepared []Prepared
	var held []Held
	var reuse [][2]string
	for _, p := range t.Plans {
		if *only != "" && p.Slug != *only {
			continue
		}
		if plansNeedApproval(c) && !p.Approved() {
			held = append(held, Held{p.Slug, "it waits for its own approval"})
			continue
		}

		repo := p.Repo()
		dir := c.w.RepoPath(repo)
		if dir == "" {
			return nil, fmt.Errorf("%s is not checked out on this machine; clone it with repo clone --id %s", repo, repo)
		}
		if gitx.HasOrigin(dir) && !fetched[dir] {
			if err := gitx.Fetch(dir); err != nil {
				return nil, fmt.Errorf("fetching %s: %v", repo, err)
			}
			fetched[dir] = true
		}
		u := ws.ParseUnit(p.Unit)
		startBranch := c.w.Config.StartBranch(u)
		if t.Intent.BoundTo != "" {
			if tg, ok := c.w.Config.Resolve(t.Intent.BoundTo, u); ok {
				startBranch = tg.Branch
			}
		}
		startRef := gitx.BranchRef(dir, startBranch)
		if predecessor != nil {
			// The last of its plans in this repository holds the most work.
			for _, q := range predecessor.Plans {
				if tip := gitx.BranchTip(dir, predecessor.PlanBranch(q)); q.Repo() == repo && tip != "" {
					startRef, startBranch = tip, predecessor.PlanBranch(q)
				}
			}
		}
		branch := t.PlanBranch(p)
		if stack := t.StacksOn(c.w.Config, p); len(stack) > 0 && !hasBranch(c, t, p) {
			waiting := ""
			for _, q := range stack {
				if where.PlanTip(c.w, t, q) == "" {
					waiting = q.Slug
				}
			}
			if waiting != "" {
				held = append(held, Held{p.Slug, "its branch starts from " + waiting + ", which has no commits yet; run task start again once that work is done"})
				continue
			}
			last := stack[len(stack)-1]
			startBranch = t.PlanBranch(last)
			startRef = gitx.BranchTip(dir, startBranch)
		}
		if startRef == "" {
			return nil, fmt.Errorf("%s has no branch %s to start from", repo, startBranch)
		}
		fresh := gitx.WorktreeOf(dir, branch) == ""
		wt, err := ensureWorktree(dir, c.w.Path(".worktrees", t.Name.Member, t.Name.Slug, repo+"--"+p.Slug), branch, startRef)
		if err != nil {
			return nil, err
		}
		if fresh {
			reuse = append(reuse, [2]string{dir, wt})
		}
		prepared = append(prepared, Prepared{Plan: p.Slug, Unit: p.Unit, Repo: dir, Branch: branch, Start: startBranch, Worktree: wt, Round: round[p.Slug]})
	}
	if len(prepared) == 0 {
		return nil, fmt.Errorf("nothing can start: %s", heldText(held))
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	var names []string
	for _, p := range prepared {
		names = append(names, p.Plan)
	}
	if err := t.AddEvent(ws.Event{Kind: "started", At: c.w.Stamp(), Text: strings.Join(names, ", ")}, "started "+strings.Join(names, ", ")); err != nil {
		return nil, err
	}
	r := &Result{Data: map[string]any{"prepared": prepared, "held": held}}
	r.Say("Started. %s", shape(w))
	for _, p := range prepared {
		r.Say("  %s: branch %s from %s, working copy %s", p.Plan, p.Branch, p.Start, rel(c, p.Worktree))
	}
	for _, pair := range reuse {
		reuseRuntime(c, r, pair[0], pair[1], "auto")
	}
	for _, h := range held {
		r.Say("  %s is not started: %s.", h.Plan, h.Why)
	}
	r.Say("Every commit ends with two lines: \"Task: %s\" and \"Plan: <the plan's name>\". Nothing is reset, stashed or discarded.", t.Name)
	if c.w.Config.KeepWork == "local" {
		r.Say("This workspace keeps work on this machine until delivery: commit without pushing.")
	} else {
		r.Say("Push each branch after committing, so the work survives a fresh session.")
	}
	saveTask(c, r, t, "task: start "+t.Name.String())
	for _, p := range prepared {
		c.agentPoints(r, t, t.Plan(p.Plan), "before work", "after work", "before review", "after review")
	}
	return r, nil
}

func heldText(held []Held) string {
	var s []string
	for _, h := range held {
		s = append(s, h.Plan+": "+h.Why)
	}
	return strings.Join(s, "; ")
}

// ensureWorktree returns the branch's working copy, making it at wt when the
// branch is not checked out anywhere yet.
func ensureWorktree(repo, wt, branch, startRef string) (string, error) {
	if at := gitx.WorktreeOf(repo, branch); at != "" {
		return at, nil
	}
	if _, err := os.Stat(wt); err == nil {
		return "", fmt.Errorf("%s exists but is not a working copy of %s; move it aside first", wt, branch)
	}
	if err := os.MkdirAll(filepath.Dir(wt), 0o755); err != nil {
		return "", err
	}
	args := []string{"worktree", "add", "--quiet", "--no-track", "-b", branch, wt, startRef}
	if ref := gitx.BranchRef(repo, branch); ref != "" {
		if gitx.Resolve(repo, "refs/heads/"+branch) == "" {
			args = []string{"worktree", "add", "--quiet", "--track", "-b", branch, wt, ref}
		} else {
			args = []string{"worktree", "add", "--quiet", wt, branch}
		}
	}
	_, err := gitx.Run(repo, args...)
	return wt, err
}
