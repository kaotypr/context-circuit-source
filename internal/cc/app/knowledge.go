package app

import (
	"fmt"
	"io/fs"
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
		command{name: "ask", usage: "[--query TEXT] [--env ENV]", summary: "select the production notes, the environment's changes backed by Git, and borrowed knowledge for a question (writes no prose)", run: ask},
		command{name: "check", summary: "report every finding, each with what settles it", run: check},
		command{name: "sync", summary: "share your task records, fast-forward the workspace, base branches and borrowed knowledge (never merges or resets)", run: syncCmd},
	)
}

// Note is a production note with its catalog line.
type Note struct {
	Path      string            `json:"path"`
	Title     string            `json:"title"`
	Answers   string            `json:"answers,omitempty"`
	Terms     []string          `json:"terms,omitempty"`
	Confirmed map[string]string `json:"confirmed,omitempty"`
	Body      string            `json:"-"`
}

type noteHead struct {
	Title     string            `yaml:"title"`
	Answers   string            `yaml:"answers"`
	Terms     []string          `yaml:"terms"`
	Confirmed map[string]string `yaml:"confirmed"`
}

func productionNotes(c *ctx) []Note {
	var res []Note
	root := c.w.Path("knowledge", "production")
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return nil
		}
		doc, err := ws.ReadDoc(p)
		if err != nil {
			return nil
		}
		var h noteHead
		_ = doc.Decode(&h)
		title := h.Title
		if title == "" {
			title = strings.TrimSuffix(filepath.Base(p), ".md")
		}
		res = append(res, Note{Path: rel(c, p), Title: title, Answers: h.Answers, Terms: h.Terms, Confirmed: h.Confirmed, Body: doc.Body})
		return nil
	})
	sort.Slice(res, func(i, j int) bool { return res[i].Path < res[j].Path })
	return res
}

// Change is one task's declared change, labelled.
type Change struct {
	Task    string   `json:"task"`
	Title   string   `json:"title"`
	Author  string   `json:"author"`
	State   string   `json:"state"`
	Notes   []string `json:"notes"`
	Text    string   `json:"text"`
	Overlap []string `json:"overlaps_with,omitempty"`
	Folded  bool     `json:"folded"`
}

var sectionLine = regexp.MustCompile(`(?m)^##\s+(.+)$`)

// knowledgeSections lists the note names a knowledge.md has sections for.
func knowledgeSections(body string) []string {
	var res []string
	for _, m := range sectionLine.FindAllStringSubmatch(body, -1) {
		res = append(res, strings.TrimSpace(m[1]))
	}
	return res
}

// envChanges are the tasks whose commits Git finds in env, plus tasks live
// in production and not yet folded, labelled with their ladder state.
func envChanges(c *ctx, env string, rd *where.Reader) []Change {
	names, _ := c.w.ListTasks(false)
	var res []Change
	for _, n := range names {
		t, err := c.w.LoadTask(n)
		if err != nil || len(t.Plans) == 0 || t.Log.CompletedAt != "" || t.Cancelled() || t.Closed() {
			continue
		}
		a := rd.Task(t)
		state := ""
		for _, e := range a.Envs {
			if e.Env == env && present(e) {
				state = e.State + " in " + env
				if env == ws.Production {
					state += ", not yet folded"
				}
			}
			if e.Env == ws.Production && present(e) && state == "" {
				state = e.State + " in production, not yet folded"
			}
		}
		if state == "" {
			continue
		}
		ch := Change{Task: n.String(), Title: t.Intent.Title, Author: t.Intent.Author, State: state}
		if t.Knowledge == nil {
			ch.Text = "changes not declared"
		} else {
			ch.Text = strings.TrimSpace(t.KnowledgeBody)
			ch.Notes = knowledgeSections(t.KnowledgeBody)
		}
		res = append(res, ch)
	}
	// Two tasks changing the same note are both shown and marked.
	for i := range res {
		for j := range res {
			if i == j {
				continue
			}
			for _, a := range res[i].Notes {
				for _, b := range res[j].Notes {
					if a == b && a != "Added" && a != "Removed" {
						res[i].Overlap = append(res[i].Overlap, res[j].Task+" ("+a+")")
					}
				}
			}
		}
	}
	return res
}

func present(e where.EnvAnswer) bool {
	if len(e.Cells) == 0 {
		return false
	}
	for _, c := range e.Cells {
		if where.Rank(c.State) < where.Rank(where.Older) || c.State == where.Reverted || c.State == where.Unknown {
			return false
		}
	}
	return true
}

func ask(c *ctx, args []string) (*Result, error) {
	fs := c.flags("ask")
	query := fs.String("query", "", "")
	env := fs.String("env", ws.Production, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if _, ok := c.w.Config.Env(*env); !ok {
		return nil, fmt.Errorf("no environment %q", *env)
	}
	rd := c.reader()
	terms := strings.Fields(strings.ToLower(*query))
	match := func(text string) bool {
		if len(terms) == 0 {
			return true
		}
		l := strings.ToLower(text)
		for _, t := range terms {
			if len(t) > 2 && strings.Contains(l, t) {
				return true
			}
		}
		return false
	}
	var notes []Note
	for _, n := range productionNotes(c) {
		if match(n.Title + " " + n.Answers + " " + strings.Join(n.Terms, " ") + " " + n.Body) {
			notes = append(notes, n)
		}
	}
	changes := envChanges(c, *env, rd)
	var picked []Change
	for _, ch := range changes {
		if match(ch.Title + " " + ch.Text) {
			picked = append(picked, ch)
		}
	}
	unowned := rd.UnownedCode(*env)
	total := 0
	for _, u := range unowned {
		total += u.Count
	}
	borrowed := borrowedMatches(c, terms)
	r := &Result{Data: map[string]any{"env": *env, "unowned_code": total, "unowned": unowned, "notes": notes, "changes": picked, "borrowed": borrowed}}
	if *env != ws.Production {
		if total > 0 {
			r.Say("Code no task owns in %s: %d commit(s); %s may differ in ways no task explains.", *env, total, *env)
		} else {
			r.Say("Code no task owns in %s: none.", *env)
		}
	}
	r.Say("Production notes (what is live):")
	for _, n := range notes {
		r.Say("  %s — %s", n.Path, n.Title)
	}
	if len(picked) == 0 {
		if *env == ws.Production {
			r.Say("No change is live and unfolded.")
		} else {
			r.Say("No task is in %s and not yet live: %s equals production apart from the code above.", *env, *env)
		}
	}
	for _, ch := range picked {
		r.Say("Change %q (%s, by %s): %s", ch.Title, ch.Task, ch.Author, ch.State)
		for _, line := range strings.Split(ch.Text, "\n") {
			if strings.TrimSpace(line) != "" {
				r.Say("    %s", line)
			}
		}
		if len(ch.Overlap) > 0 {
			r.Say("    overlaps with %s", strings.Join(ch.Overlap, ", "))
		}
	}
	for _, b := range borrowed {
		r.Say("Borrowed: %s", b)
	}
	return r, nil
}

func borrowedMatches(c *ctx, terms []string) []string {
	var res []string
	if len(terms) == 0 {
		return nil
	}
	for _, id := range keys(c.w.Config.Knowledge) {
		dir := c.borrowedPath(id)
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || len(res) > 20 {
				return filepath.SkipDir
			}
			if d.IsDir() && d.Name() == ".git" {
				return filepath.SkipDir
			}
			// A link could name a file outside the borrowed checkout.
			if !d.Type().IsRegular() || !strings.HasSuffix(p, ".md") {
				return nil
			}
			data, _ := os.ReadFile(p)
			l := strings.ToLower(string(data))
			for _, t := range terms {
				if len(t) > 2 && strings.Contains(l, t) {
					r, _ := filepath.Rel(dir, p)
					res = append(res, id+":"+filepath.ToSlash(r))
					break
				}
			}
			return nil
		})
	}
	return res
}

func check(c *ctx, args []string) (*Result, error) {
	fs := c.flags("check")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	findings := envFindings(c, false)
	rd := c.reader()
	names, _ := c.w.ListTasks(false)
	ms, _ := c.w.Members()
	prod, _ := c.w.Config.Env(ws.Production)
	for _, n := range names {
		t, err := c.w.LoadTask(n)
		if err != nil {
			findings = append(findings, Finding{Kind: "refuse", Subject: n.String(), Text: err.Error()})
			continue
		}
		if t.Closed() || t.Cancelled() {
			continue
		}
		subject := n.String()
		if t.Intent.Task != n.String() {
			findings = append(findings, Finding{Kind: "warn", Subject: subject, Text: "the intent names another task; records outside a task lane", Settle: "move the records to their own task folder"})
		}
		for _, q := range ws.Questions(t.IntentBody) {
			if q.Answer == "" && q.Suggested == "" {
				findings = append(findings, Finding{Kind: "warn", Subject: subject, Text: fmt.Sprintf("question %d has no suggestion", q.N), Settle: "add a Suggested: line"})
			}
		}
		if len(t.Plans) == 0 {
			continue
		}
		if t.HasLegacyPlan() {
			findings = append(findings, Finding{Kind: "warn", Subject: subject, Text: "plan.md is the older form; each plan has its own file now", Settle: "run migrate"})
		}
		if _, err := ws.PlanWaves(t.Plans); err != nil {
			findings = append(findings, Finding{Kind: "refuse", Subject: subject, Text: err.Error()})
		}
		for _, p := range t.Plans {
			if problem := t.PlanFileProblem(p); problem != "" {
				findings = append(findings, Finding{Kind: "warn", Subject: subject, Text: problem, Settle: "run task plan with the same plans, which renames the file"})
			}
		}
		a := rd.Task(t)
		tips := taskTips(c, t)
		if t.Knowledge != nil && len(t.Knowledge.CheckedAgainst) > 0 && !t.SameTips(t.Knowledge.CheckedAgainst, tips) {
			findings = append(findings, Finding{Kind: "warn", Subject: subject, Text: "knowledge.md may be stale: the branch moved past the commits it was checked against", Settle: "update knowledge.md and run task knowledge"})
		}
		for _, e := range a.Envs {
			for _, cell := range e.Cells {
				if cell.Stale != nil {
					findings = append(findings, Finding{Kind: "warn", Subject: subject, Text: fmt.Sprintf("the %s confirmation is for an earlier build (%d commit(s) since)", e.Env, cell.Stale.Added), Settle: "try it again and confirm"})
					break
				}
			}
			copyPath := diffPath(c, e.Env, n)
			if e.Env != ws.Production {
				if _, err := os.Stat(copyPath); err == nil && !present(e) {
					findings = append(findings, Finding{Kind: "warn", Subject: subject, Text: fmt.Sprintf("knowledge/%s/%s is a stale copy: Git no longer finds the task in %s", e.Env, n.DiffFile(), e.Env), Settle: "the next landing or clean removes it"})
				}
			}
			if e.Env == ws.Production && prod.After != "" {
				for _, cell := range e.Cells {
					if cell.State == where.Requested || where.Rank(cell.State) >= where.Rank(where.Merged) {
						gateOK := false
						for _, g := range a.Envs {
							if g.Env == prod.After && allAtLeast(g, where.Confirmed) {
								gateOK = true
							}
						}
						if !gateOK && t.Log.Last("confirmed", prod.After) == nil {
							findings = append(findings, Finding{Kind: "warn", Subject: subject, Text: "a production request was opened from commits nobody confirmed in " + prod.After, Settle: "confirm in " + prod.After + " first, or close the request"})
						}
						break
					}
				}
			}
		}
		if ev := t.Log.Last("delivered", ws.Production); ev != nil {
			if m, ok := ms[ev.By]; ok && !c.w.MayRelease(m) {
				findings = append(findings, Finding{Kind: "warn", Subject: subject, Text: ev.By + " asked for production but is not on release_to_production"})
			}
		}
		if foldDue(c, t, &a) {
			text, settle := foldWaiting(c, t)
			if text == "" {
				text, settle = "fold due: it is live in production and not yet folded", "the next session folds it"
			}
			findings = append(findings, Finding{Kind: "warn", Subject: subject, Text: text, Settle: settle})
		}
	}
	for _, env := range c.w.Config.TestEnvs() {
		for _, u := range rd.UnownedCode(env.Name) {
			if u.Count > 0 {
				findings = append(findings, Finding{Kind: "warn", Subject: u.Unit, Text: fmt.Sprintf("%d commit(s) in %s that no task owns", u.Count, env.Name), Settle: "a person's recorded decision before building on it"})
			}
		}
	}
	findings = append(findings, productionNoteFindings(c)...)
	findings = append(findings, sourceNameFindings(c)...)
	findings = append(findings, vaultFindings(c)...)
	findings = append(findings, extensionFindings(c)...)
	if c.w.Local.Member == "" {
		findings = append([]Finding{{Kind: "warn", Subject: "this machine", Text: noMemberLine}}, findings...)
	}
	r := &Result{Data: findings}
	if len(findings) == 0 {
		r.Say("No findings.")
	}
	for _, f := range findings {
		line := f.Subject + ": " + f.Text
		if f.Settle != "" {
			line += " — " + f.Settle
		}
		r.Say("%s", line)
	}
	if c.w.Local.Member == "" {
		r.Next = joinNext(c)
	}
	return r, nil
}

// productionNoteFindings reports commits that changed knowledge/production/
// other than a fold or knowledge maintenance.
func productionNoteFindings(c *ctx) []Finding {
	if !gitx.IsRepo(c.w.Root) {
		return nil
	}
	out, err := gitx.Run(c.w.Root, "log", "-n", "200", "--format=%H%x1f%s", "--", "knowledge/production")
	if err != nil {
		return nil
	}
	var res []Finding
	for _, line := range gitx.Lines(out) {
		sha, subj, _ := strings.Cut(line, "\x1f")
		if strings.HasPrefix(subj, "knowledge:") || strings.HasPrefix(subj, "migrate:") || strings.HasPrefix(subj, "init") || strings.HasPrefix(subj, "repo:") {
			continue
		}
		res = append(res, Finding{Kind: "warn", Subject: "knowledge/production", Text: fmt.Sprintf("commit %s changed production notes outside a fold (%s)", short(sha), subj), Settle: "re-confirm those notes against the production branch"})
	}
	return res
}

// sourcePath finds a path into the workspace's sources/ or a task's
// sources/ folder, as a note would write it.
var sourcePath = regexp.MustCompile(`(^|[^A-Za-z0-9@._/-])((tasks/[^/\s]+/[^/\s]+/)?sources/)`)

// sourceNameFindings reports knowledge notes that name a file under sources/
// or a task's sources/. Sources are passive and may be archived or moved, while
// a note outlives them, so a note states the fact instead of pointing there.
func sourceNameFindings(c *ctx) []Finding {
	var res []Finding
	dir := c.w.Path("knowledge")
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		if m := sourcePath.FindSubmatch(b); m != nil {
			r, _ := filepath.Rel(c.w.Root, p)
			res = append(res, Finding{Kind: "warn", Subject: filepath.ToSlash(r), Text: "the note names " + string(m[2]) + "; sources are passive and may move or be archived", Settle: "state the fact in the note instead of pointing at the source"})
		}
		return nil
	})
	return res
}

func syncCmd(c *ctx, args []string) (*Result, error) {
	fs := c.flags("sync")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	r := &Result{}
	root := c.w.Root
	if gitx.IsRepo(root) && gitx.HasOrigin(root) {
		me, _ := c.w.Active()
		if me.Save != nil && *me.Save {
			names, _ := c.w.ListTasks(false)
			var paths []string
			for _, n := range names {
				if n.Member == me.ID {
					paths = append(paths, "tasks/"+n.String())
				}
			}
			for _, env := range c.w.Config.TestEnvs() {
				matches, _ := filepath.Glob(c.w.Path("knowledge", env.Name, me.ID+"--*.md"))
				for _, m := range matches {
					paths = append(paths, rel(c, m))
				}
			}
			paths, kept := c.splitLocal(paths)
			for _, n := range kept {
				r.Say("%s is a local task; its records stay on this machine.", n)
			}
			if len(paths) > 0 {
				if res := Save(root, me.ID, "sync: "+me.ID+"'s task records", paths); res.Err != nil {
					r.Say("Your task records were not shared: %v", res.Err)
				} else if res.Committed {
					r.Say("Shared your task records.")
				}
			}
		}
		if err := ffBranch(root, gitx.CurrentBranch(root), true); err != nil {
			r.Say("The workspace was not brought up to date: %v", err)
		} else {
			r.Say("The workspace is up to date.")
		}
	}
	for _, id := range keys(c.w.Config.Repositories) {
		dir := c.w.RepoPath(id)
		if dir == "" {
			continue
		}
		for _, u := range c.w.Config.UnitsOf(id) {
			for _, env := range c.w.Config.Envs() {
				if t, ok := c.w.Config.Resolve(env.Name, u); ok {
					if err := ffBranch(dir, t.Branch, false); err != nil {
						r.Say("%s %s: %v", id, t.Branch, err)
					}
				}
			}
		}
		r.Say("%s: fetched; base branches fast-forwarded where they could be.", id)
	}
	for _, id := range keys(c.w.Config.Knowledge) {
		dir := c.borrowedPath(id)
		if !gitx.IsRepo(dir) {
			continue
		}
		_ = readOnly(dir)
		if err := ffBranch(dir, c.w.Config.Knowledge[id].DefaultBranch, true); err != nil {
			r.Say("Borrowed %s: %v", id, err)
		}
	}
	return r, nil
}

// ffBranch fetches and fast-forwards one local branch; never merges, resets
// or discards.
func ffBranch(dir, branch string, fetch bool) error {
	if branch == "" {
		return nil
	}
	if gitx.HasOrigin(dir) {
		if _, err := gitx.Run(dir, "fetch", "--quiet", "--prune", "--tags", "origin"); err != nil {
			return err
		}
	}
	remote := "refs/remotes/origin/" + branch
	if gitx.Resolve(dir, remote) == "" || gitx.Resolve(dir, "refs/heads/"+branch) == "" {
		return nil
	}
	if gitx.IsAncestor(dir, remote, "refs/heads/"+branch) {
		return nil
	}
	if !gitx.IsAncestor(dir, "refs/heads/"+branch, remote) {
		return fmt.Errorf("%s has local commits the shared branch lacks; left as it is", branch)
	}
	if gitx.CurrentBranch(dir) == branch {
		if !gitx.CleanTracked(dir) {
			return fmt.Errorf("%s is checked out with uncommitted changes; left as it is", branch)
		}
		_, err := gitx.Run(dir, "merge", "--quiet", "--ff-only", remote)
		return err
	}
	_, err := gitx.Run(dir, "update-ref", "refs/heads/"+branch, remote)
	return err
}
