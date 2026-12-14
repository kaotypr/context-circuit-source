package forge

import (
	"encoding/json"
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
	jobs, err := c.Jobs(p, "staging", "deploy-staging")
	if err != nil || len(jobs) != 1 || jobs[0].Status != Failed || jobs[0].SHA != "bbb" {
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
