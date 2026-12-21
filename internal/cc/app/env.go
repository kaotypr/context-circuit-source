package app

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/kaotypr/context-circuit-source/internal/cc/forge"
	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

func init() {
	register(
		command{name: "env list", summary: "the environments, each with its branches, deploy job, gate and try address", run: envList},
		command{name: "env add", usage: "NAME --branch BRANCH [--deploy JOB] [--try URL] [--accounts REF] [--merge agent|person]", summary: "declare a test environment", run: envAdd},
		command{name: "env set", usage: "NAME [--branch B] [--branch-for REPO=B] [--release PATTERN] [--deploy JOB] [--deploy-for REPO=JOB] [--after ENV|--no-after] [--merge agent|person] [--try URL] [--accounts REF] [--reveal allow|never] [--exclude REPO]", summary: "change an environment", run: envSet},
		command{name: "env remove", usage: "NAME", summary: "remove a test environment", run: envRemove},
		command{name: "env check", summary: "refuse a broken environment file, and test that gh or glab can read each repository", run: envCheck},
	)
}

func envList(c *ctx, args []string) (*Result, error) {
	fs := c.flags("env list")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	r := &Result{}
	type row struct {
		Name  string               `json:"name"`
		Gate  string               `json:"after,omitempty"`
		Merge string               `json:"merge"`
		Try   string               `json:"try,omitempty"`
		Units map[string]ws.Target `json:"units"`
	}
	var rows []row
	for _, e := range c.w.Config.Envs() {
		rw := row{Name: e.Name, Gate: e.After, Merge: "person", Try: e.Try, Units: map[string]ws.Target{}}
		if e.Merge == "agent" {
			rw.Merge = "agent"
		}
		r.Say("%s", e.Name)
		if e.After != "" {
			r.Say("  gate: needs a current confirmation in %s first", e.After)
		}
		if e.Merge == "agent" {
			r.Say("  merge: the agent merges its own green requests here")
		} else {
			r.Say("  merge: a person merges")
		}
		if e.Try != "" {
			r.Say("  try at: %s", e.Try)
		}
		if e.Accounts != "" {
			r.Say("  test accounts: %s", e.Accounts)
		}
		for _, u := range c.w.Config.Units() {
			t, ok := c.w.Config.Resolve(e.Name, u)
			if !ok {
				r.Say("  %s: cannot reach", u)
				continue
			}
			rw.Units[u.String()] = t
			line := fmt.Sprintf("  %s: branch %s", u, t.Branch)
			if t.Release != "" {
				line += ", released by tag " + t.Release
			}
			if t.Deploy != "" {
				line += ", deploy job " + t.Deploy
			} else {
				line += ", no deploy job (running reads unknown)"
			}
			r.Say("%s", line)
		}
		rows = append(rows, rw)
	}
	r.Data = rows
	return r, nil
}

func envAdd(c *ctx, args []string) (*Result, error) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return nil, usage("name the environment")
	}
	name := args[0]
	fs := c.flags("env add")
	branch := fs.String("branch", "", "")
	deploy := fs.String("deploy", "", "")
	try := fs.String("try", "", "")
	accounts := fs.String("accounts", "", "")
	merge := fs.String("merge", "", "")
	release := fs.String("release", "", "")
	if err := parse(fs, args[1:]); err != nil {
		return nil, err
	}
	if err := ws.ValidID("environment", name); err != nil {
		return nil, err
	}
	if name == ws.Production {
		return nil, errors.New("production always exists; change it with env set production")
	}
	if _, ok := c.w.Config.Env(name); ok {
		return nil, fmt.Errorf("%s already exists; change it with env set", name)
	}
	if *branch == "" {
		return nil, usage("--branch is required: the branch that feeds %s", name)
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	first := len(c.w.Config.TestEnvs()) == 0
	c.w.Config.SetEnv(ws.Environment{Name: name, Branch: *branch, Deploy: *deploy, Try: *try, Accounts: *accounts, Merge: *merge, Release: *release})
	if p := c.w.Config.Validate(); len(p) > 0 {
		return nil, errors.New(strings.Join(p, "; "))
	}
	if err := c.w.SaveConfig(); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("%s added: branch %s.", name, *branch)
	save(c, r, "workspace.yaml", fmt.Sprintf("env: add %s", name), []string{"workspace.yaml"})
	prod, _ := c.w.Config.Env(ws.Production)
	if first && prod.After == "" {
		r.Next = &Next{
			Offer:   fmt.Sprintf("Turn on the production gate, so production only gets changes someone tried and confirmed in %s?", name),
			Options: []Option{{Label: "Yes", Covers: "env set production --after " + name}, {Label: "Not now"}},
			Why:     "it is the first test environment",
		}
	}
	return r, nil
}

func kv(list []string) (map[string]string, error) {
	m := map[string]string{}
	for _, item := range list {
		k, v, ok := strings.Cut(item, "=")
		if !ok || k == "" {
			return nil, usage("use REPO=VALUE, not %q", item)
		}
		m[k] = v
	}
	return m, nil
}

func envSet(c *ctx, args []string) (*Result, error) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return nil, usage("name the environment")
	}
	name := args[0]
	fs := c.flags("env set")
	var branchFor, deployFor, exclude multi
	branch := fs.String("branch", "\x00", "")
	release := fs.String("release", "\x00", "")
	deploy := fs.String("deploy", "\x00", "")
	after := fs.String("after", "\x00", "")
	noAfter := fs.Bool("no-after", false, "")
	merge := fs.String("merge", "\x00", "")
	try := fs.String("try", "\x00", "")
	accounts := fs.String("accounts", "\x00", "")
	reveal := fs.String("reveal", "\x00", "")
	fs.Var(&branchFor, "branch-for", "")
	fs.Var(&deployFor, "deploy-for", "")
	fs.Var(&exclude, "exclude", "")
	if err := parse(fs, args[1:]); err != nil {
		return nil, err
	}
	e, ok := c.w.Config.Env(name)
	if !ok {
		return nil, fmt.Errorf("no environment %q; add it with env add", name)
	}
	set := func(dst *string, v string) {
		if v != "\x00" {
			*dst = v
		}
	}
	set(&e.Branch, *branch)
	set(&e.Release, *release)
	set(&e.Deploy, *deploy)
	set(&e.After, *after)
	set(&e.Merge, *merge)
	set(&e.Try, *try)
	set(&e.Accounts, *accounts)
	switch *reveal {
	case "\x00":
	case "never", "":
		e.Reveal = ""
	default:
		e.Reveal = *reveal
	}
	if *noAfter {
		e.After = ""
	}
	bm, err := kv(branchFor)
	if err != nil {
		return nil, err
	}
	for k, v := range bm {
		if e.Branches == nil {
			e.Branches = map[string]string{}
		}
		e.Branches[k] = v
	}
	dm, err := kv(deployFor)
	if err != nil {
		return nil, err
	}
	for k, v := range dm {
		if e.Deploys == nil {
			e.Deploys = map[string]string{}
		}
		e.Deploys[k] = v
	}
	e.Exclude = append(e.Exclude, exclude...)
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	c.w.Config.SetEnv(e)
	if p := c.w.Config.Validate(); len(p) > 0 {
		return nil, errors.New(strings.Join(p, "; "))
	}
	if err := c.w.SaveConfig(); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("%s updated.", name)
	if name == ws.Production && e.After != "" {
		r.Say("Production now opens only for changes confirmed in %s, for the exact commits confirmed.", e.After)
		r.Say("The Git host's branch protection is the hard stop: protect each production branch so only people can merge.")
	}
	if *reveal == "allow" {
		r.Say("The agent may now read %s vault values itself, for example to type a test password into a browser. Anything it reads can appear in its conversation.", name)
	}
	save(c, r, "workspace.yaml", fmt.Sprintf("env: set %s", name), []string{"workspace.yaml"})
	return r, nil
}

func envRemove(c *ctx, args []string) (*Result, error) {
	if len(args) != 1 {
		return nil, usage("name one environment")
	}
	name := args[0]
	if name == ws.Production {
		return nil, errors.New("production cannot be removed")
	}
	if _, ok := c.w.Config.Env(name); !ok {
		return nil, fmt.Errorf("no environment %q", name)
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	prod, _ := c.w.Config.Env(ws.Production)
	if prod.After == name {
		return nil, fmt.Errorf("production's gate needs %s; turn the gate off first with env set production --no-after", name)
	}
	c.w.Config.RemoveEnv(name)
	if err := c.w.SaveConfig(); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("%s removed. Its difference files under knowledge/%s/ stay until clean removes them.", name, name)
	save(c, r, "workspace.yaml", "env: remove "+name, []string{"workspace.yaml"})
	return r, nil
}

// Finding is one problem a check reports, with what settles it.
type Finding struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Text    string `json:"text"`
	Settle  string `json:"settle,omitempty"`
}

func envCheck(c *ctx, args []string) (*Result, error) {
	fs := c.flags("env check")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	findings := envFindings(c, true)
	r := &Result{Data: findings}
	if len(findings) == 0 {
		r.Say("The environments are sound: every repository has a production branch and its forge can be read.")
		return r, nil
	}
	for _, f := range findings {
		line := fmt.Sprintf("%s: %s", f.Subject, f.Text)
		if f.Kind == "refuse" {
			line = "must fix: " + line
		}
		if f.Settle != "" {
			line += " — " + f.Settle
		}
		r.Say("%s", line)
	}
	// The findings are the answer, so they are printed with the refusal.
	must := 0
	for _, f := range findings {
		if f.Kind == "refuse" {
			must++
		}
	}
	if must > 0 {
		r.Exit = 1
		r.Say("refused: %d problem(s) above must be fixed", must)
	}
	return r, nil
}

func envFindings(c *ctx, readForge bool) []Finding {
	var res []Finding
	for _, p := range c.w.Config.Validate() {
		res = append(res, Finding{Kind: "refuse", Subject: "workspace.yaml", Text: p})
	}
	logins := map[string]bool{}
	for _, repo := range keys(c.w.Config.Repositories) {
		dir := c.w.RepoPath(repo)
		units := c.w.Config.UnitsOf(repo)
		if dir != "" && gitx.IsRepo(dir) {
			for _, env := range c.w.Config.Envs() {
				for _, u := range units {
					t, ok := c.w.Config.Resolve(env.Name, u)
					if !ok {
						continue
					}
					if gitx.BranchRef(dir, t.Branch) == "" {
						kind := "warn"
						if env.Name == ws.Production {
							kind = "refuse"
						}
						res = append(res, Finding{Kind: kind, Subject: u.String(), Text: fmt.Sprintf("%s branch %s does not exist", env.Name, t.Branch), Settle: "fix the branch in workspace.yaml, or fetch"})
					}
				}
			}
		}
		note := c.w.Path("knowledge", "production", "git-flow", repo+".md")
		if data, err := os.ReadFile(note); err == nil {
			text := string(data)
			for _, env := range c.w.Config.Envs() {
				for _, u := range units {
					t, ok := c.w.Config.Resolve(env.Name, u)
					if ok && !strings.Contains(text, t.Branch) {
						res = append(res, Finding{Kind: "warn", Subject: u.String(), Text: fmt.Sprintf("the flow note does not mention %s's branch %s", env.Name, t.Branch), Settle: "correct the note or the declared branch"})
					}
				}
			}
		} else {
			res = append(res, Finding{Kind: "warn", Subject: repo, Text: "no flow note at knowledge/production/git-flow/" + repo + ".md", Settle: "write a short note on which branch feeds which environment"})
		}
		if !readForge {
			continue
		}
		u := c.w.Config.Repositories[repo].URL
		if u == "" && dir != "" {
			u = gitx.RemoteURL(dir)
		}
		p, err := forge.ParseProject(c.w.Config.ForgeOf(repo), u)
		if err != nil {
			res = append(res, Finding{Kind: "warn", Subject: repo, Text: err.Error()})
			continue
		}
		key := p.Kind + p.Host
		if !logins[key] {
			logins[key] = true
			if _, err := c.fc.Login(p); err != nil {
				res = append(res, Finding{Kind: "warn", Subject: repo, Text: "cannot read the forge: " + err.Error(), Settle: "the agent starts gh auth login --web or glab auth login and the person finishes it in the browser; until then running reads unknown"})
				continue
			}
		}
		if _, err := c.fc.Requests(p, "cc/__probe__"); err != nil {
			res = append(res, Finding{Kind: "warn", Subject: repo, Text: "the forge refused a read: " + err.Error()})
		}
	}
	return res
}
