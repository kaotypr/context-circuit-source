package ws

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Plan is one plan file, plans/NN-<repo>--<slug>.md: one repository (or
// service), one branch and one request per environment. The CLI owns the
// front matter and the file name; the body is the agent's.
type Plan struct {
	// Slug says what the plan does. It is unique in the task and names the
	// branch, so it is fixed once that branch exists.
	Slug string `yaml:"plan" json:"plan"`
	// Unit is the repository, or repository/service.
	Unit string `yaml:"repo" json:"repo"`
	// After names the plans that must be there before this one.
	After   []string  `yaml:"after,omitempty" json:"after,omitempty"`
	Driver  string    `yaml:"driver,omitempty" json:"driver,omitempty"`
	Paths   []string  `yaml:"paths,omitempty" json:"paths,omitempty"`
	Outside []Outside `yaml:"outside,omitempty" json:"outside,omitempty"`
	Checks  []Check   `yaml:"checks,omitempty" json:"checks,omitempty"`
	// Migration marks a data migration, which raises the size.
	Migration bool `yaml:"migration,omitempty" json:"migration,omitempty"`
	// Branch is set only for work carried over on an older branch name.
	Branch string `yaml:"branch,omitempty" json:"branch,omitempty"`
	// Was is the plan's id in Context Circuit 2.6.
	Was      string        `yaml:"was,omitempty" json:"was,omitempty"`
	Approval *PlanApproval `yaml:"approval,omitempty" json:"approval,omitempty"`

	// Body is the Markdown below the front matter; File the name on disk.
	Body string `yaml:"-" json:"-"`
	File string `yaml:"-" json:"file,omitempty"`
}

// PlanApproval is a person's yes to one plan.
type PlanApproval struct {
	By   string `yaml:"by" json:"by"`
	At   string `yaml:"at" json:"at"`
	Text string `yaml:"text" json:"text"`
	Hash string `yaml:"hash" json:"hash"`
}

// Outside is work outside the code.
type Outside struct {
	ID    string   `yaml:"id" json:"id"`
	What  string   `yaml:"what" json:"what"`
	Owner string   `yaml:"owner" json:"owner"`
	Envs  []string `yaml:"envs,omitempty" json:"envs,omitempty"`
}

// Check is an automated check the agent runs against an environment.
type Check struct {
	ID  string `yaml:"id" json:"id"`
	Run string `yaml:"run" json:"run"`
}

// Repo is the plan's repository id, without the service.
func (p *Plan) Repo() string { return ParseUnit(p.Unit).Repo }

// Title is the plan's first heading, or its slug in words.
func (p *Plan) Title() string {
	for _, l := range strings.Split(p.Body, "\n") {
		if strings.HasPrefix(l, "# ") {
			return strings.TrimSpace(l[2:])
		}
	}
	return slugTitle(p.Slug)
}

func slugTitle(slug string) string {
	s := strings.ReplaceAll(slug, "-", " ")
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (p *Plan) hash() string {
	outside := ""
	for _, o := range p.Outside {
		outside += o.ID + o.What + o.Owner + strings.Join(o.Envs, ",") + ";"
	}
	return BodyHash(strings.Join([]string{p.Unit, strings.Join(p.After, ","), strings.Join(p.Paths, ","), outside, p.Body}, "\n"))
}

// Approve records a person's yes to the plan as it is now.
func (p *Plan) Approve(by, at, text string) {
	p.Approval = &PlanApproval{By: by, At: at, Text: text, Hash: p.hash()}
}

// Approved reports an approval that still matches the plan.
func (p *Plan) Approved() bool { return p.Approval != nil && p.Approval.Hash == p.hash() }

// PlanBranch is the plan's branch: cc/<member>/<task>--<plan>.
func (t *Task) PlanBranch(p *Plan) string {
	if p.Branch != "" {
		return p.Branch
	}
	return "cc/" + t.Name.String() + "--" + p.Slug
}

// PlanEnvBranch is the plan's conflict branch toward a test environment.
func (t *Task) PlanEnvBranch(p *Plan, env string) string {
	return t.PlanBranch(p) + "--to-" + env
}

// Plan returns the plan with a slug, or nil.
func (t *Task) Plan(slug string) *Plan {
	for _, p := range t.Plans {
		if p.Slug == slug {
			return p
		}
	}
	return nil
}

// Units are the plans' distinct units in order.
func (t *Task) Units() []Unit {
	var res []Unit
	seen := map[string]bool{}
	for _, p := range t.Plans {
		if !seen[p.Unit] {
			seen[p.Unit] = true
			res = append(res, ParseUnit(p.Unit))
		}
	}
	return res
}

// Repos are the plans' distinct repositories.
func (t *Task) Repos() []string {
	var res []string
	seen := map[string]bool{}
	for _, p := range t.Plans {
		if !seen[p.Repo()] {
			seen[p.Repo()] = true
			res = append(res, p.Repo())
		}
	}
	return res
}

// PlanWaves groups plans into rounds that can run together, by After.
func PlanWaves(plans []*Plan) ([][]string, error) {
	done := map[string]bool{}
	var res [][]string
	for len(done) < len(plans) {
		var wave []string
		for _, p := range plans {
			if done[p.Slug] {
				continue
			}
			ready := true
			for _, a := range p.After {
				if !done[a] {
					ready = false
				}
			}
			if ready {
				wave = append(wave, p.Slug)
			}
		}
		if len(wave) == 0 {
			return nil, errors.New("the plans' after lines form a loop, or name a plan that does not exist")
		}
		for _, s := range wave {
			done[s] = true
		}
		res = append(res, wave)
	}
	return res, nil
}

// Before reports whether plan a comes before plan b, directly or through
// other plans.
func (t *Task) Before(a, b string) bool {
	seen := map[string]bool{}
	var walk func(s string) bool
	walk = func(s string) bool {
		p := t.Plan(s)
		if p == nil || seen[s] {
			return false
		}
		seen[s] = true
		for _, x := range p.After {
			if x == a || walk(x) {
				return true
			}
		}
		return false
	}
	return walk(b)
}

// StacksOn are the earlier plans whose code this plan's branch starts from:
// those before it in the same repository with the same start branch, in
// order. The last one is where the branch is cut.
func (t *Task) StacksOn(c *Config, p *Plan) []*Plan {
	var res []*Plan
	for _, q := range t.Plans {
		if q != p && q.Repo() == p.Repo() && t.Before(q.Slug, p.Slug) &&
			c.StartBranch(ParseUnit(q.Unit)) == c.StartBranch(ParseUnit(p.Unit)) {
			res = append(res, q)
		}
	}
	return res
}

// SharesRepo reports whether another plan of the task is in p's repository,
// so commits must say which plan they belong to.
func (t *Task) SharesRepo(p *Plan) bool {
	for _, q := range t.Plans {
		if q != p && q.Repo() == p.Repo() {
			return true
		}
	}
	return false
}

// PlanFileName is NN-<repo>--<slug>.md.
func PlanFileName(n int, p *Plan) string {
	repo := p.Repo()
	if repo == "" {
		repo = "no-repository"
	}
	return fmt.Sprintf("%02d-%s--%s.md", n, repo, p.Slug)
}

var planFile = regexp.MustCompile(`^\d{2,}-.+--.+\.md$`)

// PlanFileProblem says what is wrong with a plan's file name, or "".
func (t *Task) PlanFileProblem(p *Plan) string {
	if p.File == "" {
		return ""
	}
	waves, err := PlanWaves(t.Plans)
	if err != nil {
		return ""
	}
	for i, w := range waves {
		for _, s := range w {
			if want := PlanFileName(i+1, p); s == p.Slug && want != p.File {
				return fmt.Sprintf("plans/%s should be named %s, from its repo, plan and after lines", p.File, want)
			}
		}
	}
	return ""
}

// loadPlans reads plans/*.md, or the parts of an older plan.md.
func (t *Task) loadPlans() error {
	dir := filepath.Join(t.Dir, "plans")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		d, err := ReadDoc(filepath.Join(dir, e.Name()))
		if err != nil {
			return fmt.Errorf("%s: plans/%s: %w", t.Name, e.Name(), err)
		}
		p := &Plan{}
		if err := d.Decode(p); err != nil {
			return fmt.Errorf("%s: plans/%s %w", t.Name, e.Name(), err)
		}
		if p.Slug == "" {
			if planFile.MatchString(e.Name()) {
				return fmt.Errorf("%s: plans/%s has no plan name in its front matter", t.Name, e.Name())
			}
			continue // a note beside the plans
		}
		if t.Plan(p.Slug) != nil {
			return fmt.Errorf("%s: two files under plans/ are named %s", t.Name, p.Slug)
		}
		p.Body, p.File = d.Body, e.Name()
		t.Plans = append(t.Plans, p)
	}
	if len(t.Plans) == 0 {
		if err := t.loadLegacyPlan(); err != nil {
			return err
		}
	}
	t.sortPlans()
	return nil
}

// sortPlans orders plans by round, then by the order they were given.
func (t *Task) sortPlans() {
	waves, err := PlanWaves(t.Plans)
	if err != nil {
		return
	}
	round := map[string]int{}
	for i, w := range waves {
		for _, s := range w {
			round[s] = i
		}
	}
	sort.SliceStable(t.Plans, func(i, j int) bool { return round[t.Plans[i].Slug] < round[t.Plans[j].Slug] })
}

// SavePlans writes every plan file under the name its order gives it and
// removes the names it no longer uses, and an older plan.md.
func (t *Task) SavePlans() error {
	waves, err := PlanWaves(t.Plans)
	if err != nil {
		return err
	}
	t.sortPlans()
	dir := filepath.Join(t.Dir, "plans")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	keep := map[string]bool{}
	var old []string
	for i, w := range waves {
		for _, s := range w {
			p := t.Plan(s)
			name := PlanFileName(i+1, p)
			data, err := Encode(p, p.Body)
			if err != nil {
				return err
			}
			if err := WriteFile(filepath.Join(dir, name), data); err != nil {
				return err
			}
			if p.File != "" && p.File != name {
				old = append(old, p.File)
			}
			keep[name] = true
			p.File = name
		}
	}
	for _, f := range old {
		if !keep[f] {
			if err := os.Remove(filepath.Join(dir, f)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	if t.HasLegacyPlan() { // its whole-result checks move to the intent
		if err := t.SaveIntent(); err != nil {
			return err
		}
	}
	if err := os.Remove(filepath.Join(t.Dir, "plan.md")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// RemovePlan takes a plan and its file away.
func (t *Task) RemovePlan(slug string) error {
	for i, p := range t.Plans {
		if p.Slug != slug {
			continue
		}
		if p.File != "" {
			if err := os.Remove(filepath.Join(t.Dir, "plans", p.File)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		t.Plans = append(t.Plans[:i:i], t.Plans[i+1:]...)
		return nil
	}
	return fmt.Errorf("%s has no plan %s", t.Name, slug)
}

// legacyPlan is plan.md from the first 3.0 builds: one file, with parts.
type legacyPlan struct {
	Parts []struct {
		ID     string   `yaml:"id"`
		Unit   string   `yaml:"unit"`
		Needs  []string `yaml:"needs"`
		Paths  []string `yaml:"paths"`
		Branch string   `yaml:"branch"`
	} `yaml:"parts"`
	Outside   []Outside `yaml:"outside"`
	Checks    []Check   `yaml:"checks"`
	Migration bool      `yaml:"migration"`
}

// HasLegacyPlan reports a plan.md that SavePlans would split.
func (t *Task) HasLegacyPlan() bool {
	_, err := os.Stat(filepath.Join(t.Dir, "plan.md"))
	return err == nil
}

// loadLegacyPlan reads plan.md as one plan per part. Branches already cut
// keep their names.
func (t *Task) loadLegacyPlan() error {
	d, err := ReadDoc(filepath.Join(t.Dir, "plan.md"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var l legacyPlan
	if err := d.Decode(&l); err != nil {
		return fmt.Errorf("%s: plan.md %w", t.Name, err)
	}
	ids := map[string]bool{}
	perRepo := map[string]int{}
	for _, p := range l.Parts {
		ids[p.ID] = true
		perRepo[ParseUnit(p.Unit).Repo]++
	}
	chained := map[string]bool{}
	repoOf := map[string]string{}
	for _, p := range l.Parts {
		repoOf[p.ID] = ParseUnit(p.Unit).Repo
	}
	for _, p := range l.Parts {
		for _, n := range p.Needs {
			if repoOf[n] == repoOf[p.ID] && ids[n] {
				chained[repoOf[p.ID]] = true
			}
		}
	}
	sections, shared := legacySections(d.Body, ids)
	for i, p := range l.Parts {
		pl := &Plan{Slug: p.ID, Unit: p.Unit, Paths: p.Paths, Branch: p.Branch, Body: d.Body}
		for _, n := range p.Needs {
			if ids[n] {
				pl.After = append(pl.After, n)
			}
		}
		if pl.Branch == "" {
			pl.Branch = "cc/" + t.Name.String()
			if repo := repoOf[p.ID]; perRepo[repo] > 1 && !chained[repo] {
				pl.Branch += "--" + p.ID
			}
		}
		if len(l.Parts) > 1 {
			pl.Body = "# " + slugTitle(p.ID) + "\n\n" + sections[p.ID]
			if i == 0 && strings.TrimSpace(shared) != "" {
				pl.Body += "\n## Shared with the other plans\n\n" + strings.TrimSpace(shared) + "\n"
			}
		}
		if i == 0 {
			pl.Outside, pl.Migration = l.Outside, l.Migration
		}
		if len(l.Parts) == 1 {
			pl.Checks = l.Checks
			if oldPlanID.MatchString(p.ID) { // an id says nothing; the task's name does
				pl.Slug, pl.Was = t.Name.Slug, p.ID
			}
		}
		t.Plans = append(t.Plans, pl)
	}
	if len(l.Parts) > 1 && len(t.Intent.Checks) == 0 {
		t.Intent.Checks = l.Checks
	}
	return nil
}

var oldPlanID = regexp.MustCompile(`^p\d{4,}$`)

// SameTips reports whether recorded tips are the current ones. Tips recorded
// before plans had their own files are named by repository.
func (t *Task) SameTips(recorded, now map[string]string) bool {
	if len(recorded) != len(now) {
		return false
	}
	for _, p := range t.Plans {
		was, ok := recorded[p.Slug]
		if !ok {
			was = recorded[p.Unit]
		}
		if was != now[p.Slug] {
			return false
		}
	}
	return true
}

var legacyHeading = regexp.MustCompile(`^#{2,3} (?:Part )?([a-z][a-z0-9-]*)\b`)

// legacySections splits a plan.md body into each part's section and the rest.
func legacySections(body string, ids map[string]bool) (map[string]string, string) {
	res := map[string]string{}
	var rest strings.Builder
	cur := ""
	level := 0
	for _, line := range strings.SplitAfter(body, "\n") {
		if strings.HasPrefix(line, "#") {
			n := len(line) - len(strings.TrimLeft(line, "#"))
			if m := legacyHeading.FindStringSubmatch(line); m != nil && ids[m[1]] {
				cur, level = m[1], n
				continue
			}
			if cur != "" && n <= level {
				cur = ""
			}
			if strings.HasPrefix(line, "# ") || strings.TrimSpace(line) == "## Parts" {
				continue
			}
		}
		if cur != "" {
			res[cur] += line
		} else {
			rest.WriteString(line)
		}
	}
	for k, v := range res {
		res[k] = strings.TrimSpace(v) + "\n"
	}
	return res, rest.String()
}

// StepsHeadings name the section of a plan that lists its steps. Plans are
// written with the first; files from before it keep theirs and still load.
var StepsHeadings = []string{"Steps", "Changes", "Tasks and order"}

// oldSteps is the heading a 2.6 plan listed its work under.
var oldSteps = regexp.MustCompile(`^## Tasks and order[ \t\r]*$`)

// RenameSteps gives a 2.6 plan's body the Steps heading. Code blocks are left
// as they are.
func RenameSteps(body string) string {
	lines := strings.Split(body, "\n")
	fence := ""
	for i, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case fence != "":
			if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "" {
				fence = ""
			}
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"):
			fence = t[:len(t)-len(strings.TrimLeft(t, t[:1]))]
		case oldSteps.MatchString(l):
			lines[i] = "## " + StepsHeadings[0]
		}
	}
	return strings.Join(lines, "\n")
}

// IsSkeleton reports whether nobody has written the plan's body yet.
func (p *Plan) IsSkeleton() bool {
	return p.Body == PlanSkeleton(p.Slug) || p.Body == strings.Replace(PlanSkeleton(p.Slug), skeletonSteps, "## Changes\n\n<!-- What changes in this repository, file by file where it helps. -->\n", 1)
}

const skeletonSteps = "## Steps\n\n<!-- What to do in this repository, in order, file by file where it helps. -->\n"

// PlanSkeleton is the body task plan writes for a new plan.
func PlanSkeleton(slug string) string {
	return "# " + slugTitle(slug) + "\n\n" + skeletonSteps + `
## Why

<!-- The technical choices, for the engineer who reviews this plan. -->

## Risks
`
}
