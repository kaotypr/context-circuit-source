// Package forge reads pull and merge requests, pipelines and review comments
// through the person's own gh or glab login. It is read-only: the CLI never
// writes to a forge, stores no token and asks each repository at most once a
// minute, answering from a cache in between.
package forge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Request states.
const (
	Open   = "open"
	Merged = "merged"
	Closed = "closed"
)

// Job states.
const (
	Success = "success"
	Failed  = "failed"
	Running = "running"
)

// Request is a pull request (GitHub) or merge request (GitLab).
type Request struct {
	Number      int    `json:"number"`
	State       string `json:"state"`
	Source      string `json:"source"`
	Target      string `json:"target"`
	Head        string `json:"head,omitempty"`
	MergeCommit string `json:"merge_commit,omitempty"`
	URL         string `json:"url,omitempty"`
	Author      string `json:"author,omitempty"`
	// Unresolved counts review comments (GitLab) or review threads (GitHub)
	// not yet resolved. UnresolvedUnknown is set when they could not be read.
	Unresolved        int  `json:"unresolved"`
	UnresolvedUnknown bool `json:"unresolved_unknown,omitempty"`
}

// Job is one run of a named pipeline job on a commit.
type Job struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	SHA    string `json:"sha"`
	URL    string `json:"url,omitempty"`
}

// Exec runs a forge CLI.
type Exec func(bin string, args ...string) ([]byte, error)

// DefaultExec runs the real gh or glab.
func DefaultExec(bin string, args ...string) ([]byte, error) {
	if _, err := exec.LookPath(bin); err != nil {
		return nil, &NoLoginError{Bin: bin, Reason: bin + " is not installed"}
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GLAB_NO_PROMPT=1", "NO_COLOR=1")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		low := strings.ToLower(msg)
		if strings.Contains(low, "auth login") || strings.Contains(low, "not logged") || strings.Contains(low, "401") {
			return nil, &NoLoginError{Bin: bin, Reason: msg}
		}
		return nil, fmt.Errorf("%s %s: %s", bin, strings.Join(args, " "), msg)
	}
	return out.Bytes(), nil
}

// NoLoginError means the person's forge login could not be used.
type NoLoginError struct{ Bin, Reason string }

func (e *NoLoginError) Error() string {
	return fmt.Sprintf("no usable %s login (%s)", e.Bin, e.Reason)
}

// ErrOffline is returned offline when nothing was ever read.
var ErrOffline = errors.New("offline and never read before")

// Client reads one forge for many repositories, with a shared cache.
type Client struct {
	Exec    Exec
	Cache   *Cache
	Offline bool
	Now     func() time.Time
}

// Project names a repository on its forge.
type Project struct {
	Kind string // github or gitlab
	Host string // gitlab host, e.g. gitlab.sicepat.tech
	Path string // owner/repo or group/sub/repo
}

// ParseProject reads a remote URL.
func ParseProject(kind, remote string) (Project, error) {
	u := strings.TrimSpace(remote)
	var host, p string
	switch {
	case strings.HasPrefix(u, "git@"):
		rest := strings.TrimPrefix(u, "git@")
		host, p, _ = strings.Cut(rest, ":")
	case strings.Contains(u, "://"):
		parsed, err := url.Parse(u)
		if err != nil {
			return Project{}, err
		}
		host, p = parsed.Host, strings.TrimPrefix(parsed.Path, "/")
	default:
		return Project{}, fmt.Errorf("cannot read a forge project from %q", remote)
	}
	p = strings.TrimSuffix(strings.TrimSuffix(p, "/"), ".git")
	if kind == "" {
		switch {
		case strings.Contains(host, "github"):
			kind = "github"
		case strings.Contains(host, "gitlab"):
			kind = "gitlab"
		default:
			return Project{}, fmt.Errorf("cannot tell whether %s is GitHub or GitLab; set forge in workspace.yaml", host)
		}
	}
	if p == "" {
		return Project{}, fmt.Errorf("no repository path in %q", remote)
	}
	return Project{Kind: kind, Host: host, Path: p}, nil
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// get runs one read through the cache. A repository is asked at most once a
// minute; offline answers come from the last read whatever its age.
func (c *Client) get(p Project, args []string, into any) error {
	bin := "gh"
	if p.Kind == "gitlab" {
		bin = "glab"
		if p.Host != "" && p.Host != "gitlab.com" {
			args = append(args, "--hostname", p.Host)
		}
	}
	key := bin + " " + strings.Join(args, " ")
	if c.Cache != nil {
		if data, at, ok := c.Cache.Get(key); ok && (c.Offline || c.now().Sub(at) < time.Minute) {
			return json.Unmarshal(data, into)
		}
	}
	if c.Offline {
		return ErrOffline
	}
	out, err := c.Exec(bin, args...)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(out)) == 0 {
		out = []byte("null")
	}
	if err := json.Unmarshal(out, into); err != nil {
		return fmt.Errorf("%s: unexpected answer: %w", key, err)
	}
	if c.Cache != nil {
		c.Cache.Put(key, out, c.now())
	}
	return nil
}

func enc(p string) string { return url.PathEscape(p) }

// Requests lists every request whose source branch is source.
func (c *Client) Requests(p Project, source string) ([]Request, error) {
	switch p.Kind {
	case "github":
		owner := strings.SplitN(p.Path, "/", 2)[0]
		var pulls []struct {
			Number   int    `json:"number"`
			State    string `json:"state"`
			MergedAt string `json:"merged_at"`
			MergeSHA string `json:"merge_commit_sha"`
			HTMLURL  string `json:"html_url"`
			User     struct {
				Login string `json:"login"`
			} `json:"user"`
			Head struct {
				Ref string `json:"ref"`
				SHA string `json:"sha"`
			} `json:"head"`
			Base struct {
				Ref string `json:"ref"`
			} `json:"base"`
		}
		q := url.Values{"state": {"all"}, "per_page": {"100"}, "head": {owner + ":" + source}}
		if err := c.get(p, []string{"api", "repos/" + p.Path + "/pulls?" + q.Encode()}, &pulls); err != nil {
			return nil, err
		}
		var res []Request
		for _, pr := range pulls {
			r := Request{Number: pr.Number, Source: pr.Head.Ref, Target: pr.Base.Ref, Head: pr.Head.SHA, URL: pr.HTMLURL, Author: pr.User.Login, State: Open}
			switch {
			case pr.MergedAt != "":
				r.State, r.MergeCommit = Merged, pr.MergeSHA
			case pr.State == "closed":
				r.State = Closed
			}
			if r.Source == source {
				res = append(res, r)
			}
		}
		if len(res) > 0 {
			open, err := c.unresolvedThreads(p, source)
			for i := range res {
				n, ok := open[res[i].Number]
				res[i].Unresolved, res[i].UnresolvedUnknown = n, err != nil || !ok
			}
		}
		return res, nil
	case "gitlab":
		var mrs []struct {
			IID       int    `json:"iid"`
			State     string `json:"state"`
			Source    string `json:"source_branch"`
			Target    string `json:"target_branch"`
			SHA       string `json:"sha"`
			MergeSHA  string `json:"merge_commit_sha"`
			SquashSHA string `json:"squash_commit_sha"`
			WebURL    string `json:"web_url"`
			Author    struct {
				Username string `json:"username"`
			} `json:"author"`
			BlockingDiscussionsResolved bool `json:"blocking_discussions_resolved"`
			UserNotesCount              int  `json:"user_notes_count"`
		}
		q := url.Values{"source_branch": {source}, "per_page": {"100"}, "state": {"all"}}
		if err := c.get(p, []string{"api", "projects/" + enc(p.Path) + "/merge_requests?" + q.Encode()}, &mrs); err != nil {
			return nil, err
		}
		var res []Request
		for _, m := range mrs {
			r := Request{Number: m.IID, Source: m.Source, Target: m.Target, Head: m.SHA, URL: m.WebURL, Author: m.Author.Username}
			switch m.State {
			case "merged":
				r.State = Merged
				r.MergeCommit = m.MergeSHA
				if r.MergeCommit == "" {
					r.MergeCommit = m.SquashSHA
				}
			case "opened":
				r.State = Open
			default:
				r.State = Closed
			}
			if !m.BlockingDiscussionsResolved {
				r.Unresolved = max(1, m.UserNotesCount)
			}
			res = append(res, r)
		}
		return res, nil
	}
	return nil, fmt.Errorf("unknown forge %q", p.Kind)
}

const threadsQuery = `query($owner:String!,$name:String!,$head:String!){repository(owner:$owner,name:$name){pullRequests(headRefName:$head,first:100,orderBy:{field:CREATED_AT,direction:DESC}){nodes{number reviewThreads(first:100){totalCount nodes{isResolved}}}}}}`

// unresolvedThreads counts the unresolved review threads of each pull request
// from a branch. Only GitHub's GraphQL API says whether a thread is resolved.
// A pull request with more threads than one page holds is left out.
func (c *Client) unresolvedThreads(p Project, source string) (map[int]int, error) {
	owner, name, _ := strings.Cut(p.Path, "/")
	var answer struct {
		Data struct {
			Repository struct {
				PullRequests struct {
					Nodes []struct {
						Number        int `json:"number"`
						ReviewThreads struct {
							TotalCount int `json:"totalCount"`
							Nodes      []struct {
								IsResolved bool `json:"isResolved"`
							} `json:"nodes"`
						} `json:"reviewThreads"`
					} `json:"nodes"`
				} `json:"pullRequests"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := c.get(p, []string{"api", "graphql", "-f", "query=" + threadsQuery, "-f", "owner=" + owner, "-f", "name=" + name, "-f", "head=" + source}, &answer); err != nil {
		return nil, err
	}
	res := map[int]int{}
	for _, pr := range answer.Data.Repository.PullRequests.Nodes {
		if pr.ReviewThreads.TotalCount > len(pr.ReviewThreads.Nodes) {
			continue
		}
		n := 0
		for _, t := range pr.ReviewThreads.Nodes {
			if !t.IsResolved {
				n++
			}
		}
		res[pr.Number] = n
	}
	return res, nil
}

// Jobs lists recent runs of the named deploy job on a branch, newest first.
// A GitHub job matches a workflow's name or a job's name inside it. older says
// that the job may also have runs before the ones listed, which were not read.
func (c *Client) Jobs(p Project, branch, name string) (jobs []Job, older bool, err error) {
	switch p.Kind {
	case "github":
		return c.githubJobs(p, branch, name)
	case "gitlab":
		return c.gitlabJobs(p, branch, name)
	}
	return nil, false, fmt.Errorf("unknown forge %q", p.Kind)
}

// recentRuns is how many runs are opened one by one to look for a job.
const recentRuns = 15

// probedRuns is how many of a workflow's newest runs tell whether it has a job.
const probedRuns = 3

type githubRun struct {
	ID         int64  `json:"id"`
	HeadSHA    string `json:"head_sha"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HTMLURL    string `json:"html_url"`
}

// githubJobs reads each workflow's own runs, so that other workflows on a busy
// branch cannot push the deploy job's runs out of view.
func (c *Client) githubJobs(p Project, branch, name string) ([]Job, bool, error) {
	var list struct {
		Total     int `json:"total_count"`
		Workflows []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"workflows"`
	}
	if err := c.get(p, []string{"api", "repos/" + p.Path + "/actions/workflows?per_page=100"}, &list); err != nil {
		return nil, false, err
	}
	var named, all []int64
	for _, w := range list.Workflows {
		all = append(all, w.ID)
		if w.Name == name {
			named = append(named, w.ID)
		}
	}
	type found struct {
		run int64
		job Job
	}
	var res []found
	older := false
	oldest := int64(0) // the runs before this one were not all read
	unread := list.Total > len(list.Workflows)
	if len(named) > 0 {
		for _, id := range named {
			runs, total, err := c.workflowRuns(p, id, branch, 100)
			if err != nil {
				return nil, false, err
			}
			for _, r := range runs {
				res = append(res, found{r.ID, Job{Name: name, Status: ghState(r.Status, r.Conclusion), SHA: r.HeadSHA, URL: r.HTMLURL}})
			}
			if total > len(runs) && len(runs) > 0 {
				older, oldest = true, max(oldest, runs[len(runs)-1].ID)
			}
		}
	} else {
		for _, id := range all {
			runs, total, err := c.workflowRuns(p, id, branch, recentRuns)
			if err != nil {
				return nil, false, err
			}
			has := false
			// A workflow without the job in its newest runs is not the one.
			first := min(probedRuns, len(runs))
			for _, part := range [][]githubRun{runs[:first], runs[first:]} {
				jobs, err := c.runJobs(p, part)
				if err != nil {
					return nil, false, err
				}
				for i, r := range part {
					for _, j := range jobs[i] {
						if j.Name == name {
							has = true
							res = append(res, found{r.ID, Job{Name: name, Status: ghState(j.Status, j.Conclusion), SHA: r.HeadSHA, URL: j.HTMLURL}})
						}
					}
				}
				if !has {
					break
				}
			}
			switch {
			case has && total > len(runs):
				older, oldest = true, max(oldest, runs[len(runs)-1].ID)
			case !has && total > probedRuns:
				unread = true
			}
		}
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i].run > res[j].run })
	var jobs []Job
	for _, f := range res {
		if f.run >= oldest {
			jobs = append(jobs, f.job)
		}
	}
	return jobs, older || (len(jobs) == 0 && unread), nil
}

// workflowRuns lists a workflow's newest runs on a branch and how many it has.
func (c *Client) workflowRuns(p Project, id int64, branch string, n int) ([]githubRun, int, error) {
	var runs struct {
		Total int         `json:"total_count"`
		Runs  []githubRun `json:"workflow_runs"`
	}
	q := url.Values{"branch": {branch}, "per_page": {fmt.Sprint(n)}}
	err := c.get(p, []string{"api", fmt.Sprintf("repos/%s/actions/workflows/%d/runs?%s", p.Path, id, q.Encode())}, &runs)
	return runs.Runs, runs.Total, err
}

type githubJob struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HTMLURL    string `json:"html_url"`
}

// runJobs reads the jobs of each run, several at a time: each is its own call.
func (c *Client) runJobs(p Project, runs []githubRun) ([][]githubJob, error) {
	res, errs := make([][]githubJob, len(runs)), make([]error, len(runs))
	slots := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, r := range runs {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			var jobs struct {
				Jobs []githubJob `json:"jobs"`
			}
			errs[i] = c.get(p, []string{"api", fmt.Sprintf("repos/%s/actions/runs/%d/jobs?per_page=100", p.Path, r.ID)}, &jobs)
			res[i] = jobs.Jobs
		})
	}
	wg.Wait()
	return res, errors.Join(errs...)
}

// gitlabJobs opens the branch's newest pipelines, and goes further back while
// none of them has the job.
func (c *Client) gitlabJobs(p Project, branch, name string) ([]Job, bool, error) {
	const furthest = 3 * recentRuns
	var pipes []struct {
		ID  int    `json:"id"`
		SHA string `json:"sha"`
	}
	q := url.Values{"ref": {branch}, "per_page": {fmt.Sprint(furthest)}}
	if err := c.get(p, []string{"api", "projects/" + enc(p.Path) + "/pipelines?" + q.Encode()}, &pipes); err != nil {
		return nil, false, err
	}
	var res []Job
	for i, pl := range pipes {
		if i >= recentRuns && len(res) > 0 {
			return res, true, nil
		}
		var jobs []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			WebURL string `json:"web_url"`
		}
		if err := c.get(p, []string{"api", fmt.Sprintf("projects/%s/pipelines/%d/jobs?per_page=100&include_retried=false", enc(p.Path), pl.ID)}, &jobs); err != nil {
			return nil, false, err
		}
		for _, j := range jobs {
			if j.Name == name {
				res = append(res, Job{Name: name, Status: glState(j.Status), SHA: pl.SHA, URL: j.WebURL})
			}
		}
	}
	return res, len(pipes) == furthest, nil
}

// Login returns the signed-in user's login.
func (c *Client) Login(p Project) (string, error) {
	var u struct {
		Login    string `json:"login"`
		Username string `json:"username"`
	}
	saved := c.Cache
	c.Cache = nil
	defer func() { c.Cache = saved }()
	if err := c.get(p, []string{"api", "user"}, &u); err != nil {
		return "", err
	}
	if u.Login != "" {
		return u.Login, nil
	}
	if u.Username != "" {
		return u.Username, nil
	}
	return "", errors.New("the forge answered with no login")
}

func ghState(status, conclusion string) string {
	if status != "completed" {
		return Running
	}
	switch conclusion {
	case "success":
		return Success
	case "skipped", "neutral", "cancelled":
		return "skipped"
	}
	return Failed
}

func glState(s string) string {
	switch s {
	case "success":
		return Success
	case "failed":
		return Failed
	case "canceled", "skipped", "manual":
		return "skipped"
	}
	return Running
}

// Cache is the gitignored forge read cache in .local/cache/forge.json.
type Cache struct {
	path    string
	mu      sync.Mutex
	entries map[string]cacheEntry
	dirty   bool
}

type cacheEntry struct {
	At   time.Time       `json:"at"`
	Data json.RawMessage `json:"data"`
}

// OpenCache loads the cache file, empty when absent or unreadable.
func OpenCache(path string) *Cache {
	c := &Cache{path: path, entries: map[string]cacheEntry{}}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &c.entries)
	}
	return c
}

// Get returns a cached answer and when it was read.
func (c *Cache) Get(key string) ([]byte, time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	return e.Data, e.At, ok
}

// Put stores an answer.
func (c *Cache) Put(key string, data []byte, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = cacheEntry{At: at, Data: append(json.RawMessage(nil), data...)}
	c.dirty = true
}

// Save writes the cache when it changed.
func (c *Cache) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.dirty || c.path == "" {
		return nil
	}
	data, err := json.Marshal(c.entries)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	c.dirty = false
	return os.WriteFile(c.path, data, 0o644)
}
