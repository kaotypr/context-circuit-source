package app

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/where"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

func init() {
	register(
		command{name: "task deliver", usage: "--task TASK --env ENV", summary: "record the person's choice of environment and list the requests that can open now, one per plan in order; run again as plans arrive", run: taskDeliver},
		command{name: "task replay", usage: "--task TASK --plan PLAN --env ENV", summary: "after an earlier plan in the same repository landed as a squash: put this plan's commits on top of it, on its --to-ENV branch", run: taskReplay},
		command{name: "task confirm", usage: "--task TASK --env ENV --text WHAT-THEY-SAW [--accept-evidence] [--criterion C ...]", summary: "record \"it works\" for these exact commits, from what the person saw or their acceptance of the agent's test; a bare ok is refused", run: taskConfirm},
		command{name: "task evidence", usage: "--task TASK --env ENV --text WHAT-THE-AGENT-RAN-AND-SAW", summary: "record the agent's own test in a test environment, for these exact commits, for the person to accept", run: taskEvidence},
		command{name: "task land", usage: "--task TASK --env ENV", summary: "copy knowledge.md to knowledge/<env>/ once where shows the task merged there", run: taskLand},
		command{name: "task fold", usage: "--task TASK --note PATH ...", summary: "after the agent folded knowledge.md into the production notes: delete every copy, stamp the notes and completed_at, once", run: taskFold},
		command{name: "task cancel", usage: "--task TASK", summary: "cancel a task not live in production: the requests to close and reverts to open", run: taskCancel},
		command{name: "task undo", usage: "--task TASK --slug NEW-SLUG", summary: "undo a live task with a new task whose plan reverts its merge commits", run: taskUndo},
		command{name: "task close", usage: "--task TASK", summary: "close a task that is live in production", run: taskClose},
		command{name: "task drop", usage: "--task TASK", summary: "drop a task that never reached production; its difference files go", run: taskDrop},
		command{name: "task archive", usage: "--task TASK", summary: "move a closed task to tasks/_archive/", run: taskArchive},
	)
}

// EnvOffer is one environment's delivery state for a task.
type EnvOffer struct {
	Env    string `json:"env"`
	Open   bool   `json:"open"`
	Reason string `json:"reason,omitempty"`
	State  string `json:"state"`
	// Ready are the plans whose request can open now; Waiting says what the
	// others wait for. Started means delivery there was already asked for and
	// some of it has arrived.
	Ready   []string `json:"ready,omitempty"`
	Waiting []Held   `json:"waiting,omitempty"`
	Started bool     `json:"started,omitempty"`
}

func deliveryOffer(c *ctx, t *ws.Task) (*Result, error) {
	a := c.reader().Task(t)
	return deliveryOfferFrom(c, t, a)
}

// deliveryOfferFrom lists every environment as open or closed with the
// reason, and suggests the next test environment. Production is never
// suggested after a test environment: it opens, and waits to be asked.
func deliveryOfferFrom(c *ctx, t *ws.Task, a where.Answer) (*Result, error) {
	if len(t.Plans) == 0 || t.Closed() || t.Cancelled() {
		return nil, nil
	}
	me, _ := c.w.Active()
	offers := envOffers(c, t, a, me)
	r := &Result{Data: offers}
	var open []EnvOffer
	for _, o := range offers {
		for _, h := range o.Waiting {
			if o.Started || o.Open && len(o.Ready) > 0 {
				r.Say("In %s, %s waits: %s.", o.Env, h.Plan, h.Why)
			}
		}
		if o.Open {
			open = append(open, o)
		} else if o.Reason != "" {
			r.Say("%s is closed: %s.", o.Env, o.Reason)
		}
	}
	if len(open) == 0 {
		return r, nil
	}
	n := &Next{Offer: "Where should it go?"}
	sug := -1
	for _, o := range open {
		label := "Deliver to " + o.Env
		covers := "pushing and opening one request per repository into " + o.Env
		if len(t.Plans) > 1 {
			covers = "pushing and opening one request per plan into " + o.Env + ", in order, each once those before it are there"
		}
		if o.Started {
			label = "Continue in " + o.Env + ": " + strings.Join(o.Ready, ", ")
		}
		if o.Env == ws.Production {
			covers += ", and the knowledge fold once it is live"
		}
		n.Options = append(n.Options, Option{Label: label, Covers: covers})
		if sug < 0 && (o.Env != ws.Production || o.Started) {
			sug = len(n.Options) - 1
			if o.Started {
				n.Why = "the person already chose " + o.Env + ", and the plans before these are there"
			}
		}
	}
	if sug < 0 {
		// Only production is open. With no test environment at all, it is the
		// only way forward and is suggested; after a test environment it is
		// offered, never suggested.
		if len(c.w.Config.TestEnvs()) == 0 {
			sug = 0
			n.Why = "production is the only environment"
		} else {
			n.Options = append([]Option{{Label: "Keep it where it is for now"}}, n.Options...)
			sug = 0
			n.Why = "production is asked for, never the automatic next step"
		}
	} else if n.Why == "" {
		n.Why = "the next test environment"
	}
	n.Suggested = sug
	r.Next = n
	return r, nil
}

func envOffers(c *ctx, t *ws.Task, a where.Answer, me ws.Member) []EnvOffer {
	var res []EnvOffer
	cells := map[string]where.EnvAnswer{}
	for _, e := range a.Envs {
		cells[e.Env] = e
	}
	prod, _ := c.w.Config.Env(ws.Production)
	tips := taskTips(c, t)
	for _, env := range c.w.Config.Envs() {
		o := EnvOffer{Env: env.Name, State: cells[env.Name].State}
		o.Ready, o.Waiting = readyPlans(c, t, env, cells[env.Name])
		o.Started = t.Log.Last("delivered", env.Name) != nil && anyThere(cells[env.Name])
		reason := closedReason(c, t, env, cells, prod, tips, me)
		if reason == "" && len(o.Ready) == 0 {
			reason = heldText(o.Waiting)
			if len(t.Plans) == 1 && len(o.Waiting) == 1 {
				reason = o.Waiting[0].Why
			}
			o.Waiting = nil
		}
		if reason == "" {
			o.Open = true
		}
		o.Reason = reason
		res = append(res, o)
	}
	return res
}

func anyThere(e where.EnvAnswer) bool {
	for _, cell := range e.Cells {
		if where.Rank(cell.State) >= where.Rank(where.Merged) {
			return true
		}
	}
	return false
}

// readyPlans splits the plans not yet in an environment into those whose
// request can open now and those that wait, in order.
func readyPlans(c *ctx, t *ws.Task, env ws.Environment, ea where.EnvAnswer) (ready []string, waiting []Held) {
	cells := map[string]where.Cell{}
	for _, cell := range ea.Cells {
		cells[cell.Plan] = cell
	}
	for _, p := range t.Plans {
		cell := cells[p.Slug]
		if where.Rank(cell.State) >= where.Rank(where.Merged) {
			continue
		}
		if why := planWaits(c, t, p, env, cells); why != "" {
			waiting = append(waiting, Held{p.Slug, why})
			continue
		}
		ready = append(ready, p.Slug)
	}
	return ready, waiting
}

// planWaits says what one plan waits for before its request opens in env, or
// "" when it can open.
func planWaits(c *ctx, t *ws.Task, p *ws.Plan, env ws.Environment, cells map[string]where.Cell) string {
	cell := cells[p.Slug]
	if cell.Tip == "" {
		return "it has no work yet"
	}
	if plansNeedApproval(c) && !p.Approved() {
		return "it is not approved, or changed since approval"
	}
	for _, a := range p.After {
		if why := notThere(cells[a], env); why != "" {
			return why
		}
	}
	dir := c.w.RepoPath(p.Repo())
	for _, q := range t.StacksOn(c.w.Config, p) {
		if tip := gitx.BranchTip(dir, t.PlanBranch(q)); tip != "" && !gitx.IsAncestor(dir, tip, cell.Tip) {
			return "its branch lacks the latest commits of " + q.Slug + "; merge " + t.PlanBranch(q) + " into it first"
		}
	}
	if replayOwed(c, t, p, env.Name, cell) {
		return "an earlier plan landed in " + env.Name + " as a squash; run task replay --task " + t.Name.String() + " --plan " + p.Slug + " --env " + env.Name + " first, so this one lands on top of it"
	}
	if owed := planOutsideOwed(t, p, env.Name); len(owed) > 0 {
		return "work outside the code is owed: " + strings.Join(owed, ", ")
	}
	if cell.State == where.Requested {
		return "its request is open and waits to be merged"
	}
	return ""
}

// replayOwed reports a stacked plan whose --to-env branch does not yet hold
// its work on top of the squashed earlier plan.
func replayOwed(c *ctx, t *ws.Task, p *ws.Plan, env string, cell where.Cell) bool {
	dir := c.w.RepoPath(p.Repo())
	envRef := gitx.BranchRef(dir, cell.Branch)
	re := where.ReplayOf(c.w, t, p, dir, envRef, cell.Tip)
	if !re.Needed || len(re.Own) == 0 {
		return false
	}
	toEnv := gitx.BranchTip(dir, t.PlanEnvBranch(p, env))
	return toEnv == "" || !gitx.Replayed(dir, re.Own, toEnv)
}

// taskReplay puts a plan's own commits on top of an environment's branch, on
// the plan's --to-env branch, after an earlier plan landed there as a squash.
func taskReplay(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task replay")
	task := fs.String("task", "", "")
	plan := fs.String("plan", "", "")
	envName := fs.String("env", "", "")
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
	p := t.Plan(*plan)
	if p == nil {
		return nil, fmt.Errorf("%s has no plan %q", t.Name, *plan)
	}
	env, ok := c.w.Config.Env(*envName)
	if !ok {
		return nil, fmt.Errorf("no environment %q", *envName)
	}
	target, ok := c.w.Config.Resolve(env.Name, ws.ParseUnit(p.Unit))
	dir := c.w.RepoPath(p.Repo())
	if !ok || dir == "" {
		return nil, fmt.Errorf("%s cannot be read on this machine or has no branch for %s", p.Unit, env.Name)
	}
	if gitx.HasOrigin(dir) {
		if err := gitx.Fetch(dir); err != nil {
			return nil, err
		}
	}
	envRef := gitx.BranchRef(dir, target.Branch)
	re := where.ReplayOf(c.w, t, p, dir, envRef, where.PlanTip(c.w, t, p))
	r := &Result{}
	if !re.Needed || len(re.Own) == 0 {
		r.Say("No replay is needed: deliver %s from its own branch.", p.Slug)
		return r, nil
	}
	branch := t.PlanEnvBranch(p, env.Name)
	wt, err := ensureWorktree(dir, c.w.Path(".worktrees", t.Name.Member, t.Name.Slug, p.Repo()+"--"+p.Slug+"--to-"+env.Name), branch, envRef)
	if err != nil {
		return nil, err
	}
	if !gitx.Clean(wt) {
		return nil, fmt.Errorf("%s has unfinished work; settle it there first", rel(c, wt))
	}
	if !gitx.IsAncestor(dir, envRef, "refs/heads/"+branch) {
		if _, err := gitx.Run(wt, "merge", "--quiet", "--no-edit", envRef); err != nil {
			return nil, fmt.Errorf("merging %s into %s stopped; resolve it in %s, commit, and run this again: %w", target.Branch, branch, rel(c, wt), err)
		}
	}
	for _, sha := range re.Own {
		if gitx.Replayed(dir, []string{sha}, "refs/heads/"+branch) {
			continue
		}
		if _, err := gitx.Run(wt, "cherry-pick", "-x", "--allow-empty", "--keep-redundant-commits", sha); err != nil {
			return nil, fmt.Errorf("commit %s does not apply on %s; resolve it in %s, run git cherry-pick --continue, and run this again: %w", short(sha), target.Branch, rel(c, wt), err)
		}
	}
	r.Data = map[string]string{"branch": branch, "worktree": wt}
	r.Say("%s now sits on top of %s, on branch %s (working copy %s). Run its checks there, push it, then run task deliver again.", p.Slug, target.Branch, branch, rel(c, wt))
	return r, nil
}

// notThere says why an earlier plan does not yet count as being in env.
func notThere(cell where.Cell, env ws.Environment) string {
	switch {
	case where.Rank(cell.State) < where.Rank(where.Merged):
		return fmt.Sprintf("%s is %s in %s", cell.Plan, cell.State, env.Name)
	case cell.State == where.WaitRelease:
		return cell.Plan + " is merged but not released yet"
	case cell.State == where.Merged && cell.DeployJob && cell.Running == "no":
		return cell.Plan + " is merged but not running yet"
	case cell.State == where.Merged && cell.DeployJob:
		return "whether " + cell.Plan + " is running could not be read"
	}
	return ""
}

func closedReason(c *ctx, t *ws.Task, env ws.Environment, cells map[string]where.EnvAnswer, prod ws.Environment, tips map[string]string, me ws.Member) string {
	ea := cells[env.Name]
	for _, cell := range ea.Cells {
		if cell.State == where.Unreachable {
			return cell.Unit + " cannot reach " + env.Name
		}
	}
	if !t.ApprovalCurrent() {
		return "the intent is not approved"
	}
	if len(tips) == 0 {
		return "there is no work on a task branch yet"
	}
	if allAtLeast(ea, where.Merged) && sameTips(ea, tips) {
		return "already there"
	}
	if t.Knowledge != nil && len(t.Knowledge.CheckedAgainst) > 0 && !t.SameTips(t.Knowledge.CheckedAgainst, tips) {
		return "knowledge.md was last checked against earlier commits"
	}
	if env.Name != ws.Production {
		return ""
	}
	if !c.w.MayRelease(me) {
		return fmt.Sprintf("you are not on the list of people who can release to production (%s)", c.w.ReleaseList())
	}
	if prod.After != "" {
		gate := cells[prod.After]
		if !allAtLeast(gate, where.Confirmed) {
			stale := false
			for _, cell := range gate.Cells {
				if cell.Stale != nil {
					stale = true
				}
			}
			if stale {
				return fmt.Sprintf("the %s confirmation is for an earlier build; it needs checking again", prod.After)
			}
			return fmt.Sprintf("it needs a current confirmation in %s first", prod.After)
		}
	}
	if t.Intent.BuildsOn != "" {
		bn, _ := ws.ParseTaskName(t.Intent.BuildsOn)
		if pred, err := c.w.LoadTask(bn); err == nil {
			pa := c.reader().Task(pred)
			live := false
			for _, e := range pa.Envs {
				if e.Env == ws.Production && where.Rank(e.State) >= where.Rank(where.Merged) && e.State != where.WaitRelease {
					live = true
				}
			}
			if !live {
				return t.Intent.BuildsOn + ", which it builds on, is not live yet"
			}
		}
	}
	if t.Intent.BoundTo != "" {
		for _, p := range t.Plans {
			u := ws.ParseUnit(p.Unit)
			dir := c.w.RepoPath(u.Repo)
			pt, ok1 := c.w.Config.Resolve(ws.Production, u)
			bt, ok2 := c.w.Config.Resolve(t.Intent.BoundTo, u)
			if dir == "" || !ok1 || !ok2 {
				continue
			}
			tip := tips[p.Slug]
			base := gitx.BranchRef(dir, bt.Branch)
			prodRef := gitx.BranchRef(dir, pt.Branch)
			if tip == "" || base == "" || prodRef == "" {
				continue
			}
			mb, _ := gitx.Run(dir, "merge-base", tip, base)
			if mb != "" && !gitx.IsAncestor(dir, mb, prodRef) {
				return fmt.Sprintf("it starts from %s work that is not live yet", t.Intent.BoundTo)
			}
		}
	}
	return ""
}

func allAtLeast(ea where.EnvAnswer, state string) bool {
	if len(ea.Cells) == 0 {
		return false
	}
	for _, c := range ea.Cells {
		if where.Rank(c.State) < where.Rank(state) {
			return false
		}
	}
	return true
}

func sameTips(ea where.EnvAnswer, tips map[string]string) bool {
	for _, c := range ea.Cells {
		if c.State == where.Older || (c.Tip != "" && tips[c.Plan] != c.Tip) {
			return false
		}
	}
	return true
}

// planOutsideOwed lists a plan's work outside the code not settled for env.
// Production shows its own items again: one settled for a test
// environment is still owed in production.
func planOutsideOwed(t *ws.Task, p *ws.Plan, env string) []string {
	var owed []string
	for _, o := range p.Outside {
		applies := len(o.Envs) == 0
		for _, e := range o.Envs {
			if e == env {
				applies = true
			}
		}
		if !applies {
			continue
		}
		settled := false
		for _, ev := range t.Log.Events {
			if ev.Kind != "outside" || ev.Item != o.ID {
				continue
			}
			if ev.Env == env || (ev.Env == "" && env != ws.Production) {
				settled = true
			}
		}
		if !settled {
			owed = append(owed, fmt.Sprintf("%s (owner: %s)", o.What, o.Owner))
		}
	}
	return owed
}

// Request is a request the agent opens for a delivery.
type Request struct {
	Plan   string `json:"plan"`
	Repo   string `json:"repo"`
	Unit   string `json:"unit"`
	Source string `json:"source"`
	Target string `json:"target"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Order  int    `json:"order"`
	Merge  string `json:"merge"`
}

func taskDeliver(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task deliver")
	task := fs.String("task", "", "")
	envName := fs.String("env", "", "")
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
	env, ok := c.w.Config.Env(*envName)
	if !ok {
		return nil, fmt.Errorf("no environment %q", *envName)
	}
	me, err := c.w.Active()
	if err != nil {
		return nil, err
	}
	a := c.reader().Task(t)
	var offer EnvOffer
	for _, o := range envOffers(c, t, a, me) {
		if o.Env == env.Name {
			offer = o
		}
	}
	if !offer.Open {
		return nil, fmt.Errorf("%s is closed: %s", env.Name, offer.Reason)
	}
	w, _ := ws.PlanWaves(t.Plans)
	order := map[string]int{}
	for i, wave := range w {
		for _, s := range wave {
			order[s] = i + 1
		}
	}
	var reqs []Request
	seen := map[string]bool{}
	for _, slug := range offer.Ready {
		p := t.Plan(slug)
		u := ws.ParseUnit(p.Unit)
		tg, _ := c.w.Config.Resolve(env.Name, u)
		source := t.PlanBranch(p)
		dir := c.w.RepoPath(u.Repo)
		if eb := t.PlanEnvBranch(p, env.Name); dir != "" && gitx.BranchRef(dir, eb) != "" && (env.Name != ws.Production || len(t.StacksOn(c.w.Config, p)) > 0) {
			source = eb
		}
		key := u.Repo + " " + source + " " + tg.Branch
		if seen[key] {
			continue // carried-over plans may share one branch
		}
		seen[key] = true
		merge := "a teammate merges"
		if env.Name == ws.Production {
			merge = "a person merges; the agent never merges production"
		} else if env.Merge == "agent" {
			merge = "the agent merges once the pipeline passes"
		}
		title := t.Intent.Title
		if len(t.Plans) > 1 {
			title += ": " + lowerFirst(p.Title())
		}
		reqs = append(reqs, Request{Plan: p.Slug, Repo: u.Repo, Unit: u.String(), Source: source, Target: tg.Branch, Title: title, Body: requestBody(t, p), Order: order[p.Slug], Merge: merge})
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := t.AddEvent(ws.Event{Kind: "delivered", At: c.w.Stamp(), By: me.ID, Env: env.Name, Tips: taskTips(c, t)}, fmt.Sprintf("%s asked for delivery to %s", me.ID, env.Name)); err != nil {
		return nil, err
	}
	r := &Result{Data: reqs}
	r.Say("Open %d request(s) into %s:", len(reqs), env.Name)
	for _, q := range reqs {
		r.Say("  %s: %s -> %s (%s)", q.Repo, q.Source, q.Target, q.Merge)
	}
	for _, h := range offer.Waiting {
		r.Say("%s waits: %s.", h.Plan, h.Why)
	}
	if len(offer.Waiting) > 0 {
		r.Say("Once those are settled, run task deliver again for the next request; the choice of %s covers every plan.", env.Name)
	}
	r.Say("Say \"in review\" while a request is open, \"delivered\" only when it is running, and \"checked\" only when confirmed.")
	saveTask(c, r, t, "task: deliver "+t.Name.String()+" to "+env.Name)
	c.agentPoints(r, t, nil, "before deliver", "after deliver")
	return r, nil
}

// requestBody is a request's description, written out from the task's own
// text: reviewers may have no access to the workspace's records.
func requestBody(t *ws.Task, p *ws.Plan) string {
	var b strings.Builder
	b.WriteString(t.Intent.Title + "\n")
	section := func(title, text string) {
		if text != "" {
			b.WriteString("\n## " + title + "\n\n" + text + "\n")
		}
	}
	section("Goal", mdSection(t.IntentBody, "Goal"))
	if len(t.Plans) > 1 {
		var lines []string
		for _, q := range t.Plans {
			line := "- " + q.Title() + " (" + q.Unit + ")"
			if q == p {
				line = "- **" + q.Title() + "** (" + q.Unit + "): this request"
			}
			lines = append(lines, line)
		}
		section("In order", strings.Join(lines, "\n"))
	}
	for _, h := range ws.StepsHeadings {
		if s := mdSection(p.Body, h); s != "" {
			section(ws.StepsHeadings[0], s)
			break
		}
	}
	for _, h := range []string{"Why", "Risks"} {
		section(h, mdSection(p.Body, h))
	}
	section("Success criteria", mdSection(t.IntentBody, "Success criteria"))
	var checks []string
	for _, ch := range append(append([]ws.Check{}, p.Checks...), t.Intent.Checks...) {
		checks = append(checks, fmt.Sprintf("- %s: `%s`", ch.ID, ch.Run))
	}
	if s := mdSection(p.Body, "Checks"); s != "" {
		checks = append(checks, s)
	}
	section("Checks", strings.Join(checks, "\n"))
	b.WriteString("\nTask: " + t.Name.String() + "\nPlan: " + p.Slug + "\n")
	return b.String()
}

func lowerFirst(s string) string {
	if len(s) > 1 && s[1] >= 'a' && s[1] <= 'z' {
		return strings.ToLower(s[:1]) + s[1:]
	}
	return s
}

var htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)

// mdSection returns a level-2 section's text, without HTML comments.
func mdSection(body, heading string) string {
	lines := strings.Split(body, "\n")
	var out []string
	in := false
	for _, l := range lines {
		if strings.HasPrefix(l, "## ") {
			if in {
				break
			}
			in = strings.EqualFold(strings.TrimSpace(l[3:]), heading)
			continue
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.TrimSpace(htmlComment.ReplaceAllString(strings.Join(out, "\n"), ""))
}

var bareAnswers = map[string]bool{"ok": true, "okay": true, "yes": true, "ya": true, "iya": true, "sure": true, "y": true, "k": true, "oke": true, "sip": true, "fine": true, "done": true, "go": true}

func taskConfirm(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task confirm")
	task := fs.String("task", "", "")
	envName := fs.String("env", "", "")
	text := fs.String("text", "", "")
	var criteria multi
	fs.Var(&criteria, "criterion", "")
	accept := fs.Bool("accept-evidence", false, "")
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
	if isBare(*text) {
		if *accept {
			return nil, errors.New("accepting the agent's test needs the person's own words, such as \"I accept your test\"; a bare yes or ok is not recorded")
		}
		return nil, errors.New("\"does it work?\" has no suggested answer: record only what the person says they saw, such as \"works, the 14:30 booking got today's slot\", or their acceptance of the agent's test with --accept-evidence")
	}
	env, ok := c.w.Config.Env(*envName)
	if !ok {
		return nil, fmt.Errorf("no environment %q", *envName)
	}
	if err := deployedIn(c, t, env.Name, "confirmed"); err != nil {
		return nil, err
	}
	me, err := c.w.Active()
	if err != nil {
		return nil, err
	}
	tips := taskTips(c, t)
	ev := ws.Event{Kind: "confirmed", At: c.w.Stamp(), By: me.ID, Env: env.Name, Text: *text, Tips: tips, Criteria: criteria}
	logLine := fmt.Sprintf("%s confirmed in %s: %q", me.ID, env.Name, *text)
	if *accept {
		proof := t.Log.Last("evidence", env.Name)
		if proof == nil {
			return nil, fmt.Errorf("the agent has recorded no test in %s; it records one with task evidence first", env.Name)
		}
		if !t.SameTips(proof.Tips, tips) {
			return nil, fmt.Errorf("the agent's test in %s was for earlier commits; it needs testing again before it can be accepted", env.Name)
		}
		ev.Basis, ev.Ref = "agent-checked", proof.At
		logLine = fmt.Sprintf("%s accepted the agent's test in %s (%s): %q", me.ID, env.Name, proof.At, *text)
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := t.AddEvent(ev, logLine); err != nil {
		return nil, err
	}
	r := &Result{Data: tips}
	if *accept {
		r.Say("Recorded: confirmed in %s (agent-checked, accepted by %s), for these exact commits.", env.Name, me.ID)
	} else {
		r.Say("Recorded: confirmed in %s, for these exact commits.", env.Name)
	}
	if env.Name != ws.Production {
		r.Say("Checked in %s. It only goes to production if someone asks.", env.Name)
		opts := []Option{{Label: "Keep it in " + env.Name + " for now"}}
		if c.w.MayRelease(me) {
			opts = append(opts, Option{Label: "Deliver to production", Covers: "requests into the production branches"})
		} else {
			r.Say("You are not on the list of people who can release to production (%s).", c.w.ReleaseList())
			opts = append(opts, Option{Label: "Hand it to someone who can release", Covers: "task drive --to MEMBER"})
		}
		opts = append(opts, Option{Label: "Cancel it and take it out of " + env.Name, Covers: "task cancel"})
		r.Next = &Next{Offer: "What next?", Options: opts, Suggested: 0, Why: "production is never the automatic next step"}
	} else {
		r.Next = &Next{Offer: "Close the task?", Options: []Option{{Label: "Yes", Covers: "task close"}, {Label: "Not yet"}}}
	}
	saveTask(c, r, t, "task: confirm "+t.Name.String()+" in "+env.Name)
	return r, nil
}

func isBare(text string) bool {
	norm := strings.Trim(strings.ToLower(strings.TrimSpace(text)), ".!")
	return norm == "" || bareAnswers[norm]
}

// deployedIn refuses when what is in the environment is not this change.
func deployedIn(c *ctx, t *ws.Task, env, what string) error {
	a := c.reader().Task(t)
	for _, e := range a.Envs {
		if e.Env != env {
			continue
		}
		for _, cell := range e.Cells {
			switch {
			case cell.State == where.DeployFail:
				return fmt.Errorf("%s: the deploy job %s failed, so what was tried is not this change", cellName(e, cell), cell.Job)
			case where.Rank(cell.State) < where.Rank(where.Merged) && cell.State != where.Older:
				return fmt.Errorf("%s is %s in %s; it can be %s once it is there", cellName(e, cell), cell.State, env, what)
			case cell.State == where.Older:
				return fmt.Errorf("%s holds an earlier version in %s; deliver the latest first", cellName(e, cell), env)
			case cell.State == where.WaitRelease:
				return fmt.Errorf("%s is merged but not released in %s yet, so what was tried is not this change; it can be %s once a release contains it", cellName(e, cell), env, what)
			case cell.State == where.Merged && cell.DeployJob && cell.Running == "no":
				// Unknown passes: without a deploy job, or a forge this machine
				// can read, the person's word is the only evidence there is.
				return fmt.Errorf("%s is merged in %s but its deploy job has not succeeded yet, so what was tried is not this change; it can be %s once it runs there", cellName(e, cell), env, what)
			}
		}
	}
	return nil
}

// doesItWork is the one question with no suggested answer. Where the agent
// recorded its own test for these commits, the person may accept it.
func doesItWork(c *ctx, t *ws.Task, env string) *Next {
	n := &Next{Offer: "Does it work?", NoSuggestion: true, Options: []Option{{Label: "Tell me what you saw", Covers: "task confirm --text WHAT-YOU-SAW"}}}
	if ev := t.Log.Last("evidence", env); ev != nil && t.SameTips(ev.Tips, taskTips(c, t)) {
		n.Options = append(n.Options, Option{Label: "Accept the agent's test", Covers: "task confirm --accept-evidence --text YOUR-WORDS, recorded as agent-checked"})
	}
	return n
}

func taskEvidence(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task evidence")
	task := fs.String("task", "", "")
	envName := fs.String("env", "", "")
	text := fs.String("text", "", "")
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
	env, ok := c.w.Config.Env(*envName)
	if !ok {
		return nil, fmt.Errorf("no environment %q", *envName)
	}
	if env.Name == ws.Production {
		return nil, errors.New("the agent never tests in production; its evidence is for test environments")
	}
	if len(strings.Fields(*text)) < 3 {
		return nil, usage("--text says what the agent ran and what came back")
	}
	if err := deployedIn(c, t, env.Name, "tested"); err != nil {
		return nil, err
	}
	tips := taskTips(c, t)
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := t.AddEvent(ws.Event{Kind: "evidence", At: c.w.Stamp(), By: "agent", Env: env.Name, Text: *text, Tips: tips}, fmt.Sprintf("the agent tested it in %s: %q", env.Name, *text)); err != nil {
		return nil, err
	}
	r := &Result{Data: tips}
	r.Say("Recorded the agent's test in %s, for these exact commits. It is not a check until the person accepts it or says what they saw.", env.Name)
	r.Next = doesItWork(c, t, env.Name)
	saveTask(c, r, t, "task: evidence "+t.Name.String()+" in "+env.Name)
	return r, nil
}

func diffPath(c *ctx, env string, n ws.TaskName) string {
	return c.w.Path("knowledge", env, n.DiffFile())
}

func taskLand(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task land")
	task := fs.String("task", "", "")
	envName := fs.String("env", "", "")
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
	if *envName == ws.Production {
		return nil, errors.New("production has no difference files; once live, the task is folded into the production notes")
	}
	if _, ok := c.w.Config.Env(*envName); !ok {
		return nil, fmt.Errorf("no environment %q", *envName)
	}
	a := c.reader().Task(t)
	for _, e := range a.Envs {
		if e.Env == *envName && !allAtLeast(e, where.Merged) && !anyState(e, where.Older) {
			return nil, fmt.Errorf("%s is %s in %s; a landing is recorded once where shows it merged", t.Name, e.State, e.Env)
		}
	}
	if err := c.fire("land", "before", t, *envName); err != nil {
		return nil, err
	}
	c.fireAfter("land", t, *envName)
	t, unlock, err := lockAgain(c, t)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := c.writable(t); err != nil {
		return nil, err
	}
	body := t.KnowledgeBody
	if t.Knowledge == nil {
		body = "Changes not declared: this task has no knowledge.md.\n"
	}
	header := fmt.Sprintf("---\ntask: %s\ntitle: %q\nauthor: %s\nenv: %s\nlanded: %s\n---\n", t.Name, t.Intent.Title, t.Intent.Author, *envName, c.w.Stamp())
	p := diffPath(c, *envName, t.Name)
	if err := ws.WriteFile(p, []byte(header+body)); err != nil {
		return nil, err
	}
	if err := t.AddEvent(ws.Event{Kind: "landed", At: c.w.Stamp(), Env: *envName, Tips: taskTips(c, t)}, "landed in "+*envName); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("Recorded the landing: knowledge/%s/%s now says what %s changes there.", *envName, t.Name.DiffFile(), t.Intent.Title)
	saveTask(c, r, t, "task: land "+t.Name.String()+" in "+*envName, rel(c, p))
	// sync shares the member's task records and fast-forwards branches; offer
	// it only when it has something to share and the task may be shared.
	if me, err := c.w.Active(); err == nil && me.Save != nil && *me.Save && !t.Intent.Local {
		r.Next = &Next{Offer: "Bring your local branches up to date?", Options: []Option{{Label: "Yes", Covers: "sync: share your task records and fast-forward your branches"}, {Label: "Not now"}}}
	}
	return r, nil
}

// live reports whether a production cell holds the change where people use it.
// A merge that waits for its release does not.
func live(c where.Cell) bool {
	return where.Rank(c.State) >= where.Rank(where.Merged) && c.State != where.WaitRelease
}

func anyState(e where.EnvAnswer, s string) bool {
	for _, c := range e.Cells {
		if c.State == s {
			return true
		}
	}
	return false
}

// foldDue reports whether the task is live in production after the person
// asked for production delivery, and not yet folded.
func foldDue(c *ctx, t *ws.Task, a *where.Answer) bool {
	if t.Log.CompletedAt != "" || t.Log.Last("delivered", ws.Production) == nil {
		return false
	}
	if a == nil {
		x := c.reader().Task(t)
		a = &x
	}
	for _, e := range a.Envs {
		if e.Env != ws.Production {
			continue
		}
		for _, cell := range e.Cells {
			if cell.State == where.RunningS || cell.State == where.Confirmed {
				continue
			}
			if cell.State == where.Merged && cell.Running == "unknown" {
				continue
			}
			return false
		}
		return len(e.Cells) > 0
	}
	return false
}

func foldBranch(t *ws.Task) string { return "cc-fold/" + t.Name.String() }

// foldWaiting says that a task's fold is already on its own branch, waiting
// to be reviewed, and what settles it. Until that branch is merged, main
// still reads as not folded. It returns "" when there is no such branch.
func foldWaiting(c *ctx, t *ws.Task) (why, settle string) {
	root, branch := c.w.Root, foldBranch(t)
	if c.w.Config.ProductionKnowledge != "request" || !gitx.IsRepo(root) {
		return "", ""
	}
	here := gitx.Resolve(root, "refs/heads/"+branch) != ""
	pushed := gitx.Resolve(root, "refs/remotes/origin/"+branch) != ""
	if !c.offline && gitx.HasOrigin(root) {
		// Another machine may have pushed it, or its request was merged.
		if out, err := gitx.Run(root, "ls-remote", "--heads", "origin", "refs/heads/"+branch); err == nil {
			pushed = out != ""
		}
	}
	switch {
	case pushed:
		return "fold waiting for review: it is on branch " + branch, "merge its workspace request, then pull; to fold again instead, delete that branch here and on origin"
	case here:
		return "fold not on origin: it is on branch " + branch + " on this machine only", "push that branch and open a workspace request, or pull if the request was merged; to fold again instead, delete the branch"
	}
	return "", ""
}

func taskFold(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task fold")
	task := fs.String("task", "", "")
	var notes multi
	fs.Var(&notes, "note", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	t, err := c.loadTask(*task)
	if err != nil {
		return nil, err
	}
	if t.Log.CompletedAt != "" {
		return nil, fmt.Errorf("%s was already folded at %s; a task is folded exactly once", t.Name, t.Log.CompletedAt)
	}
	if !foldDue(c, t, nil) {
		return nil, errors.New("the fold runs once the task, asked for production, is running there (or merged, where no deploy job exists)")
	}
	if why, settle := foldWaiting(c, t); why != "" {
		return nil, fmt.Errorf("%s; %s", why, settle)
	}
	for _, n := range notes {
		if _, err := productionNote(c, n); err != nil {
			return nil, err
		}
	}
	if err := c.fire("land", "before", t, ws.Production); err != nil {
		return nil, err
	}
	c.fireAfter("land", t, ws.Production)
	t, unlock, err := lockAgain(c, t)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if t.Log.CompletedAt != "" {
		return nil, fmt.Errorf("%s was already folded at %s; a task is folded exactly once", t.Name, t.Log.CompletedAt)
	}
	// Every note is checked and stamped in memory first: a mistyped one stops
	// the fold with nothing written or removed.
	stamped := map[string][]byte{}
	var order []string
	for _, n := range notes {
		note, err := productionNote(c, n)
		if err != nil {
			return nil, err
		}
		if stamped[note] != nil {
			continue
		}
		if stamped[note], err = stampNote(c, c.w.Path(filepath.FromSlash(note)), t); err != nil {
			return nil, fmt.Errorf("%s: %w", note, err)
		}
		order = append(order, note)
	}
	paths := []string{rel(c, t.Dir)}
	for _, note := range order {
		if err := ws.WriteFile(c.w.Path(filepath.FromSlash(note)), stamped[note]); err != nil {
			return nil, err
		}
		paths = append(paths, note)
	}
	for _, env := range c.w.Config.TestEnvs() {
		p := diffPath(c, env.Name, t.Name)
		if _, err := os.Stat(p); err == nil {
			if err := os.Remove(p); err != nil {
				return nil, err
			}
			paths = append(paths, rel(c, p))
		}
	}
	t.Log.CompletedAt = c.w.Stamp()
	if err := t.AddEvent(ws.Event{Kind: "folded", At: t.Log.CompletedAt}, fmt.Sprintf("folded into %d production note(s)", len(order))); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("Folded %s into the production notes in one commit; every difference copy is gone.", t.Name)
	if c.w.Config.ProductionKnowledge == "request" {
		r.Say("This workspace reviews folds: the fold goes on branch %s for a workspace request instead of main.", foldBranch(t))
		saveOnBranch(c, r, foldBranch(t), "knowledge: fold "+t.Name.String(), paths)
	} else {
		save(c, r, "The fold", "knowledge: fold "+t.Name.String(), paths)
	}
	return r, nil
}

func productionNote(c *ctx, n string) (string, error) { return noteIn(c, ws.Production, n) }

// noteIn returns a note's workspace path, cleaned, or an error when it is not
// a note inside the environment's folder. An open task's difference file is not one.
func noteIn(c *ctx, env, n string) (string, error) {
	folder := "knowledge/" + env + "/"
	note := path.Clean(filepath.ToSlash(n))
	if !strings.HasPrefix(note, folder) || !strings.HasSuffix(note, ".md") {
		return "", fmt.Errorf("%s is not a %s note", n, env)
	}
	full := c.w.Path(filepath.FromSlash(note))
	st, err := os.Stat(full)
	if err != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("there is no %s note %s", env, note)
	}
	// A link inside the folder must not lead out of it.
	base, err := filepath.EvalSymlinks(c.w.Path("knowledge", env))
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	if in, err := filepath.Rel(base, real); err != nil || !filepath.IsLocal(in) {
		return "", fmt.Errorf("%s leads outside %s", note, folder)
	}
	if env != ws.Production {
		var h noteHead
		if d, err := ws.ReadDoc(full); err == nil {
			_ = d.Decode(&h)
		}
		if openTasks(c)[h.Task] {
			return "", fmt.Errorf("%s is the difference file of %s, which landing and folding keep", note, h.Task)
		}
	}
	return note, nil
}

// stampNote returns the note with the production commit it was confirmed
// against in its header.
func stampNote(c *ctx, file string, t *ws.Task) ([]byte, error) {
	d, err := ws.ReadDoc(file)
	if err != nil {
		return nil, err
	}
	var head map[string]any
	if err := d.Decode(&head); err != nil {
		return nil, err
	}
	if head == nil {
		head = map[string]any{}
	}
	confirmed := map[string]string{}
	for _, u := range t.Units() {
		dir := c.w.RepoPath(u.Repo)
		pt, ok := c.w.Config.Resolve(ws.Production, u)
		if dir == "" || !ok {
			continue
		}
		if ref := gitx.BranchRef(dir, pt.Branch); ref != "" {
			confirmed[u.Repo] = gitx.Resolve(dir, ref)
		}
	}
	head["confirmed"] = confirmed
	return ws.Encode(head, d.Body)
}

// saveOnBranch commits the paths on their own branch and pushes it, under the
// same rules as save: a local task's records and an unshared member's work
// stay on this machine.
func saveOnBranch(c *ctx, r *Result, branch, msg string, paths []string) {
	root := c.w.Root
	if !gitx.IsRepo(root) {
		return
	}
	paths, kept := c.splitLocal(paths)
	for _, n := range kept {
		r.Say("Kept on this machine only: %s is a local task, so its records are not committed or shared.", n)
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
		r.Say("Saved here only, and not on that branch yet: sharing was not turned on at join.")
		return
	}
	cur := gitx.CurrentBranch(root)
	if _, err := gitx.Run(root, "switch", "--quiet", "-c", branch); err != nil {
		r.Say("Saved here, but not shared: %v.", err)
		return
	}
	res := Save(root, m.ID, msg, paths)
	if cur != "" {
		if _, err := gitx.Run(root, "switch", "--quiet", cur); err != nil {
			r.Say("The workspace is still on branch %s: %v.", branch, err)
		}
	}
	switch {
	case res.Err != nil:
		r.Say("Committed on branch %s, but not pushed: %v.", branch, res.Err)
	case res.Conflict != "":
		r.Say("Not pushed: branch %s was already pushed from another machine with different changes. This work is kept on branch %s; compare the two and add what is missing to %s.", branch, res.Conflict, branch)
	case res.Pushed:
		r.Say("Pushed branch %s; open a workspace request from it.", branch)
	case res.Committed:
		r.Say("Committed on branch %s. The workspace has no origin, so nothing was pushed.", branch)
	}
}

func taskCancel(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task cancel")
	task := fs.String("task", "", "")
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
	a := c.reader().Task(t)
	type action struct {
		Kind   string `json:"kind"`
		Unit   string `json:"unit"`
		Env    string `json:"env"`
		Target string `json:"target"`
		Commit string `json:"commit,omitempty"`
		Merge  string `json:"merge"`
	}
	var acts []action
	for _, e := range a.Envs {
		env, _ := c.w.Config.Env(e.Env)
		// Last in, first out: a later plan may build on an earlier one.
		for i := len(e.Cells) - 1; i >= 0; i-- {
			cell := e.Cells[i]
			if e.Env == ws.Production && live(cell) {
				return &Result{Lines: []string{fmt.Sprintf("%s is live in production, so it cannot be cancelled. It can be undone with a new task that reverts it.", t.Intent.Title)},
					Next: &Next{Offer: "Create the undo task, going to the first test environment like any change?", Options: []Option{{Label: "Yes", Covers: "task undo"}, {Label: "No"}}}}, nil
			}
			merge := "a teammate merges"
			if env.Merge == "agent" {
				merge = "the agent merges"
			}
			switch {
			case cell.State == where.Requested:
				acts = append(acts, action{Kind: "close request", Unit: cell.Unit, Env: e.Env, Target: cell.Branch})
			case where.Rank(cell.State) >= where.Rank(where.Older) && cell.State != where.Reverted:
				acts = append(acts, action{Kind: "open revert", Unit: cell.Unit, Env: e.Env, Target: cell.Branch, Commit: cell.Point, Merge: merge})
			}
		}
	}
	me, _ := c.w.Active()
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := t.AddEvent(ws.Event{Kind: "cancelled", At: c.w.Stamp(), By: me.ID}, "cancelled by "+me.ID); err != nil {
		return nil, err
	}
	r := &Result{Data: acts}
	r.Say("Cancelled. Its records are kept, so it can be brought back as a new task.")
	for _, x := range acts {
		if x.Kind == "close request" {
			r.Say("  close the open request into %s in %s", x.Target, x.Unit)
		} else {
			r.Say("  open a revert of %s into %s in %s (%s)", short(x.Commit), x.Target, x.Unit, x.Merge)
		}
	}
	if len(acts) > 0 {
		r.Say("Until the reverts merge, answers about those environments still include it; then where reads reverted.")
	}
	saveTask(c, r, t, "task: cancel "+t.Name.String())
	return r, nil
}

func short(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

func taskUndo(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task undo")
	task := fs.String("task", "", "")
	slug := fs.String("slug", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	t, err := c.loadTask(*task)
	if err != nil {
		return nil, err
	}
	me, err := c.w.Active()
	if err != nil {
		return nil, err
	}
	if *slug == "" {
		*slug = t.Name.Slug + "-undo"
	}
	n := ws.TaskName{Member: me.ID, Slug: *slug}
	if err := ws.ValidID("task slug", n.Slug); err != nil {
		return nil, err
	}
	if _, err := os.Stat(c.w.TaskDir(n)); err == nil {
		return nil, fmt.Errorf("%s already exists", n)
	}
	a := c.reader().Task(t)
	var commits []string
	inProd := false
	for _, e := range a.Envs {
		if e.Env != ws.Production {
			continue
		}
		for i := len(e.Cells) - 1; i >= 0; i-- { // last in, first out
			cell := e.Cells[i]
			if where.Rank(cell.State) >= where.Rank(where.Merged) {
				inProd = inProd || live(cell)
				commits = append(commits, cell.Unit+"@"+cell.Point)
			}
		}
	}
	if !inProd {
		return nil, fmt.Errorf("%s is not live in production; cancel it instead", t.Name)
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	u := &ws.Task{Name: n, Dir: c.w.TaskDir(n)}
	u.Intent = ws.Intent{Task: n.String(), Title: "Undo: " + t.Intent.Title, Author: me.ID, Created: c.w.Stamp()}
	u.IntentBody = fmt.Sprintf("# Undo: %s\n\n## Goal\n\nPut back what was true before %s went live.\n\n## Success criteria\n\n## Assumptions\n\nThe plan reverts these merge commits: %s.\n\n## Conflicts\n\n## Questions\n", t.Intent.Title, t.Name, strings.Join(commits, ", "))
	if err := u.SaveIntent(); err != nil {
		return nil, err
	}
	u.Log = ws.Log{Task: n.String(), Driver: me.ID}
	if err := u.AddEvent(ws.Event{Kind: "created", At: c.w.Stamp(), By: me.ID, Text: "undo of " + t.Name.String()}, "created to undo "+t.Name.String()); err != nil {
		return nil, err
	}
	if err := t.AddEvent(ws.Event{Kind: "undo", At: c.w.Stamp(), By: me.ID, Text: n.String()}, "undo requested as "+n.String()); err != nil {
		return nil, err
	}
	r := &Result{Data: map[string]any{"task": n.String(), "revert": commits}}
	r.Say("Created %s. Its plan reverts the merge commits, and its knowledge.md states the earlier truth; it is delivered like any change.", n)
	saveTask(c, r, u, "task: undo "+t.Name.String(), rel(c, t.Dir))
	return r, nil
}

func taskClose(c *ctx, args []string) (*Result, error) {
	return endTask(c, args, "closed")
}

func taskDrop(c *ctx, args []string) (*Result, error) {
	return endTask(c, args, "dropped")
}

func endTask(c *ctx, args []string, kind string) (*Result, error) {
	fs := c.flags("task " + kind)
	task := fs.String("task", "", "")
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
	a := c.reader().Task(t)
	inProd, waiting := false, false
	for _, e := range a.Envs {
		if e.Env == ws.Production && allAtLeast(e, where.Merged) {
			waiting = anyState(e, where.WaitRelease)
			inProd = !waiting
		}
	}
	if waiting && !t.Cancelled() {
		return nil, fmt.Errorf("%s is merged for production and waiting for its release; close it once it is live, or cancel it, which takes it out before the release", t.Name)
	}
	if kind == "closed" && !inProd && !t.Cancelled() {
		return nil, errors.New("only a task live in production is closed; drop or cancel this one instead")
	}
	if kind == "dropped" && inProd {
		return nil, errors.New("a task in production cannot be dropped; undo it")
	}
	if kind == "closed" && foldDue(c, t, &a) {
		if why, settle := foldWaiting(c, t); why != "" {
			return nil, fmt.Errorf("%s; %s", why, settle)
		}
		return nil, errors.New("the knowledge fold is due first")
	}
	if err := c.fire("close", "before", t, ""); err != nil {
		return nil, err
	}
	c.fireAfter("close", t, "")
	t, unlock, err := lockAgain(c, t)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := c.writable(t); err != nil {
		return nil, err
	}
	paths := []string{rel(c, t.Dir)}
	if kind == "dropped" {
		for _, env := range c.w.Config.TestEnvs() {
			p := diffPath(c, env.Name, t.Name)
			if _, err := os.Stat(p); err == nil {
				_ = os.Remove(p)
				paths = append(paths, rel(c, p))
			}
		}
	}
	if err := t.AddEvent(ws.Event{Kind: kind, At: c.w.Stamp()}, kind); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("%s is %s.", t.Intent.Title, kind)
	saveTask(c, r, t, "task: "+kind+" "+t.Name.String(), paths[1:]...)
	r.Next = &Next{Offer: "Archive it and clean its working copies?", Options: []Option{{Label: "Yes", Covers: "task archive, then clean --task " + t.Name.String() + ", which shows what it would remove first"}, {Label: "Not now"}}}
	return r, nil
}

func taskArchive(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task archive")
	task := fs.String("task", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	t, err := c.loadTask(*task)
	if err != nil {
		return nil, err
	}
	if !t.Closed() && !t.Cancelled() {
		return nil, errors.New("only a closed, dropped or cancelled task is archived")
	}
	if t.Archived {
		return &Result{Lines: []string{"Already archived."}}, nil
	}
	if err := c.fire("archive", "before", t, ""); err != nil {
		return nil, err
	}
	c.fireAfter("archive", t, "")
	t, unlock, err := lockAgain(c, t)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if t.Archived {
		return &Result{Lines: []string{"Already archived."}}, nil
	}
	dest := c.w.Path("tasks", "_archive", t.Name.Member, t.Name.Slug)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return nil, err
	}
	old := rel(c, t.Dir)
	if err := os.Rename(t.Dir, dest); err != nil {
		return nil, err
	}
	t.Dir, t.Archived = dest, true
	r := &Result{}
	r.Say("Archived to %s.", rel(c, dest))
	save(c, r, "The archive move", "task: archive "+t.Name.String(), []string{old, rel(c, dest)})
	return r, nil
}

// lockAgain takes the workspace lock once a command's before scripts have run,
// and reads the task again. A script runs outside the lock so that it may use
// the CLI; the copy read before it ran would write over what it recorded.
// Callers repeat the checks that depend on the task.
func lockAgain(c *ctx, t *ws.Task) (*ws.Task, func(), error) {
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, nil, err
	}
	fresh, err := c.w.LoadTask(t.Name)
	if err != nil {
		unlock()
		return nil, nil, err
	}
	return fresh, unlock, nil
}
