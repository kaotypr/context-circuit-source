package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
	"github.com/kaotypr/context-circuit-source/internal/workspace"
)

func init() {
	register(
		command{name: "extension list", summary: "each extension in extensions.yaml: on or off for you, its stages, roles and skills, and whether its scripts are allowed here", run: extensionList},
		command{name: "extension add", usage: "--id ID (--path FOLDER | --url URL --ref TAG [--subpath FOLDER]) [--repo REPO ...]", summary: "use an extension: a folder in this workspace, or a Git repository pinned to the commit its ref names", run: extensionAdd},
		command{name: "extension update", usage: "--id ID --ref TAG", summary: "move a Git extension to another ref and record its commit", run: extensionUpdate},
		command{name: "extension remove", usage: "--id ID", summary: "stop using an extension", run: extensionRemove},
		command{name: "extension enable", usage: "--id ID [--member ID]", summary: "switch an extension on for you (or a member)", run: extensionSwitch(true)},
		command{name: "extension disable", usage: "--id ID [--member ID]", summary: "switch an extension off for you (or a member)", run: extensionSwitch(false)},
		command{name: "extension sync", usage: "[--prune]", summary: "fetch the recorded commits this machine lacks; reports a ref that moved, never follows it", run: extensionSync},
		command{name: "extension allow", usage: "--id ID", summary: "on the person's yes: let this exact version's scripts run for you on this machine", run: extensionAllow},
		command{name: "extension override", usage: "--id ID (--allow NAME [--rounds N] | --revoke NAME)", summary: "on the person's yes: let an extension change one of the overridable defaults", run: extensionOverride},
		command{name: "extension hooks", usage: "--stage STAGE --when before|after [--task TASK [--plan PLAN]] [--repo REPO] [--confirm ID]", summary: "what extensions add at a point: instructions to follow, and its allowed scripts run", run: extensionHooks},
	)
}

const extensionsFile = "extensions.yaml"

// roleSettings is roles.yaml and the roles of .local/local.yaml: role, then
// host, then the model and effort.
type roleSettings map[string]map[string]struct {
	Model  string `yaml:"model,omitempty"`
	Effort string `yaml:"effort,omitempty"`
}

// tiering turns role settings round to host, then role. A field left out
// inherits.
func (rs roleSettings) tiering() workspace.RoleTiering {
	out := workspace.RoleTiering{Hosts: map[string]map[string]workspace.AgentSetting{}}
	for role, hosts := range rs {
		for host, v := range hosts {
			if out.Hosts[host] == nil {
				out.Hosts[host] = map[string]workspace.AgentSetting{}
			}
			out.Hosts[host][role] = workspace.AgentSetting{Model: orInherit(v.Model), Effort: orInherit(v.Effort)}
		}
	}
	return out
}

func orInherit(v string) string {
	if v == "" {
		return "inherit"
	}
	return v
}

// store opens the extension and role machinery on this workspace.
func (c *ctx) store() (*workspace.Store, error) {
	s, err := workspace.Open(c.w.Root)
	if err != nil {
		return nil, err
	}
	s.CLIVersion = c.Version
	v := &workspace.V3{Languages: map[string]string{}, Repositories: keys(c.w.Config.Repositories)}
	members, err := c.w.Members()
	if err != nil {
		return nil, err
	}
	for id, m := range members {
		v.Languages[id] = m.Language
	}
	if _, ok := members[c.w.Local.Member]; ok {
		v.Member = c.w.Local.Member
	}
	var shared struct {
		Roles roleSettings `yaml:"roles"`
	}
	if data, err := os.ReadFile(c.w.Path("roles.yaml")); err == nil {
		if err := yaml.UnmarshalWithOptions(data, &shared, yaml.DisallowUnknownField()); err != nil {
			return nil, fmt.Errorf("roles.yaml: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	v.Shared = shared.Roles.tiering()
	var personal roleSettings
	if data, err := yaml.Marshal(c.w.Local.Roles); err == nil && len(c.w.Local.Roles) > 0 {
		if err := yaml.UnmarshalWithOptions(data, &personal, yaml.DisallowUnknownField()); err != nil {
			return nil, fmt.Errorf(".local/local.yaml: roles: %w", err)
		}
	}
	v.Personal = personal.tiering()
	s.V3 = v
	return s, nil
}

func extensionList(c *ctx, args []string) (*Result, error) {
	if err := parse(c.flags("extension list"), args); err != nil {
		return nil, err
	}
	s, err := c.store()
	if err != nil {
		return nil, err
	}
	states, err := s.ExtensionStates()
	if err != nil {
		return nil, err
	}
	r := &Result{Data: states}
	if len(states) == 0 {
		r.Say("This workspace uses no extensions.")
		return r, nil
	}
	for _, e := range states {
		line := e.ID
		if e.Version != "" {
			line += " " + e.Version
		}
		line += ": " + e.State
		if e.Reason != "" {
			line += " (" + e.Reason + ")"
		}
		r.Say("%s", line)
		for _, part := range []struct {
			label  string
			values []string
		}{{"does", one(e.Summary)}, {"at", e.Hooks}, {"only for", e.Repositories}, {"roles", e.Roles}, {"adds to roles", e.Adds}, {"skills", e.Skills}, {"asks to change", e.Overrides}} {
			if len(part.values) > 0 {
				r.Say("  %s: %s", part.label, strings.Join(part.values, ", "))
			}
		}
		if len(e.Scripts) > 0 {
			line := "  scripts at " + strings.Join(e.Scripts, ", ") + ": " + e.Trust + " on this machine"
			if e.Allow != "" {
				line += " (" + e.Allow + ", on the person's yes)"
			}
			r.Say("%s", line)
		}
	}
	setupDue(r, s)
	return r, nil
}

func one(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

// setupDue says when the roles and skills on this machine no longer match.
func setupDue(r *Result, s *workspace.Store) {
	if why := s.AgentSetupRequired(); why != "" {
		r.Say("%s%s.", strings.ToUpper(why[:1]), why[1:])
	}
}

// edit runs one change of extensions.yaml under the workspace lock, then
// shares it like any other workspace setting.
func (c *ctx) editExtensions(message string, change func(s *workspace.Store, r *Result) (extra []string, err error)) (*Result, error) {
	s, err := c.store()
	if err != nil {
		return nil, err
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	r := &Result{}
	extra, err := change(s, r)
	if err != nil {
		return nil, err
	}
	setupDue(r, s)
	save(c, r, extensionsFile, message, append([]string{extensionsFile}, extra...))
	return r, nil
}

func extensionAdd(c *ctx, args []string) (*Result, error) {
	fs := c.flags("extension add")
	id := fs.String("id", "", "")
	path := fs.String("path", "", "")
	url := fs.String("url", "", "")
	ref := fs.String("ref", "", "")
	sub := fs.String("subpath", "", "")
	var repos multi
	fs.Var(&repos, "repo", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *id == "" {
		return nil, usage("--id is required")
	}
	return c.editExtensions("extension: add "+*id, func(s *workspace.Store, r *Result) ([]string, error) {
		entry, err := s.AddExtension(c.Context, *id, *path, *url, *ref, *sub, repos)
		if err != nil {
			return nil, err
		}
		r.Data = entry
		r.Say("Added %s.", *id)
		states, err := s.ExtensionStates()
		if err != nil {
			return nil, err
		}
		for _, e := range states {
			if e.ID != *id {
				continue
			}
			if e.State != "on" {
				r.Say("It is %s for you: %s.", e.State, e.Reason)
			}
			if e.Allow != "" {
				r.Say("It has scripts, at %s. None runs until you allow this exact version on this machine.", strings.Join(e.Scripts, ", "))
				r.Next = &Next{Offer: "Let the scripts of " + *id + " run on this machine?", Options: []Option{{Label: "Show me what they do first", Covers: "read the scripts, change nothing"}, {Label: "Yes", Covers: e.Allow}, {Label: "No"}}, Why: "they run with your own permissions"}
			}
		}
		if !entry.Source.Remote() {
			return []string{filepath.ToSlash(entry.Source.Path)}, nil
		}
		return nil, nil
	})
}

func extensionUpdate(c *ctx, args []string) (*Result, error) {
	fs := c.flags("extension update")
	id := fs.String("id", "", "")
	ref := fs.String("ref", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *id == "" || *ref == "" {
		return nil, usage("--id and --ref are required")
	}
	return c.editExtensions("extension: update "+*id+" to "+*ref, func(s *workspace.Store, r *Result) ([]string, error) {
		entry, err := s.UpdateExtension(c.Context, *id, *ref)
		if err != nil {
			return nil, err
		}
		r.Data = entry
		r.Say("%s now uses %s (commit %s). Its scripts ask to be allowed again.", *id, *ref, short(entry.Source.Commit))
		return nil, nil
	})
}

func extensionRemove(c *ctx, args []string) (*Result, error) {
	fs := c.flags("extension remove")
	id := fs.String("id", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *id == "" {
		return nil, usage("--id is required")
	}
	return c.editExtensions("extension: remove "+*id, func(s *workspace.Store, r *Result) ([]string, error) {
		if err := s.RemoveExtension(*id); err != nil {
			return nil, err
		}
		r.Say("%s is no longer used. A folder it lived in is left where it is.", *id)
		return nil, nil
	})
}

func extensionSwitch(on bool) func(c *ctx, args []string) (*Result, error) {
	word := map[bool]string{true: "enable", false: "disable"}[on]
	return func(c *ctx, args []string) (*Result, error) {
		fs := c.flags("extension " + word)
		id := fs.String("id", "", "")
		member := fs.String("member", "", "")
		if err := parse(fs, args); err != nil {
			return nil, err
		}
		if *id == "" {
			return nil, usage("--id is required")
		}
		if *member == "" {
			me, err := c.w.Active()
			if err != nil {
				return nil, err
			}
			*member = me.ID
		}
		return c.editExtensions(fmt.Sprintf("extension: %s %s for %s", word, *id, *member), func(s *workspace.Store, r *Result) ([]string, error) {
			if err := s.SetExtensionSwitch(*id, *member, on); err != nil {
				return nil, err
			}
			r.Say("%s is %s for %s.", *id, map[bool]string{true: "on", false: "off"}[on], *member)
			return nil, nil
		})
	}
}

func extensionSync(c *ctx, args []string) (*Result, error) {
	fs := c.flags("extension sync")
	prune := fs.Bool("prune", false, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	s, err := c.store()
	if err != nil {
		return nil, err
	}
	res, err := s.SyncExtensions(c.Context, *prune)
	if err != nil {
		return nil, err
	}
	r := &Result{Data: res}
	if len(res.Extensions) == 0 {
		r.Say("This workspace uses no extensions.")
	}
	for _, e := range res.Extensions {
		line := e.ID + ": " + e.Status
		if e.Detail != "" {
			line += " (" + e.Detail + ")"
		}
		r.Say("%s", line)
	}
	for _, p := range res.Pruned {
		r.Say("removed %s", p)
	}
	setupDue(r, s)
	return r, nil
}

func extensionAllow(c *ctx, args []string) (*Result, error) {
	fs := c.flags("extension allow")
	id := fs.String("id", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *id == "" {
		return nil, usage("--id is required")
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
	a, err := s.AllowExtension(*id)
	if err != nil {
		return nil, err
	}
	r := &Result{Data: a}
	r.Say("The scripts of %s at %s may now run for %s on this machine. Nothing was run.", a.ID, short(a.Version), a.Member)
	for _, h := range a.Scripts {
		line := fmt.Sprintf("  %s: %s", h.Point, strings.Join(h.Run, " "))
		if h.Action != "" {
			line += "; it will " + h.Action
		}
		if h.Consent == "each-time" {
			line += " (asks before every run)"
		}
		r.Say("%s", line)
	}
	r.Say("Any change to the extension asks again.")
	return r, nil
}

func extensionOverride(c *ctx, args []string) (*Result, error) {
	fs := c.flags("extension override")
	id := fs.String("id", "", "")
	allow := fs.String("allow", "", "")
	revoke := fs.String("revoke", "", "")
	rounds := fs.Int("rounds", 0, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *id == "" || (*allow == "") == (*revoke == "") {
		return nil, usage("--id, and one of --allow and --revoke, are required")
	}
	word := "allow"
	if *revoke != "" {
		word = "revoke"
	}
	return c.editExtensions(fmt.Sprintf("extension: %s %s for %s", word, *allow+*revoke, *id), func(s *workspace.Store, r *Result) ([]string, error) {
		left, err := s.OverrideExtension(*id, *allow+*revoke, *rounds, *revoke != "")
		if err != nil {
			return nil, err
		}
		r.Data = map[string]any{"id": *id, "overrides": left}
		if *revoke != "" {
			r.Say("%s may no longer change %s.", *id, *revoke)
		} else {
			r.Say("%s may now change %s in this workspace, for everyone it is on for.", *id, *allow)
		}
		return nil, nil
	})
}

// recordID is a task's, or a plan's, ID for a script: a plain slug, because a
// script may name a file after it.
func recordID(t *ws.Task, p *ws.Plan) string {
	id := t.Name.Member + "--" + t.Name.Slug
	if p != nil {
		id += "--" + p.Slug
	}
	return id
}

// hookScope is what a point fires for: the task, and one plan of it when p is
// set.
func hookScope(c *ctx, t *ws.Task, p *ws.Plan, env string) (repos []string, sc workspace.ScriptContext) {
	sc = workspace.ScriptContext{Worktrees: map[string]string{}, Env: env}
	if t == nil {
		return nil, sc
	}
	plans := t.Plans
	sc.Task, sc.Target = t.Name.String(), "--task "+t.Name.String()
	sc.Record = &workspace.ScriptRecord{ID: recordID(t, nil), Kind: "task", Path: filepath.Join(t.Dir, "intent.md")}
	if p != nil {
		plans = []*ws.Plan{p}
		sc.Plan, sc.Target = p.Slug, sc.Target+" --plan "+p.Slug
		sc.Record = &workspace.ScriptRecord{ID: recordID(t, p), Kind: "plan", Path: filepath.Join(t.Dir, "plans", p.File)}
	}
	repos = []string{}
	for _, q := range plans {
		repos = append(repos, q.Repo())
		dir := c.w.RepoPath(q.Repo())
		if dir == "" {
			continue
		}
		if wt := gitx.WorktreeOf(dir, t.PlanBranch(q)); wt != "" {
			name := q.Repo()
			if p == nil && t.SharesRepo(q) {
				name += "--" + q.Slug
			}
			sc.Worktrees[name] = wt
		}
	}
	repos = dedupe(repos)
	sort.Strings(repos)
	sc.Record.Repositories = repos
	if p != nil && len(sc.Worktrees) == 1 {
		for _, wt := range sc.Worktrees {
			sc.Dir = wt
		}
	}
	return repos, sc
}

func extensionHooks(c *ctx, args []string) (*Result, error) {
	fs := c.flags("extension hooks")
	stage := fs.String("stage", "", "")
	when := fs.String("when", "", "")
	task := fs.String("task", "", "")
	plan := fs.String("plan", "", "")
	repo := fs.String("repo", "", "")
	confirm := fs.String("confirm", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *stage == "" || *when == "" {
		return nil, usage("--stage and --when are required")
	}
	s, err := c.store()
	if err != nil {
		return nil, err
	}
	point, err := s.HookPointFor(*stage, *when)
	if err != nil {
		return nil, err
	}
	var t *ws.Task
	var p *ws.Plan
	if *task != "" {
		if t, err = c.loadTask(*task); err != nil {
			return nil, err
		}
	}
	if *plan != "" {
		if t == nil {
			return nil, usage("--plan goes with --task")
		}
		if p = t.Plan(*plan); p == nil {
			return nil, fmt.Errorf("%s has no plan %s", t.Name, *plan)
		}
	}
	repos, sc := hookScope(c, t, p, "")
	if *repo != "" {
		if _, ok := c.w.Config.Repositories[*repo]; !ok {
			return nil, fmt.Errorf("unknown repository %q", *repo)
		}
		repos = []string{*repo}
	}
	q := workspace.HookQuery{Point: point, Member: s.V3.Member, Repositories: repos, Scoped: len(repos) > 0, Fetch: true, Run: true, Confirm: *confirm, Script: sc}
	if by, fired := workspace.V3FiredStages[point.Stage]; fired {
		// The command runs them itself, once. Here they are only listed.
		if *confirm != "" {
			return nil, fmt.Errorf("%s is fired by `%s`, which runs its scripts", point, by)
		}
		q.Run, q.NotRun = false, "script not run here: it runs when `"+by+"` fires "+point.String()
	}
	res, _, err := s.ResolveHooks(c.Context, q)
	if err != nil {
		return nil, err
	}
	if sc.Record != nil && len(res.Instructions) > 0 {
		res.Record = sc.Record.ID
	}
	r := &Result{Data: res}
	sayHooks(r.Say, res)
	if len(r.Lines) == 0 {
		r.Say("Nothing is added %s.", point)
	}
	r.Lines = dedupe(r.Lines)
	if sc.Record != nil && len(res.Instructions) > 0 {
		r.Say("Where an instruction names a record, a plan's ID or an intent's ID, it is %s.", sc.Record.ID)
	}
	if n := len(res.ConfirmationRequired); n > 0 {
		q := res.ConfirmationRequired[0]
		r.Next = &Next{Offer: fmt.Sprintf("The extension %s wants to %s. Let it?", q.ID, q.Action), Options: []Option{{Label: "Yes, this once", Covers: q.Confirm}, {Label: "No"}}, Suggested: 1, Why: "it acts outside this conversation"}
	}
	if res.Stopped {
		r.Exit = 1
	}
	return r, nil
}

// sayHooks writes one point's result the way a person would read it.
func sayHooks(say func(string, ...any), h workspace.HookResult) {
	for _, i := range h.Instructions {
		line := fmt.Sprintf("%s: follow %s (%s)", capital(h.Point), i.File, i.ID)
		for _, k := range keys(i.Settings) {
			line += fmt.Sprintf(" %s=%v", k, i.Settings[k])
		}
		say("%s", line)
	}
	for _, o := range h.Overrides {
		line := fmt.Sprintf("%s: %s, allowed for %s", capital(h.Point), o.Default, o.Extension)
		for _, part := range [][2]string{{"role", o.Role}, {"verifier", o.Verifier}, {"reviewer", o.Reviewer}, {"stage", o.Stage}, {"follow", o.Instructions}} {
			if part[1] != "" {
				line += "; " + part[0] + " " + part[1]
			}
		}
		if o.Rounds > 0 {
			line += fmt.Sprintf("; at most %d rounds", o.Rounds)
		}
		say("%s", line)
	}
	for _, run := range h.Ran {
		line := fmt.Sprintf("%s: the script of %s: %s", capital(h.Point), run.ID, run.Status)
		if run.Summary != "" {
			line += ": " + run.Summary
		}
		if run.DetailsPath != "" {
			line += " (details: " + run.DetailsPath + ")"
		}
		say("%s", line)
	}
	for _, q := range h.ConfirmationRequired {
		say("%s: %s waits for the person's yes to %s", capital(h.Point), q.ID, q.Action)
	}
	for _, k := range h.Skipped {
		say("%s: %s was skipped: %s", capital(h.Point), k.ID, k.Reason)
	}
	if h.Stopped {
		say("Stop here: %s.", h.Resolve)
	}
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// fire runs one point of a stage this CLI fires itself. It is called outside
// the workspace lock, so a script may use the CLI. A before point that stops
// is an error, and nothing has been written yet.
func (c *ctx) fire(stage, when string, t *ws.Task, env string) error {
	if !fileExists(c.w.Path(extensionsFile)) {
		return nil
	}
	s, err := c.store()
	if err != nil {
		return err
	}
	repos, sc := hookScope(c, t, nil, env)
	res := s.StageHook(c.Context, workspace.HookPoint{When: when, Stage: stage}, repos, len(repos) > 0, sc)
	if res == nil {
		return nil
	}
	if when == "before" && res.Stopped {
		var why []string
		sayHooks(func(f string, a ...any) { why = append(why, fmt.Sprintf(f, a...)) }, *res)
		return fmt.Errorf("an extension stopped this before anything was written\n%s", strings.Join(why, "\n"))
	}
	c.hooks = append(c.hooks, *res)
	return nil
}

// fireAfter runs a stage's after point once the command is done and has let go
// of the workspace lock.
func (c *ctx) fireAfter(stage string, t *ws.Task, env string) {
	c.after = append(c.after, func(r *Result) {
		if err := c.fire(stage, "after", t, env); err != nil {
			r.Say("The extensions after %s could not run: %v.", stage, err)
		}
	})
}

// agentPoints says which points the agent should fire next for a task, when an
// extension that is on for the member has something there. The CLI does not see
// those stages happen, so this is where it says so.
func (c *ctx) agentPoints(r *Result, t *ws.Task, p *ws.Plan, points ...string) {
	if !fileExists(c.w.Path(extensionsFile)) {
		return
	}
	s, err := c.store()
	if err != nil {
		r.Say("Extensions could not be read: %v.", err)
		return
	}
	repos, sc := hookScope(c, t, p, "")
	for _, text := range points {
		point, err := workspace.ParseHookPoint(text)
		if err != nil {
			continue
		}
		if s.Applies(point, repos) {
			r.Say("An extension adds something %s: run extension hooks --stage %s --when %s %s.", point, point.Stage, point.When, sc.Target)
		}
	}
}

// extensionFindings are check's findings about extensions.yaml and its
// extensions.
func extensionFindings(c *ctx) []Finding {
	if !fileExists(c.w.Path(extensionsFile)) && !fileExists(c.w.Path("roles.yaml")) {
		return nil
	}
	s, err := c.store()
	if err != nil {
		return []Finding{{Kind: "refuse", Subject: "extensions and roles", Text: err.Error(), Settle: "correct the file"}}
	}
	var out []Finding
	if _, err := s.EffectiveAgentSettings(); err != nil {
		out = append(out, Finding{Kind: "refuse", Subject: "agent roles", Text: err.Error(), Settle: "correct it with agent configure"})
	}
	if _, _, err := s.Extensions(); err != nil {
		return append(out, Finding{Kind: "refuse", Subject: extensionsFile, Text: err.Error(), Settle: "correct the file"})
	}
	issues, unchecked := s.ExtensionFindings()
	for _, f := range append(issues, unchecked...) {
		out = append(out, Finding{Kind: "warn", Subject: "extensions", Text: f.Issue, Settle: f.Resolve})
	}
	return out
}

// carryExtensionCache copies the 2.6 cache of each pinned extension commit,
// .context-circuit/local/extensions/, to where 3.0 reads it, .local/extensions/,
// so a migrated workspace keeps its extensions on a machine that already had
// them. The 2.6 copy stays, for a rollback. It returns the IDs whose commit
// this machine still lacks, which `extension sync` fetches. Trust is not
// carried: each machine allows scripts again.
func carryExtensionCache(root string) []string {
	b, err := os.ReadFile(filepath.Join(root, extensionsFile))
	if err != nil {
		return nil
	}
	var file struct {
		Extensions []struct {
			ID     string `yaml:"id"`
			Source struct {
				Commit string `yaml:"commit"`
			} `yaml:"source"`
		} `yaml:"extensions"`
	}
	if yaml.Unmarshal(b, &file) != nil {
		return nil
	}
	var missing []string
	for _, e := range file.Extensions {
		if e.Source.Commit == "" || strings.ContainsAny(e.ID+e.Source.Commit, `/\.`) {
			continue // a folder extension, or a name that is not a plain one
		}
		dst := filepath.Join(root, ".local", "extensions", e.ID, e.Source.Commit)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		src := filepath.Join(root, ".context-circuit", "local", "extensions", e.ID, e.Source.Commit)
		if info, err := os.Stat(src); err != nil || !info.IsDir() || copyTree(src, dst) != nil {
			_ = os.RemoveAll(dst)
			missing = append(missing, e.ID)
		}
	}
	return missing
}

// copyTree copies a folder of regular files and folders, keeping file modes.
// A link is skipped: a cached checkout has none it needs.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}

// extensionSyncLine tells a person what a machine still needs for the
// extensions it lacks, or is empty when it lacks none.
func extensionSyncLine(missing []string) string {
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf("This machine does not have %s yet: run `extension sync`, then `agent setup`. Scripts ask to be allowed again on each machine.", strings.Join(missing, ", "))
}
