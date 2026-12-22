package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	assets "github.com/kaotypr/context-circuit-source"
	"time"
)

func TestMigrateFrom26(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com"} {
		t.Setenv(k, v)
	}
	files := map[string]string{
		"workspace.yaml":                           "version: 3\nname: shop\npurpose: Sell\nrepositories:\n  shop:\n    url: https://github.com/acme/shop.git\n    default_branch: main\nrelationships: []\n",
		"members.yaml":                             "members:\n  maya:\n    name: Maya\n    band: 1\n    roles: [maintainer]\n  rina:\n    name: Rina\n    band: 2\n    tone: non-technical\n",
		"member.local.yaml":                        "member: rina\n",
		"repositories.local.yaml":                  "bindings:\n  shop:\n    path: ../shop\nknowledge:\n  rules:\n    path: ../rules\n",
		".context-circuit/CLI_VERSION":             "2.6.0\n",
		".context-circuit/role-tiering.yaml":       "hosts:\n  codex:\n    worker: {model: inherit, effort: inherit}\n    reviewer: {model: gpt-x, effort: high}\n",
		".context-circuit/role-tiering.local.yaml": "hosts:\n  codex:\n    worker: {model: inherit, effort: low}\n",
		".context-circuit/ids/maya.yaml":           "x: 1\n",
		"context/INDEX.md":                         "# Index\n\n- [Refunds](domains/refunds.md) {shop} — how big a refund can be · refund, limit · reviewed 2026-02-04\n",
		"context/domains/refunds.md":               "# Refunds\n\nLimit is 2M.\n",
		"context/glossary.md":                      "# Glossary\n",
		"intent/i100-refund-limit.md":              "---\nid: i100\ncreated_by: rina\ncreated_at: 2026-11-01T00:00:00Z\napproved_at: 2026-11-02T00:00:00Z\n---\n# Refund limit\n\nGoal.\n",
		"plans/p1000-api/plan.md":                  "---\nid: p1000\ncreated_by: rina\ncreated_at: 2026-11-02T00:00:00Z\nintent: i100\nrepositories: [shop]\n---\n# API\n\n## Approach\n\nOne field.\n\n```md\n## Tasks and order\n```\n\n## Tasks and order\n\n- Add the field.\n",
		"plans/p1001-web.md":                       "---\nid: p1001\ncreated_by: rina\ncreated_at: 2026-11-02T00:00:00Z\nintent: i100\nrepositories: [shop]\ndepends_on: [p1000]\n---\n# Web\n",
		"plans/p1002-alone.md":                     "---\nid: p1002\ncreated_by: maya\ncreated_at: 2026-11-03T00:00:00Z\nrepositories: [shop]\n---\n# Standalone fix\n",
		"intent/_archive/i101-old.md":              "---\nid: i101\ncreated_by: maya\ncreated_at: 2026-10-01T00:00:00Z\ncompleted_at: 2026-10-05T00:00:00Z\n---\n# Old\n",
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
	// upgrade is the same path under the name people look for.
	if out := run("upgrade"); !strings.Contains(out, "schema 3 to 4") {
		t.Fatalf("%s", out)
	}
	run("upgrade", "--confirm")
	if b := git(t, dir, "branch", "--show-current"); b != "cc-migrate-3.0.0" {
		t.Fatalf("branch %s", b)
	}
	roles, _ := os.ReadFile(filepath.Join(dir, "roles.yaml"))
	has(t, string(roles), "reviewer:", "gpt-x")
	hasNot(t, string(roles), "worker")
	local, _ := os.ReadFile(filepath.Join(dir, ".local", "local.yaml"))
	has(t, string(local), "effort: low", "../rules")
	ignored, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	has(t, string(ignored), "/.claude/agents/cc-*.md", ".local/")
	if n := git(t, dir, "rev-list", "--count", "main..HEAD"); n != "1" {
		t.Fatalf("one commit, got %s", n)
	}
	for _, p := range []string{"members/maya.yaml", "members/rina.yaml", "knowledge/production/domains/refunds.md", "knowledge/production/glossary.md",
		"tasks/rina/refund-limit/intent.md", "tasks/rina/refund-limit/plans/01-shop--api.md", "tasks/maya/alone/intent.md", "tasks/_archive/maya/old/intent.md", ".local/local.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("missing %s", p)
		}
	}
	for _, p := range []string{"members.yaml", "context", "intent/i100-refund-limit.md", ".context-circuit/ids"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Errorf("%s should be gone", p)
		}
	}
	api, _ := os.ReadFile(filepath.Join(dir, "tasks/rina/refund-limit/plans/01-shop--api.md"))
	if !strings.Contains(string(api), "## Steps\n\n- Add the field.") || !strings.Contains(string(api), "```md\n## Tasks and order\n```") {
		t.Errorf("a 2.6 plan lists its steps under Steps, and its code blocks stay:\n%s", api)
	}
	plan, _ := os.ReadFile(filepath.Join(dir, "tasks/rina/refund-limit/plans/02-shop--web.md"))
	if !strings.Contains(string(plan), "after:\n  - api") && !strings.Contains(string(plan), "after:\n    - api") || !strings.Contains(string(plan), "was: p1001") {
		t.Errorf("order carried over:\n%s", plan)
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

// TestMigrateRealShape uses the record shape 2.6 writes: the intent has only
// approved_at and each plan carries completed_at. It also covers a fresh clone
// (no member.local.yaml), the tembiter file, Claude settings and files to
// review.
func TestMigrateRealShape(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com"} {
		t.Setenv(k, v)
	}
	files := map[string]string{
		"workspace.yaml":                    "version: 3\nname: form\npurpose: Form\nrepositories:\n  form:\n    url: git@github.com:acme/form.git\n    default_branch: main\nrelationships: []\n",
		"members.yaml":                      "members:\n  kao:\n    name: Kao\n    band: 1\n",
		".context-circuit/CLI_VERSION":      "2.6.0-sicepat.1\n",
		".tembiter/config.json":             "{\n  \"formatVersion\": 1,\n  \"kind\": \"project\",\n  \"template\": {\n    \"identity\": \"git@example.com:platform/context-circuit.git\",\n    \"version\": \"v2.6.0-sicepat.1\"\n  },\n  \"extra\": true\n}\n",
		".claude/settings.json":             "{\n  \"permissions\": {\n    \"allow\": [\n      \"Bash(sh .context-circuit/cli:*)\",\n      \"Bash(npm test:*)\"\n    ]\n  },\n  \"model\": \"x\"\n}\n",
		"README.md":                         "# Form\n\n| `intent/` | Goals |\n",
		"context/INDEX.md":                  "# Index\n\n- [Admin](admin.md) {form} — what admin controls · admin · reviewed 2026-11-17\n",
		"context/admin.md":                  "# Admin\n",
		"intent/i100-optional-code.md":      "---\nid: i100\ncreated_by: kao\ncreated_at: 2026-09-16T17:26:42Z\napproved_at: 2026-09-16T17:27:24Z\nplans:\n- p1000\n---\n# Optional code\n",
		"plans/p1000-optional-code.md":      "---\nid: p1000\ncreated_by: kao\ncreated_at: 2026-09-16T17:27:39Z\nintent: i100\nrepositories:\n- form\ncompleted_at: 2026-09-16T17:32:26Z\n---\n# Optional code\n",
		"intent/i101-open-work.md":          "---\nid: i101\ncreated_by: kao\ncreated_at: 2026-09-20T00:00:00Z\napproved_at: 2026-09-20T00:01:00Z\n---\n# Open work\n",
		"plans/p1001-open-work.md":          "---\nid: p1001\ncreated_by: kao\ncreated_at: 2026-09-20T00:02:00Z\nintent: i101\nrepositories:\n- form\n---\n# Open work\n",
		"plans/p1002-open-work-part-two.md": "---\nid: p1002\ncreated_by: kao\ncreated_at: 2026-09-20T00:03:00Z\nintent: i101\nrepositories:\n- form\ncompleted_at: 2026-09-21T00:00:00Z\n---\n# Part two\n",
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
	out := run("migrate", "--confirm")
	for _, want := range []string{"1 of them were completed in 2.6", "Files to review", "  README.md", "knowledge/production/admin.md (reviewed 2026-11-17)",
		"template version v2.6.0-sicepat.1 to v3.0.0", "where a 2.6 CLI also reads it", "runs join MEMBER"} {
		if !strings.Contains(out, want) {
			t.Errorf("migrate output lacks %q:\n%s", want, out)
		}
	}
	lg, err := os.ReadFile(filepath.Join(dir, "tasks/_archive/kao/optional-code/log.md"))
	if err != nil {
		t.Fatal("a plan completed in 2.6 must become a closed task under tasks/_archive/")
	}
	if !strings.Contains(string(lg), "2026-09-16T17:32:26Z") {
		t.Errorf("completion time carried over:\n%s", lg)
	}
	if _, err := os.Stat(filepath.Join(dir, "tasks/kao/open-work/intent.md")); err != nil {
		t.Error("an intent with an unfinished plan stays open")
	}
	tb, _ := os.ReadFile(filepath.Join(dir, ".tembiter/config.json"))
	shipped, err := assets.V3Files("3.0.0-test")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tb), `"version": "v`+strings.TrimSpace(string(shipped[".context-circuit/VERSION"]))+`"`) || !strings.Contains(string(tb), `"extra": true`) || !strings.Contains(string(tb), "platform/context-circuit.git") {
		t.Errorf("tembiter file:\n%s", tb)
	}
	cs, _ := os.ReadFile(filepath.Join(dir, ".claude/settings.json"))
	for _, want := range []string{"Bash(sh .context-circuit/cli:*)", "Bash(npm test:*)", ".context-circuit/cli.ps1", `"model": "x"`} {
		if !strings.Contains(string(cs), want) {
			t.Errorf("settings lack %q:\n%s", want, cs)
		}
	}
	if strings.Count(string(cs), "Bash(sh .context-circuit/cli:*)") != 1 || strings.Contains(string(cs), ".cc/") {
		t.Errorf("settings name the launcher once, under .context-circuit/:\n%s", cs)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".context-circuit/CLI_VERSION")); strings.TrimSpace(string(b)) != "3.0.0" {
		t.Errorf("the 2.x pin file stays, pinned to 3.0.0: %q", b)
	}
	// A fresh clone has no member on this machine.
	for _, args := range [][]string{{"status"}, {"task", "list"}, {"check"}} {
		o := run(args...)
		if !strings.Contains(o, noMemberLine) || strings.Contains(o, "you are .") || !strings.Contains(o, "join kao") || strings.Contains(o, "suggested: 2") {
			t.Errorf("%v without a member:\n%s", args, o)
		}
	}
	if o := run("status"); !strings.Contains(o, "kao/open-work") || strings.Contains(o, "optional-code") {
		t.Errorf("status lists the open task only:\n%s", o)
	}
}
