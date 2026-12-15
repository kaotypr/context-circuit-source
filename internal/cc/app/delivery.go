package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/where"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

func init() {
	register(
		command{name: "task deliver", usage: "--task TASK --env ENV", summary: "record the person's choice of environment and list the requests to open (one per repository)", run: taskDeliver},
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
}

func deliveryOffer(c *ctx, t *ws.Task) (*Result, error) {
	a := c.reader().Task(t)
	return deliveryOfferFrom(c, t, a)
}

// deliveryOfferFrom lists every environment as open or closed with the
// reason, and suggests the next test environment. Production is never
// suggested after a test environment: it opens, and waits to be asked.
func deliveryOfferFrom(c *ctx, t *ws.Task, a where.Answer) (*Result, error) {
	if t.Plan == nil || t.Closed() || t.Cancelled() {
		return nil, nil
	}
	me, _ := c.w.Active()
	offers := envOffers(c, t, a, me)
	r := &Result{Data: offers}
	var open []EnvOffer
	for _, o := range offers {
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
		if o.Env == ws.Production {
			covers += ", and the knowledge fold once it is live"
		}
		n.Options = append(n.Options, Option{Label: label, Covers: covers})
		if sug < 0 && o.Env != ws.Production {
			sug = len(n.Options) - 1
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
	} else {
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
		reason := closedReason(c, t, env, cells, prod, tips, me)
		if reason == "" {
			o.Open = true
		}
		o.Reason = reason
		res = append(res, o)
	}
	return res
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
	if owed := outsideOwed(t, env.Name); len(owed) > 0 {
		return "steps outside the code are owed: " + strings.Join(owed, ", ")
	}
	if t.Knowledge != nil && len(t.Knowledge.CheckedAgainst) > 0 && !sameMap(t.Knowledge.CheckedAgainst, tips) {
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
		for _, u := range t.Plan.Units() {
			dir := c.w.RepoPath(u.Repo)
			pt, ok1 := c.w.Config.Resolve(ws.Production, u)
			bt, ok2 := c.w.Config.Resolve(t.Intent.BoundTo, u)
			if dir == "" || !ok1 || !ok2 {
				continue
			}
			tip := tips[u.String()]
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
		if c.State == where.Older || (c.Tip != "" && tips[c.Unit] != c.Tip) {
			return false
		}
	}
	return true
}

func sameMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// outsideOwed lists the plan's Outside the code steps not settled for env.
// Production shows its own items again: a step settled for a test
// environment is still owed in production.
func outsideOwed(t *ws.Task, env string) []string {
	if t.Plan == nil {
		return nil
	}
	var owed []string
	for _, o := range t.Plan.Outside {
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
	for _, o := range envOffers(c, t, a, me) {
		if o.Env == env.Name && !o.Open {
			return nil, fmt.Errorf("%s is closed: %s", env.Name, o.Reason)
		}
	}
	w, _ := waves(t.Plan.Parts)
	order := map[string]int{}
	for i, wave := range w {
		for _, id := range wave {
			order[id] = i + 1
		}
	}
	var reqs []Request
	seen := map[string]bool{}
	for _, p := range t.Plan.Parts {
		u := ws.ParseUnit(p.Unit)
		tg, _ := c.w.Config.Resolve(env.Name, u)
		key := u.Repo + "->" + tg.Branch
		if seen[key] {
			continue
		}
		seen[key] = true
		source := t.Name.Branch()
		dir := c.w.RepoPath(u.Repo)
		if env.Name != ws.Production && dir != "" && gitx.BranchRef(dir, t.Name.EnvBranch(env.Name)) != "" {
			source = t.Name.EnvBranch(env.Name)
		}
		merge := "a teammate merges"
		if env.Name == ws.Production {
			merge = "a person merges; the agent never merges production"
		} else if env.Merge == "agent" {
			merge = "the agent merges once the pipeline passes"
		}
		body := requestBody(t)
		reqs = append(reqs, Request{Repo: u.Repo, Unit: u.String(), Source: source, Target: tg.Branch, Title: t.Intent.Title, Body: body, Order: order[p.ID], Merge: merge})
	}
	sort.SliceStable(reqs, func(i, j int) bool { return reqs[i].Order < reqs[j].Order })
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
	if len(w) > 1 {
		r.Say("Merge in this order, because later parts need earlier ones.")
	}
	r.Say("Say \"in review\" while a request is open, \"delivered\" only when it is running, and \"checked\" only when confirmed.")
	saveTask(c, r, t, "task: deliver "+t.Name.String()+" to "+env.Name)
	return r, nil
}

// requestBody is a request's description, written out from the task's own
// text: reviewers may have no access to the workspace's records.
func requestBody(t *ws.Task) string {
	var b strings.Builder
	b.WriteString(t.Intent.Title + "\n")
	if s := mdSection(t.IntentBody, "Goal"); s != "" {
		b.WriteString("\n## Goal\n\n" + s + "\n")
	}
	if s := mdSection(t.IntentBody, "Success criteria"); s != "" {
		b.WriteString("\n## Success criteria\n\n" + s + "\n")
	}
	var checks []string
	if t.Plan != nil {
		for _, ch := range t.Plan.Checks {
			checks = append(checks, fmt.Sprintf("- %s: `%s`", ch.ID, ch.Run))
		}
	}
	if s := mdSection(t.PlanBody, "Checks"); s != "" {
		checks = append(checks, s)
	}
	if len(checks) > 0 {
		b.WriteString("\n## Checks\n\n" + strings.Join(checks, "\n") + "\n")
	}
	b.WriteString("\nTask: " + t.Name.String() + "\n")
	return b.String()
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
		if !sameMap(proof.Tips, tips) {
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
				return fmt.Errorf("%s: the deploy job %s failed, so what was tried is not this change", cell.Unit, cell.Job)
			case where.Rank(cell.State) < where.Rank(where.Merged) && cell.State != where.Older:
				return fmt.Errorf("%s is %s in %s; it can be %s once it is there", cell.Unit, cell.State, env, what)
			case cell.State == where.Older:
				return fmt.Errorf("%s holds an earlier version in %s; deliver the latest first", cell.Unit, env)
			}
		}
	}
	return nil
}

// doesItWork is the one question with no suggested answer. Where the agent
// recorded its own test for these commits, the person may accept it.
func doesItWork(c *ctx, t *ws.Task, env string) *Next {
	n := &Next{Offer: "Does it work?", NoSuggestion: true, Options: []Option{{Label: "Tell me what you saw", Covers: "task confirm --text WHAT-YOU-SAW"}}}
	if ev := t.Log.Last("evidence", env); ev != nil && sameMap(ev.Tips, taskTips(c, t)) {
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
	body := t.KnowledgeBody
	if t.Knowledge == nil {
		body = "Changes not declared: this task has no knowledge.md.\n"
	}
	header := fmt.Sprintf("---\ntask: %s\ntitle: %q\nauthor: %s\nenv: %s\nlanded: %s\n---\n", t.Name, t.Intent.Title, t.Intent.Author, *envName, c.w.Stamp())
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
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
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	paths := []string{rel(c, t.Dir)}
	for _, env := range c.w.Config.TestEnvs() {
		p := diffPath(c, env.Name, t.Name)
		if _, err := os.Stat(p); err == nil {
			if err := os.Remove(p); err != nil {
				return nil, err
			}
			paths = append(paths, rel(c, p))
		}
	}
	stamped := 0
	for _, n := range notes {
		full := c.w.Path(n)
		if !strings.HasPrefix(filepath.ToSlash(n), "knowledge/production/") {
			return nil, fmt.Errorf("%s is not a production note", n)
		}
		if err := stampNote(c, full, t); err != nil {
			return nil, err
		}
		paths = append(paths, n)
		stamped++
	}
	t.Log.CompletedAt = c.w.Stamp()
	if err := t.AddEvent(ws.Event{Kind: "folded", At: t.Log.CompletedAt}, fmt.Sprintf("folded into %d production note(s)", stamped)); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("Folded %s into the production notes in one commit; every difference copy is gone.", t.Name)
	if c.w.Config.ProductionKnowledge == "request" {
		r.Say("This workspace reviews folds: the fold goes on branch cc-fold/%s for a workspace request instead of main.", t.Name)
		if res := saveOnBranch(c, "cc-fold/"+t.Name.String(), "knowledge: fold "+t.Name.String(), paths); res != nil {
			r.Say("%v", res)
		}
	} else {
		save(c, r, "The fold", "knowledge: fold "+t.Name.String(), paths)
	}
	return r, nil
}

// stampNote records the production commit each touched note was confirmed
// against, in its header.
func stampNote(c *ctx, path string, t *ws.Task) error {
	d, err := ws.ReadDoc(path)
	if err != nil {
		return err
	}
	var head map[string]any
	_ = d.Decode(&head)
	if head == nil {
		head = map[string]any{}
	}
	confirmed := map[string]string{}
	if t.Plan != nil {
		for _, u := range t.Plan.Units() {
			dir := c.w.RepoPath(u.Repo)
			pt, ok := c.w.Config.Resolve(ws.Production, u)
			if dir == "" || !ok {
				continue
			}
			if ref := gitx.BranchRef(dir, pt.Branch); ref != "" {
				confirmed[u.Repo] = gitx.Resolve(dir, ref)
			}
		}
	}
	head["confirmed"] = confirmed
	data, err := ws.Encode(head, d.Body)
	if err != nil {
		return err
	}
	return ws.WriteFile(path, data)
}

func saveOnBranch(c *ctx, branch, msg string, paths []string) error {
	root := c.w.Root
	if !gitx.IsRepo(root) {
		return nil
	}
	cur := gitx.CurrentBranch(root)
	if _, err := gitx.Run(root, "switch", "--quiet", "-c", branch); err != nil {
		return err
	}
	res := Save(root, c.w.Local.Member, msg, paths)
	if cur != "" {
		_, _ = gitx.Run(root, "switch", "--quiet", cur)
	}
	return res.Err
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
		for _, cell := range e.Cells {
			if e.Env == ws.Production && where.Rank(cell.State) >= where.Rank(where.Merged) {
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
	live := false
	for _, e := range a.Envs {
		if e.Env != ws.Production {
			continue
		}
		for _, cell := range e.Cells {
			if where.Rank(cell.State) >= where.Rank(where.Merged) {
				live = true
				commits = append(commits, cell.Unit+"@"+cell.Point)
			}
		}
	}
	if !live {
		return nil, fmt.Errorf("%s is not in production; cancel it instead", t.Name)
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
	inProd := false
	for _, e := range a.Envs {
		if e.Env == ws.Production && allAtLeast(e, where.Merged) {
			inProd = true
		}
	}
	if kind == "closed" && !inProd && !t.Cancelled() {
		return nil, errors.New("only a task live in production is closed; drop or cancel this one instead")
	}
	if kind == "dropped" && inProd {
		return nil, errors.New("a task in production cannot be dropped; undo it")
	}
	if kind == "closed" && foldDue(c, t, &a) {
		return nil, errors.New("the knowledge fold is due first")
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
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
	r.Next = &Next{Offer: "Archive it and clean its working copies?", Options: []Option{{Label: "Yes", Covers: "task archive"}, {Label: "Not now"}}}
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
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	dest := c.w.Path("tasks", "_archive", t.Name.Member, t.Name.Slug)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return nil, err
	}
	old := rel(c, t.Dir)
	if err := os.Rename(t.Dir, dest); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("Archived to %s.", rel(c, dest))
	save(c, r, "The archive move", "task: archive "+t.Name.String(), []string{old, rel(c, dest)})
	return r, nil
}
