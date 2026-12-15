package ws

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// TaskName is member/slug.
type TaskName struct{ Member, Slug string }

func (n TaskName) String() string { return n.Member + "/" + n.Slug }

// Branch is the task branch in every repository: cc/<member>/<slug>.
func (n TaskName) Branch() string { return "cc/" + n.String() }

// EnvBranch is the conflict branch toward a test environment.
func (n TaskName) EnvBranch(env string) string { return n.Branch() + "--to-" + env }

// PartBranch is an independent part's own branch.
func (n TaskName) PartBranch(part string) string { return n.Branch() + "--" + part }

// DiffFile is the difference file name in knowledge/<env>/.
func (n TaskName) DiffFile() string { return n.Member + "--" + n.Slug + ".md" }

// ParseTaskName reads member/slug.
func ParseTaskName(s string) (TaskName, error) {
	m, slug, ok := strings.Cut(strings.TrimPrefix(s, "cc/"), "/")
	if !ok {
		return TaskName{}, fmt.Errorf("task %q: name it member/slug, such as maya/refund-limit", s)
	}
	if err := ValidID("member", m); err != nil {
		return TaskName{}, err
	}
	if err := ValidID("task slug", slug); err != nil {
		return TaskName{}, err
	}
	return TaskName{Member: m, Slug: slug}, nil
}

// Intent is the CLI-owned front matter of intent.md.
type Intent struct {
	Task        string   `yaml:"task" json:"task"`
	Title       string   `yaml:"title" json:"title"`
	Author      string   `yaml:"author" json:"author"`
	Created     string   `yaml:"created" json:"created"`
	Direct      bool     `yaml:"direct,omitempty" json:"direct,omitempty"`
	BuildsOn    string   `yaml:"builds_on,omitempty" json:"builds_on,omitempty"`
	BoundTo     string   `yaml:"bound_to,omitempty" json:"bound_to,omitempty"`
	CarriedOver bool     `yaml:"carried_over,omitempty" json:"carried_over,omitempty"`
	Aliases     []string `yaml:"aliases,omitempty" json:"aliases,omitempty"`
	// Local keeps the task's records on this machine: they are never
	// committed or shared until task share.
	Local    bool      `yaml:"local,omitempty" json:"local,omitempty"`
	Approval *Approval `yaml:"approval,omitempty" json:"approval,omitempty"`
}

// Approval is a person's yes to the intent, in their own words.
type Approval struct {
	By       string `yaml:"by" json:"by"`
	Text     string `yaml:"text" json:"text"`
	At       string `yaml:"at" json:"at"`
	Proceed  string `yaml:"proceed" json:"proceed"`
	BodyHash string `yaml:"body_hash" json:"body_hash"`
	Accepted []int  `yaml:"accepted_suggestions,omitempty" json:"accepted_suggestions,omitempty"`
}

// Part is one repository's share of the plan.
type Part struct {
	ID    string   `yaml:"id" json:"id"`
	Unit  string   `yaml:"unit" json:"unit"`
	Needs []string `yaml:"needs,omitempty" json:"needs,omitempty"`
	Paths []string `yaml:"paths,omitempty" json:"paths,omitempty"`
	// Branch is set for a part carried over from 2.6 whose work sits on an
	// older branch; empty means the task branch.
	Branch string `yaml:"branch,omitempty" json:"branch,omitempty"`
}

// Outside is a step outside the code.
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

// Plan is the CLI-owned front matter of plan.md.
type Plan struct {
	Task    string    `yaml:"task" json:"task"`
	Parts   []Part    `yaml:"parts" json:"parts"`
	Outside []Outside `yaml:"outside,omitempty" json:"outside,omitempty"`
	Checks  []Check   `yaml:"checks,omitempty" json:"checks,omitempty"`
	// Migration marks a data migration, which raises the size.
	Migration bool `yaml:"migration,omitempty" json:"migration,omitempty"`
}

// Units are the plan's distinct units in part order.
func (p *Plan) Units() []Unit {
	var res []Unit
	seen := map[string]bool{}
	for _, part := range p.Parts {
		if !seen[part.Unit] {
			seen[part.Unit] = true
			res = append(res, ParseUnit(part.Unit))
		}
	}
	return res
}

// Repos are the plan's distinct repositories.
func (p *Plan) Repos() []string {
	var res []string
	seen := map[string]bool{}
	for _, u := range p.Units() {
		if !seen[u.Repo] {
			seen[u.Repo] = true
			res = append(res, u.Repo)
		}
	}
	return res
}

// Event is one entry of log.md's front matter. Kinds: decided, report,
// delivered, confirmed, landed, folded, outside, driver, cancelled, undo,
// closed, dropped.
type Event struct {
	Kind     string            `yaml:"kind" json:"kind"`
	At       string            `yaml:"at" json:"at"`
	By       string            `yaml:"by,omitempty" json:"by,omitempty"`
	Env      string            `yaml:"env,omitempty" json:"env,omitempty"`
	Text     string            `yaml:"text,omitempty" json:"text,omitempty"`
	Item     string            `yaml:"item,omitempty" json:"item,omitempty"`
	State    string            `yaml:"state,omitempty" json:"state,omitempty"`
	Tips     map[string]string `yaml:"tips,omitempty" json:"tips,omitempty"`
	Criteria []string          `yaml:"criteria,omitempty" json:"criteria,omitempty"`
	// Basis is "agent-checked" on a confirmation that accepts the agent's
	// recorded evidence; Ref is that evidence's time.
	Basis string `yaml:"basis,omitempty" json:"basis,omitempty"`
	Ref   string `yaml:"ref,omitempty" json:"ref,omitempty"`
}

// Log is log.md's front matter.
type Log struct {
	Task        string  `yaml:"task" json:"task"`
	Driver      string  `yaml:"driver,omitempty" json:"driver,omitempty"`
	CompletedAt string  `yaml:"completed_at,omitempty" json:"completed_at,omitempty"`
	Events      []Event `yaml:"events" json:"events"`
}

// Last returns the newest event of a kind, optionally for one environment.
func (l *Log) Last(kind, env string) *Event {
	for i := len(l.Events) - 1; i >= 0; i-- {
		e := &l.Events[i]
		if e.Kind == kind && (env == "" || e.Env == env) {
			return e
		}
	}
	return nil
}

// Knowledge is the front matter of the task's knowledge.md.
type Knowledge struct {
	Task           string            `yaml:"task" json:"task"`
	CheckedAgainst map[string]string `yaml:"checked_against,omitempty" json:"checked_against,omitempty"`
}

// Task is one task folder, loaded.
type Task struct {
	Name       TaskName
	Dir        string
	Archived   bool
	Intent     Intent
	IntentBody string
	Plan       *Plan
	PlanBody   string
	Log        Log
	LogBody    string
	// Knowledge is nil when the task declares no knowledge.md.
	Knowledge     *Knowledge
	KnowledgeBody string
}

// TaskDir is tasks/<member>/<slug>.
func (w *Workspace) TaskDir(n TaskName) string { return w.Path("tasks", n.Member, n.Slug) }

// Stamp is the workspace clock as RFC 3339 UTC.
func (w *Workspace) Stamp() string { return w.Now().UTC().Format(time.RFC3339) }

// LoadTask reads a task folder, looking in the archive too.
func (w *Workspace) LoadTask(n TaskName) (*Task, error) {
	dir := w.TaskDir(n)
	archived := false
	if _, err := os.Stat(dir); err != nil {
		alt := w.Path("tasks", "_archive", n.Member, n.Slug)
		if _, err2 := os.Stat(alt); err2 != nil {
			return nil, fmt.Errorf("no task %s", n)
		}
		dir, archived = alt, true
	}
	t := &Task{Name: n, Dir: dir, Archived: archived}
	d, err := ReadDoc(filepath.Join(dir, "intent.md"))
	if err != nil {
		return nil, fmt.Errorf("%s: intent.md: %w", n, err)
	}
	if err := d.Decode(&t.Intent); err != nil {
		return nil, fmt.Errorf("%s: intent.md %w", n, err)
	}
	t.IntentBody = d.Body
	if d, err := ReadDoc(filepath.Join(dir, "plan.md")); err == nil {
		var p Plan
		if err := d.Decode(&p); err != nil {
			return nil, fmt.Errorf("%s: plan.md %w", n, err)
		}
		t.Plan, t.PlanBody = &p, d.Body
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if d, err := ReadDoc(filepath.Join(dir, "log.md")); err == nil {
		if err := d.Decode(&t.Log); err != nil {
			return nil, fmt.Errorf("%s: log.md %w", n, err)
		}
		t.LogBody = d.Body
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	t.Log.Task = n.String()
	if d, err := ReadDoc(filepath.Join(dir, "knowledge.md")); err == nil {
		var k Knowledge
		if err := d.Decode(&k); err != nil {
			return nil, fmt.Errorf("%s: knowledge.md %w", n, err)
		}
		t.Knowledge, t.KnowledgeBody = &k, d.Body
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return t, nil
}

// SaveIntent writes intent.md, keeping the body.
func (t *Task) SaveIntent() error {
	data, err := Encode(t.Intent, t.IntentBody)
	if err != nil {
		return err
	}
	return WriteFile(filepath.Join(t.Dir, "intent.md"), data)
}

// SavePlan writes plan.md.
func (t *Task) SavePlan() error {
	data, err := Encode(t.Plan, t.PlanBody)
	if err != nil {
		return err
	}
	return WriteFile(filepath.Join(t.Dir, "plan.md"), data)
}

// SaveKnowledge writes knowledge.md.
func (t *Task) SaveKnowledge() error {
	data, err := Encode(t.Knowledge, t.KnowledgeBody)
	if err != nil {
		return err
	}
	return WriteFile(filepath.Join(t.Dir, "knowledge.md"), data)
}

// AddEvent appends an event and a readable line to log.md and saves it.
func (t *Task) AddEvent(e Event, line string) error {
	t.Log.Events = append(t.Log.Events, e)
	if line != "" {
		if t.LogBody == "" {
			t.LogBody = "# Log\n\n"
		}
		t.LogBody += fmt.Sprintf("- %s %s\n", e.At, line)
	}
	return t.SaveLog()
}

// SaveLog writes log.md.
func (t *Task) SaveLog() error {
	data, err := Encode(t.Log, t.LogBody)
	if err != nil {
		return err
	}
	return WriteFile(filepath.Join(t.Dir, "log.md"), data)
}

// BodyHash fingerprints the intent body an approval was given for.
func BodyHash(body string) string {
	norm := strings.Join(strings.Fields(body), " ")
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:8])
}

// ApprovalCurrent reports an approval that still matches the intent text.
func (t *Task) ApprovalCurrent() bool {
	return t.Intent.Approval != nil && t.Intent.Approval.BodyHash == BodyHash(t.IntentBody)
}

// Closed reports a closed, dropped or cancelled task.
func (t *Task) Closed() bool {
	for _, e := range t.Log.Events {
		switch e.Kind {
		case "closed", "dropped":
			return true
		}
	}
	return t.Archived
}

// Cancelled reports a cancelled task.
func (t *Task) Cancelled() bool { return t.Log.Last("cancelled", "") != nil }

// Question is one numbered question in the intent's Questions section.
type Question struct {
	N         int      `json:"n"`
	Text      string   `json:"text"`
	Options   []string `json:"options,omitempty"`
	Suggested string   `json:"suggested,omitempty"`
	Answer    string   `json:"answer,omitempty"`
}

var (
	qLine   = regexp.MustCompile(`^(\d+)\.\s+(.+)$`)
	optLine = regexp.MustCompile(`^\s+[-*]\s+(.+)$`)
	sugLine = regexp.MustCompile(`^\s*(?:[-*]\s+)?(?:\*\*)?Suggested:(?:\*\*)?\s*(.*)$`)
	ansLine = regexp.MustCompile(`^\s*(?:[-*]\s+)?(?:\*\*)?Answer:(?:\*\*)?\s*(.*)$`)
)

// Questions parses the "## Questions" section of the intent body: numbered
// lines, indented options, and Suggested: and Answer: lines.
func Questions(body string) []Question {
	var res []Question
	in := false
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "## ") {
			h := strings.ToLower(strings.TrimSpace(line[3:]))
			in = strings.HasPrefix(h, "question") || strings.HasPrefix(h, "open question")
			continue
		}
		if !in {
			continue
		}
		if m := qLine.FindStringSubmatch(line); m != nil {
			var n int
			fmt.Sscan(m[1], &n)
			res = append(res, Question{N: n, Text: strings.TrimSpace(m[2])})
			continue
		}
		if len(res) == 0 {
			continue
		}
		q := &res[len(res)-1]
		switch {
		case sugLine.MatchString(line):
			q.Suggested = strings.TrimSpace(sugLine.FindStringSubmatch(line)[1])
		case ansLine.MatchString(line):
			q.Answer = strings.TrimSpace(ansLine.FindStringSubmatch(line)[1])
		case optLine.MatchString(line):
			q.Options = append(q.Options, strings.TrimSpace(optLine.FindStringSubmatch(line)[1]))
		}
	}
	return res
}

// ListTasks lists task names under tasks/, sorted; archived ones only when
// asked.
func (w *Workspace) ListTasks(archived bool) ([]TaskName, error) {
	var res []TaskName
	roots := []string{w.Path("tasks")}
	if archived {
		roots = append(roots, w.Path("tasks", "_archive"))
	}
	for i, root := range roots {
		members, err := os.ReadDir(root)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, m := range members {
			if !m.IsDir() || strings.HasPrefix(m.Name(), "_") || strings.HasPrefix(m.Name(), ".") {
				continue
			}
			slugs, err := os.ReadDir(filepath.Join(root, m.Name()))
			if err != nil {
				return nil, err
			}
			for _, s := range slugs {
				if !s.IsDir() {
					continue
				}
				if _, err := os.Stat(filepath.Join(root, m.Name(), s.Name(), "intent.md")); err != nil {
					continue
				}
				n := TaskName{Member: m.Name(), Slug: s.Name()}
				if i == 1 && containsName(res, n) {
					continue
				}
				res = append(res, n)
			}
		}
	}
	sort.Slice(res, func(i, j int) bool { return res[i].String() < res[j].String() })
	return res, nil
}

func containsName(list []TaskName, n TaskName) bool {
	for _, x := range list {
		if x == n {
			return true
		}
	}
	return false
}

// IntentSkeleton is the body task new writes for the agent to fill.
func IntentSkeleton(title string) string {
	return "# " + title + `

## Goal

<!-- One or two sentences: what the person gets. -->

## Success criteria

<!-- One line each, marked (you check) or (I check). -->

## Assumptions

## Conflicts

## Questions

<!-- Numbered. Each has options and a Suggested: line. Only questions whose
answer changes what the person gets. -->
`
}

// PlanSkeleton is the body task plan writes when plan.md has none.
func PlanSkeleton(title string) string {
	return "# Plan: " + title + `

## Parts

<!-- One per repository or service: what changes and why. The parts, their
needs and paths live in the front matter, written by task plan. -->

## Outside the code

## Checks

## Decisions taken
`
}
