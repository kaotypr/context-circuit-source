package forge

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseProject(t *testing.T) {
	for in, want := range map[string]Project{
		"https://github.com/kaotypr/context-circuit.git":           {Kind: "github", Host: "github.com", Path: "kaotypr/context-circuit"},
		"git@gitlab.sicepat.tech:crews/pickup-workspace.git":       {Kind: "gitlab", Host: "gitlab.sicepat.tech", Path: "crews/pickup-workspace"},
		"https://gitlab.sicepat.tech/platform/sub/context-circuit": {Kind: "gitlab", Host: "gitlab.sicepat.tech", Path: "platform/sub/context-circuit"},
	} {
		got, err := ParseProject("", in)
		if err != nil || got != want {
			t.Errorf("%s: %+v %v", in, got, err)
		}
	}
}

func TestGitLabRequestsAndJobs(t *testing.T) {
	var seen []string
	exec := func(bin string, args ...string) ([]byte, error) {
		seen = append(seen, bin+" "+strings.Join(args, " "))
		path := args[1]
		switch {
		case strings.Contains(path, "/merge_requests?"):
			return json.Marshal([]map[string]any{{"iid": 4, "state": "merged", "source_branch": "cc/maya/x", "target_branch": "staging", "sha": "aaa", "merge_commit_sha": "", "squash_commit_sha": "bbb", "blocking_discussions_resolved": false, "user_notes_count": 2}})
		case strings.Contains(path, "/pipelines?"):
			return json.Marshal([]map[string]any{{"id": 9, "sha": "bbb"}})
		case strings.Contains(path, "/pipelines/9/jobs"):
			return json.Marshal([]map[string]any{{"name": "deploy-staging", "status": "failed", "web_url": "u"}, {"name": "test", "status": "success"}})
		}
		return nil, nil
	}
	now := time.Now()
	c := &Client{Exec: exec, Cache: OpenCache(""), Now: func() time.Time { return now }}
	p := Project{Kind: "gitlab", Host: "gitlab.sicepat.tech", Path: "crews/pickup"}
	reqs, err := c.Requests(p, "cc/maya/x")
	if err != nil || len(reqs) != 1 || reqs[0].State != Merged || reqs[0].MergeCommit != "bbb" || reqs[0].Unresolved != 2 {
		t.Fatalf("%+v %v", reqs, err)
	}
	jobs, older, err := c.Jobs(p, "staging", "deploy-staging")
	if err != nil || older || len(jobs) != 1 || jobs[0].Status != Failed || jobs[0].SHA != "bbb" {
		t.Fatalf("%+v %v", jobs, err)
	}
	if !strings.Contains(seen[0], "--hostname gitlab.sicepat.tech") || !strings.Contains(seen[0], "crews%2Fpickup") {
		t.Fatalf("glab call: %s", seen[0])
	}
	// Within a minute the cache answers; offline answers from the cache.
	n := len(seen)
	c.Requests(p, "cc/maya/x")
	if len(seen) != n {
		t.Fatal("asked twice within a minute")
	}
	c.Offline = true
	now = now.Add(time.Hour)
	if _, err := c.Requests(p, "cc/maya/x"); err != nil {
		t.Fatalf("offline from cache: %v", err)
	}
	if _, err := c.Requests(p, "cc/other"); err != ErrOffline {
		t.Fatalf("offline, never read: %v", err)
	}
}

// A job inside a workflow is found however many runs other workflows have.
func TestGitHubJobInsideABusyBranch(t *testing.T) {
	var deploys, others []map[string]any
	run := func(id int) map[string]any {
		return map[string]any{"id": id, "head_sha": fmt.Sprintf("sha%d", id), "status": "completed", "conclusion": "success"}
	}
	for i := range 40 {
		others = append(others, run(900-i))
	}
	for i := range 20 {
		deploys = append(deploys, run(100-i))
	}
	exec := func(bin string, args ...string) ([]byte, error) {
		u, _ := url.Parse(args[1])
		page := func(all []map[string]any) ([]byte, error) {
			n, _ := strconv.Atoi(u.Query().Get("per_page"))
			return json.Marshal(map[string]any{"total_count": len(all), "workflow_runs": all[:min(n, len(all))]})
		}
		switch {
		case strings.HasSuffix(u.Path, "/actions/workflows"):
			return json.Marshal(map[string]any{"total_count": 2, "workflows": []map[string]any{{"id": 1, "name": "Updates"}, {"id": 2, "name": "Pipeline"}}})
		case strings.HasSuffix(u.Path, "/workflows/1/runs"):
			return page(others)
		case strings.HasSuffix(u.Path, "/workflows/2/runs"):
			return page(deploys)
		case strings.HasSuffix(u.Path, "/jobs"):
			name := "deploy"
			if len(strings.Split(u.Path, "/")[5]) == 3 && !strings.Contains(u.Path, "/runs/100/") {
				name = "update"
			}
			return json.Marshal(map[string]any{"jobs": []map[string]any{{"name": name, "status": "completed", "conclusion": "success"}}})
		}
		return nil, fmt.Errorf("no answer for %s", args[1])
	}
	c := &Client{Exec: exec, Now: time.Now}
	p := Project{Kind: "github", Host: "github.com", Path: "acme/shop"}
	jobs, older, err := c.Jobs(p, "main", "deploy")
	if err != nil || len(jobs) != recentRuns || jobs[0].SHA != "sha100" || !older {
		t.Fatalf("%d %v %v %+v", len(jobs), older, err, jobs)
	}
	// A job nobody can find is not known to have never run.
	if jobs, older, err := c.Jobs(p, "main", "missing"); err != nil || len(jobs) != 0 || !older {
		t.Fatalf("%+v %v %v", jobs, older, err)
	}
}

// Pipelines without the deploy job do not hide an older one that has it.
func TestGitLabJobBehindOtherPipelines(t *testing.T) {
	exec := func(bin string, args ...string) ([]byte, error) {
		if strings.Contains(args[1], "/pipelines?") {
			var pipes []map[string]any
			for i := range 30 {
				pipes = append(pipes, map[string]any{"id": 100 - i, "sha": fmt.Sprintf("sha%d", 100-i)})
			}
			u, _ := url.Parse(args[1])
			n, _ := strconv.Atoi(u.Query().Get("per_page"))
			return json.Marshal(pipes[:min(n, len(pipes))])
		}
		if strings.Contains(args[1], "/pipelines/80/jobs") {
			return json.Marshal([]map[string]any{{"name": "deploy", "status": "success"}})
		}
		return json.Marshal([]map[string]any{{"name": "scan", "status": "success"}})
	}
	c := &Client{Exec: exec, Now: time.Now}
	jobs, older, err := c.Jobs(Project{Kind: "gitlab", Host: "gitlab.com", Path: "acme/shop"}, "main", "deploy")
	if err != nil || len(jobs) != 1 || jobs[0].SHA != "sha80" || !older {
		t.Fatalf("%+v %v %v", jobs, older, err)
	}
}
