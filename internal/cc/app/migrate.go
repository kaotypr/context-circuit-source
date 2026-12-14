package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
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
	register(command{name: "migrate", usage: "[--confirm] [--author MEMBER]", summary: "preview, then make one commit on its own branch moving a 2.6 workspace to schema 4", run: migrate, noWorkspace: true})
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
	if err := parse(fs, args); err != nil {
		return nil, err
	}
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
		return &Result{Lines: []string{"This workspace is already schema 4."}}, nil
	}
	if old.Version != 3 {
		return nil, fmt.Errorf("migrate moves schema 3 (Context Circuit 2.x) to 4; this workspace is schema %d", old.Version)
	}
	isRepo := gitx.IsRepo(root)
	if isRepo && !gitx.Clean(root) {
		return nil, errors.New("the workspace has uncommitted changes; commit or put them aside, pull, and run migrate again")
	}
	plan, err := planMigration(root, &old, *author)
	if err != nil {
		return nil, err
	}
	r := &Result{Data: plan.steps}
	r.Say("Migration to Context Circuit 3.0 (schema 4):")
	for _, s := range plan.steps {
		r.Say("  %s", s.What)
	}
	if len(plan.suspect) > 0 {
		r.Say("These notes mention work that may not be live yet; context/ is moved as a description of production:")
		for _, s := range plan.suspect {
			r.Say("  %s", s)
		}
	}
	if !*confirm {
		r.Next = &Next{Offer: "Make this one commit on its own branch, for the team to review and merge as one workspace request?",
			Options: []Option{{Label: "Yes", Covers: "migrate --confirm: a branch cc-migrate-3.0.0 with one commit"}, {Label: "Not now"}},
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
	if isRepo {
		if _, err := gitx.Run(root, "add", "-A"); err != nil {
			return nil, err
		}
		if _, err := gitx.Run(root, "commit", "--quiet", "--no-verify", "-m", "migrate: move the workspace to Context Circuit 3.0 (schema 4)"); err != nil {
			return nil, err
		}
	}
	r.Say("Done: one commit on branch cc-migrate-3.0.0. Open a workspace request for the team to review; rollback is reverting that commit and reinstalling 2.6.")
	r.Next = &Next{Offer: "Add a test environment now, and turn on the production gate?", Options: []Option{{Label: "Yes", Covers: "env add, then env set production --after"}, {Label: "Later"}}}
	return r, nil
}

type migration struct {
	steps   []Step
	suspect []string
	moves   [][2]string // git mv from, to
	writes  map[string][]byte
	removes []string
}

func (m *migration) say(format string, a ...any) {
	m.steps = append(m.steps, Step{What: fmt.Sprintf(format, a...)})
}

func planMigration(root string, old *v2Config, author string) (*migration, error) {
	m := &migration{writes: map[string][]byte{}}
	cfg := ws.NewConfig(old.Name, old.Purpose)
	cfg.WorkspaceRepository = old.WorkspaceRepository
	cfg.Relationships = old.Relationships
	cfg.Knowledge = old.Knowledge
	cfg.CLIRegistry = old.CLIRegistry
	for id, r := range old.Repositories {
		cfg.Repositories[id] = ws.Repository{URL: r.URL, DefaultBranch: r.DefaultBranch}
	}
	data, err := cfg.Marshal()
	if err != nil {
		return nil, err
	}
	m.writes["workspace.yaml"] = data
	m.say("workspace.yaml: schema 3 to 4, with production only; each repository's default branch is its production branch")
	v3files, err := assets.V3Files()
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
	m.say("the 2.6 template files (15 skills, launcher, docs) are replaced by the 3.0 template under .cc/ with 8 skills; AGENTS.md, CLAUDE.md and GEMINI.md are replaced")
	m.say("the CLI pin moves to 3.0.0 (a 2.6 CLI then refuses this workspace and names 3.0.0 to install)")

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
		_ = filepath.WalkDir(filepath.Join(root, "context"), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			relp, _ := filepath.Rel(filepath.Join(root, "context"), p)
			relp = filepath.ToSlash(relp)
			if relp == "INDEX.md" {
				return nil
			}
			dest := "knowledge/production/" + relp
			m.moves = append(m.moves, [2]string{"context/" + relp, dest})
			if e, ok := catalog[relp]; ok && strings.HasSuffix(relp, ".md") {
				body, _ := os.ReadFile(p)
				doc, _ := ws.ParseDoc(body)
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
						if r, ok := cfg.Repositories[repo]; ok {
							if sha := commitAt(root, repo, r.DefaultBranch, e.reviewed); sha != "" {
								conf[repo] = sha
							}
						}
					}
					if len(conf) > 0 {
						head["confirmed"] = conf
					} else {
						head["reviewed"] = e.reviewed
					}
				}
				out, _ := ws.Encode(head, doc.Body)
				m.writes[dest] = out
			}
			if strings.HasSuffix(relp, ".md") {
				b, _ := os.ReadFile(p)
				l := strings.ToLower(string(b))
				for _, w := range []string{"unreleased", "not yet released", "only in staging", "planned", "upcoming"} {
					if strings.Contains(l, w) {
						m.suspect = append(m.suspect, dest)
						break
					}
				}
			}
			return nil
		})
		m.removes = append(m.removes, "context/INDEX.md")
		m.say("context/ moves to knowledge/production/; each catalog line moves into its note's header, with the reviewed date turned into the production commit at that date")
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
	tasks := 0
	makeTask := func(lead *v2Record, plans []*v2Record, carried bool) {
		owner := lead.CreatedBy
		if owner == "" {
			owner = author
		}
		if owner == "" {
			owner = "unknown"
		}
		n := ws.TaskName{Member: owner, Slug: lead.slug}
		dir := "tasks/"
		archived := lead.archived || lead.CompletedAt != ""
		for _, p := range plans {
			if p.CompletedAt == "" && !p.archived {
				archived = false
			}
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
		in := ws.Intent{Task: n.String(), Title: lead.title, Author: owner, Created: lead.CreatedAt, Aliases: aliases, CarriedOver: carried}
		body := lead.body
		if carried {
			body = "# " + lead.title + "\n\n## Goal\n\nCarried over from plan " + lead.ID + ": its stated outcome.\n\n" + lead.body
		}
		if lead.ApprovedAt != "" || carried {
			in.Approval = &ws.Approval{By: owner, Text: "approved in Context Circuit 2.6", At: lead.ApprovedAt, Proceed: "plan", BodyHash: ws.BodyHash(body)}
		}
		b, _ := ws.Encode(in, body)
		m.writes[dir+"/intent.md"] = b
		if len(plans) > 0 {
			pl := ws.Plan{Task: n.String()}
			var pbody strings.Builder
			pbody.WriteString("# Plan: " + lead.title + "\n")
			sort.Slice(plans, func(i, j int) bool { return plans[i].ID < plans[j].ID })
			for _, p := range plans {
				repos := p.Repositories
				if len(repos) == 0 {
					repos = []string{""}
				}
				for i, repo := range repos {
					id := p.ID
					if len(repos) > 1 {
						id = fmt.Sprintf("%s-%d", p.ID, i+1)
					}
					part := ws.Part{ID: id, Unit: repo, Needs: p.DependsOn}
					if repo != "" && branchExists(root, cfg, repo, "cc/"+p.ID+"/"+repo) {
						part.Branch = "cc/" + p.ID + "/" + repo
					}
					pl.Parts = append(pl.Parts, part)
				}
				pbody.WriteString("\n## Part " + p.ID + "\n\n" + strings.TrimSpace(p.body) + "\n")
			}
			b, _ := ws.Encode(pl, pbody.String())
			m.writes[dir+"/plan.md"] = b
		}
		lg := ws.Log{Task: n.String(), Driver: owner, CompletedAt: lead.CompletedAt, Events: []ws.Event{{Kind: "migrated", At: lead.CreatedAt, Text: "carried over from 2.6 as " + strings.Join(aliases, ", ")}}}
		if archived {
			lg.Events = append(lg.Events, ws.Event{Kind: "closed", At: lead.CompletedAt})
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
		m.say("%d intent(s) and their plans become tasks under tasks/<author>/<slug>/; each plan becomes a part, its dependencies become needs, and old IDs stay as aliases", tasks)
	}
	for _, p := range []string{".context-circuit/ids", "intent/README.md", "plans/README.md"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			m.removes = append(m.removes, p)
		}
	}
	m.say(".context-circuit/ids is removed; member.local.yaml and repositories.local.yaml move to .local/ on each machine")
	m.say("in-flight cc/<plan>/<repo> branches stay where they are and are recorded on their part")
	return m, nil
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

func commitAt(root, repo, branch, date string) string {
	for _, dir := range []string{filepath.Join(root, "repositories", repo)} {
		if !gitx.IsRepo(dir) {
			continue
		}
		ref := gitx.BranchRef(dir, branch)
		if ref == "" {
			continue
		}
		out, _ := gitx.Run(dir, "rev-list", "-n1", "--before="+date+"T23:59:59", ref)
		return out
	}
	return ""
}

func branchExists(root string, cfg *ws.Config, repo, branch string) bool {
	dir := filepath.Join(root, "repositories", repo)
	return gitx.IsRepo(dir) && gitx.BranchRef(dir, branch) != ""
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
			Bindings map[string]struct {
				Path string `yaml:"path"`
			} `yaml:"bindings"`
		}
		_ = yaml.Unmarshal(b, &bind)
		for id, bnd := range bind.Bindings {
			if local.Repositories == nil {
				local.Repositories = map[string]ws.LocalRepo{}
			}
			local.Repositories[id] = ws.LocalRepo{Path: bnd.Path}
		}
	}
	lb, _ := yaml.Marshal(local)
	if err := ws.WriteFile(filepath.Join(root, ".local", "local.yaml"), lb); err != nil {
		return err
	}
	gi := filepath.Join(root, ".gitignore")
	cur, _ := os.ReadFile(gi)
	add := ""
	for _, line := range []string{".local/", ".worktrees/", "repositories/"} {
		if !bytes.Contains(cur, []byte(line)) {
			add += line + "\n"
		}
	}
	if add != "" {
		if len(cur) > 0 && !bytes.HasSuffix(cur, []byte("\n")) {
			add = "\n" + add
		}
		if err := os.WriteFile(gi, append(cur, []byte(add)...), 0o644); err != nil {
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
