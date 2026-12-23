package app

import (
	"fmt"
	"io/fs"
	"os"
	"path"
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
		command{name: "knowledge gather", usage: "--repo ID ... [--env ENV] [--note PATH ...] [--drop PATH ...]", summary: "gather notes from what is live in connected repositories, or from what a test environment holds with --env: without --note, the commit to read in each; with --note, after the agent wrote those notes, stamp each with it and save them in one commit; --drop removes the note one of them replaces in another environment", run: knowledgeGather},
		command{name: "check", summary: "report every finding, each with what settles it", run: check},
		command{name: "sync", summary: "share your task records, fast-forward the workspace, base branches and borrowed knowledge (never merges or resets)", run: syncCmd},
	)
}

// Note is a note with its catalog line.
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
	Task      string            `yaml:"task"` // set in a task's difference file only
	Confirmed map[string]string `yaml:"confirmed"`
}

// openTasks are the names of the tasks not yet archived.
func openTasks(c *ctx) map[string]bool {
	res := map[string]bool{}
	names, _ := c.w.ListTasks(false)
	for _, n := range names {
		res[n.String()] = true
	}
	return res
}

// notesIn lists an environment's own notes. Under a test environment that is
// every file but the open tasks' difference files: a note there describes what
// the environment has and production does not, and stands in for the production
// note at the same path. A file naming an archived task is a note, since no
// answer reads that task any more: work done in 2.6 can be closed and still
// wait for production.
func notesIn(c *ctx, env string) []Note {
	var res []Note
	root := c.w.Path("knowledge", env)
	open := openTasks(c)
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
		if env != ws.Production && open[h.Task] {
			return nil
		}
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
	matches := func(n Note) bool {
		return match(n.Title + " " + n.Answers + " " + strings.Join(n.Terms, " ") + " " + n.Body)
	}
	var notes, own []Note
	replaced := map[string]Note{}
	hasOwn := false
	if *env != ws.Production {
		for _, n := range notesIn(c, *env) {
			hasOwn = true
			replaced[inEnv(n.Path)] = n
		}
	}
	for _, n := range notesIn(c, ws.Production) {
		at, ok := replaced[inEnv(n.Path)]
		switch {
		case !ok && matches(n):
			notes = append(notes, n)
		case ok && (matches(n) || matches(at)):
			own = append(own, at)
		}
		delete(replaced, inEnv(n.Path))
	}
	for _, p := range keys(replaced) {
		if matches(replaced[p]) {
			own = append(own, replaced[p])
		}
	}
	// A production answer names what only a test environment's notes describe,
	// so it is not taken for something nobody knows, or for live.
	notLive := map[string][]Note{}
	if *env == ws.Production && len(terms) > 0 {
		for _, e := range c.w.Config.TestEnvs() {
			for _, n := range notesIn(c, e.Name) {
				if matches(n) {
					notLive[e.Name] = append(notLive[e.Name], n)
				}
			}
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
	r := &Result{Data: map[string]any{"env": *env, "unowned_code": total, "unowned": unowned, "notes": notes, "env_notes": own, "not_live": notLive, "changes": picked, "borrowed": borrowed}}
	if *env != ws.Production {
		if total > 0 {
			r.Say("Code no task owns in %s: %d commit(s); %s may differ in ways no task explains.", *env, total, *env)
		} else {
			r.Say("Code no task owns in %s: none.", *env)
		}
	}
	if len(own) > 0 {
		r.Say("Notes of %s (what it has and production does not; one at a production note's path replaces it):", *env)
		for _, n := range own {
			r.Say("  %s — %s", n.Path, n.Title)
		}
	}
	r.Say("Production notes (what is live):")
	for _, n := range notes {
		r.Say("  %s — %s", n.Path, n.Title)
	}
	for _, e := range keys(notLive) {
		r.Say("Not live, described for %s only:", e)
		for _, n := range notLive[e] {
			r.Say("  %s — %s", n.Path, n.Title)
		}
	}
	if len(picked) == 0 {
		if *env == ws.Production {
			r.Say("No change is live and unfolded.")
		} else if hasOwn {
			r.Say("No open task is in %s and not yet live; its own notes say how it differs from production.", *env)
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

// inEnv is a note's path inside its environment's folder.
func inEnv(p string) string {
	parts := strings.SplitN(p, "/", 3)
	return parts[len(parts)-1]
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
	findings = append(findings, envNoteFindings(c)...)
	findings = append(findings, sourceNameFindings(c)...)
	findings = append(findings, oldVaultFindings(c)...)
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

// knowledgeGather backs the gathering of production notes from repositories
// that already exist: what is live there becomes knowledge without a task. It
// writes no prose. Without notes it names the production branch and commit to
// read in each repository; with notes it stamps each note with those commits
// and saves the notes in one knowledge commit, as a fold would. With --env it
// does the same for a test environment's own notes.
func knowledgeGather(c *ctx, args []string) (*Result, error) {
	fs := c.flags("knowledge gather")
	var repos, notes, drops multi
	env := fs.String("env", ws.Production, "")
	fs.Var(&repos, "repo", "")
	fs.Var(&notes, "note", "")
	fs.Var(&drops, "drop", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if _, ok := c.w.Config.Env(*env); !ok {
		return nil, fmt.Errorf("no environment %q; add it with env add", *env)
	}
	if len(drops) > 0 && len(notes) == 0 {
		return nil, usage("--drop removes a note that another one replaces; name that one with --note")
	}
	if len(repos) == 0 {
		return nil, usage("name each repository to gather from with --repo")
	}
	type live struct {
		Repo   string `json:"repo"`
		Branch string `json:"branch"`
		Commit string `json:"commit"`
		Path   string `json:"path"`
	}
	var lives []live
	confirmed := map[string]string{}
	for _, id := range repos {
		if _, ok := c.w.Config.Repositories[id]; !ok {
			return nil, fmt.Errorf("no connected repository %q; connect it first (repo propose, then repo connect)", id)
		}
		dir := c.w.RepoPath(id)
		if dir == "" {
			return nil, fmt.Errorf("%s is not cloned on this machine; clone it first with repo clone --id %s", id, id)
		}
		t, ok := c.w.Config.Resolve(*env, ws.Unit{Repo: id})
		if !ok || t.Branch == "" {
			return nil, fmt.Errorf("%s has no %s branch in workspace.yaml", id, *env)
		}
		if !c.offline {
			_, _ = gitx.Run(dir, "fetch", "--quiet", "origin", t.Branch)
		}
		ref := gitx.BranchRef(dir, t.Branch)
		if ref == "" {
			return nil, fmt.Errorf("%s has no branch %s here or on origin", id, t.Branch)
		}
		sha := gitx.Resolve(dir, ref)
		confirmed[id] = sha
		lives = append(lives, live{Repo: id, Branch: t.Branch, Commit: sha, Path: rel(c, dir)})
	}
	r := &Result{Data: lives}
	if len(notes) == 0 {
		if *env == ws.Production {
			r.Say("What is live, to read for the production notes:")
		} else {
			r.Say("What %s holds, to read for its notes:", *env)
		}
		for _, l := range lives {
			r.Say("  %s: branch %s at %s (%s)", l.Repo, l.Branch, short(l.Commit), l.Path)
		}
		if *env != ws.Production {
			r.Say("Read each at that commit. Under knowledge/%s/ write only the notes whose truth differs from production, each whole and at the same path as the production note it stands in for, show them, and on a yes run this again with --note for each.", *env)
			return r, nil
		}
		r.Say("Read each at that commit, never a branch still in development. Write one note per durable concept under knowledge/production/, show them, and on a yes run this again with --note for each.")
		return r, nil
	}
	stamped := map[string][]byte{}
	var order []string
	for _, n := range notes {
		note, err := noteIn(c, *env, n)
		if err != nil {
			return nil, err
		}
		if stamped[note] != nil {
			continue
		}
		file := c.w.Path(filepath.FromSlash(note))
		d, err := ws.ReadDoc(file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", note, err)
		}
		var head map[string]any
		if err := d.Decode(&head); err != nil {
			return nil, fmt.Errorf("%s: %w", note, err)
		}
		if head == nil {
			head = map[string]any{}
		}
		if t, _ := head["title"].(string); t == "" {
			return nil, fmt.Errorf("%s has no title in its header; write its catalog line (title, answers, terms) first", note)
		}
		was := map[string]string{}
		if old, ok := head["confirmed"].(map[string]any); ok {
			for k, v := range old {
				if s, ok := v.(string); ok {
					was[k] = s
				}
			}
		}
		for k, v := range confirmed {
			was[k] = v
		}
		head["confirmed"] = was
		if stamped[note], err = ws.Encode(head, d.Body); err != nil {
			return nil, fmt.Errorf("%s: %w", note, err)
		}
		order = append(order, note)
	}
	var dropped []string
	reviewed := *env == ws.Production
	for _, d := range drops {
		_, rest, _ := strings.Cut(path.Clean(filepath.ToSlash(d)), "knowledge/")
		from, _, _ := strings.Cut(rest, "/")
		if _, ok := c.w.Config.Env(from); !ok || from == *env {
			return nil, fmt.Errorf("%s is not a note of another environment than %s", d, *env)
		}
		note, err := noteIn(c, from, d)
		if err != nil {
			return nil, err
		}
		dropped = append(dropped, note)
		reviewed = reviewed || from == ws.Production
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	for _, note := range order {
		if err := ws.WriteFile(c.w.Path(filepath.FromSlash(note)), stamped[note]); err != nil {
			return nil, err
		}
	}
	for _, note := range dropped {
		// Git refuses to save the removal of a file it never held.
		if gitx.OK(c.w.Root, "ls-files", "--error-unmatch", note) {
			order = append(order, note)
		}
		if err := os.Remove(c.w.Path(filepath.FromSlash(note))); err != nil {
			return nil, err
		}
		r.Say("Removed %s, which the new text replaces.", note)
	}
	sort.Strings(repos)
	msg := "knowledge: gather from " + strings.Join(repos, ", ")
	if *env == ws.Production {
		r.Say("Stamped %s with what is live in %s.", count(len(stamped), "production note"), strings.Join(repos, ", "))
	} else {
		msg += " in " + *env
		r.Say("Stamped %s with what %s holds in %s.", count(len(stamped), "note"), *env, strings.Join(repos, ", "))
	}
	if reviewed && c.w.Config.ProductionKnowledge == "request" {
		branch := "cc-gather/" + strings.Join(repos, "-") + "-" + c.w.Now().UTC().Format("20060102-150405")
		r.Say("This workspace reviews production notes: they go on branch %s for a workspace request instead of main.", branch)
		saveOnBranch(c, r, branch, msg, order)
	} else {
		save(c, r, "The notes", msg, order)
	}
	return r, nil
}

// oldVaultFindings names what 3.0.0-rc.1's test-secret vault left behind.
// Context Circuit holds no secrets; an extension can keep test logins.
func oldVaultFindings(c *ctx) []Finding {
	const settle = "Context Circuit no longer keeps test secrets: remove it, and keep test logins with an extension or your team's password manager"
	var res []Finding
	for _, e := range c.w.Config.Envs() {
		if e.OldVault != nil || e.OldReveal != nil {
			res = append(res, Finding{Kind: "warn", Subject: "workspace.yaml", Text: e.Name + " still declares vault or reveal", Settle: settle})
		}
	}
	ms, _ := c.w.Members()
	for _, id := range ws.SortedKeys(ms) {
		if ms[id].OldVaultKey != "" {
			res = append(res, Finding{Kind: "warn", Subject: "members/" + id + ".yaml", Text: "still holds a vault_key", Settle: settle})
		}
	}
	if _, err := os.Stat(c.w.Path("vault")); err == nil {
		res = append(res, Finding{Kind: "warn", Subject: "vault/", Text: "the old encrypted test secrets are still here", Settle: settle})
	}
	return res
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

// envNoteFindings reports a test environment's note whose code production now
// has too: the note may describe what is live, and belongs with production.
func envNoteFindings(c *ctx) []Finding {
	var res []Finding
	for _, e := range c.w.Config.TestEnvs() {
		for _, n := range notesIn(c, e.Name) {
			s := codeOf(n.Body, c.w.Config, e.Name, c.w.RepoPath)
			if s.same > 0 && len(s.only)+len(s.differs)+s.unread == 0 {
				res = append(res, Finding{Kind: "warn", Subject: n.Path, Text: "production now has the code this note names as " + e.Name + " has it", Settle: "if what it says is live, write it into knowledge/production/ and run knowledge gather with --note for that and --drop for this"})
			}
		}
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
