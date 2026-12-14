package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMigrateFrom26(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com"} {
		t.Setenv(k, v)
	}
	files := map[string]string{
		"workspace.yaml":                 "version: 3\nname: shop\npurpose: Sell\nrepositories:\n  shop:\n    url: https://github.com/acme/shop.git\n    default_branch: main\nrelationships: []\n",
		"members.yaml":                   "members:\n  maya:\n    name: Maya\n    band: 1\n    roles: [maintainer]\n  rina:\n    name: Rina\n    band: 2\n    tone: non-technical\n",
		"member.local.yaml":              "member: rina\n",
		"repositories.local.yaml":        "bindings:\n  shop:\n    path: ../shop\n",
		".context-circuit/CLI_VERSION":   "2.6.0\n",
		".context-circuit/ids/maya.yaml": "x: 1\n",
		"context/INDEX.md":               "# Index\n\n- [Refunds](domains/refunds.md) {shop} — how big a refund can be · refund, limit · reviewed 2026-02-04\n",
		"context/domains/refunds.md":     "# Refunds\n\nLimit is 2M.\n",
		"context/glossary.md":            "# Glossary\n",
		"intent/i100-refund-limit.md":    "---\nid: i100\ncreated_by: rina\ncreated_at: 2026-11-01T00:00:00Z\napproved_at: 2026-11-02T00:00:00Z\n---\n# Refund limit\n\nGoal.\n",
		"plans/p1000-api/plan.md":        "---\nid: p1000\ncreated_by: rina\ncreated_at: 2026-11-02T00:00:00Z\nintent: i100\nrepositories: [shop]\n---\n# API\n",
		"plans/p1001-web.md":             "---\nid: p1001\ncreated_by: rina\ncreated_at: 2026-11-02T00:00:00Z\nintent: i100\nrepositories: [shop]\ndepends_on: [p1000]\n---\n# Web\n",
		"plans/p1002-alone.md":           "---\nid: p1002\ncreated_by: maya\ncreated_at: 2026-11-03T00:00:00Z\nrepositories: [shop]\n---\n# Standalone fix\n",
		"intent/_archive/i101-old.md":    "---\nid: i101\ncreated_by: maya\ncreated_at: 2026-10-01T00:00:00Z\ncompleted_at: 2026-10-05T00:00:00Z\n---\n# Old\n",
	}
	for p, body := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		os.WriteFile(filepath.Join(dir, p), []byte(body), 0o644)
	}
	git(t, dir, "init", "--quiet", "-b", "main")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "--quiet", "-m", "2.6")
	run := func(args ...string) string {
		var out, errb bytes.Buffer
		if code := Run(context.Background(), args, &Env{Dir: dir, Out: &out, Err: &errb, Now: time.Now, ForgeExec: (&fakeForge{}).exec}); code != 0 {
			t.Fatalf("%v: %s%s", args, out.String(), errb.String())
		}
		return out.String()
	}
	if out := run("migrate"); !strings.Contains(out, "schema 3 to 4") {
		t.Fatalf("%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "members.yaml")); err != nil {
		t.Fatal("the preview must change nothing")
	}
	run("migrate", "--confirm")
	if b := git(t, dir, "branch", "--show-current"); b != "cc-migrate-3.0.0" {
		t.Fatalf("branch %s", b)
	}
	if n := git(t, dir, "rev-list", "--count", "main..HEAD"); n != "1" {
		t.Fatalf("one commit, got %s", n)
	}
	for _, p := range []string{"members/maya.yaml", "members/rina.yaml", "knowledge/production/domains/refunds.md", "knowledge/production/glossary.md",
		"tasks/rina/refund-limit/intent.md", "tasks/rina/refund-limit/plan.md", "tasks/maya/alone/intent.md", "tasks/_archive/maya/old/intent.md", ".local/local.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("missing %s", p)
		}
	}
	for _, p := range []string{"members.yaml", "context", "intent/i100-refund-limit.md", ".context-circuit/ids"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Errorf("%s should be gone", p)
		}
	}
	plan, _ := os.ReadFile(filepath.Join(dir, "tasks/rina/refund-limit/plan.md"))
	if !strings.Contains(string(plan), "needs:\n      - p1000") && !strings.Contains(string(plan), "needs:\n    - p1000") {
		t.Errorf("needs carried over:\n%s", plan)
	}
	note, _ := os.ReadFile(filepath.Join(dir, "knowledge/production/domains/refunds.md"))
	if !strings.Contains(string(note), "title: Refunds") || !strings.Contains(string(note), "answers: how big a refund can be") {
		t.Errorf("catalog line in header:\n%s", note)
	}
	out := run("status")
	if !strings.Contains(out, "schema 4") || !strings.Contains(out, "rina/refund-limit") {
		t.Fatalf("%s", out)
	}
	alone := run("task", "show", "--task", "maya/alone")
	if !strings.Contains(alone, "Standalone fix") {
		t.Fatalf("%s", alone)
	}
}
