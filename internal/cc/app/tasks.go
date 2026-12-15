package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/where"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

func init() {
	register(
		command{name: "task share", usage: "--task TASK", summary: "stop keeping a local task on this machine: commit and share its records", run: taskShare},
		command{name: "task new", usage: "--task MEMBER/SLUG --title TITLE [--builds-on TASK] [--bound-to ENV] [--direct] [--local]", summary: "create the task folder and its intent skeleton (on the person's yes to writing it up)", run: taskNew},
		command{name: "task show", usage: "--task TASK", summary: "the task's intent, questions, plan and stage, with the review offer", run: taskShow},
		command{name: "task list", usage: "[--all] [--archived]", summary: "your open tasks, newest first, each with its stage and what it waits on", run: taskList},
		command{name: "task approve", usage: "--task TASK --text WORDS --proceed plan|execute [--accept-all | --accept N ...] [--share]", summary: "stamp approval in the person's words; refused while a question has no answer", run: taskApprove},
		command{name: "task decide", usage: "--task TASK --text WORDS [--outside ID --done|--waive] [--env ENV]", summary: "record a decision, or settle an Outside the code step", run: taskDecide},
		command{name: "task plan", usage: "--task TASK --spec FILE", summary: "save the plan's parts, needs, paths, Outside the code and Checks; warns of overlaps", run: taskPlan},
		command{name: "task order", usage: "--task TASK", summary: "the parts as waves or a chain", run: taskOrder},
		command{name: "task start", usage: "--task TASK [--size-ok]", summary: "cut each part's branch from the fresh start branch and prepare its working copy", run: taskStart},
		command{name: "task report", usage: "--task TASK --state progress|ready|stopped --text WORDS", summary: "record progress, ready to deliver, or stopped with a problem", run: taskReport},
		command{name: "task where", usage: "--task TASK [--env ENV]", summary: "where the task is in every environment, read from Git and the forge", run: taskWhere},
		command{name: "task drive", usage: "--task TASK [--to MEMBER]", summary: "take over driving a task (or hand it to someone)", run: taskDrive},
		command{name: "task overlaps", usage: "--task TASK", summary: "other open tasks touching the same repositories and paths", run: taskOverlaps},
		command{name: "task claim", usage: "--task TASK [--session ID] [--take-over] [--release]", summary: "mark the task busy in this conversation", run: taskClaim},
		command{name: "task knowledge", usage: "--task TASK", summary: "stamp knowledge.md as checked against the task branch tips now", run: taskKnowledge},
		command{name: "status", summary: "your tasks first, then the team's: who, stage, where, what it touches", run: status},
	)
}

func (c *ctx) loadTask(name string) (*ws.Task, error) {
	if name == "" {
		return nil, usage("--task is required: every call in a conversation carries its task")
	}
	n, err := ws.ParseTaskName(name)
	if err != nil {
		return nil, err
	}
	return c.w.LoadTask(n)
}

// writable checks that this conversation may write the task's records.
func (c *ctx) writable(t *ws.Task) error {
	if t.Archived {
		return fmt.Errorf("%s is archived", t.Name)
	}
	if hold := c.otherClaim(t.Name); hold != nil {
		return fmt.Errorf("%s is busy in another conversation (%s, last active %s); look only, take over with task claim --take-over, or start a new task", t.Name, hold.Host, hold.Last)
	}
	return nil
}

func taskNew(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task new")
	task := fs.String("task", "", "")
	title := fs.String("title", "", "")
	builds := fs.String("builds-on", "", "")
	bound := fs.String("bound-to", "", "")
	direct := fs.Bool("direct", false, "")
	local := fs.Bool("local", false, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *title == "" {
		return nil, usage("--title is required")
	}
	n, err := ws.ParseTaskName(*task)
	if err != nil {
		return nil, err
	}
	me, err := c.w.Active()
	if err != nil {
		return nil, err
	}
	if n.Member != me.ID {
		return nil, fmt.Errorf("a task is named for whoever asks for it; you are %s, so name it %s/%s", me.ID, me.ID, n.Slug)
	}
	if _, err := os.Stat(c.w.TaskDir(n)); err == nil {
		return nil, fmt.Errorf("%s already exists", n)
	}
	if _, err := os.Stat(c.w.Path("tasks", "_archive", n.Member, n.Slug)); err == nil {
		return nil, fmt.Errorf("%s exists in the archive; choose another slug", n)
	}
	if *builds != "" {
		bn, err := ws.ParseTaskName(*builds)
		if err != nil {
			return nil, err
		}
		if _, err := c.w.LoadTask(bn); err != nil {
			return nil, err
		}
	}
	if *bound != "" {
		if _, ok := c.w.Config.Env(*bound); !ok || *bound == ws.Production {
			return nil, fmt.Errorf("--bound-to names a test environment, not %q", *bound)
		}
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	t := &ws.Task{Name: n, Dir: c.w.TaskDir(n)}
	t.Intent = ws.Intent{Task: n.String(), Title: *title, Author: me.ID, Created: c.w.Stamp(), BuildsOn: *builds, BoundTo: *bound, Direct: *direct, Local: *local}
	t.IntentBody = ws.IntentSkeleton(*title)
	if err := t.SaveIntent(); err != nil {
		return nil, err
	}
	t.Log = ws.Log{Task: n.String(), Driver: me.ID}
	if err := t.AddEvent(ws.Event{Kind: "created", At: c.w.Stamp(), By: me.ID}, "created by "+me.ID); err != nil {
		return nil, err
	}
	_ = c.claim(n, false)
	r := &Result{Data: map[string]string{"task": n.String(), "folder": rel(c, t.Dir), "branch": n.Branch()}}
	r.Say("Created %s at %s. Write the intent into intent.md (below the front matter), then show it for review.", n, rel(c, t.Dir))
	if *builds != "" {
		r.Say("It builds on %s: its branch starts from that task's branch, and production stays closed for it until %s is live.", *builds, *builds)
	}
	if *bound != "" {
		r.Say("It starts from %s's branch, so it can reach production only once that %s work does.", *bound, *bound)
	}
	if *local {
		r.Say("It is kept on this machine: its records are not committed or shared until task share. Code branches are still pushed when work is saved online.")
	}
	saveTask(c, r, t, "task: new "+n.String())
	return r, nil
}

func rel(c *ctx, p string) string {
	r, err := filepath.Rel(c.w.Root, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}

// saveTask shares the task's own folder.
func saveTask(c *ctx, r *Result, t *ws.Task, msg string, extra ...string) {
	save(c, r, "The task", msg, append([]string{rel(c, t.Dir)}, extra...))
}

func taskShow(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task show")
	task := fs.String("task", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	t, err := c.loadTask(*task)
	if err != nil {
		return nil, err
	}
	qs := ws.Questions(t.IntentBody)
	stage := where.PreStage(c.w, t)
	data := map[string]any{"task": t.Name.String(), "intent": t.Intent, "questions": qs, "stage": stage, "plan": t.Plan}
	r := &Result{Data: data}
	r.Say("%s: %s", t.Name, t.Intent.Title)
	r.Say("Stage: %s", stage)
	for _, q := range qs {
		line := fmt.Sprintf("  %d. %s", q.N, q.Text)
		if q.Answer != "" {
			line += " — answered: " + q.Answer
		} else if q.Suggested != "" {
			line += " — suggested: " + q.Suggested
		} else {
			line += " — NO SUGGESTION (add one before asking)"
		}
		r.Say("%s", line)
	}
	if t.Plan != nil {
		for _, p := range t.Plan.Parts {
			needs := "none"
			if len(p.Needs) > 0 {
				needs = strings.Join(p.Needs, ", ")
			}
			r.Say("  part %s in %s, needs %s", p.ID, p.Unit, needs)
		}
	}
	if !t.ApprovalCurrent() {
		me, _ := c.w.Active()
		proceed := me.DefaultProceed()
		if t.Plan != nil {
			if big, why := planSize(c, t); big {
				proceed = "plan"
				r.Say("Size: %s, so plan only is suggested.", why)
			}
		}
		share := ""
		if me.Save != nil && !*me.Save {
			share = " and share with the team"
		}
		opts := []Option{
			{Label: "Confirm all suggestions, then plan and do it, saving the work to its own branch online" + share, Covers: "approval, plan.md, commits on the task's own branches pushed online"},
			{Label: "Confirm all suggestions, plan only" + share, Covers: "approval and plan.md; no code change"},
			{Label: "Change something first"},
		}
		sug := 0
		if proceed == "plan" {
			sug = 1
		}
		if t.Intent.Direct {
			opts = []Option{{Label: "Make it as a direct change", Covers: "a task-named branch, no folder"}, {Label: "Write it up as a task instead"}}
			sug = 0
		}
		r.Next = &Next{Offer: "Is this right?", Options: opts, Suggested: sug, Why: "from your plan review setting"}
		if containsMissingSuggestion(qs) {
			r.Next.Why = "every question needs a suggestion before it is asked"
		}
	}
	return r, nil
}

func containsMissingSuggestion(qs []ws.Question) bool {
	for _, q := range qs {
		if q.Answer == "" && q.Suggested == "" {
			return true
		}
	}
	return false
}

// planSize reports when the work is above the size limit, and why.
func planSize(c *ctx, t *ws.Task) (bool, string) {
	if t.Plan == nil {
		return false, ""
	}
	limit := 3
	if c.w.Config.SizeLimit != nil && c.w.Config.SizeLimit.Repositories > 0 {
		limit = c.w.Config.SizeLimit.Repositories
	}
	var why []string
	if n := len(t.Plan.Repos()); n > limit {
		why = append(why, fmt.Sprintf("it spans %d repositories", n))
	}
	if t.Plan.Migration {
		why = append(why, "it includes a data migration")
	}
	for _, o := range t.Plan.Outside {
		if o.Owner == "operations" || o.Owner == "ops" {
			why = append(why, "operations owns a step outside the code")
			break
		}
	}
	return len(why) > 0, strings.Join(why, ", ")
}

func taskApprove(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task approve")
	task := fs.String("task", "", "")
	text := fs.String("text", "", "")
	proceed := fs.String("proceed", "", "")
	all := fs.Bool("accept-all", false, "")
	share := fs.Bool("share", false, "")
	var accept multi
	fs.Var(&accept, "accept", "")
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
	if strings.TrimSpace(*text) == "" {
		return nil, usage("--text is the person's own words of approval")
	}
	if *proceed != "plan" && *proceed != "execute" {
		return nil, usage("--proceed is plan or execute")
	}
	accepted := map[int]bool{}
	for _, a := range accept {
		var n int
		if _, err := fmt.Sscan(a, &n); err != nil {
			return nil, usage("--accept takes question numbers")
		}
		accepted[n] = true
	}
	var acc []int
	for _, q := range ws.Questions(t.IntentBody) {
		if q.Answer != "" {
			continue
		}
		if q.Suggested == "" {
			return nil, fmt.Errorf("question %d has no answer and no suggestion; add a Suggested: line or the answer, then ask again", q.N)
		}
		if !*all && !accepted[q.N] {
			return nil, fmt.Errorf("question %d has no answer; accept its suggestion (--accept %d or --accept-all) or record an answer", q.N, q.N)
		}
		acc = append(acc, q.N)
	}
	if strings.Contains(t.IntentBody, "<!-- One or two sentences") && !strings.Contains(strings.SplitN(strings.SplitN(t.IntentBody, "## Goal", 2)[1]+"\n## ", "\n## ", 2)[0], ".") {
		return nil, errors.New("intent.md still has the empty skeleton; write the goal first")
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
	t.Intent.Approval = &ws.Approval{By: me.ID, Text: *text, At: c.w.Stamp(), Proceed: *proceed, BodyHash: ws.BodyHash(t.IntentBody), Accepted: acc}
	if err := t.SaveIntent(); err != nil {
		return nil, err
	}
	if err := t.AddEvent(ws.Event{Kind: "approved", At: c.w.Stamp(), By: me.ID, Text: *text, State: *proceed}, fmt.Sprintf("approved by %s (%s): %q", me.ID, *proceed, *text)); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("Approved in your words. Next: %s.", map[string]string{"plan": "a plan, then wait for your yes before any code changes", "execute": "a plan, then the work on the task's own branches"}[*proceed])
	if *share && (me.Save == nil || !*me.Save) && !t.Intent.Local {
		res := Save(c.w.Root, me.ID, "task: approve "+t.Name.String(), []string{rel(c, t.Dir)})
		if res.Err != nil {
			r.Say("Not shared: %v", res.Err)
		} else if res.Pushed {
			r.Say("Shared with the team.")
		}
	} else {
		saveTask(c, r, t, "task: approve "+t.Name.String())
	}
	return r, nil
}

func taskDecide(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task decide")
	task := fs.String("task", "", "")
	text := fs.String("text", "", "")
	outside := fs.String("outside", "", "")
	done := fs.Bool("done", false, "")
	waive := fs.Bool("waive", false, "")
	env := fs.String("env", "", "")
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
	if strings.TrimSpace(*text) == "" {
		return nil, usage("--text records what was decided, in the person's words")
	}
	me, err := c.w.Active()
	if err != nil {
		return nil, err
	}
	ev := ws.Event{Kind: "decided", At: c.w.Stamp(), By: me.ID, Text: *text, Env: *env}
	line := fmt.Sprintf("decided by %s: %s", me.ID, *text)
	if *outside != "" {
		if *done == *waive {
			return nil, usage("an Outside the code step is settled with --done or --waive")
		}
		if t.Plan == nil || !hasOutside(t.Plan, *outside) {
			return nil, fmt.Errorf("the plan has no Outside the code step %q", *outside)
		}
		ev.Kind, ev.Item = "outside", *outside
		ev.State = "done"
		if *waive {
			ev.State = "waived"
		}
		line = fmt.Sprintf("outside step %s %s by %s: %s", *outside, ev.State, me.ID, *text)
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := t.AddEvent(ev, line); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("Recorded.")
	saveTask(c, r, t, "task: decide "+t.Name.String())
	return r, nil
}

func hasOutside(p *ws.Plan, id string) bool {
	for _, o := range p.Outside {
		if o.ID == id {
			return true
		}
	}
	return false
}

type planSpec struct {
	Parts     []ws.Part    `yaml:"parts"`
	Outside   []ws.Outside `yaml:"outside"`
	Checks    []ws.Check   `yaml:"checks"`
	Migration bool         `yaml:"migration"`
}

func taskPlan(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task plan")
	task := fs.String("task", "", "")
	spec := fs.String("spec", "", "")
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
		return nil, usage("--spec names a YAML file with parts, outside, checks and migration")
	}
	data, err := os.ReadFile(*spec)
	if err != nil {
		return nil, err
	}
	var s planSpec
	if err := yaml.NewDecoder(bytes.NewReader(data), yaml.DisallowUnknownField()).Decode(&s); err != nil {
		return nil, fmt.Errorf("plan spec: %w", err)
	}
	if len(s.Parts) == 0 {
		return nil, errors.New("a plan needs at least one part")
	}
	ids := map[string]bool{}
	for _, p := range s.Parts {
		if err := ws.ValidID("part", p.ID); err != nil {
			return nil, err
		}
		if ids[p.ID] {
			return nil, fmt.Errorf("part %s is named twice", p.ID)
		}
		ids[p.ID] = true
		u := ws.ParseUnit(p.Unit)
		repo, ok := c.w.Config.Repositories[u.Repo]
		if !ok {
			return nil, fmt.Errorf("part %s names unknown repository %q", p.ID, u.Repo)
		}
		if u.Service != "" {
			if _, ok := repo.Services[u.Service]; !ok {
				return nil, fmt.Errorf("part %s names unknown service %q", p.ID, p.Unit)
			}
		} else if len(repo.Services) > 0 {
			return nil, fmt.Errorf("part %s: %s has services; name one as %s/<service>", p.ID, u.Repo, u.Repo)
		}
	}
	for _, p := range s.Parts {
		for _, n := range p.Needs {
			if !ids[n] {
				return nil, fmt.Errorf("part %s needs unknown part %q", p.ID, n)
			}
		}
	}
	if _, err := waves(s.Parts); err != nil {
		return nil, err
	}
	for _, o := range s.Outside {
		if o.ID == "" || o.What == "" || o.Owner == "" {
			return nil, errors.New("each Outside the code step needs id, what and owner")
		}
		for _, e := range o.Envs {
			if _, ok := c.w.Config.Env(e); !ok {
				return nil, fmt.Errorf("outside step %s names unknown environment %q", o.ID, e)
			}
		}
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if t.Plan == nil {
		t.PlanBody = ws.PlanSkeleton(t.Intent.Title)
	}
	t.Plan = &ws.Plan{Task: t.Name.String(), Parts: s.Parts, Outside: s.Outside, Checks: s.Checks, Migration: s.Migration}
	if err := t.SavePlan(); err != nil {
		return nil, err
	}
	if err := t.AddEvent(ws.Event{Kind: "planned", At: c.w.Stamp()}, fmt.Sprintf("plan saved with %d part(s)", len(s.Parts))); err != nil {
		return nil, err
	}
	r := &Result{}
	w, _ := waves(s.Parts)
	r.Say("Plan saved: %d part(s). %s", len(s.Parts), shape(w))
	if big, why := planSize(c, t); big {
		r.Say("Size: %s. Execution waits for a yes.", why)
	}
	ov := overlaps(c, t)
	r.Data = map[string]any{"waves": w, "overlaps": ov}
	saveTask(c, r, t, "task: plan "+t.Name.String())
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
		r.Next = &Next{Offer: "The plan is ready for review. Start once you are happy with it?", Options: []Option{{Label: "Yes, start", Covers: "commits on the task's own branches, pushed online"}, {Label: "Not yet"}}, Suggested: 1, Why: "you chose plan only"}
	}
	return r, nil
}

// waves groups parts into rounds that can run together.
func waves(parts []ws.Part) ([][]string, error) {
	done := map[string]bool{}
	var res [][]string
	for len(done) < len(parts) {
		var wave []string
		for _, p := range parts {
			if done[p.ID] {
				continue
			}
			ready := true
			for _, n := range p.Needs {
				if !done[n] {
					ready = false
				}
			}
			if ready {
				wave = append(wave, p.ID)
			}
		}
		if len(wave) == 0 {
			return nil, errors.New("the parts' needs form a cycle")
		}
		for _, id := range wave {
			done[id] = true
		}
		res = append(res, wave)
	}
	return res, nil
}

func shape(w [][]string) string {
	if len(w) == 1 && len(w[0]) == 1 {
		return "One part."
	}
	if len(w) == 1 {
		return fmt.Sprintf("All %d parts run at the same time.", len(w[0]))
	}
	var parts []string
	for i, wave := range w {
		parts = append(parts, fmt.Sprintf("round %d: %s", i+1, strings.Join(wave, " and ")))
	}
	return "They run in order — " + strings.Join(parts, "; ") + "."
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
	if t.Plan == nil {
		return nil, errors.New("the task has no plan yet")
	}
	w, err := waves(t.Plan.Parts)
	if err != nil {
		return nil, err
	}
	r := &Result{Data: w}
	r.Say("%s", shape(w))
	return r, nil
}

// Overlap is another open task touching the same code.
type Overlap struct {
	Task   string   `json:"task"`
	Who    string   `json:"who"`
	Shared []string `json:"shared"`
}

func overlaps(c *ctx, t *ws.Task) []Overlap {
	if t.Plan == nil {
		return nil
	}
	names, _ := c.w.ListTasks(false)
	var res []Overlap
	for _, n := range names {
		if n == t.Name {
			continue
		}
		o, err := c.w.LoadTask(n)
		if err != nil || o.Plan == nil || o.Closed() || o.Cancelled() {
			continue
		}
		var shared []string
		for _, a := range t.Plan.Parts {
			for _, b := range o.Plan.Parts {
				if ws.ParseUnit(a.Unit).Repo != ws.ParseUnit(b.Unit).Repo {
					continue
				}
				if s := pathOverlap(a.Paths, b.Paths); s != "" {
					shared = append(shared, ws.ParseUnit(a.Unit).Repo+":"+s)
				}
			}
		}
		if len(shared) > 0 {
			sort.Strings(shared)
			res = append(res, Overlap{Task: n.String(), Who: o.Log.Driver, Shared: dedupe(shared)})
		}
	}
	return res
}

// pathOverlap returns a shared path prefix, or "" when two path lists cannot
// touch the same file. No paths means the whole repository.
func pathOverlap(a, b []string) string {
	if len(a) == 0 || len(b) == 0 {
		return "the whole repository"
	}
	for _, x := range a {
		for _, y := range b {
			px, py := globPrefix(x), globPrefix(y)
			if strings.HasPrefix(px, py) || strings.HasPrefix(py, px) {
				if len(px) > len(py) {
					return px
				}
				return py
			}
		}
	}
	return ""
}

func globPrefix(p string) string {
	if i := strings.IndexAny(p, "*?["); i >= 0 {
		p = p[:i]
	}
	return path.Clean("/" + p)[1:] + "/"
}

func dedupe(s []string) []string {
	var res []string
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			res = append(res, v)
		}
	}
	return res
}

func taskOverlaps(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task overlaps")
	task := fs.String("task", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	t, err := c.loadTask(*task)
	if err != nil {
		return nil, err
	}
	ov := overlaps(c, t)
	r := &Result{Data: ov}
	if len(ov) == 0 {
		r.Say("No other open task touches the same code.")
	}
	for _, o := range ov {
		r.Say("%s (%s): %s", o.Task, o.Who, strings.Join(o.Shared, ", "))
	}
	return r, nil
}

// Prepared is one part's branch and working copy.
type Prepared struct {
	Part     string `json:"part"`
	Unit     string `json:"unit"`
	Repo     string `json:"repo_path"`
	Branch   string `json:"branch"`
	Start    string `json:"start"`
	Worktree string `json:"worktree"`
	Wave     int    `json:"wave"`
}

func taskStart(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task start")
	task := fs.String("task", "", "")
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
	if !t.ApprovalCurrent() {
		return nil, errors.New("the intent is not approved, or changed since approval")
	}
	if t.Plan == nil || len(t.Plan.Parts) == 0 {
		return nil, errors.New("start needs a plan.md with at least one part")
	}
	if big, why := planSize(c, t); big && !*sizeOK {
		return nil, fmt.Errorf("the work is above the size limit (%s); start only after the person's yes, with --size-ok", why)
	}
	if t.Cancelled() || t.Closed() {
		return nil, fmt.Errorf("%s is closed", t.Name)
	}
	w, err := waves(t.Plan.Parts)
	if err != nil {
		return nil, err
	}
	waveOf := map[string]int{}
	for i, wave := range w {
		for _, id := range wave {
			waveOf[id] = i + 1
		}
	}
	// Parts of one repository that do not depend on each other run on part
	// branches; dependent ones stack on the task branch.
	byRepo := map[string][]ws.Part{}
	for _, p := range t.Plan.Parts {
		repo := ws.ParseUnit(p.Unit).Repo
		byRepo[repo] = append(byRepo[repo], p)
	}
	var prepared []Prepared
	var predecessor *ws.Task
	if t.Intent.BuildsOn != "" {
		bn, _ := ws.ParseTaskName(t.Intent.BuildsOn)
		predecessor, _ = c.w.LoadTask(bn)
	}
	for _, repo := range keys(byRepo) {
		dir := c.w.RepoPath(repo)
		if dir == "" {
			return nil, fmt.Errorf("%s is not checked out on this machine; clone it with repo clone --id %s", repo, repo)
		}
		if gitx.HasOrigin(dir) {
			if err := gitx.Fetch(dir); err != nil {
				return nil, fmt.Errorf("fetching %s: %v", repo, err)
			}
		}
		parts := byRepo[repo]
		independent := len(parts) > 1 && !chained(parts)
		for _, p := range parts {
			u := ws.ParseUnit(p.Unit)
			startBranch := c.w.Config.StartBranch(u)
			if t.Intent.BoundTo != "" {
				if tg, ok := c.w.Config.Resolve(t.Intent.BoundTo, u); ok {
					startBranch = tg.Branch
				}
			}
			startRef := gitx.BranchRef(dir, startBranch)
			if predecessor != nil {
				if ref := gitx.BranchRef(dir, predecessor.Name.Branch()); ref != "" {
					startRef, startBranch = ref, predecessor.Name.Branch()
				}
			}
			if startRef == "" {
				return nil, fmt.Errorf("%s has no branch %s to start from", repo, startBranch)
			}
			branch := t.Name.Branch()
			wt := c.w.Path(".worktrees", t.Name.Member, t.Name.Slug, repo)
			if independent {
				branch = t.Name.PartBranch(p.ID)
				wt += "--" + p.ID
			}
			if p.Branch != "" {
				branch = p.Branch
			}
			if err := ensureWorktree(dir, wt, branch, startRef); err != nil {
				return nil, err
			}
			prepared = append(prepared, Prepared{Part: p.ID, Unit: p.Unit, Repo: dir, Branch: branch, Start: startBranch, Worktree: wt, Wave: waveOf[p.ID]})
		}
		if independent {
			// The task branch exists too, for the parts to merge back into.
			startRef := prepared[len(prepared)-1].Start
			if gitx.BranchRef(dir, t.Name.Branch()) == "" {
				if _, err := gitx.Run(dir, "branch", t.Name.Branch(), gitx.BranchRef(dir, startRef)); err != nil {
					return nil, err
				}
			}
		}
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := t.AddEvent(ws.Event{Kind: "started", At: c.w.Stamp()}, "started"); err != nil {
		return nil, err
	}
	r := &Result{Data: prepared}
	r.Say("Started. %s", shape(w))
	for _, p := range prepared {
		r.Say("  %s: branch %s from %s, working copy %s", p.Part, p.Branch, p.Start, rel(c, p.Worktree))
	}
	r.Say("Every commit carries the trailer \"Task: %s\". Nothing is reset, stashed or discarded.", t.Name)
	if c.w.Config.KeepWork == "local" {
		r.Say("This workspace keeps work on this machine until delivery: commit without pushing.")
	} else {
		r.Say("Push each branch after committing, so the work survives a fresh session.")
	}
	saveTask(c, r, t, "task: start "+t.Name.String())
	return r, nil
}

func chained(parts []ws.Part) bool {
	ids := map[string]bool{}
	for _, p := range parts {
		ids[p.ID] = true
	}
	for _, p := range parts {
		for _, n := range p.Needs {
			if ids[n] {
				return true
			}
		}
	}
	return false
}

func ensureWorktree(repo, wt, branch, startRef string) error {
	if _, err := os.Stat(wt); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(wt), 0o755); err != nil {
		return err
	}
	if ref := gitx.BranchRef(repo, branch); ref != "" {
		if gitx.Resolve(repo, "refs/heads/"+branch) == "" {
			_, err := gitx.Run(repo, "worktree", "add", "--quiet", "--track", "-b", branch, wt, ref)
			return err
		}
		_, err := gitx.Run(repo, "worktree", "add", "--quiet", wt, branch)
		return err
	}
	_, err := gitx.Run(repo, "worktree", "add", "--quiet", "--no-track", "-b", branch, wt, startRef)
	return err
}

func taskReport(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task report")
	task := fs.String("task", "", "")
	state := fs.String("state", "", "")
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
	switch *state {
	case "progress", "ready", "stopped":
	default:
		return nil, usage("--state is progress, ready or stopped")
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := t.AddEvent(ws.Event{Kind: "report", At: c.w.Stamp(), State: *state, Text: *text}, *state+": "+*text); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("Recorded.")
	if *state == "ready" {
		res, err := deliveryOffer(c, t)
		if err == nil {
			r.Lines = append(r.Lines, res.Lines...)
			r.Next = res.Next
			r.Data = res.Data
		}
	}
	saveTask(c, r, t, "task: report "+t.Name.String())
	return r, nil
}

func taskWhere(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task where")
	task := fs.String("task", "", "")
	env := fs.String("env", "", "")
	pending := fs.Bool("pending", false, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	_ = pending
	t, err := c.loadTask(*task)
	if err != nil {
		return nil, err
	}
	rd := c.reader()
	a := rd.Task(t)
	if *env != "" {
		var keep []where.EnvAnswer
		for _, e := range a.Envs {
			if e.Env == *env {
				keep = append(keep, e)
			}
		}
		if keep == nil {
			return nil, fmt.Errorf("no environment %q", *env)
		}
		a.Envs = keep
	}
	r := &Result{}
	r.Say("%s: %s", t.Intent.Title, a.Stage)
	for _, e := range a.Envs {
		r.Say("%s: %s", e.Env, e.Summary)
		for _, cell := range e.Cells {
			line := fmt.Sprintf("  %s: %s — %s", cell.Unit, cell.State, cell.Evidence)
			if cell.Stale != nil {
				line += fmt.Sprintf("; %s confirmed an earlier build (%d commit(s) added since)", cell.Stale.By, cell.Stale.Added)
			}
			if cell.Comments > 0 {
				line += fmt.Sprintf("; %d unresolved review comment(s)", cell.Comments)
			}
			for _, m := range cell.Missing {
				line += "; missing " + m
			}
			r.Say("%s", line)
		}
	}
	offer, err := deliveryOfferFrom(c, t, a)
	data := map[string]any{"where": a}
	if err == nil && offer != nil {
		data["delivery"] = offer.Data
		r.Lines = append(r.Lines, offer.Lines...)
		r.Next = offer.Next
	}
	if r.Next == nil && !t.Closed() && !t.Cancelled() {
		for _, e := range a.Envs {
			if e.Env != ws.Production && allAtLeast(e, where.Merged) && !allAtLeast(e, where.Confirmed) && !anyState(e, where.DeployFail) {
				r.Next = doesItWork(c, t, e.Env)
				break
			}
		}
	}
	r.Data = data
	return r, nil
}

func (c *ctx) reader() *where.Reader {
	return &where.Reader{W: c.w, Forge: c.fc, Offline: c.offline, Fetch: !c.offline}
}

func taskDrive(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task drive")
	task := fs.String("task", "", "")
	to := fs.String("to", "", "")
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
	next := me.ID
	if *to != "" {
		m, err := c.w.Member(*to)
		if err != nil {
			return nil, err
		}
		next = m.ID
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	prev := t.Log.Driver
	r := &Result{}
	if prev != "" && prev != next && prev == me.ID {
		r.Say("Before handing over, push every commit of %s so %s sees them.", t.Name, next)
	}
	t.Log.Driver = next
	if err := t.AddEvent(ws.Event{Kind: "driver", At: c.w.Stamp(), By: me.ID, Text: next}, fmt.Sprintf("driver: %s -> %s", prev, next)); err != nil {
		return nil, err
	}
	r.Say("%s now drives %s.", next, t.Name)
	saveTask(c, r, t, "task: drive "+t.Name.String())
	return r, nil
}

func taskKnowledge(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task knowledge")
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
	if t.Knowledge == nil {
		return nil, errors.New("the task has no knowledge.md; write it first (one section per production note it changes, plus Added and Removed)")
	}
	tips := taskTips(c, t)
	if len(tips) == 0 {
		return nil, errors.New("the task has no branch yet to check knowledge.md against")
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	t.Knowledge.Task = t.Name.String()
	t.Knowledge.CheckedAgainst = tips
	if err := t.SaveKnowledge(); err != nil {
		return nil, err
	}
	r := &Result{Data: tips}
	r.Say("knowledge.md is checked against the current task branch tips.")
	saveTask(c, r, t, "task: knowledge "+t.Name.String())
	return r, nil
}

// taskTips are the current task branch tips per unit.
func taskTips(c *ctx, t *ws.Task) map[string]string {
	tips := map[string]string{}
	if t.Plan == nil {
		return tips
	}
	for _, u := range t.Plan.Units() {
		dir := c.w.RepoPath(u.Repo)
		if dir == "" {
			continue
		}
		if tip := gitx.BranchTip(dir, t.Name.Branch()); tip != "" {
			tips[u.String()] = tip
		}
	}
	return tips
}

func taskList(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task list")
	all := fs.Bool("all", false, "")
	archived := fs.Bool("archived", false, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if r := (&Result{}); !*all && noMember(c, r) {
		return r, nil
	}
	me, _ := c.w.Active()
	names, err := c.w.ListTasks(*archived)
	if err != nil {
		return nil, err
	}
	type row struct {
		Task    string `json:"task"`
		Title   string `json:"title"`
		Stage   string `json:"stage"`
		Waits   string `json:"waits_on"`
		Created string `json:"created"`
		Local   bool   `json:"kept_local,omitempty"`
	}
	var rows []row
	for _, n := range names {
		if !*all && n.Member != me.ID {
			continue
		}
		t, err := c.w.LoadTask(n)
		if err != nil {
			continue
		}
		if !*archived && (t.Closed() || t.Cancelled()) {
			continue
		}
		st := where.PreStage(c.w, t)
		rows = append(rows, row{Task: n.String(), Title: t.Intent.Title, Stage: st, Waits: waitsOn(st), Created: t.Intent.Created, Local: t.Intent.Local})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Created > rows[j].Created })
	r := &Result{Data: rows}
	if len(rows) == 0 {
		r.Say("No open tasks.")
	}
	for _, x := range rows {
		line := fmt.Sprintf("%s (%s): %s, waiting on %s", x.Title, x.Task, x.Stage, x.Waits)
		if x.Local {
			line += "; kept local"
		}
		r.Say("%s", line)
	}
	if len(rows) > 0 {
		r.Next = &Next{Offer: "Continue with one of these, or start something new?", Options: []Option{{Label: "Continue " + rows[0].Title}, {Label: "Start something new"}}}
	}
	return r, nil
}

func waitsOn(stage string) string {
	switch {
	case strings.Contains(stage, "review"):
		return "your review of the write-up"
	case stage == "approved":
		return "the plan"
	case stage == "planned":
		return "your yes to start"
	case stage == "working":
		return "the work in progress"
	case strings.Contains(stage, "problem"):
		return "your choice on the problem"
	case stage == "ready to deliver":
		return "where to deliver it"
	}
	return "nothing"
}

func status(c *ctx, args []string) (*Result, error) {
	fs := c.flags("status")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	me, _ := c.w.Active()
	names, err := c.w.ListTasks(false)
	if err != nil {
		return nil, err
	}
	type row struct {
		Task    string   `json:"task"`
		Who     string   `json:"who"`
		Stage   string   `json:"stage"`
		Touches []string `json:"touches"`
		Mine    bool     `json:"mine"`
		Local   bool     `json:"kept_local,omitempty"`
	}
	var mine, team []row
	for _, n := range names {
		t, err := c.w.LoadTask(n)
		if err != nil || t.Closed() || t.Cancelled() {
			continue
		}
		var touches []string
		if t.Plan != nil {
			for _, u := range t.Plan.Units() {
				touches = append(touches, u.String())
			}
		}
		x := row{Task: n.String(), Who: t.Log.Driver, Stage: where.PreStage(c.w, t), Touches: touches, Mine: me.ID != "" && n.Member == me.ID, Local: t.Intent.Local}
		if x.Local {
			x.Stage += ", kept local"
		}
		if x.Mine {
			mine = append(mine, x)
		} else {
			team = append(team, x)
		}
	}
	r := &Result{Data: append(mine, team...)}
	if me.ID == "" {
		r.Say("Workspace %s (schema %d).", c.w.Config.Name, c.w.Config.Version)
		noMember(c, r)
	} else {
		r.Say("Workspace %s (schema %d), you are %s.", c.w.Config.Name, c.w.Config.Version, me.ID)
		r.Say("Your tasks:")
		if len(mine) == 0 {
			r.Say("  none open")
		}
		for _, x := range mine {
			r.Say("  %s: %s; touches %s", x.Task, x.Stage, strings.Join(x.Touches, ", "))
		}
	}
	r.Say("The team's:")
	if len(team) == 0 {
		r.Say("  none open")
	}
	for _, x := range team {
		r.Say("  %s (%s): %s; touches %s", x.Task, x.Who, x.Stage, strings.Join(x.Touches, ", "))
	}
	return r, nil
}

// Claim is .local/claims/<member>--<slug>.yaml.
type Claim struct {
	Session string `yaml:"session"`
	Host    string `yaml:"host"`
	PID     int    `yaml:"pid"`
	Last    string `yaml:"last"`
}

const claimTTL = 2 * time.Hour

// hostSessionVars are the conversation ids agent hosts export to the
// commands they run, after CC_SESSION, which anyone may set.
var hostSessionVars = []string{"CLAUDE_CODE_SESSION_ID"}

// session names the conversation a command runs in. Every command an agent
// runs is a new process, so a process id would make each call look like a
// new conversation; without an id from the host, this machine counts as one
// conversation.
func (c *ctx) session() string {
	if s := c.Getenv("CC_SESSION"); s != "" {
		return s
	}
	for _, v := range hostSessionVars {
		if s := c.Getenv(v); s != "" {
			return v + ":" + s
		}
	}
	host, _ := os.Hostname()
	return machineSession + host
}

const machineSession = "machine:"

// sessionGuessed reports whether this conversation has no id from its host.
func (c *ctx) sessionGuessed() bool { return strings.HasPrefix(c.session(), machineSession) }

func (c *ctx) claimPath(n ws.TaskName) string {
	return c.w.Path(".local", "claims", n.Member+"--"+n.Slug+".yaml")
}

func (c *ctx) readClaim(n ws.TaskName) *Claim {
	data, err := os.ReadFile(c.claimPath(n))
	if err != nil {
		return nil
	}
	var cl Claim
	if yaml.Unmarshal(data, &cl) != nil {
		return nil
	}
	return &cl
}

// otherClaim returns a live claim held by another conversation.
func (c *ctx) otherClaim(n ws.TaskName) *Claim {
	cl := c.readClaim(n)
	if cl == nil || cl.Session == c.session() {
		return nil
	}
	last, err := time.Parse(time.RFC3339, cl.Last)
	if err != nil || c.Now().Sub(last) > claimTTL {
		return nil
	}
	return cl
}

func (c *ctx) claim(n ws.TaskName, takeOver bool) error {
	if other := c.otherClaim(n); other != nil && !takeOver {
		return fmt.Errorf("%s is busy in another conversation on %s since %s", n, other.Host, other.Last)
	}
	host, _ := os.Hostname()
	data, _ := yaml.Marshal(Claim{Session: c.session(), Host: host, PID: os.Getpid(), Last: c.w.Stamp()})
	return ws.WriteFile(c.claimPath(n), data)
}

func taskClaim(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task claim")
	task := fs.String("task", "", "")
	sess := fs.String("session", "", "")
	take := fs.Bool("take-over", false, "")
	release := fs.Bool("release", false, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	n, err := ws.ParseTaskName(*task)
	if err != nil {
		return nil, err
	}
	if *sess != "" {
		c.Getenv = func(k string) string {
			if k == "CC_SESSION" {
				return *sess
			}
			return os.Getenv(k)
		}
	}
	r := &Result{}
	if *release {
		if cl := c.readClaim(n); cl != nil && cl.Session == c.session() {
			_ = os.Remove(c.claimPath(n))
		}
		r.Say("Released.")
		return r, nil
	}
	if other := c.otherClaim(n); other != nil && !*take {
		last, _ := time.Parse(time.RFC3339, other.Last)
		quiet := c.Now().Sub(last)
		sug := 0
		if quiet > time.Hour {
			sug = 1
		}
		r.Say("%s is busy in another conversation (%s, last active %s).", n, other.Host, other.Last)
		r.Next = &Next{Offer: "What would you like to do?", Options: []Option{{Label: "Look only"}, {Label: "Take over", Covers: "task claim --take-over"}, {Label: "Start a new task"}}, Suggested: sug, Why: "take over is suggested after an hour of quiet"}
		return r, nil
	}
	if err := c.claim(n, *take); err != nil {
		return nil, err
	}
	r.Say("%s is bound to this conversation.", n)
	if c.sessionGuessed() {
		r.Say("This host gives commands no conversation id, so every conversation on this machine counts as one; set CC_SESSION in each conversation to tell them apart.")
	}
	return r, nil
}

func taskShare(c *ctx, args []string) (*Result, error) {
	fs := c.flags("task share")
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
	r := &Result{}
	if !t.Intent.Local {
		r.Say("%s is not kept local; its records are shared as usual.", t.Name)
		return r, nil
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	t.Intent.Local = false
	if err := t.SaveIntent(); err != nil {
		return nil, err
	}
	me, _ := c.w.Active()
	if err := t.AddEvent(ws.Event{Kind: "shared", At: c.w.Stamp(), By: me.ID}, "no longer kept local"); err != nil {
		return nil, err
	}
	extra := []string{}
	for _, env := range c.w.Config.TestEnvs() {
		if p := diffPath(c, env.Name, t.Name); fileExists(p) {
			extra = append(extra, rel(c, p))
		}
	}
	r.Say("%s is no longer kept local.", t.Name)
	saveTask(c, r, t, "task: share "+t.Name.String(), extra...)
	return r, nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
