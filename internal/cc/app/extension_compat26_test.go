package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kaotypr/context-circuit-source/internal/workspace"
)

// The two official 2.6 extensions, verifier and token-usage, as their
// manifests and instructions are written: stage names, the dispatch line their
// instructions give, and the record file token-usage totals.
const (
	verifier26 = "id: verifier\nversion: 1.0.0\nmembers: default-on\nrequires_cli: \">=2.6.0\"\nhooks: []\nroles:\n  - id: checker\n    description: Checks an implementation against its plan.\n    access: read-only\n    stages: [implement]\n    like: reviewer\n    instructions: roles/checker.md\n    returns: [Verdict, Findings, Not checked]\noverrides:\n  - default: verify-during-execution\n    instructions: overrides/verify.md\n    verifier: checker\n  - default: repair-loop\n    instructions: overrides/loop.md\n    verifier: checker\n    rounds: 3\n"
	tokens26   = "id: token-usage\nversion: 1.0.0\nmembers: default-on\nrequires_cli: \">=2.6.0\"\nsettings:\n  folder:\n    summary: Folder for the entries.\nhooks:\n  - at: before plan\n    instructions: instructions/record-dispatch.md\n  - at: before implement\n    instructions: instructions/record-dispatch.md\n  - at: before review\n    instructions: instructions/record-dispatch.md\n  - at: after implement\n    script:\n      run: [sh, scripts/summarize.sh]\n      on_failure: report\n      consent: none\n      timeout: 1m\n"
	// summarize26 reads the record ID from its input the way token-usage's
	// script does, and reports whether the agent's entries are where the
	// instruction told it to write them.
	summarize26 = "#!/bin/sh\ninput=$(cat)\nroot=$(printf '%s' \"$input\" | sed -n 's/.*\"workspace_root\":\"\\([^\"]*\\)\".*/\\1/p')\nrecord=$(printf '%s' \"$input\" | sed -n 's/.*\"record\":{\"id\":\"\\([^\"]*\\)\".*/\\1/p')\nif [ -f \"$root/.context-circuit/local/token-usage/$record.log\" ]; then\n  printf '{\"status\":\"ok\",\"summary\":\"totalled %s\"}\\n' \"$record\"\nelse\n  printf '{\"status\":\"skipped\",\"summary\":\"no entries recorded for %s\"}\\n' \"$record\"\nfi\n"
)

func TestTwoSixExtensionsOnThreeZero(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	w := newWorld(t)
	w.extension("verifier", verifier26, map[string]string{"roles/checker.md": "# Checker\n", "overrides/verify.md": "Dispatch the checker with the worktree's path.\n", "overrides/loop.md": "Loop.\n"})
	w.extension("token-usage", tokens26, map[string]string{"instructions/record-dispatch.md": "Append to <folder>/<record>.log, where <record> is the plan's ID.\n", "scripts/summarize.sh": summarize26})
	hasNot(t, w.ok("check"), "extension", "verifier", "token-usage")
	w.ok("agent", "setup", "--host", "claude-code")
	wt := w.readyTask("maya/limit", "shop", "services/api/**")

	// The instruction names a record; the point says which file that is.
	var point workspace.HookResult
	w.jsonOf(&point, "extension", "hooks", "--stage", "implement", "--when", "before", "--task", "maya/limit", "--plan", "p1")
	if point.Point != "before work" || point.Record != "maya--limit--p1" || len(point.Instructions) != 1 {
		t.Fatalf("before implement, read as before work, names its record: %+v", point)
	}
	has(t, w.ok("extension", "hooks", "--stage", "implement", "--when", "before", "--task", "maya/limit", "--plan", "p1"), "it is maya--limit--p1")

	// The entries go where the instruction said, and the script finds them.
	w.write(".context-circuit/local/token-usage/maya--limit--p1.log", "at=2026-12-14T09:00:00Z role=worker tokens=10 from=host-result\n")
	w.ok("extension", "allow", "--id", "token-usage")
	w.jsonOf(&point, "extension", "hooks", "--stage", "implement", "--when", "after", "--task", "maya/limit", "--plan", "p1")
	if len(point.Ran) != 1 || point.Ran[0].Status != "ok" || point.Ran[0].Summary != "totalled maya--limit--p1" {
		t.Fatalf("the summary found no entries: %+v", point.Ran)
	}
	// Those entries stay on this machine, as they did in 2.6.
	if st := git(t, w.ws, "status", "--porcelain", "--untracked-files=all", "--", ".context-circuit"); st != "" {
		t.Fatalf("token-usage's default folder is not ignored:\n%s", st)
	}

	// The 2.6 dispatch line: --plan and the worktree's --path, no task.
	var d workspace.Dispatch
	w.jsonOf(&d, "agent", "dispatch", "--host", "claude-code", "--role", "x-verifier-checker", "--plan", "p1", "--path", wt)
	if real(t, d.WorkingDirectory) != real(t, wt) || !d.ReadOnly {
		t.Fatalf("2.6 dispatch line: %+v", d)
	}
	has(t, d.Prompt, "Task: maya/limit", "Plan p1 of maya/limit", "it is maya--limit--p1")
	// The 3.0 line may name the working copy too, and no other folder.
	w.ok("agent", "dispatch", "--host", "claude-code", "--role", "x-verifier-checker", "--task", "maya/limit", "--plan", "p1", "--path", wt)
	has(t, w.fail("agent", "dispatch", "--host", "claude-code", "--role", "x-verifier-checker", "--task", "maya/limit", "--plan", "p1", "--path", w.dir), "no other --path")
	has(t, w.fail("agent", "dispatch", "--host", "claude-code", "--role", "x-verifier-checker", "--plan", "p1", "--path", w.dir), "has its working copy at")
	has(t, w.fail("agent", "dispatch", "--host", "claude-code", "--role", "x-verifier-checker", "--plan", "nope"), "no open task has a plan nope")

	// Overrides still need a person, and rounds stay capped.
	loop := []string{"agent", "dispatch", "--host", "claude-code", "--role", "x-verifier-checker", "--plan", "p1", "--path", wt, "--override", "repair-loop", "--round"}
	w.fail(append(loop, "1")...)
	w.ok("extension", "override", "--id", "verifier", "--allow", "repair-loop", "--rounds", "2")
	// A 2.6 fix line passes the findings as --task.
	fix := w.ok("agent", "dispatch", "--host", "claude-code", "--role", "worker", "--task", "fix the findings", "--plan", "p1", "--path", wt, "--override", "repair-loop", "--round", "1")
	has(t, fix, "# Assignment\n\nfix the findings", "Task: maya/limit")
	has(t, w.fail("agent", "dispatch", "--host", "codex", "--role", "worker", "--task", "maya/nope", "--plan", "p1"), "maya/nope")
	w.ok(append(loop, "2")...)
	w.fail(append(loop, "3")...)
}

// A plan name that two open tasks share needs its task, or the worktree path.
func TestTwoSixDispatchLineAmbiguous(t *testing.T) {
	w := newWorld(t)
	a := w.readyTask("maya/limit", "shop", "services/api/**")
	w.readyTask("maya/page", "shop", "services/web/**")
	has(t, w.fail("agent", "dispatch", "--host", "codex", "--role", "worker", "--plan", "p1", "--text", "x"), "--task maya/limit --plan p1", "--task maya/page --plan p1")
	var d workspace.Dispatch
	w.jsonOf(&d, "agent", "dispatch", "--host", "codex", "--role", "worker", "--plan", "p1", "--path", a, "--text", "x")
	has(t, d.Prompt, "Task: maya/limit")
}

// migrate copies this machine's cached extension commits to where 3.0 reads
// them, and names the ones it still lacks.
func TestMigrateCarriesExtensionCache(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com"} {
		t.Setenv(k, v)
	}
	have, lack := strings.Repeat("a", 40), strings.Repeat("b", 40)
	files := map[string]string{
		"workspace.yaml":               "version: 3\nname: shop\npurpose: Sell\nrepositories: {}\nrelationships: []\n",
		"members.yaml":                 "members:\n  maya:\n    name: Maya\n    roles: [maintainer]\n",
		"member.local.yaml":            "member: maya\n",
		".context-circuit/CLI_VERSION": "2.6.0\n",
		".gitignore":                   "/.context-circuit/local/\n/member.local.yaml\n",
		"extensions.yaml":              "extensions:\n- id: verifier\n  source:\n    path: verifier\n    url: https://example.com/x.git\n    ref: verifier/v1.0.0\n    commit: " + have + "\n- id: token-usage\n  source:\n    path: token-usage\n    url: https://example.com/x.git\n    ref: token-usage/v1.0.0\n    commit: " + lack + "\n",
		".context-circuit/local/extensions/verifier/" + have + "/verifier/extension.yaml": verifier26,
	}
	for p, body := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		os.WriteFile(filepath.Join(dir, p), []byte(body), 0o644)
	}
	git(t, dir, "init", "--quiet", "-b", "main")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "--quiet", "-m", "2.6")
	var out, errb bytes.Buffer
	if code := Run(context.Background(), []string{"migrate", "--confirm", "--author", "maya"}, &Env{Dir: dir, Out: &out, Err: &errb, Now: time.Now, ForgeExec: (&fakeForge{}).exec}); code != 0 {
		t.Fatalf("%s%s", out.String(), errb.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".local/extensions/verifier", have, "verifier/extension.yaml")); err != nil {
		t.Fatalf("the cached verifier was not carried over: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".context-circuit/local/extensions/verifier", have)); err != nil {
		t.Fatal("the 2.6 cache stays, for a rollback")
	}
	has(t, out.String(), "does not have token-usage yet: run `extension sync`")
	hasNot(t, out.String(), "does not have verifier")
}
