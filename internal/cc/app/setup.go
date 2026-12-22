package app

import (
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	assets "github.com/kaotypr/context-circuit-source"
	"github.com/kaotypr/context-circuit-source/internal/cc/forge"
	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

func init() {
	register(
		command{name: "version", summary: "print the CLI version", run: version, noWorkspace: true},
		command{name: "init", usage: "--name NAME --purpose TEXT --member ID --member-name NAME [--role ROLE ...]", summary: "make this folder a schema 4 workspace with production only and its first member", run: initCmd, noWorkspace: true},
		command{name: "join", usage: "MEMBER", summary: "be this member on this machine; saves your own gh or glab login in your member file", run: join},
		command{name: "member add", usage: "--id ID --name NAME [--language L] [--tone T] [--role R ...] [--team T ...] [--plan-review plan|execute]", summary: "write a member file", run: memberAdd},
		command{name: "member set", usage: "--id ID [--name N] [--language L] [--tone T] [--role R ...] [--team T ...] [--plan-review plan|execute]", summary: "change a member file; --team \"\" clears the teams", run: memberSet},
		command{name: "member share", usage: "--yes|--no", summary: "record the active member's answer to sharing their work with the team as they go", run: memberShare},
		command{name: "member list", summary: "every member, their teams and who may release to production", run: memberList},
		command{name: "team set", usage: "--id TEAM --about TEXT", summary: "describe a team in workspace.yaml (teams are context for the agent, never a gate)", run: teamSet},
		command{name: "team list", summary: "every team, what it is about and who is on it", run: teamList},
		command{name: "release set", usage: "ENTRY ... (member IDs or role:NAME)", summary: "who may ask for a production delivery", run: releaseSet},
		command{name: "repo propose", usage: "--path PATH", summary: "read a repository's branches, tags and pipelines and propose services, branches and the start branch (writes nothing)", run: repoPropose},
		command{name: "repo connect", usage: "--id ID --path PATH [--url URL] --production-branch B [--start B] [--service NAME=PATH ...] [--service-branch NAME:ENV=B ...] [--service-release NAME:ENV=PATTERN ...] [--service-deploy NAME:ENV=JOB ...] [--service-start NAME=B ...]", summary: "save a repository as the maintainer confirmed it", run: repoConnect},
		command{name: "repo clone", usage: "--id ID [--path PATH]", summary: "clone a connected repository on this machine (only when a task needs it)", run: repoClone},
		command{name: "repo list", summary: "repositories, their services and this machine's checkouts", run: repoList},
	)
}

func version(c *ctx, args []string) (*Result, error) {
	r := &Result{Data: map[string]string{"version": c.Version}}
	r.Say("%s", c.Version)
	return r, nil
}

func initCmd(c *ctx, args []string) (*Result, error) {
	fs := c.flags("init")
	name := fs.String("name", "", "")
	purpose := fs.String("purpose", "", "")
	member := fs.String("member", "", "")
	memberName := fs.String("member-name", "", "")
	var roles multi
	fs.Var(&roles, "role", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *name == "" || *purpose == "" || *member == "" || *memberName == "" {
		return nil, usage("--name, --purpose, --member and --member-name are required")
	}
	if err := ws.ValidID("member", *member); err != nil {
		return nil, err
	}
	root := c.Dir
	if c.workspace != "" {
		root = c.workspace
	}
	root, _ = filepath.Abs(root)
	var registry map[string]string
	if data, err := os.ReadFile(filepath.Join(root, "workspace.yaml")); err == nil {
		cfg, err := ws.ParseConfig(data)
		if err != nil {
			return nil, fmt.Errorf("this folder already holds a workspace that cannot be read: %v", err)
		}
		if cfg.Name != "" {
			return nil, fmt.Errorf("this folder is already the workspace %q", cfg.Name)
		}
		// A template published elsewhere names where its CLI comes from.
		registry = cfg.CLIRegistry
	}
	if len(roles) == 0 {
		roles = multi{"maintainer"}
	}
	cfg := ws.NewConfig(*name, *purpose)
	cfg.CLIRegistry = registry
	w := &ws.Workspace{Root: root, Config: cfg, Now: c.Now}
	if err := w.SaveConfig(); err != nil {
		return nil, err
	}
	if err := w.SaveMember(ws.Member{ID: *member, Name: *memberName, Roles: roles}); err != nil {
		return nil, err
	}
	tmpl, err := assets.V3Files(c.Version)
	if err != nil {
		return nil, err
	}
	for path, body := range tmpl {
		if path == "workspace.yaml" {
			continue
		}
		full := filepath.Join(root, path)
		if _, err := os.Stat(full); err == nil {
			continue
		}
		if err := writeTemplateFile(root, path, body); err != nil {
			return nil, err
		}
	}
	for path, body := range seedFiles() {
		full := filepath.Join(root, path)
		if _, err := os.Stat(full); err == nil {
			continue
		}
		if err := ws.WriteFile(full, []byte(body)); err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(filepath.Join(root, "README.md")); errors.Is(err, os.ErrNotExist) {
		if err := ws.WriteFile(filepath.Join(root, "README.md"), []byte(frontPage(root, *name, *purpose))); err != nil {
			return nil, err
		}
	}
	local, _ := ws.ReadLocal(root)
	local.Member = *member
	if err := local.Save(); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("Created the workspace %q with production only. %s is the active member here.", *name, *memberName)
	r.Next = &Next{
		Offer:   "Share your work with the team as you go? Your tasks and any setting or note you ask to change are pushed straight to main.",
		Options: []Option{{Label: "Yes", Covers: "member share --yes"}, {Label: "No, ask me each time", Covers: "member share --no"}},
		Why:     "teammates see every open task only when records are shared",
	}
	return r, nil
}

// gitignore is the template's, for a folder that did not start from it.
func gitignore() string {
	files, err := assets.V3Files("")
	if err != nil {
		return ".local/\nrepositories/\n.worktrees/\n"
	}
	return string(files[".gitignore"])
}

// untrackedInitFiles are the files init wrote that Git does not have yet, so
// the first save shares the new workspace whole. A file someone already
// committed, and maybe edited, is left to them.
func untrackedInitFiles(c *ctx) []string {
	if !gitx.IsRepo(c.w.Root) {
		return nil
	}
	out, err := gitx.Run(c.w.Root, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil
	}
	wrote := map[string]bool{"workspace.yaml": true, "README.md": true}
	for p := range seedFiles() {
		wrote[p] = true
	}
	if tmpl, err := assets.V3Files(c.Version); err == nil {
		for p := range tmpl {
			wrote[p] = true
		}
	}
	var paths []string
	for _, p := range strings.Split(out, "\n") {
		if p = strings.TrimSpace(p); p != "" && wrote[p] {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	return paths
}

// frontPage is the README.md init gives a workspace that has none: whose
// workspace it is, the versions it received, and the template's license. A
// workspace made with tembiter starts without one, because the template
// repository keeps its own front page out of the archive tembiter copies.
func frontPage(root, name, purpose string) string {
	stamp := func(p string) string {
		b, err := os.ReadFile(filepath.Join(root, ".context-circuit", p))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	var badges []string
	for _, b := range []struct{ alt, label, version string }{
		{"Workspace template version", "workspace", stamp("VERSION")},
		{"CLI version", "cli", stamp("CLI_VERSION")},
	} {
		if b.version != "" {
			badges = append(badges, fmt.Sprintf(`  <img alt="%s" src="https://img.shields.io/static/v1?label=%s&message=v%s&color=1f6feb">`, b.alt, b.label, url.QueryEscape(b.version)))
		}
	}
	badges = append(badges, `  <img alt="License" src="https://img.shields.io/badge/license-0BSD-2f855a">`)
	return fmt.Sprintf(`<h1 align="center">%s</h1>

<p align="center">
%s
</p>

<p align="center"><strong>%s</strong></p>

This is a **Context Circuit workspace**: the shared place this project keeps
what is live in each environment, the tasks people asked for, and how each one
moves from a request to running in production. The code lives in its own
repositories; this one holds the knowledge and the records, as Markdown and
YAML in Git.

Open this folder in your coding agent (Claude Code, Codex, Cursor, Antigravity
or Muse Code) and ask in plain words:

`+"```"+`text
Set me up in this workspace. I am <your name>.
What is live in production?
`+"```"+`

The agent reads `+"`AGENTS.md`"+`, and `+"`.context-circuit/docs/`"+` explains the model and
lists every command. The files Context Circuit shipped are under the 0BSD
license; what this workspace holds is the project's own.
`, html.EscapeString(name), strings.Join(badges, "\n"), html.EscapeString(purpose))
}

// sourcesReadme is the seeded sources/README.md: what belongs here, what
// belongs in a task's sources/, and how both are read.
const sourcesReadme = `# Sources

Passive material for the whole workspace: specs, PRDs, exports, screenshots,
and system designs under system-design/. Material for one task goes in that
task's own sources/ folder instead, and moves to the archive with it.

The agent reads a file here only when a person, an intent or a plan names it.
It never scans or searches this folder, which .ignore hides from search, and
no catalog lists it. Knowledge notes state the facts they need and never point
here. Commit files up to 10 MB; link anything larger from a short note.
`

// seedFiles are the files every new workspace gets beside the template's.
func seedFiles() map[string]string {
	return map[string]string{
		".gitignore":                       gitignore(),
		"knowledge/production/glossary.md": "# Glossary\n\n| Term | Meaning |\n| --- | --- |\n",
		"tasks/README.md":                  "# Tasks\n\nOne folder per task: tasks/<member>/<slug>/. The CLI writes the front matter; the agent writes the rest.\n",
		"sources/README.md":                sourcesReadme,
	}
}

func join(c *ctx, args []string) (*Result, error) {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		return nil, usage("name your member file, as members/<name>.yaml")
	}
	m, err := c.w.Member(args[0])
	if err != nil {
		ms, _ := c.w.Members()
		return nil, fmt.Errorf("%v; members are: %s", err, strings.Join(keys(ms), ", "))
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	r := &Result{}
	// The member's own forge login, read from gh or glab with no question.
	for _, p := range workspaceForges(c) {
		login, err := c.fc.Login(p)
		if err != nil {
			r.Say("Could not read your %s login (%v); production release rights are matched by it, so sign in (the agent starts %s auth login --web; the person finishes it in the browser) and join again.", p.Kind, err, map[string]string{"github": "gh", "gitlab": "glab"}[p.Kind])
			continue
		}
		if m.Logins == nil {
			m.Logins = map[string]string{}
		}
		key := p.Kind
		if p.Kind == "gitlab" && p.Host != "" {
			key = p.Host
		}
		if m.Logins[key] != login {
			m.Logins[key] = login
			r.Say("Saved your %s login, %s, in your member file.", key, login)
		}
	}
	if err := c.w.SaveMember(m); err != nil {
		return nil, err
	}
	c.w.Local.Member = m.ID
	if err := c.w.Local.Save(); err != nil {
		return nil, err
	}
	r.Say("You are now %s on this machine. Code repositories are not cloned now; each is cloned when a task needs it.", m.Name)
	r.Data = m
	if line := extensionSyncLine(carryExtensionCache(c.w.Root)); line != "" {
		r.Say("%s", line)
	}
	if m.Save == nil {
		r.Next = &Next{
			Offer:   "Share your work with the team automatically? Your tasks and any setting or note you ask to change are pushed straight to main.",
			Options: []Option{{Label: "Yes", Covers: "member share --yes"}, {Label: "No, ask me each time", Covers: "member share --no"}},
			Why:     "teammates see every open task only when records are shared",
		}
	} else {
		save(c, r, "Your member file", "member: join "+m.ID, []string{"members/" + m.ID + ".yaml"})
		r.Next = &Next{Offer: "Ask about the product, or ask for a change."}
	}
	return r, nil
}

// workspaceForges are the distinct forges of the workspace and its repositories.
func workspaceForges(c *ctx) []forge.Project {
	seen := map[string]bool{}
	var res []forge.Project
	add := func(kind, u string) {
		if u == "" {
			return
		}
		p, err := forge.ParseProject(kind, u)
		if err != nil {
			return
		}
		k := p.Kind + "|" + p.Host
		if !seen[k] {
			seen[k] = true
			res = append(res, p)
		}
	}
	if wr := c.w.Config.WorkspaceRepository; wr != nil {
		add("", wr.URL)
	} else if gitx.IsRepo(c.w.Root) {
		add("", gitx.RemoteURL(c.w.Root))
	}
	for _, id := range keys(c.w.Config.Repositories) {
		add(c.w.Config.ForgeOf(id), c.w.Config.Repositories[id].URL)
	}
	return res
}

func memberAdd(c *ctx, args []string) (*Result, error) { return memberWrite(c, args, true) }
func memberSet(c *ctx, args []string) (*Result, error) { return memberWrite(c, args, false) }

var tones = map[string]bool{"colleague": true, "casual": true, "formal": true, "non-technical": true}

func memberWrite(c *ctx, args []string, add bool) (*Result, error) {
	fs := c.flags("member")
	id := fs.String("id", "", "")
	name := fs.String("name", "\x00", "")
	lang := fs.String("language", "\x00", "")
	tone := fs.String("tone", "\x00", "")
	review := fs.String("plan-review", "\x00", "")
	var roles, teams multi
	fs.Var(&roles, "role", "")
	fs.Var(&teams, "team", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *id == "" {
		return nil, usage("--id is required")
	}
	if err := ws.ValidID("member", *id); err != nil {
		return nil, err
	}
	m, err := c.w.Member(*id)
	switch {
	case add && err == nil:
		return nil, fmt.Errorf("%s already exists; change it with member set", *id)
	case add:
		if *name == "\x00" || *name == "" {
			return nil, usage("--name is required")
		}
		m = ws.Member{ID: *id}
	case err != nil:
		return nil, err
	}
	if *name != "\x00" {
		m.Name = *name
	}
	if *lang != "\x00" {
		m.Language = *lang
	}
	if *tone != "\x00" {
		m.Tone = *tone
	}
	if *review != "\x00" {
		if *review != "plan" && *review != "execute" && *review != "" {
			return nil, usage("--plan-review is plan or execute")
		}
		m.PlanReview = *review
	}
	if len(roles) > 0 {
		m.Roles = append([]string(nil), roles...)
	}
	if len(teams) > 0 {
		m.Teams = ws.CleanTeams(teams)
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := c.w.SaveMember(m); err != nil {
		return nil, err
	}
	r := &Result{Data: m}
	desc := m.Name
	if len(m.Roles) > 0 {
		desc += ": " + strings.Join(m.Roles, ", ")
	}
	if len(m.Teams) > 0 {
		desc += "; teams: " + strings.Join(m.Teams, ", ")
	}
	if m.Tone != "" && !tones[m.Tone] {
		desc += " (own tone)"
	}
	r.Say("Saved members/%s.yaml (%s).", m.ID, desc)
	save(c, r, "The member file", "member: "+m.ID, []string{"members/" + m.ID + ".yaml"})
	return r, nil
}

func memberShare(c *ctx, args []string) (*Result, error) {
	fs := c.flags("member share")
	yes := fs.Bool("yes", false, "")
	no := fs.Bool("no", false, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *yes == *no {
		return nil, usage("give --yes or --no")
	}
	m, err := c.w.Active()
	if err != nil {
		return nil, err
	}
	v := *yes
	m.Save = &v
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := c.w.SaveMember(m); err != nil {
		return nil, err
	}
	r := &Result{}
	if v {
		r.Say("Noted: your tasks, and any setting or note you ask to change, are shared with the team as you go.")
		save(c, r, "Your member file", "member: "+m.ID+" shares as they go", append([]string{"members/" + m.ID + ".yaml"}, untrackedInitFiles(c)...))
	} else {
		r.Say("Noted: nothing is shared until you say so. Each approval will offer \"approve and share with the team\".")
	}
	return r, nil
}

func memberList(c *ctx, args []string) (*Result, error) {
	ms, err := c.w.Members()
	if err != nil {
		return nil, err
	}
	r := &Result{}
	var list []ws.Member
	for _, id := range keys(ms) {
		m := ms[id]
		list = append(list, m)
		line := fmt.Sprintf("%s: %s", id, m.Name)
		if len(m.Roles) > 0 {
			line += " (" + strings.Join(m.Roles, ", ") + ")"
		}
		if len(m.Teams) > 0 {
			line += ", teams: " + strings.Join(m.Teams, ", ")
		}
		if c.w.MayRelease(m) {
			line += ", may release to production"
		}
		if id == c.w.Local.Member {
			line += ", active here"
		}
		r.Say("%s", line)
	}
	r.Data = list
	return r, nil
}

func teamSet(c *ctx, args []string) (*Result, error) {
	fs := c.flags("team set")
	id := fs.String("id", "", "")
	about := fs.String("about", "\x00", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	team := strings.TrimSpace(*id)
	if team == "" {
		return nil, usage("--id is required")
	}
	if *about == "\x00" {
		return nil, usage("--about is required; say what the team owns or works on")
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if c.w.Config.Teams == nil {
		c.w.Config.Teams = map[string]ws.Team{}
	}
	c.w.Config.Teams[team] = ws.Team{About: strings.TrimSpace(*about)}
	if err := c.w.SaveConfig(); err != nil {
		return nil, err
	}
	r := &Result{Data: map[string]string{"team": team, "about": strings.TrimSpace(*about)}}
	r.Say("Saved the %s team in workspace.yaml. Teams only help the agent know who works on what; they allow or block nothing.", team)
	save(c, r, "workspace.yaml", "team: "+team, []string{"workspace.yaml"})
	return r, nil
}

// TeamInfo is one team as team list shows it.
type TeamInfo struct {
	ID      string   `json:"id"`
	About   string   `json:"about,omitempty"`
	Members []string `json:"members"`
}

func teamList(c *ctx, args []string) (*Result, error) {
	ms, err := c.w.Members()
	if err != nil {
		return nil, err
	}
	byTeam := map[string][]string{}
	for id := range c.w.Config.Teams {
		byTeam[id] = nil
	}
	for _, id := range keys(ms) {
		for _, t := range ms[id].Teams {
			byTeam[t] = append(byTeam[t], id)
		}
	}
	r := &Result{}
	list := []TeamInfo{}
	if len(byTeam) == 0 {
		r.Say("No teams yet. Add one with member set --id MEMBER --team TEAM, and describe it with team set.")
	}
	for _, t := range keys(byTeam) {
		info := TeamInfo{ID: t, About: c.w.Config.Teams[t].About, Members: byTeam[t]}
		if info.Members == nil {
			info.Members = []string{}
		}
		list = append(list, info)
		line := t
		if info.About != "" {
			line += ": " + info.About
		}
		if len(info.Members) > 0 {
			line += " (" + strings.Join(info.Members, ", ") + ")"
		} else {
			line += " (no members yet)"
		}
		r.Say("%s", line)
	}
	r.Data = list
	return r, nil
}

func releaseSet(c *ctx, args []string) (*Result, error) {
	if len(args) == 0 {
		return nil, usage("name at least one member or role:NAME")
	}
	ms, _ := c.w.Members()
	for _, a := range args {
		if strings.HasPrefix(a, "role:") {
			continue
		}
		if _, ok := ms[a]; !ok {
			return nil, fmt.Errorf("no member %q", a)
		}
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	c.w.Config.ReleaseToProduction = args
	if err := c.w.SaveConfig(); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("Production can be asked for by: %s. Who can merge is still decided by the Git host.", strings.Join(args, ", "))
	save(c, r, "workspace.yaml", "release: "+strings.Join(args, ", "), []string{"workspace.yaml"})
	return r, nil
}

// Proposal is what repo propose read from a repository.
type Proposal struct {
	Path             string            `json:"path"`
	URL              string            `json:"url,omitempty"`
	Forge            string            `json:"forge,omitempty"`
	ProductionBranch string            `json:"production_branch"`
	TestBranches     []string          `json:"test_branches,omitempty"`
	Services         []ProposedService `json:"services,omitempty"`
	DeployJobs       []string          `json:"deploy_jobs,omitempty"`
	TagPatterns      []string          `json:"tag_patterns,omitempty"`
	Notes            []string          `json:"notes,omitempty"`
}

// ProposedService is a guessed service.
type ProposedService struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Branch  string `json:"production_branch,omitempty"`
	Release string `json:"release,omitempty"`
}

var jobLine = regexp.MustCompile(`(?m)^([A-Za-z0-9_.:-]*deploy[A-Za-z0-9_.:-]*):\s*$`)
var ghJobLine = regexp.MustCompile(`(?m)^\s{2}([A-Za-z0-9_-]*deploy[A-Za-z0-9_-]*):\s*$`)
var ghName = regexp.MustCompile(`(?m)^name:\s*["']?([^"'\n]+)`)

func repoPropose(c *ctx, args []string) (*Result, error) {
	fs := c.flags("repo propose")
	path := fs.String("path", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	dir := *path
	if !filepath.IsAbs(dir) {
		dir = c.w.Path(dir)
	}
	if !gitx.IsRepo(dir) {
		return nil, fmt.Errorf("%s is not a Git repository", dir)
	}
	p := proposeRepo(dir)
	r := &Result{Data: p}
	r.Say("Production branch: %s (suggested; confirm with the repository's engineers).", p.ProductionBranch)
	for _, s := range p.Services {
		line := fmt.Sprintf("Service %s at %s", s.Name, s.Path)
		if s.Branch != "" {
			line += ", goes live from " + s.Branch
		}
		if s.Release != "" {
			line += ", by tag " + s.Release
		}
		r.Say("%s", line)
	}
	if len(p.TestBranches) > 0 {
		r.Say("Branches that look like test environments: %s", strings.Join(p.TestBranches, ", "))
	}
	if len(p.DeployJobs) > 0 {
		r.Say("Deploy jobs found: %s", strings.Join(p.DeployJobs, ", "))
	} else {
		r.Say("No deploy job found: running will read unknown, and a person's confirmation is the proof.")
	}
	for _, n := range p.Notes {
		r.Say("%s", n)
	}
	r.Next = &Next{
		Offer:   "Save these, with work starting from each service's live branch?",
		Options: []Option{{Label: "Yes", Covers: "repo connect with the proposed branches"}, {Label: "Change something first"}},
		Why:     "nothing guessed is saved without your yes",
	}
	return r, nil
}

func proposeRepo(dir string) Proposal {
	p := Proposal{Path: dir, URL: gitx.RemoteURL(dir)}
	p.Forge = ws.ForgeFromURL(p.URL)
	branches := gitx.Branches(dir)
	has := map[string]bool{}
	for _, b := range branches {
		has[b] = true
	}
	head, _ := gitx.Run(dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	p.ProductionBranch = strings.TrimPrefix(head, "origin/")
	if p.ProductionBranch == "" {
		for _, b := range []string{"main", "master", "production"} {
			if has[b] {
				p.ProductionBranch = b
				break
			}
		}
	}
	for _, b := range branches {
		switch {
		case b == "staging" || b == "develop" || b == "development" || b == "dev" || b == "uat" || b == "qa" || strings.HasPrefix(b, "staging"):
			p.TestBranches = append(p.TestBranches, b)
		}
	}
	// release/<service> branches beside services/<service> folders.
	for _, b := range branches {
		name, ok := strings.CutPrefix(b, "release/")
		if !ok {
			continue
		}
		for _, parent := range []string{"services", "apps", "cmd", ""} {
			rel := filepath.Join(parent, name)
			if st, err := os.Stat(filepath.Join(dir, rel)); err == nil && st.IsDir() {
				p.Services = append(p.Services, ProposedService{Name: name, Path: filepath.ToSlash(rel), Branch: b})
				break
			}
		}
	}
	patterns := map[string]bool{}
	for _, t := range gitx.Tags(dir) {
		if i := strings.LastIndex(t, "-v"); i > 0 {
			patterns[t[:i]+"-v*"] = true
		} else if strings.HasPrefix(t, "v") {
			patterns["v*"] = true
		}
	}
	for pat := range patterns {
		p.TagPatterns = append(p.TagPatterns, pat)
		svc := strings.TrimSuffix(pat, "-v*")
		for _, parent := range []string{"services", "apps", ""} {
			rel := filepath.Join(parent, svc)
			if st, err := os.Stat(filepath.Join(dir, rel)); err == nil && st.IsDir() && svc != "v*" {
				p.Services = append(p.Services, ProposedService{Name: svc, Path: filepath.ToSlash(rel), Release: pat})
				break
			}
		}
	}
	sort.Strings(p.TagPatterns)
	if data, err := os.ReadFile(filepath.Join(dir, ".gitlab-ci.yml")); err == nil {
		for _, m := range jobLine.FindAllStringSubmatch(string(data), -1) {
			p.DeployJobs = append(p.DeployJobs, m[1])
		}
	}
	if files, _ := filepath.Glob(filepath.Join(dir, ".github", "workflows", "*.y*ml")); len(files) > 0 {
		for _, f := range files {
			data, _ := os.ReadFile(f)
			for _, m := range ghJobLine.FindAllStringSubmatch(string(data), -1) {
				p.DeployJobs = append(p.DeployJobs, m[1])
			}
			if m := ghName.FindStringSubmatch(string(data)); m != nil && strings.Contains(strings.ToLower(m[1]), "deploy") {
				p.DeployJobs = append(p.DeployJobs, strings.TrimSpace(m[1]))
			}
		}
	}
	for _, s := range p.Services {
		if s.Release != "" {
			has := false
			for _, j := range p.DeployJobs {
				if strings.Contains(j, s.Name) {
					has = true
				}
			}
			if !has {
				p.Notes = append(p.Notes, fmt.Sprintf("%s has no deploy job, so for %s a person's confirmation is the only proof that it is live.", s.Name, s.Name))
			}
		}
	}
	return p
}

func repoConnect(c *ctx, args []string) (*Result, error) {
	fs := c.flags("repo connect")
	id := fs.String("id", "", "")
	path := fs.String("path", "", "")
	url := fs.String("url", "", "")
	prod := fs.String("production-branch", "", "")
	start := fs.String("start", "", "")
	forgeKind := fs.String("forge", "", "")
	var services, svcBranch, svcRelease, svcDeploy, svcStart multi
	fs.Var(&services, "service", "")
	fs.Var(&svcBranch, "service-branch", "")
	fs.Var(&svcRelease, "service-release", "")
	fs.Var(&svcDeploy, "service-deploy", "")
	fs.Var(&svcStart, "service-start", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *id == "" || *prod == "" {
		return nil, usage("--id and --production-branch are required")
	}
	if err := ws.ValidID("repository", *id); err != nil {
		return nil, err
	}
	repo := ws.Repository{URL: *url, DefaultBranch: *prod, Start: *start, Forge: *forgeKind}
	if *path != "" {
		dir := *path
		if !filepath.IsAbs(dir) {
			dir = c.w.Path(dir)
		}
		if !gitx.IsRepo(dir) {
			return nil, fmt.Errorf("%s is not a Git repository", dir)
		}
		if repo.URL == "" {
			repo.URL = gitx.RemoteURL(dir)
		}
		if c.w.Local.Repositories == nil {
			c.w.Local.Repositories = map[string]ws.LocalRepo{}
		}
		rel, err := filepath.Rel(c.w.Root, dir)
		if err != nil || strings.HasPrefix(rel, "..") {
			rel = dir
		}
		c.w.Local.Repositories[*id] = ws.LocalRepo{Path: rel}
	}
	for _, s := range services {
		name, p, ok := strings.Cut(s, "=")
		if !ok {
			return nil, usage("--service NAME=PATH")
		}
		if err := ws.ValidID("service", name); err != nil {
			return nil, err
		}
		if repo.Services == nil {
			repo.Services = map[string]ws.Service{}
		}
		repo.Services[name] = ws.Service{Path: p}
	}
	apply := func(list multi, set func(*ws.Target, string)) error {
		for _, s := range list {
			lhs, val, ok := strings.Cut(s, "=")
			name, env, ok2 := strings.Cut(lhs, ":")
			if !ok || !ok2 {
				return usage("use NAME:ENV=VALUE, not %q", s)
			}
			svc, ok := repo.Services[name]
			if !ok {
				return fmt.Errorf("no service %q; add it with --service %s=PATH", name, name)
			}
			if svc.Environments == nil {
				svc.Environments = map[string]ws.Target{}
			}
			t := svc.Environments[env]
			set(&t, val)
			svc.Environments[env] = t
			repo.Services[name] = svc
		}
		return nil
	}
	if err := apply(svcBranch, func(t *ws.Target, v string) { t.Branch = v }); err != nil {
		return nil, err
	}
	if err := apply(svcRelease, func(t *ws.Target, v string) { t.Release = v }); err != nil {
		return nil, err
	}
	if err := apply(svcDeploy, func(t *ws.Target, v string) { t.Deploy = v }); err != nil {
		return nil, err
	}
	for _, s := range svcStart {
		name, b, ok := strings.Cut(s, "=")
		svc, has := repo.Services[name]
		if !ok || !has {
			return nil, usage("--service-start NAME=BRANCH for a declared service")
		}
		svc.Start = b
		repo.Services[name] = svc
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	c.w.Config.Repositories[*id] = repo
	if p := c.w.Config.Validate(); len(p) > 0 {
		delete(c.w.Config.Repositories, *id)
		return nil, errors.New(strings.Join(p, "; "))
	}
	if err := c.w.SaveConfig(); err != nil {
		return nil, err
	}
	if err := c.w.Local.Save(); err != nil {
		return nil, err
	}
	r := &Result{}
	for _, u := range c.w.Config.UnitsOf(*id) {
		t, _ := c.w.Config.Resolve(ws.Production, u)
		r.Say("%s: goes live from %s; work starts from %s.", u, describeTarget(t), c.w.Config.StartBranch(u))
	}
	save(c, r, "workspace.yaml", "repo: connect "+*id, []string{"workspace.yaml"})
	if _, err := os.Stat(c.w.Path("knowledge", "production", "git-flow", *id+".md")); err != nil {
		r.Next = &Next{Offer: fmt.Sprintf("Write the flow note for %s: which branch feeds which environment, who merges, and release habits?", *id),
			Options: []Option{{Label: "Yes", Covers: "writing knowledge/production/git-flow/" + *id + ".md"}, {Label: "Later"}}}
	}
	return r, nil
}

func describeTarget(t ws.Target) string {
	s := t.Branch
	if t.Release != "" {
		s += " by tag " + t.Release
	}
	return s
}

func repoClone(c *ctx, args []string) (*Result, error) {
	fs := c.flags("repo clone")
	id := fs.String("id", "", "")
	path := fs.String("path", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	repo, ok := c.w.Config.Repositories[*id]
	if !ok {
		return nil, fmt.Errorf("no repository %q", *id)
	}
	if dir := c.w.RepoPath(*id); dir != "" {
		return &Result{Lines: []string{fmt.Sprintf("%s is already checked out at %s.", *id, dir)}}, nil
	}
	if repo.URL == "" {
		return nil, fmt.Errorf("%s has no URL to clone from", *id)
	}
	dest := *path
	if dest == "" {
		dest = filepath.Join("repositories", *id)
	}
	full := dest
	if !filepath.IsAbs(full) {
		full = c.w.Path(dest)
	}
	if _, err := gitx.Run(c.w.Root, "clone", "--quiet", repo.URL, full); err != nil {
		return nil, err
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if c.w.Local.Repositories == nil {
		c.w.Local.Repositories = map[string]ws.LocalRepo{}
	}
	c.w.Local.Repositories[*id] = ws.LocalRepo{Path: dest}
	if err := c.w.Local.Save(); err != nil {
		return nil, err
	}
	return &Result{Lines: []string{fmt.Sprintf("Cloned %s to %s.", *id, dest)}}, nil
}

func repoList(c *ctx, args []string) (*Result, error) {
	r := &Result{Data: c.w.Config.Repositories}
	for _, id := range keys(c.w.Config.Repositories) {
		where := "not checked out here"
		if dir := c.w.RepoPath(id); dir != "" {
			where = dir
		}
		r.Say("%s (%s)", id, where)
		for _, u := range c.w.Config.UnitsOf(id) {
			if u.Service != "" {
				r.Say("  service %s at %s", u.Service, c.w.Config.Repositories[id].Services[u.Service].Path)
			}
		}
	}
	return r, nil
}

// noMemberLine is said wherever a command needs to know who is asking and this
// machine has not joined yet, as on a fresh clone.
const noMemberLine = "No member is set on this machine: run join MEMBER"

// noMember reports whether this machine has no member, and if so says so and
// offers join for each member file.
func noMember(c *ctx, r *Result) bool {
	if c.w.Local.Member != "" {
		return false
	}
	r.Say("%s", noMemberLine)
	r.Next = joinNext(c)
	return true
}

// joinNext offers join for each member file.
func joinNext(c *ctx) *Next {
	ms, _ := c.w.Members()
	n := &Next{Offer: "Which member are you on this machine?", Why: "join saves who you are in .local/, which a fresh clone does not have"}
	for _, id := range keys(ms) {
		label := id
		if ms[id].Name != "" {
			label = ms[id].Name + " (" + id + ")"
		}
		n.Options = append(n.Options, Option{Label: label, Covers: "join " + id})
	}
	return n
}
