package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeForge answers gh api calls for one GitHub project from memory.
type fakeForge struct {
	login    string
	noLogin  bool
	requests []map[string]any     // GitHub pull objects
	runs     map[string][]fakeRun // branch -> runs newest first
	calls    atomic.Int64
	threads  map[int][]bool // pull number -> whether each review thread is resolved
	noGraph  bool
}

type fakeRun struct {
	ID         int64
	Name       string
	SHA        string
	Conclusion string // success, failure, "" (running)
}

func (f *fakeForge) exec(bin string, args ...string) ([]byte, error) {
	f.calls.Add(1)
	if bin != "gh" {
		return nil, fmt.Errorf("unexpected %s", bin)
	}
	if f.noLogin {
		return nil, fmt.Errorf("gh: not logged in; run gh auth login")
	}
	if len(args) < 2 || args[0] != "api" {
		return nil, fmt.Errorf("unexpected gh %v", args)
	}
	u, _ := url.Parse(args[1])
	p, q := u.Path, u.Query()
	switch {
	case p == "graphql":
		if f.noGraph {
			return nil, fmt.Errorf("gh: graphql is not available")
		}
		nodes := []any{}
		for _, r := range f.requests {
			threads := []any{}
			for _, resolved := range f.threads[r["number"].(int)] {
				threads = append(threads, map[string]any{"isResolved": resolved})
			}
			nodes = append(nodes, map[string]any{"number": r["number"], "reviewThreads": map[string]any{"totalCount": len(threads), "nodes": threads}})
		}
		return json.Marshal(map[string]any{"data": map[string]any{"repository": map[string]any{"pullRequests": map[string]any{"nodes": nodes}}}})
	case p == "user":
		return json.Marshal(map[string]string{"login": f.login})
	case strings.HasSuffix(p, "/pulls"):
		head := q.Get("head")
		_, src, _ := strings.Cut(head, ":")
		var out []map[string]any
		for _, r := range f.requests {
			if r["head"].(map[string]any)["ref"] == src {
				out = append(out, r)
			}
		}
		if out == nil {
			out = []map[string]any{}
		}
		return json.Marshal(out)
	case strings.HasSuffix(p, "/actions/workflows"):
		var out []map[string]any
		for i, name := range f.workflows() {
			out = append(out, map[string]any{"id": i + 1, "name": name})
		}
		return json.Marshal(map[string]any{"total_count": len(out), "workflows": out})
	case strings.HasSuffix(p, "/runs"):
		only := ""
		if _, id, ok := strings.Cut(strings.TrimSuffix(p, "/runs"), "/actions/workflows/"); ok {
			n, _ := strconv.Atoi(id)
			only = f.workflows()[n-1]
		}
		limit, err := strconv.Atoi(q.Get("per_page"))
		if err != nil {
			limit = 30
		}
		total, out := 0, []map[string]any{}
		for _, r := range f.runs[q.Get("branch")] {
			if only != "" && r.Name != only {
				continue
			}
			total++
			if len(out) == limit {
				continue
			}
			status, concl := "completed", r.Conclusion
			if concl == "" {
				status = "in_progress"
			}
			out = append(out, map[string]any{"id": r.ID, "name": r.Name, "head_sha": r.SHA, "status": status, "conclusion": concl})
		}
		return json.Marshal(map[string]any{"total_count": total, "workflow_runs": out})
	case strings.Contains(p, "/actions/runs/") && strings.HasSuffix(p, "/jobs"):
		return json.Marshal(map[string]any{"jobs": []any{}})
	}
	return nil, fmt.Errorf("fake forge: no answer for %s", args[1])
}

// workflows names every workflow that has run, in a stable order.
func (f *fakeForge) workflows() []string {
	seen := map[string]bool{}
	var names []string
	for _, runs := range f.runs {
		for _, r := range runs {
			if !seen[r.Name] {
				seen[r.Name] = true
				names = append(names, r.Name)
			}
		}
	}
	sort.Strings(names)
	return names
}

func (f *fakeForge) addPull(number int, src, target, head, mergeSHA string, merged, open bool) {
	pr := map[string]any{"number": number, "head": map[string]any{"ref": src, "sha": head}, "base": map[string]any{"ref": target}, "state": "closed", "html_url": fmt.Sprintf("https://github.com/acme/shop/pull/%d", number), "user": map[string]any{"login": "maya"}}
	if open {
		pr["state"] = "open"
	}
	if merged {
		pr["merged_at"] = "2026-12-14T10:00:00Z"
		pr["merge_commit_sha"] = mergeSHA
	}
	f.requests = append(f.requests, pr)
}

func (f *fakeForge) deploy(branch, name, sha, conclusion string) {
	if f.runs == nil {
		f.runs = map[string][]fakeRun{}
	}
	id := int64(len(f.runs[branch]) + 100)
	f.runs[branch] = append([]fakeRun{{ID: id, Name: name, SHA: sha, Conclusion: conclusion}}, f.runs[branch]...)
}

// world is a workspace with one code repository and its origin.
type world struct {
	t      *testing.T
	dir    string
	ws     string
	origin string
	repo   string // workspace's checkout of shop
	server string // a clone acting as the forge's merge button
	forge  *fakeForge
	now    time.Time
	member string
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newWorld(t *testing.T) *world {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
	t.Setenv("CC_SESSION", "test-session")
	dir := t.TempDir()
	w := &world{t: t, dir: dir, forge: &fakeForge{login: "maya-gh"}, now: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), member: "maya"}
	w.origin = filepath.Join(dir, "shop.git")
	git(t, dir, "init", "--quiet", "--bare", "-b", "main", w.origin)
	seed := filepath.Join(dir, "seed")
	git(t, dir, "clone", "--quiet", w.origin, seed)
	os.MkdirAll(filepath.Join(seed, "services", "api"), 0o755)
	os.MkdirAll(filepath.Join(seed, "services", "web"), 0o755)
	os.WriteFile(filepath.Join(seed, "services", "api", "limit.txt"), []byte("2M\n"), 0o644)
	os.WriteFile(filepath.Join(seed, "services", "web", "page.txt"), []byte("hello\n"), 0o644)
	git(t, seed, "add", ".")
	git(t, seed, "commit", "--quiet", "-m", "seed")
	git(t, seed, "push", "--quiet", "origin", "main")
	git(t, seed, "push", "--quiet", "origin", "main:staging")
	w.server = seed
	w.ws = filepath.Join(dir, "ws")
	os.MkdirAll(w.ws, 0o755)
	git(t, w.ws, "init", "--quiet", "-b", "main")
	w.repo = filepath.Join(w.ws, "repositories", "shop")
	git(t, dir, "clone", "--quiet", w.origin, w.repo)
	w.ok("init", "--name", "shop", "--purpose", "Sell things", "--member", "maya", "--member-name", "Maya")
	git(t, w.ws, "add", "-A")
	git(t, w.ws, "commit", "--quiet", "-m", "init")
	w.ok("repo", "connect", "--id", "shop", "--path", "repositories/shop", "--url", "https://github.com/acme/shop.git", "--production-branch", "main")
	return w
}

func (w *world) run(args ...string) (string, string, int) {
	w.t.Helper()
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &Env{Dir: w.ws, Out: &out, Err: &errb, Version: "3.0.0-test", ForgeExec: w.forge.exec, Now: func() time.Time { return w.now }, Getenv: os.Getenv})
	return out.String(), errb.String(), code
}

func (w *world) ok(args ...string) string {
	w.t.Helper()
	out, errs, code := w.run(args...)
	if code != 0 {
		w.t.Fatalf("%v: exit %d\n%s%s", args, code, out, errs)
	}
	return out
}

func (w *world) fail(args ...string) string {
	w.t.Helper()
	out, errs, code := w.run(args...)
	if code == 0 {
		w.t.Fatalf("%v: expected refusal, got\n%s", args, out)
	}
	return errs + out
}

func (w *world) jsonOf(v any, args ...string) {
	w.t.Helper()
	out := w.ok(append(args, "--json")...)
	var env struct {
		Data json.RawMessage `json:"data"`
		Next *Next           `json:"next"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		w.t.Fatalf("%v: %v\n%s", args, err, out)
	}
	if err := json.Unmarshal(env.Data, v); err != nil {
		w.t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

func (w *world) write(rel, body string) {
	w.t.Helper()
	p := filepath.Join(w.ws, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// readyTask creates, writes, approves, plans and starts a task touching unit.
func (w *world) readyTask(name, unit, paths string) string {
	w.t.Helper()
	w.ok("task", "new", "--task", name, "--title", "Raise the refund limit")
	body := "# Raise the refund limit\n\n## Goal\n\nRefunds up to 5M go through.\n\n## Success criteria\n\n- A 4M refund is accepted (I check)\n\n## Questions\n\n1. All shops?\n   - Yes\n   - Only Jakarta\n   Suggested: Yes\n"
	front := w.front(name)
	w.write("tasks/"+name+"/intent.md", front+body)
	w.ok("task", "approve", "--task", name, "--text", "ok", "--proceed", "execute", "--accept-all")
	spec := filepath.Join(w.dir, strings.ReplaceAll(name, "/", "-")+".yaml")
	os.WriteFile(spec, []byte(fmt.Sprintf("plans:\n  - plan: p1\n    repo: %s\n    paths: [%s]\n", unit, paths)), 0o644)
	w.ok("task", "plan", "--task", name, "--spec", spec)
	w.writeSteps(name)
	w.ok("task", "start", "--task", name)
	return filepath.Join(w.ws, ".worktrees", name, "shop--p1")
}

func (w *world) front(name string) string {
	data, err := os.ReadFile(filepath.Join(w.ws, "tasks", name, "intent.md"))
	if err != nil {
		w.t.Fatal(err)
	}
	s := string(data)
	end := strings.Index(s[4:], "\n---\n")
	return s[:4+end+5]
}

// commit makes a task commit with the trailer in a working copy and pushes it.
func (w *world) commit(wt, task, file, content string) string {
	w.t.Helper()
	os.MkdirAll(filepath.Dir(filepath.Join(wt, file)), 0o755)
	os.WriteFile(filepath.Join(wt, file), []byte(content), 0o644)
	git(w.t, wt, "add", ".")
	git(w.t, wt, "commit", "--quiet", "-m", "change "+file+"\n\nTask: "+task)
	git(w.t, wt, "push", "--quiet", "origin", "HEAD:refs/heads/"+git(w.t, wt, "branch", "--show-current"))
	return git(w.t, wt, "rev-parse", "HEAD")
}

// merge merges a branch into target on the server clone, the way a forge's
// merge button does, and pushes. It returns the merge commit.
func (w *world) merge(branch, target string, how string) string {
	w.t.Helper()
	s := w.server
	git(w.t, s, "fetch", "--quiet", "origin")
	git(w.t, s, "checkout", "--quiet", "-B", target, "origin/"+target)
	switch how {
	case "squash":
		git(w.t, s, "merge", "--quiet", "--squash", "origin/"+branch)
		git(w.t, s, "commit", "--quiet", "-m", "squashed "+branch)
	case "squash-trailer":
		git(w.t, s, "merge", "--quiet", "--squash", "origin/"+branch)
		task := strings.TrimPrefix(branch, "cc/")
		git(w.t, s, "commit", "--quiet", "-m", "squashed "+branch+"\n\nTask: "+task)
	default:
		git(w.t, s, "merge", "--quiet", "--no-ff", "-m", "Merge "+branch, "origin/"+branch)
	}
	git(w.t, s, "push", "--quiet", "origin", target)
	return git(w.t, s, "rev-parse", "HEAD")
}

func (w *world) fetchRepo() { git(w.t, w.repo, "fetch", "--quiet", "--prune", "origin") }

type cellView struct {
	Unit, Env, State, Running, Job, Evidence string
	Stale                                    *struct {
		Added int `json:"commits_added"`
	} `json:"confirmed_earlier"`
}

// state returns the state of the only unit (or the named one) in env.
func (w *world) state(task, env, unit string) cellView {
	w.t.Helper()
	w.fetchRepo()
	var data struct {
		Where struct {
			Envs []struct {
				Env   string     `json:"env"`
				Cells []cellView `json:"units"`
			} `json:"environments"`
		} `json:"where"`
	}
	w.tick(2 * time.Minute)
	w.jsonOf(&data, "task", "where", "--task", task)
	for _, e := range data.Where.Envs {
		if e.Env != env {
			continue
		}
		for _, c := range e.Cells {
			if unit == "" || c.Unit == unit {
				return c
			}
		}
	}
	w.t.Fatalf("no cell for %s %s", env, unit)
	return cellView{}
}

func (w *world) tick(d time.Duration) { w.now = w.now.Add(d) }

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeSteps writes a step into every plan of task still at its skeleton,
// the way an agent does before starting.
func (w *world) writeSteps(task string) {
	w.t.Helper()
	dir := filepath.Join(w.ws, "tasks", task, "plans")
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		p := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(p)
		if err != nil {
			w.t.Fatal(err)
		}
		s := strings.Replace(string(b), "<!-- What to do in this repository, in order, file by file where it helps. -->", "1. Make the change.", 1)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			w.t.Fatal(err)
		}
	}
}
