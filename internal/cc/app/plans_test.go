package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

// addRepo connects another repository and returns a world that commits to
// and merges in it.
func (w *world) addRepo(id string) *world {
	w.t.Helper()
	x := *w
	x.origin = filepath.Join(w.dir, id+".git")
	git(w.t, w.dir, "init", "--quiet", "--bare", "-b", "main", x.origin)
	x.server = filepath.Join(w.dir, id+"-seed")
	git(w.t, w.dir, "clone", "--quiet", x.origin, x.server)
	writeFile(w.t, filepath.Join(x.server, "README"), id+"\n")
	git(w.t, x.server, "add", ".")
	git(w.t, x.server, "commit", "--quiet", "-m", "seed "+id)
	git(w.t, x.server, "push", "--quiet", "origin", "main", "main:staging")
	x.repo = filepath.Join(w.ws, "repositories", id)
	git(w.t, w.dir, "clone", "--quiet", x.origin, x.repo)
	w.ok("repo", "connect", "--id", id, "--path", "repositories/"+id, "--url", "https://github.com/acme/"+id+".git", "--production-branch", "main")
	return &x
}

func (w *world) approved(task string) {
	w.t.Helper()
	w.ok("task", "new", "--task", task, "--title", "Referral program")
	w.write("tasks/"+task+"/intent.md", w.front(task)+"# Referral program\n\n## Goal\n\nPartners can refer partners.\n\n## Success criteria\n\n- A referral shows up (you check)\n")
	w.ok("task", "approve", "--task", task, "--text", "go", "--proceed", "execute")
}

func (w *world) plan(task, spec string, more ...string) string {
	w.t.Helper()
	f := filepath.Join(w.dir, "spec.yaml")
	writeFile(w.t, f, spec)
	out := w.ok(append([]string{"task", "plan", "--task", task, "--spec", f}, more...)...)
	w.writeSteps(task)
	return out
}

func (w *world) planFiles(task string) string {
	w.t.Helper()
	es, err := os.ReadDir(filepath.Join(w.ws, "tasks", task, "plans"))
	if err != nil {
		w.t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

// commitPlan commits on a plan's working copy with both trailers.
func (w *world) commitPlan(task, repo, plan, file, content string) string {
	w.t.Helper()
	wt := filepath.Join(w.ws, ".worktrees", task, repo+"--"+plan)
	if content == "" {
		os.Remove(filepath.Join(wt, file))
	} else {
		writeFile(w.t, filepath.Join(wt, file), content)
	}
	git(w.t, wt, "add", "-A")
	git(w.t, wt, "commit", "--quiet", "-m", plan+"\n\nTask: "+task+"\nPlan: "+plan)
	git(w.t, wt, "push", "--quiet", "origin", "HEAD")
	return git(w.t, wt, "rev-parse", "HEAD")
}

const abac = `plans:
  - plan: add-field
    repo: shop
  - plan: use-field
    repo: form
    after: [add-field]
  - plan: remove-old-field
    repo: shop
    after: [use-field]
  - plan: admin-list
    repo: admin
    after: [remove-old-field]
checks:
  - id: e2e
    run: make e2e
`

func (w *world) ready(task, env string) []Request {
	w.t.Helper()
	w.tick(2 * 60e9)
	var reqs []Request
	w.jsonOf(&reqs, "task", "deliver", "--task", task, "--env", env)
	return reqs
}

func (w *world) planState(task, env, plan string) string {
	w.t.Helper()
	w.tick(2 * 60e9)
	var raw struct {
		Where struct {
			Envs []struct {
				Env   string `json:"env"`
				Cells []struct {
					Plan  string `json:"plan"`
					State string `json:"state"`
				} `json:"units"`
			} `json:"environments"`
		} `json:"where"`
	}
	w.jsonOf(&raw, "task", "where", "--task", task)
	for _, e := range raw.Where.Envs {
		for _, c := range e.Cells {
			if e.Env == env && c.Plan == plan {
				return c.State
			}
		}
	}
	w.t.Fatalf("no %s in %s", plan, env)
	return ""
}

// A repository that comes back later in the order (A, B, A, C) is delivered
// step by step, with merge commits and with squashes, with no forge record.
func TestPlansDeliverInOrderAcrossRepositories(t *testing.T) {
	for _, how := range []string{"merge", "squash-trailer"} {
		t.Run(how, func(t *testing.T) {
			shop := newWorld(t)
			form, admin := shop.addRepo("form"), shop.addRepo("admin")
			shop.ok("env", "add", "staging", "--branch", "staging")
			shop.ok("env", "set", "production", "--after", "staging")
			task := "maya/referral"
			shop.approved(task)
			shop.plan(task, abac)
			want := "01-shop--add-field.md 02-form--use-field.md 03-shop--remove-old-field.md 04-admin--admin-list.md"
			if got := shop.planFiles(task); got != want {
				t.Fatalf("files: %s", got)
			}
			out := shop.ok("task", "start", "--task", task)
			if !strings.Contains(out, "remove-old-field is not started") {
				t.Fatalf("the second step in shop waits for the first:\n%s", out)
			}
			merge := func(w *world, plan, env string) {
				t.Helper()
				branch := "cc/" + task + "--" + plan
				if how != "merge" && plan == "remove-old-field" {
					branch += "--to-" + map[string]string{"staging": "staging", "main": "production"}[env]
				}
				if how == "merge" {
					w.merge(branch, env, "merge")
				} else {
					git(t, w.server, "fetch", "--quiet", "origin")
					git(t, w.server, "checkout", "--quiet", "-B", env, "origin/"+env)
					git(t, w.server, "merge", "--quiet", "--squash", "origin/"+branch)
					// The title carries the request number, as a forge's does. With
					// the branch commit's own message, a squash made in the same
					// second would be that very commit.
					git(t, w.server, "commit", "--quiet", "-m", plan+" (#1)\n\nTask: "+task+"\nPlan: "+plan)
					git(t, w.server, "push", "--quiet", "origin", env)
				}
				w.fetchRepo()
			}
			shop.commitPlan(task, "shop", "add-field", "field.txt", "new\n")
			form.commitPlan(task, "form", "use-field", "use.txt", "uses new\n")
			admin.commitPlan(task, "admin", "admin-list", "list.txt", "list\n")
			out = shop.ok("task", "start", "--task", task)
			if !strings.Contains(out, "remove-old-field: branch cc/maya/referral--remove-old-field from cc/maya/referral--add-field") {
				t.Fatalf("stacked on the first step:\n%s", out)
			}
			if s := shop.planState(task, "staging", "remove-old-field"); s != "absent" {
				t.Fatalf("a branch with no commit of its own is nowhere: %s", s)
			}
			// It undoes the first step exactly, so it nets to no change.
			shop.commitPlan(task, "shop", "remove-old-field", "field.txt", "")
			if s := shop.planState(task, "staging", "remove-old-field"); s != "absent" {
				t.Fatalf("not there before the plan it builds on: %s", s)
			}
			steps := []struct {
				w    *world
				plan string
			}{{shop, "add-field"}, {form, "use-field"}, {shop, "remove-old-field"}, {admin, "admin-list"}}
			for _, env := range []struct{ name, branch string }{{"staging", "staging"}, {"production", "main"}} {
				for i, s := range steps {
					if how != "merge" && i == 2 {
						// The first step in shop landed as a squash, so merging
						// this one's branch as it is would remove nothing.
						shop.tick(2 * 60e9)
						if e := shop.fail("task", "deliver", "--task", task, "--env", env.name); !strings.Contains(e, "task replay") {
							t.Fatalf("%s", e)
						}
						shop.ok("task", "replay", "--task", task, "--plan", s.plan, "--env", env.name)
						git(t, filepath.Join(shop.ws, ".worktrees", task, "shop--"+s.plan+"--to-"+env.name), "push", "--quiet", "origin", "HEAD")
					}
					reqs := shop.ready(task, env.name)
					if len(reqs) != 1 || reqs[0].Plan != s.plan || reqs[0].Order != i+1 {
						t.Fatalf("%s step %d: want only %s, got %+v", env.name, i+1, s.plan, reqs)
					}
					if i == 2 {
						if reqs[0].Title != "Referral program: remove old field" || !strings.Contains(reqs[0].Body, "this request") || !strings.Contains(reqs[0].Body, "make e2e") {
							t.Fatalf("%+v", reqs[0])
						}
					}
					if env.name == "staging" && i == 1 {
						if e := shop.fail("task", "confirm", "--task", task, "--env", "staging", "--text", "half of it works"); !strings.Contains(e, "use-field (form) is absent") {
							t.Fatalf("asked once, for the whole result: %s", e)
						}
						if out := shop.ok("task", "where", "--task", task); !strings.Contains(out, "1 of 4 plans in staging") || !strings.Contains(out, "Continue in staging: use-field") {
							t.Fatalf("%s", out)
						}
					}
					merge(s.w, s.plan, env.branch)
				}
				if out := shop.ok("task", "where", "--task", task, "--env", env.name); !strings.Contains(out, env.name+": merged in all 4 plans") {
					t.Fatalf("all there:\n%s", out)
				}
				if out := git(t, shop.server, "ls-tree", "--name-only", "origin/"+env.branch); strings.Contains(out, "field.txt") {
					t.Fatalf("the old field is still in %s", env.name)
				}
				if env.name == "staging" {
					if e := shop.fail("task", "deliver", "--task", task, "--env", "production"); !strings.Contains(e, "confirmation in staging") {
						t.Fatalf("%s", e)
					}
					shop.ok("task", "confirm", "--task", task, "--env", "staging", "--text", "a referral shows up in the list")
					if how != "merge" {
						return // production repeats the same steps, and Git is slow on Windows
					}
				}
			}
		})
	}
}

func TestPlanWaitsUntilTheOneBeforeRuns(t *testing.T) {
	w := stagingWorld(t)
	form := w.addRepo("form")
	w.approved("maya/r")
	w.plan("maya/r", "plans:\n  - plan: one\n    repo: shop\n  - plan: two\n    repo: form\n    after: [one]\n")
	w.ok("task", "start", "--task", "maya/r")
	w.commitPlan("maya/r", "shop", "one", "a.txt", "a\n")
	form.commitPlan("maya/r", "form", "two", "b.txt", "b\n")
	m := w.merge("cc/maya/r--one", "staging", "merge")
	w.fetchRepo()
	w.tick(2 * 60e9)
	if e := w.fail("task", "deliver", "--task", "maya/r", "--env", "staging"); !strings.Contains(e, "one is merged but not running yet") {
		t.Fatalf("%s", e)
	}
	w.forge.deploy("staging", "deploy-staging", m, "success")
	if r := w.ready("maya/r", "staging"); len(r) != 1 || r[0].Plan != "two" {
		t.Fatalf("%+v", r)
	}
}

func TestIndependentPlansInOneRepository(t *testing.T) {
	w := newWorld(t)
	w.ok("env", "add", "staging", "--branch", "staging")
	w.approved("maya/i")
	w.plan("maya/i", "plans:\n  - plan: api-part\n    repo: shop\n  - plan: web-part\n    repo: shop\n")
	if got := w.planFiles("maya/i"); got != "01-shop--api-part.md 01-shop--web-part.md" {
		t.Fatalf("same number when they can run together: %s", got)
	}
	w.ok("task", "start", "--task", "maya/i")
	w.commitPlan("maya/i", "shop", "api-part", "api.txt", "a\n")
	if r := w.ready("maya/i", "staging"); len(r) != 1 || r[0].Plan != "api-part" {
		t.Fatalf("one is ready without the other: %+v", r)
	}
	w.commitPlan("maya/i", "shop", "web-part", "web.txt", "w\n")
	w.merge("cc/maya/i--api-part", "staging", "squash-trailer")
	w.fetchRepo()
	if s := w.planState("maya/i", "staging", "web-part"); s != "absent" {
		t.Fatalf("one plan's commit is not the other's: %s", s)
	}
}

func TestPlanFilesRenumberAndKeepTheirText(t *testing.T) {
	w := newWorld(t)
	w.addRepo("form")
	w.approved("maya/n")
	w.plan("maya/n", "plans:\n  - plan: page\n    repo: form\n")
	p := filepath.Join(w.ws, "tasks/maya/n/plans/01-form--page.md")
	b, _ := os.ReadFile(p)
	writeFile(t, p, strings.Replace(string(b), "## Steps\n", "## Steps\n\nThe registration page.\n", 1))
	spec := "plans:\n  - plan: page\n    repo: form\n    after: [field]\n  - plan: field\n    repo: shop\n"
	w.plan("maya/n", spec)
	if got := w.planFiles("maya/n"); got != "01-shop--field.md 02-form--page.md" {
		t.Fatalf("%s", got)
	}
	b, _ = os.ReadFile(filepath.Join(w.ws, "tasks/maya/n/plans/02-form--page.md"))
	if !strings.Contains(string(b), "The registration page.") {
		t.Fatalf("text lost:\n%s", b)
	}
	f := filepath.Join(w.dir, "spec.yaml")
	refuse := func(spec, want string) {
		t.Helper()
		writeFile(t, f, spec)
		if e := w.fail("task", "plan", "--task", "maya/n", "--spec", f); !strings.Contains(e, want) {
			t.Fatalf("want %q: %s", want, e)
		}
	}
	refuse("plans:\n  - plan: field\n    repo: shop\n", "--remove page")
	refuse("plans:\n  - plan: page\n    repo: form\n    after: [field]\n  - plan: field\n    repo: shop\n    after: [page]\n", "loop")
	refuse("plans:\n  - plan: page\n    repo: form\n    after: [nope]\n  - plan: field\n    repo: shop\n", "not a plan of this task")
	// A hand-renamed file is reported.
	os.Rename(filepath.Join(w.ws, "tasks/maya/n/plans/02-form--page.md"), filepath.Join(w.ws, "tasks/maya/n/plans/02-shop--page.md"))
	if out, _, _ := w.run("check"); !strings.Contains(out, "should be named 02-form--page.md") {
		t.Fatalf("%s", out)
	}
	// Once work exists the plan cannot be taken away.
	w.ok("task", "start", "--task", "maya/n")
	w.commitPlan("maya/n", "shop", "field", "x.txt", "x\n")
	writeFile(t, f, "plans:\n  - plan: page\n    repo: form\n")
	if e := w.fail("task", "plan", "--task", "maya/n", "--spec", f, "--remove", "field"); !strings.Contains(e, "already has work") {
		t.Fatalf("%s", e)
	}
	w.plan("maya/n", "plans:\n  - plan: field\n    repo: shop\n", "--remove", "page")
	if got := w.planFiles("maya/n"); got != "01-shop--field.md" {
		t.Fatalf("%s", got)
	}
}

func TestPlanApprovalWhenTheWorkspaceAsksForIt(t *testing.T) {
	w := newWorld(t)
	b, _ := os.ReadFile(filepath.Join(w.ws, "workspace.yaml"))
	w.write("workspace.yaml", string(b)+"plan_approval: required\n")
	w.addRepo("form")
	w.approved("maya/a")
	spec := filepath.Join(w.dir, "a.yaml")
	writeFile(t, spec, "plans:\n  - plan: field\n    repo: shop\n  - plan: page\n    repo: form\n")
	w.ok("task", "plan", "--task", "maya/a", "--spec", spec)
	if e := w.fail("task", "start", "--task", "maya/a"); !strings.Contains(e, "waits for its own approval") {
		t.Fatalf("%s", e)
	}
	if e := w.fail("task", "approve", "--task", "maya/a", "--plan", "field", "--text", "fine"); !strings.Contains(e, "empty skeleton") {
		t.Fatalf("%s", e)
	}
	p := filepath.Join(w.ws, "tasks/maya/a/plans/01-shop--field.md")
	add := func(s string) {
		b, _ := os.ReadFile(p)
		writeFile(t, p, string(b)+s)
	}
	add("\nNone.\n")
	w.ok("task", "approve", "--task", "maya/a", "--plan", "field", "--text", "fine by me")
	out := w.ok("task", "start", "--task", "maya/a")
	if !strings.Contains(out, "field: branch") || !strings.Contains(out, "page is not started") {
		t.Fatalf("an approved plan is not held up by the other:\n%s", out)
	}
	w.commitPlan("maya/a", "shop", "field", "x.txt", "x\n")
	add("\nOne more thing.\n")
	if e := w.fail("task", "deliver", "--task", "maya/a", "--env", "production"); !strings.Contains(e, "changed since approval") {
		t.Fatalf("%s", e)
	}
}

func TestAnOlderPlanFileIsSplit(t *testing.T) {
	w := newWorld(t)
	w.addRepo("form")
	w.approved("maya/old")
	w.write("tasks/maya/old/plan.md", "---\ntask: maya/old\nparts:\n  - id: api\n    unit: shop\n  - id: page\n    unit: form\n    needs: [api]\nchecks:\n  - id: e2e\n    run: make e2e\n---\n# Plan: Old\n\n## Parts\n\n### api (shop)\n\nThe field.\n\n### page (form)\n\nThe page.\n\n## Decisions taken\n\nKeep it nullable.\n")
	git(t, w.repo, "branch", "cc/maya/old")
	git(t, w.ws, "add", "-A")
	git(t, w.ws, "commit", "--quiet", "-m", "old")
	if out := w.ok("migrate"); !strings.Contains(out, "maya/old: 2 plans") || !strings.Contains(out, "Nothing is changed yet") {
		t.Fatalf("%s", out)
	}
	w.ok("migrate", "--confirm")
	if got := w.planFiles("maya/old"); got != "01-shop--api.md 02-form--page.md" {
		t.Fatalf("%s", got)
	}
	if fileExists(filepath.Join(w.ws, "tasks/maya/old/plan.md")) {
		t.Fatal("plan.md should be gone")
	}
	api, _ := os.ReadFile(filepath.Join(w.ws, "tasks/maya/old/plans/01-shop--api.md"))
	page, _ := os.ReadFile(filepath.Join(w.ws, "tasks/maya/old/plans/02-form--page.md"))
	if !strings.Contains(string(api), "The field.") || !strings.Contains(string(api), "Keep it nullable.") || !strings.Contains(string(api), "branch: cc/maya/old\n") ||
		!strings.Contains(string(page), "The page.") || strings.Contains(string(page), "The field.") {
		t.Fatalf("%s\n-----\n%s", api, page)
	}
	if !strings.Contains(w.front("maya/old"), "make e2e") {
		t.Fatalf("whole-result checks move to the intent:\n%s", w.front("maya/old"))
	}
	if out := w.ok("migrate"); !strings.Contains(out, "already schema 4") {
		t.Fatalf("%s", out)
	}
}

// A plan lists its steps under Steps. Files written before that name keep
// their heading, load, and reach the reviewer as Steps.
func TestOlderStepHeadingsStillLoad(t *testing.T) {
	w := newWorld(t)
	w.approved("maya/h")
	w.plan("maya/h", "plans:\n  - plan: page\n    repo: shop\n")
	p := filepath.Join(w.ws, "tasks/maya/h/plans/01-shop--page.md")
	b, _ := os.ReadFile(p)
	has(t, string(b), "## Steps\n")
	hasNot(t, string(b), "## Changes")
	for _, old := range []string{"Steps", "Changes", "Tasks and order"} {
		writeFile(t, p, strings.Replace(string(b), "## Steps\n", "## "+old+"\n\n1. Add the page.\n", 1))
		wsp, err := ws.Open(w.ws)
		if err != nil {
			t.Fatal(err)
		}
		t1, err := wsp.LoadTask(ws.TaskName{Member: "maya", Slug: "h"})
		if err != nil {
			t.Fatal(err)
		}
		if t1.Plans[0].IsSkeleton() {
			t.Fatalf("%s: a written plan reads as empty", old)
		}
		body := requestBody(t1, t1.Plans[0])
		has(t, body, "## Steps\n\n1. Add the page.")
		if old != "Steps" {
			hasNot(t, body, "## "+old)
		}
		w.ok("task", "order", "--task", "maya/h")
	}
	empty := &ws.Plan{Slug: "page", Body: "# Page\n\n## Changes\n\n<!-- What changes in this repository, file by file where it helps. -->\n\n## Why\n\n<!-- The technical choices, for the engineer who reviews this plan. -->\n\n## Risks\n"}
	if !empty.IsSkeleton() {
		t.Fatal("an unwritten plan from before the rename reads as written")
	}
}
