package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"
	assets "github.com/kaotypr/context-circuit-source"
	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

func init() {
	register(command{name: "migrate", usage: "[--confirm] [--author MEMBER] " + migrateEnvUsage, summary: "preview, then make one commit on its own branch moving a 2.6 workspace to schema 4, each note under the environment it describes; on an early 3.0 workspace, split each plan.md into plan files", run: migrate, noWorkspace: true})
}

type v2Config struct {
	Version             int                               `yaml:"version"`
	Name                string                            `yaml:"name"`
	Purpose             string                            `yaml:"purpose"`
	WorkspaceRepository *ws.RepoRemote                    `yaml:"workspace_repository"`
	Repositories        map[string]ws.RepoRemote          `yaml:"repositories"`
	Knowledge           map[string]ws.KnowledgeRepository `yaml:"knowledge_repositories"`
	KnowledgeReviewDays int                               `yaml:"knowledge_review_days"`
	Relationships       []ws.Relationship                 `yaml:"relationships"`
	CLIRegistry         map[string]string                 `yaml:"cli_registry"`
}

type v2Member struct {
	Name     string   `yaml:"name"`
	Band     *int     `yaml:"band"`
	Language string   `yaml:"language"`
	Tone     string   `yaml:"tone"`
	Roles    []string `yaml:"roles"`
}

type v2Record struct {
	ID           string   `yaml:"id"`
	CreatedBy    string   `yaml:"created_by"`
	CreatedAt    string   `yaml:"created_at"`
	ApprovedAt   string   `yaml:"approved_at"`
	Intent       string   `yaml:"intent"`
	Repositories []string `yaml:"repositories"`
	DependsOn    []string `yaml:"depends_on"`
	CompletedAt  string   `yaml:"completed_at"`
	path         string
	body         string
	archived     bool
	slug         string
	title        string
}

var recordFile = regexp.MustCompile(`^(i[0-9]{3,}|p[0-9]{4,})-([a-z][a-z0-9-]*)(\.md)?$`)
var catalogLine = regexp.MustCompile(`^\s*-\s+\[([^\]]+)\]\(([^)]+)\)\s*(\{[^}]*\})?\s*[—-]+\s*(.*)$`)
var reviewedRe = regexp.MustCompile(`reviewed\s+(\d{4}-\d{2}-\d{2})`)

// Step is one migration step, for the preview.
type Step struct {
	What string `json:"what"`
}

func migrate(c *ctx, args []string) (*Result, error) {
	fs := c.flags("migrate")
	confirm := fs.Bool("confirm", false, "")
	author := fs.String("author", "", "")
	var o migrateChoices
	o.flags(fs)
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	return migrateWith(c, *confirm, *author, &o)
}

func migrateWith(c *ctx, confirm bool, author string, o *migrateChoices) (*Result, error) {
	root, err := c.root()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(root, "workspace.yaml"))
	if err != nil {
		return nil, err
	}
	var old v2Config
	if err := yaml.Unmarshal(data, &old); err != nil {
		return nil, fmt.Errorf("workspace.yaml: %w", err)
	}
	if old.Version == ws.Schema {
		if o.any() {
			return nil, usage("environments and notes are chosen when a 2.6 workspace moves; here use env add and knowledge gather --env")
		}
		return splitPlanFiles(c, confirm)
	}
	if old.Version != 3 {
		return nil, fmt.Errorf("migrate moves schema 3 (Context Circuit 2.x) to 4; this workspace is schema %d", old.Version)
	}
	isRepo := gitx.IsRepo(root)
	if isRepo && !gitx.Clean(root) {
		return nil, errors.New("the workspace has uncommitted changes; commit or put them aside, pull, and run migrate again")
	}
	plan, err := planMigration(root, &old, author, c.Version, o)
	if err != nil {
		return nil, err
	}
	r := &Result{Data: plan.steps}
	r.Say("Migration to Context Circuit 3.0 (schema 4):")
	for _, s := range plan.steps {
		r.Say("  %s", s.What)
	}
	if len(plan.undecided) > 0 {
		r.Say("To decide before the move:")
		for _, s := range plan.undecided {
			r.Say("  %s", s)
		}
	}
	if len(plan.undecidedNotes) > 0 {
		r.Say("These notes name code a test environment changed, so they may not describe production. Read each against both branches and place it with --note PATH=ENV, or say what all of context/ described with --context ENV:")
		for _, s := range plan.undecidedNotes {
			r.Say("  %s", s)
		}
	}
	if len(plan.suspect) > 0 {
		r.Say("These notes mention work that may not be live yet; context/ is moved as a description of production:")
		for _, s := range plan.suspect {
			r.Say("  %s", s)
		}
	}
	if len(plan.unconfirmed) > 0 {
		r.Say("These notes keep their reviewed date, because no repository they name is both connected and cloned on this machine to find the commit at that date; the next fold or knowledge check replaces it:")
		for _, s := range plan.unconfirmed {
			r.Say("  %s", s)
		}
	}
	if len(plan.edited) > 0 {
		r.Say("These files differ from the 2.6 template, so they may hold the team's own text, which this commit replaces or removes; carry it over into the 3.0 files. A workspace made from an older 2.x template lists files nobody edited too:")
		for _, s := range plan.edited {
			r.Say("  %s", s)
		}
	}
	if len(plan.review) > 0 {
		r.Say("Files to review: they are not part of the template and still mention intent/, plans/, context/ or .context-circuit/; migrate leaves them as they are:")
		for _, s := range plan.review {
			r.Say("  %s", s)
		}
	}
	open := len(plan.undecided) + len(plan.undecidedNotes)
	if confirm && open > 0 {
		return nil, fmt.Errorf("nothing was moved: %s to decide first:\n  %s", count(open, "thing"), strings.Join(append(plan.undecided, plan.undecidedNotes...), "\n  "))
	}
	if !confirm && open > 0 {
		r.Next = plan.ask(o)
		return r, nil
	}
	if !confirm {
		r.Next = &Next{Offer: "Make this one commit on its own branch, for the team to review and merge as one workspace request?",
			Options: []Option{{Label: "Yes", Covers: "migrate --confirm with the same choices: a branch cc-migrate-3.0.0 with one commit"}, {Label: "Not now"}},
			Why:     "nothing is rewritten in place on main"}
		if len(plan.suspect) > 0 {
			r.Next.Offer = "Did context/ describe production? " + r.Next.Offer
		}
		return r, nil
	}
	if isRepo {
		if _, err := gitx.Run(root, "switch", "--quiet", "-c", "cc-migrate-3.0.0"); err != nil {
			return nil, err
		}
	}
	if err := plan.apply(root, isRepo); err != nil {
		return nil, err
	}
	missing := carryExtensionCache(root)
	if isRepo {
		if _, err := gitx.Run(root, "add", "-A"); err != nil {
			return nil, err
		}
		if _, err := gitx.Run(root, "commit", "--quiet", "--no-verify", "-m", "migrate: move the workspace to Context Circuit 3.0 (schema 4)"); err != nil {
			return nil, err
		}
	}
	r.Say("Done: one commit on branch cc-migrate-3.0.0. Open a workspace request for the team to review; rollback is reverting that commit and reinstalling 2.6.")
	r.Say("After it is merged, each member's agent pulls, installs 3.0 and runs join MEMBER once on each computer: 3.0 keeps who you are in .local/, which a pull does not bring.")
	if line := extensionSyncLine(missing); line != "" {
		r.Say("%s", line)
	}
	if len(o.testEnvs) > 0 {
		name, _, _ := strings.Cut(o.testEnvs[0], "=")
		r.Next = &Next{Offer: fmt.Sprintf("Turn on the production gate, so production only gets changes someone tried and confirmed in %s?", name), Options: []Option{{Label: "Yes", Covers: "env set production --after " + name}, {Label: "Not now"}}}
		return r, nil
	}
	r.Next = &Next{Offer: "Add a test environment now, and turn on the production gate?", Options: []Option{{Label: "Yes", Covers: "env add, then env set production --after"}, {Label: "Later"}}}
	return r, nil
}

// ask offers the next open choice: environments first, since the notes are
// compared against them.
func (m *migration) ask(o *migrateChoices) *Next {
	if len(m.foundEnvs) > 0 {
		n := &Next{Offer: "Which of these is a test environment, where a change waits before it is live?", Why: "a note about work that is only there must not be recorded as live"}
		for _, e := range m.foundEnvs {
			n.Options = append(n.Options, Option{Label: e, Covers: "migrate --test-env " + e + ", which previews again"})
		}
		n.Options = append(n.Options, Option{Label: "None", Covers: "migrate --production-only"})
		return n
	}
	if len(m.undecided) > 0 {
		return &Next{Offer: "Which branch is live in each repository named above?", Options: []Option{{Label: "As suggested", Covers: "migrate with those --production-branch choices, which previews again"}, {Label: "Another branch"}}}
	}
	name, _, _ := strings.Cut(o.testEnvs[0], "=")
	return &Next{Offer: "Place each note under the environment it describes, as read from the code?", Options: []Option{
		{Label: "Yes", Covers: "migrate with a --note PATH=ENV for each, which previews again"},
		{Label: "All of context/ described " + name, Covers: "migrate --context " + name},
		{Label: "All of it described production", Covers: "migrate --context production"}}}
}

type migration struct {
	steps          []Step
	undecided      []string // environment choices a person has not made
	foundEnvs      []string // branches that read as test environments
	undecidedNotes []string // notes that may describe a test environment
	suspect        []string
	unconfirmed    []string    // notes whose reviewed date found no production commit
	review         []string    // files outside the template that mention 2.6 paths
	edited         []string    // 2.6 template files that differ from it and are replaced or removed
	moves          [][2]string // git mv from, to
	writes         map[string][]byte
	removes        []string
	ignore         []string // .gitignore lines of the template
}

// ignoreLines are the patterns of a .gitignore.
func ignoreLines(b []byte) []string {
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// oldRoles reads 2.6 role settings (host, then role) as roles.yaml has them
// (role, then host). A setting that only inherits says nothing, so it is left
// out.
func oldRoles(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	var old struct {
		Hosts map[string]map[string]struct {
			Model  string `yaml:"model"`
			Effort string `yaml:"effort"`
		} `yaml:"hosts"`
	}
	if err := yaml.Unmarshal(b, &old); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	roles := map[string]any{}
	for host, settings := range old.Hosts {
		for role, v := range settings {
			if orInherit(v.Model) == "inherit" && orInherit(v.Effort) == "inherit" {
				continue
			}
			hosts, _ := roles[role].(map[string]any)
			if hosts == nil {
				hosts = map[string]any{}
				roles[role] = hosts
			}
			hosts[host] = map[string]any{"model": orInherit(v.Model), "effort": orInherit(v.Effort)}
		}
	}
	return roles, nil
}

func (m *migration) say(format string, a ...any) {
	m.steps = append(m.steps, Step{What: fmt.Sprintf(format, a...)})
}

func planMigration(root string, old *v2Config, author, cli string, o *migrateChoices) (*migration, error) {
	m := &migration{writes: map[string][]byte{}}
	cfg := ws.NewConfig(old.Name, old.Purpose)
	cfg.WorkspaceRepository = old.WorkspaceRepository
	cfg.Relationships = old.Relationships
	cfg.Knowledge = old.Knowledge
	cfg.CLIRegistry = old.CLIRegistry
	for id, r := range old.Repositories {
		cfg.Repositories[id] = ws.Repository{URL: r.URL, DefaultBranch: r.DefaultBranch}
	}
	checkout := oldCheckouts(root)
	envs := "production"
	for _, v := range o.testEnvs {
		name, _, _ := strings.Cut(v, "=")
		envs += ", " + name
	}
	m.say("workspace.yaml: schema 3 to 4, with these environments: %s; each repository's default branch is its production branch unless named otherwise", envs)
	if err := m.declareEnvs(cfg, o, checkout); err != nil {
		return nil, err
	}
	data, err := cfg.Marshal()
	if err != nil {
		return nil, err
	}
	m.writes["workspace.yaml"] = data
	roles, err := oldRoles(filepath.Join(root, ".context-circuit", "role-tiering.yaml"))
	if err != nil {
		return nil, err
	}
	v3files, err := assets.V3Files(cli)
	if err != nil {
		return nil, err
	}
	old26, err := assets.Files()
	if err != nil {
		return nil, err
	}
	for p := range old26 {
		if _, keep := v3files[p]; keep || p == "workspace.yaml" || p == "members.yaml" || p == ".gitignore" || strings.HasPrefix(p, "context/") || strings.HasPrefix(p, "intent/") || strings.HasPrefix(p, "plans/") || strings.HasPrefix(p, "sources/") {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			m.removes = append(m.removes, p)
		}
	}
	for p, b := range v3files {
		if p == "workspace.yaml" || p == ".gitignore" {
			continue
		}
		m.writes[p] = b
	}
	m.say("the 2.6 template files (15 skills, launcher, docs) are replaced by the 3.0 template under .context-circuit/ with 8 skills; AGENTS.md, CLAUDE.md and GEMINI.md are replaced")
	if len(roles) > 0 {
		b, err := yaml.Marshal(map[string]any{"roles": roles})
		if err != nil {
			return nil, err
		}
		m.writes[rolesFile] = append([]byte("# Roles shared by the team. Personal overrides live in .local/.\n"), b...)
		m.say("the team's agent role settings move from .context-circuit/role-tiering.yaml to %s", rolesFile)
	}
	if _, err := os.Stat(filepath.Join(root, extensionsFile)); err == nil {
		m.say("%s stays as it is: an extension written for 2.6 keeps working, its stage names are read as the 3.0 ones, this machine's cached copies are copied to .local/extensions/, and its scripts ask to be allowed again on each machine", extensionsFile)
	}
	m.ignore = ignoreLines(v3files[".gitignore"])
	pin := strings.TrimSpace(string(v3files[".context-circuit/CLI_VERSION"]))
	m.say("the CLI pin moves to %s in .context-circuit/CLI_VERSION, where a 2.6 CLI also reads it, so a 2.6 CLI refuses this workspace and names %s to install", pin, pin)
	if b, err := os.ReadFile(filepath.Join(root, ".claude", "settings.json")); err == nil {
		merged, err := mergeClaudeSettings(b, v3files[".claude/settings.json"])
		if err != nil {
			return nil, fmt.Errorf(".claude/settings.json: %w", err)
		}
		m.writes[".claude/settings.json"] = merged
		m.say(".claude/settings.json: the 3.0 launcher permissions are added; the workspace's own entries are kept")
	}
	if b, err := os.ReadFile(filepath.Join(root, ".tembiter", "config.json")); err == nil {
		version := "v" + strings.TrimSpace(string(v3files[".context-circuit/VERSION"]))
		out, from, err := setTembiterVersion(b, version)
		if err != nil {
			return nil, fmt.Errorf(".tembiter/config.json: %w", err)
		}
		if out != nil {
			m.writes[".tembiter/config.json"] = out
			m.say(".tembiter/config.json: template version %s to %s, so the next template sync starts from 3.0; other keys are kept", from, version)
		}
	}

	// Members.
	var roster struct {
		Members map[string]v2Member `yaml:"members"`
	}
	if b, err := os.ReadFile(filepath.Join(root, "members.yaml")); err == nil {
		if err := yaml.Unmarshal(b, &roster); err != nil {
			return nil, fmt.Errorf("members.yaml: %w", err)
		}
	}
	var maintainer string
	for _, id := range keys(roster.Members) {
		v := roster.Members[id]
		mem := ws.Member{ID: id, Name: v.Name, Language: v.Language, Tone: v.Tone, Roles: v.Roles}
		b, _ := yaml.Marshal(mem)
		m.writes["members/"+id+".yaml"] = b
		for _, r := range v.Roles {
			if r == "maintainer" && maintainer == "" {
				maintainer = id
			}
		}
	}
	if len(roster.Members) > 0 {
		m.removes = append(m.removes, "members.yaml")
		m.say("members.yaml: one file per member under members/; bands dropped")
	}
	if author == "" {
		author = maintainer
	}
	if author == "" && len(roster.Members) > 0 {
		author = keys(roster.Members)[0]
	}

	// Knowledge.
	if st, err := os.Stat(filepath.Join(root, "context")); err == nil && st.IsDir() {
		catalog := readCatalog(filepath.Join(root, "context", "INDEX.md"))
		var files []string
		err := filepath.WalkDir(filepath.Join(root, "context"), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			relp, _ := filepath.Rel(filepath.Join(root, "context"), p)
			if relp = filepath.ToSlash(relp); relp != "INDEX.md" {
				files = append(files, relp)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		placed, err := m.placeNotes(root, files, cfg, o, checkout)
		if err != nil {
			return nil, err
		}
		for _, relp := range files {
			if err := m.moveNote(root, relp, placed, catalog, cfg, checkout); err != nil {
				return nil, err
			}
		}
		m.removes = append(m.removes, "context/INDEX.md")
		m.say("context/ moves to knowledge/production/; each catalog line moves into its note's header, with the reviewed date turned into the commit its environment had at that date")
		for _, e := range cfg.TestEnvs() {
			var there []string
			for _, f := range files {
				if placed[f] == e.Name {
					there = append(there, f)
				}
			}
			if len(there) > 0 {
				m.say("these notes describe %s and move to knowledge/%s/ instead: %s", e.Name, e.Name, strings.Join(there, ", "))
			}
		}
	}

	// Records.
	records, err := readRecords(root)
	if err != nil {
		return nil, err
	}
	byID := map[string]*v2Record{}
	for _, r := range records {
		byID[r.ID] = r
	}
	plansOf := map[string][]*v2Record{}
	for _, r := range records {
		if strings.HasPrefix(r.ID, "p") && r.Intent != "" {
			plansOf[r.Intent] = append(plansOf[r.Intent], r)
		}
	}
	tasks, done := 0, 0
	names := map[ws.TaskName]bool{}
	makeTask := func(lead *v2Record, plans []*v2Record, carried bool) {
		owner := lead.CreatedBy
		if owner == "" {
			owner = author
		}
		if owner == "" {
			owner = "unknown"
		}
		n := ws.TaskName{Member: owner, Slug: lead.slug}
		if names[n] {
			// 2.6 told records apart by ID; a task is known by its name.
			n.Slug = slugWithID(lead.slug, lead.ID)
			for i := 2; names[n]; i++ {
				n.Slug = slugWithID(lead.slug, fmt.Sprintf("%s-%d", lead.ID, i))
			}
			m.say("%s becomes %s, because %s already has a task named %s", lead.ID, n, owner, lead.slug)
		}
		names[n] = true
		dir := "tasks/"
		// 2.6 records completion on plans (completed_at); an intent is done
		// when every plan it has is done, and an intent with no plans only
		// by its own completed_at or archive folder.
		completedAt := lead.CompletedAt
		archived := lead.archived || completedAt != ""
		if len(plans) > 0 {
			allDone := true
			for _, p := range plans {
				if p.CompletedAt == "" && !p.archived {
					allDone = false
				}
				if p.CompletedAt > completedAt {
					completedAt = p.CompletedAt
				}
			}
			archived = allDone
			if !allDone {
				completedAt = ""
			}
		}
		if archived {
			done++
		}
		if archived {
			dir += "_archive/"
		}
		dir += n.Member + "/" + n.Slug
		aliases := []string{lead.ID}
		for _, p := range plans {
			if p != lead {
				aliases = append(aliases, p.ID)
			}
		}
		// A plan folder's supporting files move beside the plan files, and the
		// links to them follow.
		leadBody := lead.body
		for _, p := range plans {
			files := supportingFiles(root, p.path)
			if len(files) == 0 {
				continue
			}
			folder := path.Base(p.path)
			for _, f := range files {
				m.moves = append(m.moves, [2]string{p.path + "/" + f, dir + "/plans/" + folder + "/" + f})
			}
			m.say("%s/: supporting files move to %s/plans/%s/: %s", p.path, dir, folder, strings.Join(files, ", "))
			if p == lead {
				leadBody = relink(p.body, files, "plans/"+folder)
			}
			p.body = relink(p.body, files, folder)
		}
		in := ws.Intent{Task: n.String(), Title: lead.title, Author: owner, Created: lead.CreatedAt, Aliases: aliases, CarriedOver: carried}
		body := leadBody
		if carried {
			body = "# " + lead.title + "\n\n## Goal\n\nCarried over from plan " + lead.ID + ": its stated outcome.\n\n" + leadBody
		}
		if lead.ApprovedAt != "" || carried {
			in.Approval = &ws.Approval{By: owner, Text: "approved in Context Circuit 2.6", At: lead.ApprovedAt, Proceed: "plan", BodyHash: ws.BodyHash(body)}
		}
		b, _ := ws.Encode(in, body)
		m.writes[dir+"/intent.md"] = b
		if len(plans) > 0 {
			for name, data := range migratePlans(root, cfg, plans) {
				m.writes[dir+"/plans/"+name] = data
			}
		}
		lg := ws.Log{Task: n.String(), Driver: owner, CompletedAt: completedAt, Events: []ws.Event{{Kind: "migrated", At: lead.CreatedAt, Text: "carried over from 2.6 as " + strings.Join(aliases, ", ")}}}
		if archived {
			lg.Events = append(lg.Events, ws.Event{Kind: "closed", At: completedAt, Text: "completed in Context Circuit 2.6"})
		}
		b, _ = ws.Encode(lg, "# Log\n\n- carried over from Context Circuit 2.6\n")
		m.writes[dir+"/log.md"] = b
		m.removes = append(m.removes, lead.path)
		for _, p := range plans {
			if p != lead {
				m.removes = append(m.removes, p.path)
			}
		}
		tasks++
	}
	for _, r := range records {
		switch {
		case strings.HasPrefix(r.ID, "i"):
			makeTask(r, plansOf[r.ID], false)
		case r.Intent == "" || byID[r.Intent] == nil:
			makeTask(r, []*v2Record{r}, true)
		}
	}
	if tasks > 0 {
		m.say("%d intent(s) and their plans become tasks under tasks/<author>/<slug>/; each plan becomes a file under the task's plans/, its dependencies become after lines, and old IDs stay as aliases", tasks)
		if done > 0 {
			m.say("%d of them were completed in 2.6 and become closed tasks under tasks/_archive/, with their completion time in the log", done)
		}
	}
	for _, p := range []string{".context-circuit/ids", "intent/README.md", "plans/README.md"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			m.removes = append(m.removes, p)
		}
	}
	m.say(".context-circuit/ids is removed; member.local.yaml and repositories.local.yaml move to .local/ on each machine")
	m.say("in-flight cc/<plan>/<repo> branches stay where they are and are recorded on their plan")
	m.review = filesToReview(root, m, v3files)
	m.edited = editedTemplateFiles(root, m, old26)
	return m, nil
}

// editedTemplateFiles are the 2.6 template files that differ from the 2.6
// template and that the migration replaces or removes, so the team can carry
// its own text over. Files it merges keep the workspace's entries and are left
// out.
func editedTemplateFiles(root string, m *migration, old26 map[string][]byte) []string {
	removed := map[string]bool{}
	for _, p := range m.removes {
		removed[p] = true
	}
	var out []string
	for _, p := range keys(old26) {
		if p == ".claude/settings.json" || p == ".tembiter/config.json" {
			continue
		}
		if _, written := m.writes[p]; !written && !removed[p] {
			continue
		}
		cur, err := os.ReadFile(filepath.Join(root, p))
		if err != nil || bytes.Equal(cur, old26[p]) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// oldPathMention matches a mention of a 2.6 workspace path.
var oldPathMention = regexp.MustCompile(`(^|[^A-Za-z0-9_./-])(intent/|plans/|context/|\.context-circuit/)`)

// filesToReview lists the workspace's own files, outside the template and the
// records migrate moves, that still mention a 2.6 path.
func filesToReview(root string, m *migration, v3files map[string][]byte) []string {
	skip := map[string]bool{}
	for _, p := range m.removes {
		skip[p] = true
	}
	for _, mv := range m.moves {
		skip[mv[0]] = true
	}
	for p := range m.writes {
		skip[p] = true
	}
	var paths []string
	if gitx.IsRepo(root) {
		out, _ := gitx.Run(root, "ls-files")
		paths = strings.Split(out, "\n")
	}
	var res []string
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" || skip[p] || v3files[p] != nil {
			continue
		}
		if strings.HasPrefix(p, "context/") || strings.HasPrefix(p, "intent/") || strings.HasPrefix(p, "plans/") || strings.HasPrefix(p, ".context-circuit/") || strings.HasPrefix(p, ".tembiter/") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, p))
		if err != nil || len(b) > 1<<20 || bytes.IndexByte(b, 0) >= 0 {
			continue
		}
		if oldPathMention.Match(b) {
			res = append(res, p)
		}
	}
	sort.Strings(res)
	return res
}

// mergeClaudeSettings moves the workspace's Claude Code settings to the 3.0
// launcher: each permission for the 3.0.0-rc.1 launcher under .cc/ moves to
// .context-circuit/, the template's entries are added, and every other entry
// and key is kept.
func mergeClaudeSettings(current, template []byte) ([]byte, error) {
	var cur, tmpl map[string]any
	if err := json.Unmarshal(current, &cur); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(template, &tmpl); err != nil {
		return nil, err
	}
	if cur == nil {
		cur = map[string]any{}
	}
	perms, _ := cur["permissions"].(map[string]any)
	if perms == nil {
		perms = map[string]any{}
		cur["permissions"] = perms
	}
	var allow []any
	seen := map[string]bool{}
	add := func(v any) {
		if s, ok := v.(string); ok {
			s = strings.ReplaceAll(s, ".cc/cli", ".context-circuit/cli")
			if seen[s] {
				return
			}
			seen[s] = true
			v = s
		}
		allow = append(allow, v)
	}
	if list, ok := perms["allow"].([]any); ok {
		for _, v := range list {
			add(v)
		}
	}
	if tp, ok := tmpl["permissions"].(map[string]any); ok {
		if list, ok := tp["allow"].([]any); ok {
			for _, v := range list {
				add(v)
			}
		}
	}
	perms["allow"] = allow
	out, err := json.MarshalIndent(cur, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

var tembiterVersion = regexp.MustCompile(`("version"\s*:\s*)"([^"]*)"`)

// setTembiterVersion points a tembiter project file at the new template
// version, changing only that value. It returns nil when nothing changes.
func setTembiterVersion(data []byte, version string) ([]byte, string, error) {
	var cfg struct {
		Template *struct {
			Version string `json:"version"`
		} `json:"template"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, "", err
	}
	if cfg.Template == nil || cfg.Template.Version == "" || cfg.Template.Version == version {
		return nil, "", nil
	}
	from := cfg.Template.Version
	at := bytes.Index(data, []byte(`"template"`))
	loc := tembiterVersion.FindSubmatchIndex(data[at:])
	if loc == nil {
		return nil, "", errors.New("no template version to update")
	}
	out := append([]byte{}, data[:at+loc[4]]...)
	out = append(out, version...)
	out = append(out, data[at+loc[5]:]...)
	return out, from, nil
}

type catalogEntry struct {
	title, answers, reviewed string
	repos, terms             []string
}

func readCatalog(path string) map[string]catalogEntry {
	res := map[string]catalogEntry{}
	data, err := os.ReadFile(path)
	if err != nil {
		return res
	}
	for _, line := range strings.Split(string(data), "\n") {
		mm := catalogLine.FindStringSubmatch(line)
		if mm == nil || strings.Contains(mm[2], "://") {
			continue
		}
		e := catalogEntry{title: mm[1]}
		if mm[3] != "" {
			for _, r := range strings.Split(strings.Trim(mm[3], "{}"), ",") {
				if r = strings.TrimSpace(r); r != "" {
					e.repos = append(e.repos, r)
				}
			}
		}
		rest := mm[4]
		if rv := reviewedRe.FindStringSubmatch(rest); rv != nil {
			e.reviewed = rv[1]
		}
		parts := strings.Split(rest, "·")
		if len(parts) > 0 {
			e.answers = strings.TrimSpace(parts[0])
		}
		if len(parts) > 1 {
			for _, t := range strings.Split(parts[1], ",") {
				if t = strings.TrimSpace(t); t != "" {
					e.terms = append(e.terms, t)
				}
			}
		}
		res[strings.TrimPrefix(mm[2], "./")] = e
	}
	return res
}

// moveNote plans one file of context/ into its environment's folder, with its
// catalog line in its header.
func (m *migration) moveNote(root, relp string, placed map[string]string, catalog map[string]catalogEntry, cfg *ws.Config, checkout func(string) string) error {
	env := placed[relp]
	dest := "knowledge/" + env + "/" + relp
	m.moves = append(m.moves, [2]string{"context/" + relp, dest})
	if !strings.HasSuffix(relp, ".md") {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(root, "context", filepath.FromSlash(relp)))
	if err != nil {
		return err
	}
	body := rehome(string(data), relp, placed)
	if body != string(data) {
		m.writes[dest] = []byte(body)
	}
	if e, ok := catalog[relp]; ok {
		doc, _ := ws.ParseDoc([]byte(body))
		head := map[string]any{}
		_ = doc.Decode(&head)
		head["title"] = e.title
		if e.answers != "" {
			head["answers"] = e.answers
		}
		if len(e.terms) > 0 {
			head["terms"] = e.terms
		}
		if e.reviewed != "" {
			conf := map[string]string{}
			for _, repo := range e.repos {
				r, ok := cfg.Repositories[repo]
				if !ok {
					continue
				}
				branch := r.DefaultBranch
				if t, ok := cfg.Resolve(env, ws.Unit{Repo: repo}); ok {
					branch = t.Branch
				}
				if sha := commitAt(checkout(repo), branch, e.reviewed); sha != "" {
					conf[repo] = sha
				}
			}
			if len(conf) > 0 {
				head["confirmed"] = conf
			} else {
				head["reviewed"] = e.reviewed
				m.unconfirmed = append(m.unconfirmed, dest+" (reviewed "+e.reviewed+")")
			}
		}
		m.writes[dest], _ = ws.Encode(head, doc.Body)
	}
	if env != ws.Production {
		return nil
	}
	l := strings.ToLower(body)
	for _, w := range []string{"unreleased", "not yet released", "only in staging", "planned", "upcoming"} {
		if strings.Contains(l, w) {
			m.suspect = append(m.suspect, dest)
			break
		}
	}
	return nil
}

func commitAt(dir, branch, date string) string {
	if dir == "" {
		return ""
	}
	ref := gitx.BranchRef(dir, branch)
	if ref == "" {
		return ""
	}
	out, _ := gitx.Run(dir, "rev-list", "-n1", "--before="+date+"T23:59:59", ref)
	return out
}

func branchExists(root string, cfg *ws.Config, repo, branch string) bool {
	dir := filepath.Join(root, "repositories", repo)
	return gitx.IsRepo(dir) && gitx.BranchRef(dir, branch) != ""
}

// supportingFiles lists the files in a 2.6 plan folder other than plan.md, or
// nothing when the plan is a single file.
func supportingFiles(root, folder string) []string {
	base := filepath.Join(root, filepath.FromSlash(folder))
	var res []string
	_ = filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		f, _ := filepath.Rel(base, p)
		if f = filepath.ToSlash(f); f != "plan.md" && f != "." {
			res = append(res, f)
		}
		return nil
	})
	return res
}

// relink points a plan's Markdown links to its supporting files at folder.
func relink(body string, files []string, folder string) string {
	for _, f := range files {
		link := regexp.MustCompile(`(\]\(<?)(?:\./)?(` + regexp.QuoteMeta(f) + `[)#>\s])`)
		body = link.ReplaceAllString(body, "${1}"+strings.ReplaceAll(folder, "$", "$$")+"/${2}")
	}
	return body
}

// slugWithID adds a record's ID to its slug, within a slug's length limit.
func slugWithID(slug, id string) string {
	if most := 64 - len(id) - 1; len(slug) > most {
		slug = strings.TrimRight(slug[:most], "-")
	}
	return slug + "-" + id
}

func readRecords(root string) ([]*v2Record, error) {
	var res []*v2Record
	for _, base := range []string{"intent", "plans"} {
		for _, sub := range []string{"", "_archive"} {
			dir := filepath.Join(root, base, sub)
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				mm := recordFile.FindStringSubmatch(e.Name())
				if mm == nil {
					continue
				}
				p := filepath.Join(dir, e.Name())
				if e.IsDir() {
					p = filepath.Join(p, "plan.md")
				}
				data, err := os.ReadFile(p)
				if err != nil {
					continue
				}
				doc, err := ws.ParseDoc(data)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", p, err)
				}
				var r v2Record
				if err := doc.Decode(&r); err != nil {
					return nil, fmt.Errorf("%s: %w", p, err)
				}
				rp, _ := filepath.Rel(root, filepath.Join(dir, e.Name()))
				r.path, r.body, r.archived, r.slug = filepath.ToSlash(rp), doc.Body, sub != "", mm[2]
				r.title = firstHeading(doc.Body, mm[2])
				res = append(res, &r)
			}
		}
	}
	sort.Slice(res, func(i, j int) bool { return res[i].ID < res[j].ID })
	return res, nil
}

func firstHeading(body, fallback string) string {
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "# ") {
			return strings.TrimSpace(l[2:])
		}
	}
	return fallback
}

func (m *migration) apply(root string, isRepo bool) error {
	for _, mv := range m.moves {
		dst := filepath.Join(root, mv[1])
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if isRepo && gitx.OK(root, "ls-files", "--error-unmatch", mv[0]) {
			if _, err := gitx.Run(root, "mv", mv[0], mv[1]); err != nil {
				return err
			}
		} else if err := os.Rename(filepath.Join(root, mv[0]), dst); err != nil {
			return err
		}
	}
	for _, p := range m.removes {
		full := filepath.Join(root, p)
		if _, err := os.Stat(full); err != nil {
			continue
		}
		if err := os.RemoveAll(full); err != nil {
			return err
		}
	}
	for p, b := range m.writes {
		if err := ws.WriteFile(filepath.Join(root, p), b); err != nil {
			return err
		}
	}
	for _, d := range []string{"context", "intent", "plans", ".claude/skills", ".agents/skills", ".cursor/skills", ".context-circuit"} {
		removeEmptyDirs(filepath.Join(root, d))
	}
	// Machine-local files move under .local/.
	local := &ws.Local{}
	if b, err := os.ReadFile(filepath.Join(root, "member.local.yaml")); err == nil {
		var id struct {
			Member string `yaml:"member"`
		}
		_ = yaml.Unmarshal(b, &id)
		local.Member = id.Member
	}
	if b, err := os.ReadFile(filepath.Join(root, "repositories.local.yaml")); err == nil {
		var bind struct {
			Bindings  map[string]ws.LocalRepo `yaml:"bindings"`
			Knowledge map[string]ws.LocalRepo `yaml:"knowledge"`
		}
		_ = yaml.Unmarshal(b, &bind)
		local.Knowledge = bind.Knowledge
		for id, bnd := range bind.Bindings {
			if local.Repositories == nil {
				local.Repositories = map[string]ws.LocalRepo{}
			}
			local.Repositories[id] = ws.LocalRepo{Path: bnd.Path}
		}
	}
	if mine, err := oldRoles(filepath.Join(root, ".context-circuit", "role-tiering.local.yaml")); err == nil && len(mine) > 0 {
		local.Roles = mine
	}
	lb, _ := yaml.Marshal(local)
	if err := ws.WriteFile(filepath.Join(root, ".local", "local.yaml"), lb); err != nil {
		return err
	}
	gi := filepath.Join(root, ".gitignore")
	cur, _ := os.ReadFile(gi)
	if merged := addIgnores(cur, m.ignore); !bytes.Equal(merged, cur) {
		if err := os.WriteFile(gi, merged, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// removeEmptyDirs deletes dir when nothing but empty folders remain in it.
func removeEmptyDirs(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	empty := true
	for _, e := range entries {
		if !e.IsDir() || !removeEmptyDirs(filepath.Join(dir, e.Name())) {
			empty = false
		}
	}
	if empty {
		return os.Remove(dir) == nil
	}
	return false
}

// migratePlans turns an intent's 2.6 plans into plan files, one per plan and
// repository. Each keeps its old id in was, and its old branch when that
// branch exists.
func migratePlans(root string, cfg *ws.Config, plans []*v2Record) map[string][]byte {
	sort.Slice(plans, func(i, j int) bool { return plans[i].ID < plans[j].ID })
	used := map[string]bool{}
	unique := func(slug string) string {
		if len(slug) > 56 {
			slug = strings.TrimRight(slug[:56], "-")
		}
		if ws.ValidID("plan", slug) != nil {
			slug = "plan"
		}
		res := slug
		for i := 2; used[res]; i++ {
			res = fmt.Sprintf("%s-%d", slug, i)
		}
		used[res] = true
		return res
	}
	t := &ws.Task{}
	byID := map[string][]string{}
	var deps [][]string
	for _, p := range plans {
		repos := p.Repositories
		if len(repos) == 0 {
			repos = []string{""}
		}
		for _, repo := range repos {
			pl := &ws.Plan{Unit: repo, Was: p.ID, Body: ws.RenameSteps(strings.TrimSpace(p.body)) + "\n"}
			slug := p.slug
			if len(repos) > 1 {
				slug += "-" + repo
			}
			pl.Slug = unique(slug)
			if repo != "" && branchExists(root, cfg, repo, "cc/"+p.ID+"/"+repo) {
				pl.Branch = "cc/" + p.ID + "/" + repo
			}
			byID[p.ID] = append(byID[p.ID], pl.Slug)
			t.Plans = append(t.Plans, pl)
			deps = append(deps, p.DependsOn)
		}
	}
	for i, pl := range t.Plans {
		var elsewhere []string
		for _, d := range deps[i] {
			if slugs, ok := byID[d]; ok && d != pl.Was {
				pl.After = append(pl.After, slugs...)
			} else {
				elsewhere = append(elsewhere, d)
			}
		}
		if len(elsewhere) > 0 {
			pl.Body += "\nIn Context Circuit 2.6 this also depended on " + strings.Join(elsewhere, ", ") + ", which belongs to another task.\n"
		}
	}
	waves, err := ws.PlanWaves(t.Plans)
	if err != nil { // a loop in the old records: keep the plans, drop the order
		var all []string
		for _, pl := range t.Plans {
			pl.Body += "\nIn Context Circuit 2.6 this depended on " + strings.Join(pl.After, ", ") + ", in a loop.\n"
			pl.After = nil
			all = append(all, pl.Slug)
		}
		waves = [][]string{all}
	}
	res := map[string][]byte{}
	for i, wave := range waves {
		for _, slug := range wave {
			pl := t.Plan(slug)
			data, _ := ws.Encode(pl, pl.Body)
			res[ws.PlanFileName(i+1, pl)] = data
		}
	}
	return res
}

// splitPlanFiles moves a schema 4 workspace made by an early 3.0 build from
// one plan.md per task to one file per plan.
func splitPlanFiles(c *ctx, confirm bool) (*Result, error) {
	root, err := c.root()
	if err != nil {
		return nil, err
	}
	w, err := ws.Open(root)
	if err != nil {
		return nil, err
	}
	names, err := w.ListTasks(true)
	if err != nil {
		return nil, err
	}
	var old []*ws.Task
	for _, n := range names {
		t, err := w.LoadTask(n)
		if err != nil {
			return nil, err
		}
		if t.HasLegacyPlan() {
			old = append(old, t)
		}
	}
	r := &Result{}
	if len(old) == 0 {
		r.Say("This workspace is already schema 4.")
		return r, nil
	}
	r.Say("This workspace is schema 4, with %s still holding one plan.md. Each part becomes its own file under plans/:", count(len(old), "task"))
	for _, t := range old {
		r.Say("  %s: %s", t.Name, count(len(t.Plans), "plan"))
	}
	if !confirm {
		r.Say("Nothing is changed yet; run migrate --confirm to do it.")
		return r, nil
	}
	if gitx.IsRepo(root) && !gitx.Clean(root) {
		return nil, errors.New("the workspace has uncommitted changes; commit or put them aside, and run migrate again")
	}
	unlock, err := w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	for _, t := range old {
		if err := t.SavePlans(); err != nil {
			return nil, err
		}
	}
	r.Say("Done. Review the change and commit it; work under way keeps its branches.")
	return r, nil
}
