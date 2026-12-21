package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/kaotypr/context-circuit-source/internal/workspace"
)

// extension writes an extension folder into the workspace and uses it.
func (w *world) extension(id, manifest string, files map[string]string) {
	w.t.Helper()
	w.write("extensions/"+id+"/extension.yaml", manifest)
	for p, body := range files {
		w.write("extensions/"+id+"/"+p, body)
		if strings.HasSuffix(p, ".sh") {
			os.Chmod(filepath.Join(w.ws, "extensions", id, p), 0o755)
		}
	}
	w.ok("extension", "add", "--id", id, "--path", "extensions/"+id)
}

func has(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
}

func hasNot(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if strings.Contains(text, want) {
			t.Fatalf("unexpected %q in:\n%s", want, text)
		}
	}
}

func TestExtensionLifecycle(t *testing.T) {
	w := newWorld(t)
	has(t, w.ok("extension", "list"), "uses no extensions")
	w.extension("style", "id: style\nversion: 1.2.0\nsummary: House style.\nmembers: default-on\nhooks:\n  - at: after work\n    instructions: after.md\n", map[string]string{"after.md": "Check the style.\n"})
	out := w.ok("extension", "list")
	has(t, out, "style 1.2.0: on", "does: House style.", "at: after work")

	// Nothing of it lives in the 2.6 folder.
	if fileExists(filepath.Join(w.ws, ".context-circuit", "local")) {
		t.Fatal("a v3 workspace got a .context-circuit folder")
	}
	w.ok("extension", "disable", "--id", "style")
	has(t, w.ok("extension", "list"), "style 1.2.0: off")
	w.ok("extension", "enable", "--id", "style")
	has(t, w.ok("extension", "list"), "style 1.2.0: on")
	w.ok("extension", "remove", "--id", "style")
	has(t, w.ok("extension", "list"), "uses no extensions")
	w.fail("extension", "add", "--id", "gone", "--path", "extensions/nothing")
	w.fail("extension", "hooks", "--stage", "nonsense", "--when", "before")
}

// An extension written for 2.6 names stages 3.0 does not have. Each one runs
// at the point it became, in the manifest's order.
func TestExtensionWrittenFor26KeepsWorking(t *testing.T) {
	w := newWorld(t)
	w.extension("old", "id: old\nmembers: default-on\nrequires_cli: \">=2.6.0\"\nhooks:\n  - at: after prepare\n    instructions: prepared.md\n  - at: before implement\n    instructions: before.md\n  - at: after implement\n    instructions: after.md\n  - at: before approve\n    instructions: approve.md\n  - at: before complete\n    instructions: complete.md\n",
		map[string]string{"prepared.md": "a", "before.md": "b", "after.md": "c", "approve.md": "d", "complete.md": "e"})
	w.readyTask("maya/limit", "shop", "services/api/**")
	out := w.ok("extension", "hooks", "--stage", "work", "--when", "before", "--task", "maya/limit", "--plan", "p1")
	has(t, out, "prepared.md", "before.md")
	hasNot(t, out, "after.md")
	if strings.Index(out, "prepared.md") > strings.Index(out, "before.md") {
		t.Fatalf("hooks ran out of order:\n%s", out)
	}
	// The 2.6 name is accepted as an alias on the command line too.
	has(t, w.ok("extension", "hooks", "--stage", "implement", "--when", "after", "--task", "maya/limit"), "after.md")
	has(t, w.ok("extension", "hooks", "--stage", "intent", "--when", "after", "--task", "maya/limit"), "approve.md")
	has(t, w.ok("extension", "hooks", "--stage", "close", "--when", "before", "--task", "maya/limit"), "complete.md")
	has(t, w.ok("extension", "list"), "before work", "after work", "after intent", "before close")
}

func TestTwoAskingScriptsOnOnePointAreRefused(t *testing.T) {
	w := newWorld(t)
	m := "id: ask\nmembers: default-on\nhooks:\n"
	for _, at := range []string{"after prepare", "before implement"} {
		m += "  - at: " + at + "\n    script:\n      run: [./run.sh]\n      consent: each-time\n      on_failure: report\n      action: post a message\n"
	}
	w.write("extensions/ask/extension.yaml", m)
	w.write("extensions/ask/run.sh", "echo hi\n")
	has(t, w.fail("extension", "add", "--id", "ask", "--path", "extensions/ask"), "one yes covers one action")
}

func TestExtensionScriptsNeedAnAllowAndGetTheTask(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	w := newWorld(t)
	script := "#!/bin/sh\nd=$(cat)\nprintf '%s' \"$d\" > \"$CC_OUT\"\nprintf '{\"status\":\"ok\",\"summary\":\"counted\"}\\n'\n"
	out := filepath.Join(w.dir, "input.json")
	script = strings.ReplaceAll(script, "$CC_OUT", out)
	w.extension("count", "id: count\nmembers: default-on\nhooks:\n  - at: after work\n    script:\n      run: [./run.sh]\n      on_failure: stop\n", map[string]string{"run.sh": script})
	w.readyTask("maya/limit", "shop", "services/api/**")
	hooks := []string{"extension", "hooks", "--stage", "work", "--when", "after", "--task", "maya/limit", "--plan", "p1"}
	has(t, w.ok(hooks...), "skipped", "extension allow --id count")
	if fileExists(out) {
		t.Fatal("a script ran before it was allowed")
	}
	has(t, w.ok("extension", "allow", "--id", "count"), "Nothing was run")
	has(t, w.ok(hooks...), "the script of count: ok: counted")
	b, _ := os.ReadFile(out)
	has(t, string(b), `"id":"maya--limit--p1"`, `"kind":"plan"`, `"task":"maya/limit"`, `"plan":"p1"`, "shop--p1")

	// Changed text needs a new allow.
	w.write("extensions/count/run.sh", script+"# changed\n")
	os.Remove(out)
	has(t, w.ok(hooks...), "skipped")
	if fileExists(out) {
		t.Fatal("a changed script ran on the old allow")
	}
}

func TestAskingScriptRunsOnlyWithItsYes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	w := newWorld(t)
	w.extension("post", "id: post\nmembers: default-on\nhooks:\n  - at: after deliver\n    script:\n      run: [./run.sh]\n      consent: each-time\n      on_failure: report\n      action: post to the team channel\n", map[string]string{"run.sh": "#!/bin/sh\ncat >/dev/null\nprintf '{\"status\":\"ok\",\"summary\":\"posted\"}\\n'\n"})
	w.ok("extension", "allow", "--id", "post")
	w.readyTask("maya/limit", "shop", "services/api/**")
	out := w.ok("extension", "hooks", "--stage", "deliver", "--when", "after", "--task", "maya/limit")
	has(t, out, "wants to post to the team channel", "--confirm post", "--task maya/limit")
	hasNot(t, out, "posted")
	has(t, w.ok("extension", "hooks", "--stage", "deliver", "--when", "after", "--task", "maya/limit", "--confirm", "post"), "posted")
}

// land, close and archive are the CLI's own acts, so it fires their points.
func TestStagesTheCLIFires(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	w := newWorld(t)
	log := filepath.Join(w.dir, "fired")
	m := "id: log\nmembers: default-on\nhooks:\n"
	files := map[string]string{}
	for _, at := range []string{"before land", "after land", "before close", "after close", "before archive", "after archive"} {
		f := strings.ReplaceAll(at, " ", "-") + ".sh"
		m += "  - at: " + at + "\n    script:\n      run: [./" + f + "]\n      on_failure: stop\n"
		// A script may use the CLI, so the workspace must not be locked.
		files[f] = "#!/bin/sh\ncat >/dev/null\nif [ -e '" + filepath.Join(w.ws, ".local") + "' ]; then echo '" + at + "' >> '" + log + "'; fi\nprintf '{\"status\":\"ok\"}\\n'\n"
	}
	w.extension("log", m, files)
	w.ok("extension", "allow", "--id", "log")
	w.ok("env", "add", "staging", "--branch", "staging")
	wt := w.readyTask("maya/limit", "shop", "services/api/**")
	w.commit(wt, "maya/limit", "services/api/limit.txt", "5M\n")
	w.ok("task", "report", "--task", "maya/limit", "--state", "ready", "--text", "done")
	w.ok("task", "deliver", "--task", "maya/limit", "--env", "staging")
	has(t, w.fail("task", "land", "--task", "maya/limit", "--env", "staging"), "recorded once where shows it merged")
	if fileExists(log) {
		t.Fatal("a refused landing fired its hooks")
	}
	w.merge(branchOf(t, wt), "staging", "merge")
	w.fetchRepo()
	has(t, w.ok("task", "land", "--task", "maya/limit", "--env", "staging"), "Before land: the script of log: ok", "After land: the script of log: ok")
	w.ok("task", "drop", "--task", "maya/limit")
	w.ok("task", "archive", "--task", "maya/limit")
	b, _ := os.ReadFile(log)
	if got := strings.TrimSpace(string(b)); got != "before land\nafter land\nbefore close\nafter close\nbefore archive\nafter archive" {
		t.Fatalf("fired:\n%s", got)
	}
	// extension hooks never runs them a second time.
	has(t, w.ok("extension", "hooks", "--stage", "land", "--when", "after", "--task", "maya/limit"), "script not run here")
}

func branchOf(t *testing.T, wt string) string { return git(t, wt, "branch", "--show-current") }

// A required extension whose script may not run stops the stage before
// anything is written. The hook names a Windows command too: a hook without
// one is skipped on Windows before its allow is checked, as documented.
func TestRequiredExtensionStopsTheStage(t *testing.T) {
	w := newWorld(t)
	w.extension("must", "id: must\nmembers: required\nhooks:\n  - at: before close\n    script:\n      run: [./run.sh]\n      run_windows: [powershell, -NoProfile, -Command, exit]\n      on_failure: stop\n", map[string]string{"run.sh": "#!/bin/sh\nexit 0\n"})
	w.readyTask("maya/limit", "shop", "services/api/**")
	has(t, w.fail("task", "drop", "--task", "maya/limit"), "stopped this before anything was written", "extension allow --id must")
	hasNot(t, w.ok("task", "show", "--task", "maya/limit"), "dropped")
	b, _ := os.ReadFile(filepath.Join(w.ws, "tasks/maya/limit/log.md"))
	hasNot(t, string(b), "dropped")
}

func TestTaskCommandsNameTheNextPoints(t *testing.T) {
	w := newWorld(t)
	w.extension("style", "id: style\nmembers: default-on\nhooks:\n  - at: after work\n    instructions: after.md\n", map[string]string{"after.md": "x"})
	w.readyTask("maya/limit", "shop", "services/api/**")
	out := w.ok("task", "start", "--task", "maya/limit")
	has(t, out, "extension hooks --stage work --when after --task maya/limit --plan p1")
	hasNot(t, out, "--when before")
	w.ok("extension", "disable", "--id", "style")
	hasNot(t, w.ok("task", "start", "--task", "maya/limit"), "extension hooks")
}

func TestExtensionFromGitIsPinnedAndCached(t *testing.T) {
	w := newWorld(t)
	src := filepath.Join(w.dir, "ext")
	os.MkdirAll(src, 0o755)
	git(t, src, "init", "--quiet", "-b", "main")
	writeFile(t, filepath.Join(src, "extension.yaml"), "id: remote\nversion: 1.0.0\nmembers: default-on\nhooks:\n  - at: before plan\n    instructions: a.md\n")
	writeFile(t, filepath.Join(src, "a.md"), "one\n")
	git(t, src, "add", ".")
	git(t, src, "commit", "--quiet", "-m", "one")
	git(t, src, "tag", "v1")
	w.ok("extension", "add", "--id", "remote", "--url", "file://"+src, "--ref", "v1")
	out := w.ok("extension", "hooks", "--stage", "plan", "--when", "before")
	has(t, out, ".local/extensions/remote/")
	writeFile(t, filepath.Join(src, "a.md"), "two\n")
	git(t, src, "commit", "--quiet", "-am", "two")
	git(t, src, "tag", "-f", "v1")
	has(t, w.ok("extension", "sync"), "ref-moved")
	w.ok("extension", "update", "--id", "remote", "--ref", "v1")
	has(t, w.ok("extension", "sync", "--prune"), "cached", "removed .local/extensions/remote/")
}

func TestCheckReportsExtensions(t *testing.T) {
	w := newWorld(t)
	w.write("extensions.yaml", "extensions:\n  - id: gone\n    source: {path: extensions/gone}\n")
	has(t, w.ok("check"), "extensions: ", "gone")
	w.write("roles.yaml", "roles:\n  worker:\n    emacs: {model: x, effort: y}\n")
	has(t, w.ok("check"), "agent roles: ", "emacs")
}

func TestAgentRoles(t *testing.T) {
	w := newWorld(t)
	w.write("roles.yaml", "# Ours.\nroles: {}\n")
	w.ok("agent", "configure", "--host", "claude-code", "--role", "reviewer", "--model", "opus", "--effort", "high")
	w.ok("agent", "configure", "--host", "codex", "--role", "reviewer", "--model", "inherit", "--effort", "high")
	w.ok("agent", "configure", "--host", "claude-code", "--role", "reviewer", "--model", "sonnet", "--effort", "high", "--local")
	b, _ := os.ReadFile(filepath.Join(w.ws, "roles.yaml"))
	has(t, string(b), "# Ours.", "opus", "codex")
	hasNot(t, string(b), "sonnet")
	out := w.ok("agent", "settings")
	has(t, out, "reviewer on claude-code: model sonnet, effort high (yours, on this machine)", "reviewer on codex: model inherit, effort high")
	has(t, w.fail("agent", "configure", "--host", "gemini", "--role", "worker", "--model", "x", "--effort", "high"), "host must be")
	has(t, w.fail("agent", "configure", "--host", "codex", "--role", "boss", "--model", "x", "--effort", "high"), "boss")

	w.ok("agent", "setup")
	def, err := os.ReadFile(filepath.Join(w.ws, ".claude/agents/cc-reviewer.md"))
	if err != nil {
		t.Fatal(err)
	}
	has(t, string(def), "sonnet", "Read, Glob, Grep")
	for _, p := range []string{".codex/agents/cc-worker.toml", ".cursor/agents/cc-planner.md", ".local/agents-codex.yaml"} {
		if !fileExists(filepath.Join(w.ws, p)) {
			t.Fatalf("setup did not write %s", p)
		}
	}
	// What setup writes is this machine's, so Git does not see it.
	if st := git(t, w.ws, "status", "--porcelain", "--untracked-files=all", "--", ".claude", ".codex", ".cursor", ".local"); st != "" {
		t.Fatalf("not ignored:\n%s", st)
	}
	w.ok("agent", "setup")
	// A definition someone edited is theirs.
	w.write(".claude/agents/cc-reviewer.md", string(def)+"\nmine\n")
	w.ok("agent", "configure", "--host", "claude-code", "--role", "reviewer", "--model", "haiku", "--effort", "high", "--local")
	w.fail("agent", "setup")
	b, _ = os.ReadFile(filepath.Join(w.ws, ".claude/agents/cc-reviewer.md"))
	has(t, string(b), "mine")
}

func TestAgentDispatch(t *testing.T) {
	w := newWorld(t)
	w.ok("task", "new", "--task", "maya/early", "--title", "Early")
	has(t, w.fail("agent", "dispatch", "--host", "codex", "--role", "planner", "--task", "maya/early"), "not approved")
	wt := w.readyTask("maya/limit", "shop", "services/api/**")
	var d workspace.Dispatch
	w.jsonOf(&d, "agent", "dispatch", "--host", "codex", "--role", "worker", "--task", "maya/limit", "--plan", "p1")
	if real(t, d.WorkingDirectory) != real(t, wt) || d.ReadOnly {
		t.Fatalf("dispatch %+v", d)
	}
	has(t, d.Prompt, "# Working directory", "Task: maya/limit\nPlan: p1", "# Intent of maya/limit", "Refunds up to 5M go through.", "Branch: cc/maya/limit")
	// sh .context-circuit/cli on Unix, powershell … .context-circuit\cli.ps1 on Windows.
	has(t, d.SetupRequired, filepath.FromSlash(".context-circuit/cli"))
	hasNot(t, d.Prompt, ".context-circuit", "record ")

	w.jsonOf(&d, "agent", "dispatch", "--host", "claude-code", "--role", "planner", "--task", "maya/limit")
	has(t, d.Prompt, "Propose the plans; do not write them", "# Where the work is", "- Plans and steps: each plan covers one repository")
	hasNot(t, d.Prompt, "Tasks and order")
	if !d.ReadOnly {
		t.Fatal("a planner may write")
	}
	has(t, w.fail("agent", "dispatch", "--host", "codex", "--role", "reviewer", "--task", "maya/limit", "--plan", "p1"), "--review-requested")
	w.ok("agent", "dispatch", "--host", "codex", "--role", "reviewer", "--task", "maya/limit", "--plan", "p1", "--review-requested")
	has(t, w.fail("agent", "dispatch", "--host", "codex", "--role", "worker", "--task", "maya/limit"), "--plan")
	has(t, w.fail("agent", "dispatch", "--host", "codex", "--role", "worker", "--task", "maya/limit", "--plan", "nope"), "no plan nope")
	has(t, w.fail("agent", "dispatch", "--host", "codex", "--role", "explorer"), "--text")
	has(t, w.ok("agent", "dispatch", "--host", "codex", "--role", "explorer", "--text", "Where is the limit read?"), "Where is the limit read?")
}

func real(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The published verifier extension: a read-only role, and two defaults a
// person has to let it change.
func TestExtensionRolesAndOverrides(t *testing.T) {
	w := newWorld(t)
	w.extension("verifier", "id: verifier\nversion: 1.0.0\nmembers: default-on\nrequires_cli: \">=2.6.0\"\nhooks: []\nroles:\n  - id: checker\n    description: Checks a plan.\n    access: read-only\n    stages: [implement]\n    like: reviewer\n    instructions: checker.md\n    returns: [Verdict, Findings]\noverrides:\n  - default: repair-loop\n    instructions: loop.md\n    verifier: checker\n    rounds: 3\n",
		map[string]string{"checker.md": "Check it.\n", "loop.md": "Repair it.\n"})
	w.readyTask("maya/limit", "shop", "services/api/**")
	dispatch := []string{"agent", "dispatch", "--host", "codex", "--role", "x-verifier-checker", "--task", "maya/limit", "--plan", "p1"}
	has(t, w.ok(dispatch...), "Verdict", "Findings", "cc_x_verifier_checker")
	w.fail(append(dispatch, "--override", "repair-loop", "--round", "1")...)
	w.ok("extension", "override", "--id", "verifier", "--allow", "repair-loop", "--rounds", "2")
	has(t, w.ok("extension", "hooks", "--stage", "work", "--when", "after", "--task", "maya/limit", "--plan", "p1"), "repair-loop, allowed for verifier", "at most 2 rounds")
	has(t, w.ok(append(dispatch, "--override", "repair-loop", "--round", "1")...), "epair")
	w.fail(append(dispatch, "--override", "repair-loop", "--round", "3")...)
	has(t, w.ok("extension", "override", "--id", "verifier", "--revoke", "repair-loop"), "no longer")
	w.ok("agent", "setup")
	b, err := os.ReadFile(filepath.Join(w.ws, ".claude/agents/cc-x-verifier-checker.md"))
	if err != nil {
		t.Fatal(err)
	}
	has(t, string(b), ".context-circuit/cli", "--task")
	hasNot(t, string(b), ".cc/", ".agents/skills/cc-cli")
}

func TestExtensionSkillsAreInstalled(t *testing.T) {
	w := newWorld(t)
	w.extension("qa", "id: qa\nmembers: default-on\nhooks: []\nskills:\n  - id: pass\n    path: skills/pass\n    stage: qa\n", map[string]string{"skills/pass/SKILL.md": "---\nname: pass\ndescription: Run a QA pass.\n---\n\nDo it.\n"})
	has(t, w.ok("extension", "list"), "agent setup")
	w.ok("agent", "setup")
	for _, p := range []string{".agents/skills/x-qa-pass/SKILL.md", ".claude/skills/x-qa-pass/SKILL.md"} {
		if !fileExists(filepath.Join(w.ws, p)) {
			t.Fatalf("%s is missing", p)
		}
	}
	w.ok("extension", "disable", "--id", "qa")
	w.ok("agent", "setup")
	if fileExists(filepath.Join(w.ws, ".agents/skills/x-qa-pass")) {
		t.Fatal("the skill of an extension that is off stayed")
	}
}
