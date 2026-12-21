package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
	"github.com/kaotypr/context-circuit-source/internal/workspace"
)

func init() {
	register(
		command{name: "agent settings", summary: "the model and effort each role uses on each host, and which are yours alone", run: agentSettings},
		command{name: "agent configure", usage: "--host claude-code|codex|cursor --role ROLE --model MODEL --effort EFFORT [--local]", summary: "set a role's model and effort for the team, or with --local only for this machine (inherit means the host's own)", run: agentConfigure},
		command{name: "agent setup", usage: "[--host HOST]", summary: "write the role definitions and extension skills this machine's hosts read; never over a file someone edited", run: agentSetup},
		command{name: "agent dispatch", usage: "--host HOST --role explorer|planner|worker|reviewer|x-EXTENSION-ROLE [--task TASK [--plan PLAN]] [--text ASSIGNMENT] [--path DIR] [--shared] [--review-requested] [--override NAME --round N]", summary: "write the whole brief for one subagent: its working copy, the plan and intent, what it may change, and what it returns", run: agentDispatch},
	)
}

const rolesFile = "roles.yaml"

func agentSettings(c *ctx, args []string) (*Result, error) {
	if err := parse(c.flags("agent settings"), args); err != nil {
		return nil, err
	}
	s, err := c.store()
	if err != nil {
		return nil, err
	}
	eff, err := s.EffectiveAgentSettings()
	if err != nil {
		return nil, err
	}
	r := &Result{Data: eff}
	mine := map[string]bool{}
	for _, k := range eff.LocalOverrides {
		mine[k] = true
	}
	for _, host := range keys(eff.Hosts) {
		for _, role := range keys(eff.Hosts[host]) {
			v := eff.Hosts[host][role]
			line := fmt.Sprintf("%s on %s: model %s, effort %s", role, host, v.Model, v.Effort)
			if mine[host+"/"+role] {
				line += " (yours, on this machine)"
			}
			r.Say("%s", line)
		}
	}
	r.Say("Every other role uses its host's own model and effort.")
	setupDue(r, s)
	return r, nil
}

func agentConfigure(c *ctx, args []string) (*Result, error) {
	fs := c.flags("agent configure")
	host := fs.String("host", "", "")
	role := fs.String("role", "", "")
	model := fs.String("model", "", "")
	effort := fs.String("effort", "", "")
	local := fs.Bool("local", false, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *host == "" || *role == "" || *model == "" || *effort == "" {
		return nil, usage("--host, --role, --model and --effort are required")
	}
	s, err := c.store()
	if err != nil {
		return nil, err
	}
	if err := s.KnownRole(*role); err != nil {
		return nil, err
	}
	setting := workspace.AgentSetting{Model: *model, Effort: *effort}
	if err := workspace.ValidRoleSetting(*host, *role, setting); err != nil {
		return nil, err
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	r := &Result{}
	if *local {
		if c.w.Local.Roles == nil {
			c.w.Local.Roles = map[string]any{}
		}
		hosts, _ := c.w.Local.Roles[*role].(map[string]any)
		if hosts == nil {
			hosts = map[string]any{}
		}
		hosts[*host] = map[string]any{"model": *model, "effort": *effort}
		c.w.Local.Roles[*role] = hosts
		if err := c.w.Local.Save(); err != nil {
			return nil, err
		}
		r.Say("%s on %s uses model %s, effort %s, for you on this machine.", *role, *host, *model, *effort)
	} else {
		if err := setSharedRole(c, s, *role, *host, setting); err != nil {
			return nil, err
		}
		r.Say("%s on %s uses model %s, effort %s, for the whole team.", *role, *host, *model, *effort)
	}
	// Read it again, so what is said about setup is about the new setting.
	if s, err = c.store(); err != nil {
		return nil, err
	}
	r.Say("Run agent setup, so the role definitions on this machine use it.")
	if !*local {
		save(c, r, rolesFile, fmt.Sprintf("roles: set %s on %s", *role, *host), []string{rolesFile})
	}
	return r, nil
}

// setSharedRole writes one setting into roles.yaml and leaves the rest of the
// file, comments included, as it is.
func setSharedRole(c *ctx, s *workspace.Store, role, host string, v workspace.AgentSetting) error {
	setting := map[string]string{"model": v.Model, "effort": v.Effort}
	if !fileExists(c.w.Path(rolesFile)) {
		if err := ws.WriteFile(c.w.Path(rolesFile), []byte("roles: {}\n")); err != nil {
			return err
		}
	}
	for _, hosts := range s.V3.Shared.Hosts {
		if _, ok := hosts[role]; ok {
			return s.Update(rolesFile, []string{"roles", role, host}, setting, 0o644)
		}
	}
	return s.Update(rolesFile, []string{"roles", role}, map[string]any{host: setting}, 0o644)
}

func agentSetup(c *ctx, args []string) (*Result, error) {
	fs := c.flags("agent setup")
	host := fs.String("host", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	s, err := c.store()
	if err != nil {
		return nil, err
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	done, err := s.SetupAgents(*host)
	if err != nil {
		return nil, err
	}
	r := &Result{Data: done}
	for _, p := range done.Written {
		r.Say("wrote %s", p)
	}
	for _, p := range done.Removed {
		r.Say("removed %s", p)
	}
	for _, k := range done.Kept {
		r.Say("kept %s: %s", k.Path, k.Reason)
	}
	r.Say("These files are for this machine only and are not committed. Reload the host's agents and skills if it does not pick them up.")
	return r, nil
}

func agentDispatch(c *ctx, args []string) (*Result, error) {
	fs := c.flags("agent dispatch")
	host := fs.String("host", "", "")
	role := fs.String("role", "", "")
	task := fs.String("task", "", "")
	plan := fs.String("plan", "", "")
	text := fs.String("text", "", "")
	path := fs.String("path", "", "")
	shared := fs.Bool("shared", false, "")
	review := fs.Bool("review-requested", false, "")
	override := fs.String("override", "", "")
	round := fs.Int("round", 0, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *host == "" || *role == "" {
		return nil, usage("--host and --role are required")
	}
	if *task != "" && *text == "" && *plan != "" {
		// In 2.6, --task was the assignment's words, as a 2.6 extension's
		// instructions still pass the findings to fix. Words that name no task
		// are read that way.
		if _, err := c.taskName(*task); err != nil {
			*text, *task = *task, ""
		}
	}
	if *task == "" && *plan != "" {
		// A 2.6 dispatch line, as a 2.6 extension's instructions still write
		// it: --plan with the worktree's --path and no task.
		t, pl, err := legacyPlan(c, *plan, *path)
		if err != nil {
			return nil, err
		}
		*task, *plan = t, pl
	}
	if *task == "" && (*plan != "" || *role != "explorer") {
		return nil, usage("--task is required for every role but an explorer answering a question")
	}
	s, err := c.store()
	if err != nil {
		return nil, err
	}
	a := workspace.Assignment{Host: *host, Role: *role, Words: *text, Shared: *shared, ReviewRequested: *review, Author: s.V3.Member,
		Override: workspace.DispatchOverride{Name: *override, Round: *round}}
	var t *ws.Task
	var p *ws.Plan
	if *task != "" {
		if t, err = c.loadTask(*task); err != nil {
			return nil, err
		}
		if t.Closed() || t.Cancelled() {
			return nil, fmt.Errorf("%s is closed", t.Name)
		}
		if !t.ApprovalCurrent() && *role != "explorer" {
			return nil, errors.New("the intent is not approved, or changed since approval")
		}
		a.Task, a.Author = t.Name.String(), t.Intent.Author
		a.Intent, a.IntentFile = t.IntentBody, rel(c, filepath.Join(t.Dir, "intent.md"))
	}
	if *plan != "" {
		if p = t.Plan(*plan); p == nil {
			return nil, fmt.Errorf("%s has no plan %s", t.Name, *plan)
		}
		a.Plan, a.Branch = p.Slug, t.PlanBranch(p)
		a.PlanText, a.PlanFile = p.Body, rel(c, filepath.Join(t.Dir, "plans", p.File))
		for _, ch := range p.Checks {
			a.Checks = append(a.Checks, ch.ID+": "+ch.Run)
		}
	}
	if t != nil {
		a.Record = recordID(t, p)
	}
	if a.Repositories, a.Copies, err = dispatchCopies(c, t, p); err != nil {
		return nil, err
	}
	if a.Directory, err = dispatchDirectory(c, *path, p, a.Copies); err != nil {
		return nil, err
	}
	// Gemini CLI has no role definitions to write: the brief is the same, and
	// the agent hands it to a plain subagent.
	gemini := a.Host == "gemini"
	if gemini {
		a.Host = "claude-code"
	}
	d, err := s.DispatchTask(a)
	if err != nil {
		return nil, err
	}
	if gemini {
		d.Host, d.AgentType, d.Setting = "gemini", "", workspace.AgentSetting{Model: "inherit", Effort: "inherit"}
		d.DefinitionPath, d.DefinitionInstalled, d.SetupRequired = "", false, ""
	}
	r := &Result{Data: d}
	if gemini {
		where := rel(c, a.Directory)
		if where == "." {
			where = "the workspace root"
		}
		r.Say("Gemini has no role definitions: start a plain subagent with the brief below, word for word, in %s.", where)
		if d.Report != "" {
			r.Say("%s", d.Report)
		}
		r.Say("%s", d.Prompt)
		return r, nil
	}
	where := rel(c, a.Directory)
	if where == "." {
		where = "the workspace root"
	}
	r.Say("Start %s on %s with the brief below, word for word, in %s.", d.AgentType, d.Host, where)
	if d.SetupRequired != "" {
		r.Say("Its definition is not on this machine yet: run %s first.", d.SetupRequired)
	}
	if d.Report != "" {
		r.Say("%s", d.Report)
	}
	r.Say("")
	r.Say("%s", d.Prompt)
	return r, nil
}

// dispatchCopies are the repositories an assignment touches, and where each
// plan's work, or the checkout when there is none yet, is on this machine.
func dispatchCopies(c *ctx, t *ws.Task, p *ws.Plan) (repos []string, copies []workspace.WorkingCopy, err error) {
	if t == nil {
		return nil, nil, nil
	}
	plans := t.Plans
	if p != nil {
		plans = []*ws.Plan{p}
	}
	for _, q := range plans {
		repos = append(repos, q.Repo())
		dir := c.w.RepoPath(q.Repo())
		if dir == "" {
			continue
		}
		if at := gitx.WorktreeOf(dir, t.PlanBranch(q)); at != "" {
			copies = append(copies, workspace.WorkingCopy{Plan: q.Slug, Repository: q.Repo(), Branch: t.PlanBranch(q), Path: at})
		}
	}
	return dedupe(repos), copies, nil
}

// dispatchDirectory is where the subagent works: the plan's working copy, the
// folder that was named, or the workspace for work that only reads.
func dispatchDirectory(c *ctx, path string, p *ws.Plan, copies []workspace.WorkingCopy) (string, error) {
	if p != nil {
		if len(copies) == 0 {
			return "", fmt.Errorf("plan %s has no working copy on this machine; run task start --plan %s first", p.Slug, p.Slug)
		}
		if path != "" && !samePath(c, path, copies[0].Path) {
			return "", usage("a plan's work happens in its own working copy, %s, so --plan takes no other --path", copies[0].Path)
		}
		return copies[0].Path, nil
	}
	if path == "" {
		return c.w.Root, nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.Dir, path)
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return "", fmt.Errorf("%s is not a folder", path)
	}
	return strings.TrimRight(path, string(filepath.Separator)), nil
}

// samePath reports whether path, relative to where the CLI runs, names the
// folder want.
func samePath(c *ctx, path, want string) bool {
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.Dir, path)
	}
	a, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	b, err := filepath.EvalSymlinks(want)
	return err == nil && a == b
}

// legacyPlan finds the task and plan a 2.6 dispatch line means by --plan alone:
// a 2.6 plan ID a migrated task keeps as an alias, or a plan name. Where several
// plans fit, the worktree --path names the one whose working copy it is.
func legacyPlan(c *ctx, plan, path string) (task, slug string, err error) {
	names, err := c.w.ListTasks(false)
	if err != nil {
		return "", "", err
	}
	type found struct{ task, plan string }
	var fits []found
	elsewhere := false
	for _, n := range names {
		t, err := c.w.LoadTask(n)
		if err != nil || t.Closed() || t.Cancelled() {
			continue
		}
		var plans []*ws.Plan
		if slices.Contains(t.Intent.Aliases, plan) {
			plans = t.Plans
		} else if p := t.Plan(plan); p != nil {
			plans = []*ws.Plan{p}
		}
		for _, p := range plans {
			if path != "" {
				dir := c.w.RepoPath(p.Repo())
				at := ""
				if dir != "" {
					at = gitx.WorktreeOf(dir, t.PlanBranch(p))
				}
				if at == "" || !samePath(c, path, at) {
					elsewhere = true
					continue
				}
			}
			fits = append(fits, found{t.Name.String(), p.Slug})
		}
	}
	switch len(fits) {
	case 1:
		return fits[0].task, fits[0].plan, nil
	case 0:
		if elsewhere {
			return "", "", usage("--plan goes with --task: no open plan %s has its working copy at %s", plan, path)
		}
		return "", "", usage("--plan goes with --task: no open task has a plan %s here", plan)
	}
	var lines []string
	for _, f := range fits {
		lines = append(lines, "--task "+f.task+" --plan "+f.plan)
	}
	return "", "", usage("--plan %s fits more than one plan; pass one of: %s", plan, strings.Join(lines, ", "))
}
