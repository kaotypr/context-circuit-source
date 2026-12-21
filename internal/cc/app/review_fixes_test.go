package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// teammatePushes commits one file to the workspace's main from another clone.
func teammatePushes(t *testing.T, w *world, hub, file, content string) {
	t.Helper()
	d := filepath.Join(t.TempDir(), "mate")
	git(t, w.dir, "clone", "--quiet", hub, d)
	os.MkdirAll(filepath.Dir(filepath.Join(d, file)), 0o755)
	writeFile(t, filepath.Join(d, file), content)
	git(t, d, "add", "-A")
	git(t, d, "commit", "--quiet", "-m", "teammate")
	git(t, d, "push", "--quiet", "origin", "main")
}

// commitAndPush puts everything in the workspace on the shared main.
func commitAndPush(t *testing.T, w *world) {
	t.Helper()
	git(t, w.ws, "add", "-A")
	git(t, w.ws, "commit", "--quiet", "-m", "base")
	git(t, w.ws, "push", "--quiet", "origin", "main")
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// A save replays on a teammate's push without losing the new records or the
// person's uncommitted edits.
func TestSaveKeepsWorkWhenTheCheckoutIsDirty(t *testing.T) {
	w, hub := sharedWorld(t)
	w.write("sources/README.md", "base\n")
	commitAndPush(t, w)

	teammatePushes(t, w, hub, "other.txt", "x\n")
	w.write("sources/README.md", "my edit\n")
	if out := w.ok("task", "new", "--task", "maya/one", "--title", "One"); !strings.Contains(out, "Shared with the team") {
		t.Fatalf("%s", out)
	}
	w.ok("task", "show", "--task", "maya/one")
	if !onHub(t, hub, "tasks/maya/one/intent.md") {
		t.Fatal("the task did not reach main")
	}
	if got := readFile(t, filepath.Join(w.ws, "sources/README.md")); got != "my edit\n" {
		t.Fatalf("uncommitted edit: %q", got)
	}

	// The teammate changes the very file being edited: nothing moves.
	teammatePushes(t, w, hub, "sources/README.md", "theirs\n")
	out := w.ok("task", "new", "--task", "maya/two", "--title", "Two")
	if !strings.Contains(out, "not shared") || !strings.Contains(out, "sources/README.md") {
		t.Fatalf("%s", out)
	}
	w.ok("task", "show", "--task", "maya/two")
	if got := readFile(t, filepath.Join(w.ws, "sources/README.md")); got != "my edit\n" {
		t.Fatalf("uncommitted edit: %q", got)
	}
	if b := git(t, w.ws, "branch", "--list", "cc-unsaved/*"); b != "" {
		t.Fatalf("no conflict, yet %s", b)
	}
	// Once the edit is put aside, the next save shares both.
	git(t, w.ws, "checkout", "--quiet", "--", "sources/README.md")
	w.ok("task", "new", "--task", "maya/three", "--title", "Three")
	if !onHub(t, hub, "tasks/maya/two/intent.md") || !onHub(t, hub, "tasks/maya/three/intent.md") {
		t.Fatal("the waiting commit was not shared")
	}
}

// A real conflict still goes to a cc-unsaved branch, and leaves unrelated
// uncommitted edits alone.
func TestSaveConflictIsKeptOnABranch(t *testing.T) {
	w, hub := sharedWorld(t)
	w.write("notes.txt", "base\n")
	commitAndPush(t, w)
	teammatePushes(t, w, hub, "shared.txt", "theirs\n")
	w.write("notes.txt", "my edit\n")
	w.write("shared.txt", "mine\n")
	res := Save(w.ws, "maya", "shared", []string{"shared.txt"})
	if res.Conflict == "" || res.Err != nil {
		t.Fatalf("%+v", res)
	}
	if got := git(t, w.ws, "show", res.Conflict+":shared.txt"); got != "mine" {
		t.Fatalf("kept %q", got)
	}
	if readFile(t, filepath.Join(w.ws, "shared.txt")) != "theirs\n" || readFile(t, filepath.Join(w.ws, "notes.txt")) != "my edit\n" {
		t.Fatal("the checkout should hold the new main and the unrelated edit")
	}
}

// world26 is a 2.6 workspace holding the given records.
func world26(t *testing.T, files map[string]string) *world {
	t.Helper()
	w := &world{t: t, ws: t.TempDir(), forge: &fakeForge{}, now: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "t")
		t.Setenv("GIT_"+who+"_EMAIL", "t@example.com")
	}
	w.write("workspace.yaml", "version: 3\nname: shop\npurpose: Sell\nrepositories:\n  shop:\n    url: https://github.com/acme/shop.git\n    default_branch: main\nrelationships: []\n")
	w.write("members.yaml", "members:\n  maya:\n    name: Maya\n    roles: [maintainer]\n")
	for p, body := range files {
		w.write(p, body)
	}
	git(t, w.ws, "init", "--quiet", "-b", "main")
	git(t, w.ws, "add", "-A")
	git(t, w.ws, "commit", "--quiet", "-m", "2.6")
	return w
}

// Intents of one person that share a slug stay separate tasks.
func TestMigrateKeepsIntentsWithOneSlugApart(t *testing.T) {
	long := strings.Repeat("a", 64)
	head := func(id, more string) string {
		return "---\nid: " + id + "\ncreated_by: maya\ncreated_at: 2026-11-01T00:00:00Z\n" + more + "---\n# T\n\nbody of " + id + "\n"
	}
	w := world26(t, map[string]string{
		"intent/i100-fix-login.md":          head("i100", ""),
		"intent/i105-fix-login.md":          head("i105", ""),
		"intent/_archive/i090-fix-login.md": head("i090", "completed_at: 2026-11-02T00:00:00Z\n"),
		"plans/p1000-fix-login.md":          head("p1000", "repositories: [shop]\n"),
		"intent/i110-" + long + ".md":       head("i110", ""),
		"intent/i111-" + long + ".md":       head("i111", ""),
	})
	if out := w.ok("migrate"); !strings.Contains(out, "i105 becomes maya/fix-login-i105") {
		t.Fatalf("the preview names the new name:\n%s", out)
	}
	w.ok("migrate", "--confirm")
	for p, id := range map[string]string{
		"tasks/_archive/maya/fix-login":     "i090",
		"tasks/maya/fix-login-i100":         "i100",
		"tasks/maya/fix-login-i105":         "i105",
		"tasks/maya/fix-login-p1000":        "p1000",
		"tasks/maya/" + long:                "i110",
		"tasks/maya/" + long[:59] + "-i111": "i111",
	} {
		if got := readFile(t, filepath.Join(w.ws, p, "intent.md")); !strings.Contains(got, "body of "+id) {
			t.Errorf("%s does not hold %s:\n%s", p, id, got)
		}
	}
	w.ok("task", "show", "--task", "maya/fix-login-i105")
}

// Files beside a 2.6 plan.md move with their plan, and links to them hold.
func TestMigrateCarriesSupportingFiles(t *testing.T) {
	head := func(id, more string) string {
		return "---\nid: " + id + "\ncreated_by: maya\ncreated_at: 2026-11-01T00:00:00Z\nrepositories: [shop]\n" + more + "---\n"
	}
	w := world26(t, map[string]string{
		"intent/i100-x.md":           "---\nid: i100\ncreated_by: maya\ncreated_at: 2026-11-01T00:00:00Z\n---\n# X\n",
		"plans/p1000-x/plan.md":      head("p1000", "intent: i100\n") + "# X\n\n## Details\n\n[schema](schema.md), [flow](./img/flow.txt)\n",
		"plans/p1000-x/schema.md":    "SCHEMA\n",
		"plans/p1000-x/img/flow.txt": "FLOW\n",
		"plans/p1001-alone/plan.md":  head("p1001", "") + "# Alone\n\n[notes](notes.md)\n",
		"plans/p1001-alone/notes.md": "NOTES\n",
	})
	if out := w.ok("migrate"); !strings.Contains(out, "tasks/maya/x/plans/p1000-x/: img/flow.txt, schema.md") {
		t.Fatalf("the preview lists the files:\n%s", out)
	}
	w.ok("migrate", "--confirm")
	for p, want := range map[string]string{
		"tasks/maya/x/plans/p1000-x/schema.md":        "SCHEMA\n",
		"tasks/maya/x/plans/p1000-x/img/flow.txt":     "FLOW\n",
		"tasks/maya/alone/plans/p1001-alone/notes.md": "NOTES\n",
	} {
		if got := readFile(t, filepath.Join(w.ws, p)); got != want {
			t.Errorf("%s: %q", p, got)
		}
	}
	for p, link := range map[string]string{
		"tasks/maya/x/plans/01-shop--x.md":         "[schema](p1000-x/schema.md), [flow](p1000-x/img/flow.txt)",
		"tasks/maya/alone/plans/01-shop--alone.md": "[notes](p1001-alone/notes.md)",
		"tasks/maya/alone/intent.md":               "[notes](plans/p1001-alone/notes.md)",
	} {
		if got := readFile(t, filepath.Join(w.ws, p)); !strings.Contains(got, link) {
			t.Errorf("%s lacks %s:\n%s", p, link, got)
		}
	}
	if _, err := os.Stat(filepath.Join(w.ws, "plans")); err == nil {
		t.Error("plans/ should be gone")
	}
	w.ok("task", "show", "--task", "maya/x")
}

// mergedInStaging takes a task through a merge into staging that has not
// been deployed, and returns the merge commit.
func mergedInStaging(w *world, task string) string {
	w.t.Helper()
	wt := w.readyTask(task, "shop", "services/**")
	tip := w.commit(wt, task, "services/api/limit.txt", "changed by "+task+"\n")
	w.ok("task", "deliver", "--task", task, "--env", "staging")
	m := w.merge("cc/"+task+"--p1", "staging", "merge")
	w.forge.addPull(len(w.forge.requests)+1, "cc/"+task+"--p1", "staging", tip, m, true, false)
	w.fetchRepo()
	w.tick(2 * time.Minute)
	return m
}

// Nobody can have tried a change before its deploy finished.
func TestNoConfirmationBeforeTheDeploySucceeds(t *testing.T) {
	w := stagingWorld(t)
	m := mergedInStaging(w, "maya/c")
	confirm := []string{"task", "confirm", "--task", "maya/c", "--env", "staging", "--text", "works, a 4M refund went through"}
	evidence := []string{"task", "evidence", "--task", "maya/c", "--env", "staging", "--text", "posted a refund, got 200"}
	for _, state := range []string{"none", "running"} {
		if state == "running" {
			w.forge.deploy("staging", "deploy-staging", m, "")
			w.tick(2 * time.Minute)
		}
		for _, args := range [][]string{confirm, evidence} {
			if e := w.fail(args...); !strings.Contains(e, "has not succeeded yet") {
				t.Fatalf("deploy %s: %s", state, e)
			}
		}
		if out := w.ok("task", "where", "--task", "maya/c"); strings.Contains(out, "Does it work?") {
			t.Fatalf("deploy %s: asked too early:\n%s", state, out)
		}
	}
	w.forge.deploy("staging", "deploy-staging", m, "success")
	if s := w.state("maya/c", "staging", ""); s.State != "running" {
		t.Fatalf("nothing was confirmed: %+v", s)
	}
	if out := w.ok("task", "where", "--task", "maya/c"); !strings.Contains(out, "Does it work?") {
		t.Fatalf("%s", out)
	}
	w.ok(evidence...)
	w.ok(confirm...)
}

// Where no deploy job is set, or the forge cannot be read, whether it runs is
// unknown and the person's word is accepted.
func TestConfirmationWhenRunningIsUnknown(t *testing.T) {
	w := newWorld(t)
	w.ok("env", "add", "staging", "--branch", "staging")
	mergedInStaging(w, "maya/u")
	w.ok("task", "confirm", "--task", "maya/u", "--env", "staging", "--text", "works, I saw the new limit")
	if s := w.state("maya/u", "staging", ""); s.State != "confirmed" {
		t.Fatalf("%+v", s)
	}

	w = stagingWorld(t)
	mergedInStaging(w, "maya/n")
	w.forge.noLogin = true
	w.ok("task", "confirm", "--task", "maya/n", "--env", "staging", "--text", "works, I saw the new limit")
}

// A newer run that has not finished, or was skipped or cancelled, replaced
// nothing: what an earlier run deployed still runs. A newer failure counts.
func TestNewerUnfinishedDeployKeepsTheEarlierSuccess(t *testing.T) {
	w := stagingWorld(t)
	deliverToStaging(w, "maya/h", "services/api/limit.txt")
	w.ok("task", "confirm", "--task", "maya/h", "--env", "staging", "--text", "works, a 4M refund went through")
	next := func(conclusion string) cellView {
		writeFile(t, filepath.Join(w.server, "other.txt"), conclusion+"\n")
		git(t, w.server, "add", "-A")
		git(t, w.server, "commit", "--quiet", "--allow-empty", "-m", "other "+conclusion)
		git(t, w.server, "push", "--quiet", "origin", "staging")
		w.forge.deploy("staging", "deploy-staging", git(t, w.server, "rev-parse", "HEAD"), conclusion)
		return w.state("maya/h", "staging", "")
	}
	for _, conclusion := range []string{"skipped", "cancelled", ""} {
		if s := next(conclusion); s.State != "confirmed" || s.Running != "yes" {
			t.Fatalf("newer run %q: %+v", conclusion, s)
		}
	}
	if s := next("failure"); s.State != "deploy failed" {
		t.Fatalf("newer failure: %+v", s)
	}
	// A retry under way is neither failed nor running yet.
	if s := next(""); s.State != "merged" || s.Running != "no" {
		t.Fatalf("retry after a failure: %+v", s)
	}
	if s := next("success"); s.State != "confirmed" {
		t.Fatalf("retry succeeded: %+v", s)
	}
}

// Merged into a production branch that ships by tag is not live: the task is
// not closed, undone or dropped, and cancel takes it out.
func TestWaitingForReleaseIsNotLive(t *testing.T) {
	w := newWorld(t)
	w.ok("env", "set", "production", "--release", "v*")
	for _, name := range []string{"maya/w", "maya/x"} {
		wt := w.readyTask(name, "shop", name+"/**")
		w.commit(wt, name, name+"/a.txt", "a\n")
		w.ok("task", "deliver", "--task", name, "--env", "production")
		w.merge("cc/"+name+"--p1", "main", "merge")
	}
	if s := w.state("maya/w", "production", ""); s.State != "waiting for release" {
		t.Fatalf("%+v", s)
	}
	for _, args := range [][]string{{"close"}, {"drop"}} {
		if e := w.fail("task", args[0], "--task", "maya/w"); !strings.Contains(e, "waiting for its release") {
			t.Fatalf("%s: %s", args[0], e)
		}
	}
	if e := w.fail("task", "undo", "--task", "maya/w"); !strings.Contains(e, "not live in production") {
		t.Fatalf("undo: %s", e)
	}
	if e := w.fail("task", "confirm", "--task", "maya/w", "--env", "production", "--text", "works, I saw it"); !strings.Contains(e, "not released") {
		t.Fatalf("confirm: %s", e)
	}
	if out := w.ok("task", "cancel", "--task", "maya/x"); !strings.Contains(out, "open a revert of") || strings.Contains(out, "live in production") {
		t.Fatalf("cancel: %s", out)
	}
	// The release ships it: the fold is due, then the task closes.
	git(t, w.server, "tag", "v1")
	git(t, w.server, "push", "--quiet", "origin", "v1")
	git(t, w.repo, "fetch", "--quiet", "--tags", "origin")
	w.tick(2 * time.Minute)
	if out := w.ok("check"); !strings.Contains(out, "fold due") {
		t.Fatalf("check: %s", out)
	}
	if e := w.fail("task", "close", "--task", "maya/w"); !strings.Contains(e, "fold is due") {
		t.Fatalf("close: %s", e)
	}
	w.ok("task", "fold", "--task", "maya/w")
	w.ok("task", "close", "--task", "maya/w")
}

// GitLab's revert button on a merge request names the request, not a commit.
func TestGitLabMergeRequestRevertReadsReverted(t *testing.T) {
	w := stagingWorld(t)
	_, m := deliverToStaging(w, "maya/r", "services/api/limit.txt") // request 1
	s := w.server
	// revertVia reverts a merge on its own branch and merges that branch.
	revertVia := func(merge string, reverted, request int) string {
		git(t, s, "checkout", "--quiet", "-b", fmt.Sprintf("revert-%d", request))
		git(t, s, "revert", "--no-commit", "-m", "1", merge)
		git(t, s, "commit", "--quiet", "-m", fmt.Sprintf("Revert \"Merge branch\"\n\nThis reverts merge request !%d", reverted))
		git(t, s, "checkout", "--quiet", "staging")
		git(t, s, "merge", "--quiet", "--no-ff", "-m", fmt.Sprintf("Merge branch 'revert'\n\nSee merge request acme/shop!%d", request), fmt.Sprintf("revert-%d", request))
		git(t, s, "push", "--quiet", "origin", "staging")
		return git(t, s, "rev-parse", "HEAD")
	}
	// Another request whose number only starts the same.
	git(t, s, "commit", "--quiet", "--allow-empty", "-m", "Revert \"other\"\n\nThis reverts merge request !12")
	git(t, s, "push", "--quiet", "origin", "staging")
	if st := w.state("maya/r", "staging", ""); st.State != "running" {
		t.Fatalf("!12 is not !1: %+v", st)
	}
	rv := revertVia(m, 1, 20)
	if st := w.state("maya/r", "staging", ""); st.State != "reverted" {
		t.Fatalf("revert of !1: %+v", st)
	}
	revertVia(rv, 20, 21)
	if st := w.state("maya/r", "staging", ""); st.State != "running" {
		t.Fatalf("the revert was reverted: %+v", st)
	}
}

// Without the forge, the merge commit's own message names the request.
func TestGitLabRevertIsFoundWithoutTheForge(t *testing.T) {
	w := stagingWorld(t)
	wt := w.readyTask("maya/o", "shop", "services/**")
	w.commit(wt, "maya/o", "services/api/limit.txt", "5M\n")
	w.merge("cc/maya/o--p1", "staging", "merge")
	s := w.server
	git(t, s, "commit", "--quiet", "--amend", "-m", "Merge branch 'x' into 'staging'\n\nSee merge request acme/shop!7")
	m := git(t, s, "rev-parse", "HEAD")
	git(t, s, "push", "--quiet", "--force", "origin", "staging")
	w.forge.noLogin = true
	if st := w.state("maya/o", "staging", ""); st.State != "merged" {
		t.Fatalf("%+v", st)
	}
	git(t, s, "revert", "--no-commit", "-m", "1", m)
	git(t, s, "commit", "--quiet", "-m", "Revert \"x\"\n\nThis reverts merge request !7")
	git(t, s, "push", "--quiet", "origin", "staging")
	if st := w.state("maya/o", "staging", ""); st.State != "reverted" {
		t.Fatalf("%+v", st)
	}
}

// liveTask takes a task to a merge in a production without a deploy job.
func liveTask(w *world, task string) {
	w.t.Helper()
	wt := w.readyTask(task, "shop", task+"/**")
	w.commit(wt, task, task+"/a.txt", "a\n")
	w.ok("task", "deliver", "--task", task, "--env", "production")
	w.merge("cc/"+task+"--p1", "main", "merge")
	w.fetchRepo()
	w.tick(2 * time.Minute)
}

// production_knowledge: request puts each fold on its own pushed branch.
func TestFoldForReviewPushesItsBranch(t *testing.T) {
	w, hub := sharedWorld(t)
	w.write("workspace.yaml", readFile(t, filepath.Join(w.ws, "workspace.yaml"))+"\nproduction_knowledge: request\n")
	w.write("knowledge/production/refunds.md", "---\ntitle: Refunds\n---\nThe refund limit is 2M.\n")
	commitAndPush(t, w)
	liveTask(w, "maya/f")
	w.write("knowledge/production/refunds.md", "---\ntitle: Refunds\n---\nThe refund limit is 5M.\n")
	out := w.ok("task", "fold", "--task", "maya/f", "--note", "knowledge/production/refunds.md")
	if !strings.Contains(out, "Pushed branch cc-fold/maya/f") {
		t.Fatalf("%s", out)
	}
	if got := git(t, hub, "show", "cc-fold/maya/f:knowledge/production/refunds.md"); !strings.Contains(got, "5M") {
		t.Fatalf("the branch holds %s", got)
	}
	if got := git(t, hub, "show", "main:knowledge/production/refunds.md"); !strings.Contains(got, "2M") {
		t.Fatalf("main waits for the review: %s", got)
	}
	if b := git(t, w.ws, "branch", "--show-current"); b != "main" {
		t.Fatalf("left on %s", b)
	}
	// An origin that cannot be reached is still an error, not a first push.
	liveTask(w, "maya/g")
	git(t, w.ws, "remote", "set-url", "origin", filepath.Join(w.dir, "gone.git"))
	if out := w.ok("task", "fold", "--task", "maya/g"); !strings.Contains(out, "not pushed") {
		t.Fatalf("%s", out)
	}
}

// Without the yes to sharing, a fold for review pushes nothing.
func TestFoldForReviewRespectsSharing(t *testing.T) {
	w, hub := sharedWorld(t)
	w.write("workspace.yaml", readFile(t, filepath.Join(w.ws, "workspace.yaml"))+"\nproduction_knowledge: request\n")
	commitAndPush(t, w)
	w.ok("member", "share", "--no")
	liveTask(w, "maya/f")
	if out := w.ok("task", "fold", "--task", "maya/f"); !strings.Contains(out, "Saved here only") {
		t.Fatalf("%s", out)
	}
	if b := git(t, hub, "branch", "--list", "cc-fold/*"); b != "" {
		t.Fatalf("pushed %s", b)
	}
}

// env check prints what it found, not only that it found something.
func TestEnvCheckPrintsItsFindings(t *testing.T) {
	w := newWorld(t)
	p := filepath.Join(w.ws, "workspace.yaml")
	w.write("workspace.yaml", strings.ReplaceAll(readFile(t, p), "default_branch: main", "default_branch: nope"))
	out, errs, code := w.run("env", "check")
	if code != 1 || !strings.Contains(out, "must fix: shop: production branch nope does not exist") || !strings.Contains(out, "refused: 1 problem(s) above must be fixed") {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	out, _, code = w.run("env", "check", "--json")
	if code != 1 || !strings.Contains(out, `"production branch nope does not exist"`) {
		t.Fatalf("exit %d\n%s", code, out)
	}
}

// An intent whose goal is still the placeholder cannot be approved.
func TestApproveRefusesAnEmptyGoal(t *testing.T) {
	w := newWorld(t)
	w.ok("task", "new", "--task", "maya/s", "--title", "S")
	approve := []string{"task", "approve", "--task", "maya/s", "--text", "go ahead", "--proceed", "execute"}
	if e := w.fail(approve...); !strings.Contains(e, "write the goal first") {
		t.Fatalf("%s", e)
	}
	// The placeholder may stay beside a goal, with or without a full stop.
	p := filepath.Join(w.ws, "tasks/maya/s/intent.md")
	w.write("tasks/maya/s/intent.md", strings.Replace(readFile(t, p), "what the person gets. -->\n", "what the person gets. -->\n\nRefunds up to 5M go through\n", 1))
	w.ok(approve...)
}

func TestPathOverlapWithWildcards(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"**/*.go", "services/api/", true},
		{"**", "services/api/**", true},
		{"**", "*.md", true},
		{"src/foo*", "src/foobar/x.go", true},
		{"src/foo*", "src/", true},
		{"src/foo*", "src/f*", true},
		{"src/{a,b}/**", "src/a/x.go", true},
		{"./services/api/**", "services/api/limit.txt", true},
		{"src/foo*", "src/bar.go", false},
		{"src/foo", "src/foobar/x.go", false},
		{"services/api/**", "services/web/**", false},
	} {
		for _, p := range [][2]string{{c.a, c.b}, {c.b, c.a}} {
			if got := pathOverlap([]string{p[0]}, []string{p[1]}); (got != "") != c.want {
				t.Errorf("%s and %s: %q", p[0], p[1], got)
			}
		}
	}
}

// A claim lasts as long as its conversation keeps writing.
func TestClaimIsRenewedByWork(t *testing.T) {
	w := newWorld(t)
	w.readyTask("maya/c", "shop", "x/**")
	report := []string{"task", "report", "--task", "maya/c", "--state", "progress", "--text", "x"}
	for i := 0; i < 5; i++ {
		w.tick(30 * time.Minute)
		w.ok(report...)
	}
	t.Setenv("CC_SESSION", "other")
	if e := w.fail(report...); !strings.Contains(e, "busy in another conversation") {
		t.Fatalf("%s", e)
	}
	// Reading, or being refused, renews nothing; after two quiet hours the
	// task is free.
	w.tick(119 * time.Minute)
	t.Setenv("CC_SESSION", "test-session")
	w.ok("task", "show", "--task", "maya/c")
	w.fail("task", "fold", "--task", "maya/c")
	w.fail("task", "close", "--task", "maya/c")
	w.tick(2 * time.Minute)
	t.Setenv("CC_SESSION", "other")
	w.ok(report...)
}

// The one-time code is a secret too: vault run masks it.
func TestVaultRunMasksTheOneTimeCode(t *testing.T) {
	w := newWorld(t)
	t.Setenv("CC_VAULT_IDENTITY", filepath.Join(w.dir, "maya.key"))
	w.ok("env", "add", "staging", "--branch", "staging")
	w.ok("vault", "declare", "staging", "admin", "--kind", "login", "--for", "the portal")
	w.ok("vault", "key")
	if out, errs, code := w.runIn("ops\nCourier-Pass-77\nGEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ\n", "vault", "set", "staging", "admin"); code != 0 {
		t.Fatalf("%s%s", out, errs)
	}
	out, errs, code := w.runIn("", "vault", "run", "--env", "staging", "--", "sh", "-c", `test ${#CC_ADMIN_OTP} = 6 && echo "otp=$CC_ADMIN_OTP"; echo "otp=$CC_ADMIN_OTP" >&2`)
	if code != 0 || out != "otp=••••\n" || errs != "otp=••••\n" {
		t.Fatalf("%d %q %q", code, out, errs)
	}
}

// A fold with a wrong note changes nothing, and only production notes can be
// stamped.
func TestFoldChecksItsNotesFirst(t *testing.T) {
	w := newWorld(t)
	w.ok("env", "add", "staging", "--branch", "staging")
	w.write("knowledge/production/refunds.md", "---\ntitle: Refunds\n---\nThe refund limit is 5M.\n")
	w.write("outside.md", "outside\n")
	mergedInStaging(w, "maya/f")
	w.ok("task", "land", "--task", "maya/f", "--env", "staging")
	w.ok("task", "deliver", "--task", "maya/f", "--env", "production")
	w.merge("cc/maya/f--p1", "main", "merge")
	w.fetchRepo()
	w.tick(2 * time.Minute)
	files := []string{"knowledge/staging/maya--f.md", "knowledge/production/refunds.md", "members/maya.yaml", "outside.md", "tasks/maya/f/log.md"}
	before := map[string]string{}
	for _, f := range files {
		before[f] = readFile(t, filepath.Join(w.ws, f))
	}
	bad := []string{"knowledge/prodution/refunds.md", "knowledge/production/refund.md", "knowledge/production/../../members/maya.yaml", "knowledge/production/../../outside.md", "knowledge/production"}
	if os.Symlink(filepath.Join(w.ws, "outside.md"), filepath.Join(w.ws, "knowledge/production/link.md")) == nil {
		bad = append(bad, "knowledge/production/link.md")
	}
	for _, note := range bad {
		// The good note comes first: it must not be stamped either.
		w.fail("task", "fold", "--task", "maya/f", "--note", "knowledge/production/refunds.md", "--note", note)
		for _, f := range files {
			if got := readFile(t, filepath.Join(w.ws, f)); got != before[f] {
				t.Fatalf("--note %s changed %s:\n%s", note, f, got)
			}
		}
	}
	w.ok("task", "fold", "--task", "maya/f", "--note", "./knowledge/production/refunds.md", "--note", "knowledge/production/refunds.md")
	if got := readFile(t, filepath.Join(w.ws, "knowledge/production/refunds.md")); !strings.Contains(got, "confirmed:") {
		t.Fatalf("not stamped:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(w.ws, "knowledge/staging/maya--f.md")); err == nil {
		t.Fatal("the staging copy should be gone")
	}
}

// GitHub's unresolved count comes from its review threads, and is unknown
// rather than zero when they cannot be read.
func TestGitHubUnresolvedComments(t *testing.T) {
	w := stagingWorld(t)
	wt := w.readyTask("maya/q", "shop", "services/**")
	tip := w.commit(wt, "maya/q", "services/api/limit.txt", "5M\n")
	w.forge.addPull(1, "cc/maya/q--p1", "staging", tip, "", false, true)
	w.forge.threads = map[int][]bool{1: {false, true, false}}
	w.fetchRepo()
	where := func() string {
		w.tick(2 * time.Minute)
		return w.ok("task", "where", "--task", "maya/q")
	}
	if out := where(); !strings.Contains(out, "2 unresolved review comment(s)") {
		t.Fatalf("%s", out)
	}
	w.forge.threads = map[int][]bool{1: {true, true}}
	if out := where(); strings.Contains(out, "unresolved") {
		t.Fatalf("all resolved:\n%s", out)
	}
	w.forge.noGraph = true
	if out := where(); !strings.Contains(out, "request !1 into staging is open") || !strings.Contains(out, "unresolved could not be read") {
		t.Fatalf("%s", out)
	}
}

// reviewedFoldWorld has a live task whose fold goes to a workspace request.
func reviewedFoldWorld(t *testing.T, task string) (*world, string) {
	t.Helper()
	w, hub := sharedWorld(t)
	w.write("workspace.yaml", readFile(t, filepath.Join(w.ws, "workspace.yaml"))+"\nproduction_knowledge: request\n")
	w.write("knowledge/production/refunds.md", "---\ntitle: Refunds\n---\nThe refund limit is 5M.\n")
	commitAndPush(t, w)
	liveTask(w, task)
	return w, hub
}

// pushFoldBranch pushes another machine's fold of the task to the hub.
func pushFoldBranch(t *testing.T, w *world, hub, task string) {
	t.Helper()
	d := filepath.Join(t.TempDir(), "other")
	git(t, w.dir, "clone", "--quiet", hub, d)
	git(t, d, "switch", "--quiet", "-c", "cc-fold/"+task)
	writeFile(t, filepath.Join(d, "tasks", task, "log.md"), "folded elsewhere\n")
	git(t, d, "commit", "--quiet", "-am", "fold")
	git(t, d, "push", "--quiet", "origin", "cc-fold/"+task)
}

// A fold that meets a different one on the same branch names where it is kept.
func TestConflictingFoldNamesItsBranch(t *testing.T) {
	w, hub := reviewedFoldWorld(t, "maya/f")
	pushFoldBranch(t, w, hub, "maya/f")
	// Offline reads do not ask origin first, so the save meets the branch.
	out := w.ok("task", "fold", "--offline", "--task", "maya/f", "--note", "knowledge/production/refunds.md")
	kept := git(t, w.ws, "branch", "--list", "--format=%(refname:short)", "cc-unsaved/*")
	if kept == "" || !strings.Contains(out, kept) || !strings.Contains(out, "already pushed from another machine") || strings.Contains(out, "no origin") {
		t.Fatalf("kept on %q:\n%s", kept, out)
	}
	if got := git(t, w.ws, "show", kept+":knowledge/production/refunds.md"); !strings.Contains(got, "confirmed:") {
		t.Fatalf("the kept branch lacks the fold:\n%s", got)
	}
	if b := git(t, w.ws, "branch", "--show-current"); b != "main" {
		t.Fatalf("left on %s", b)
	}
}

// A fold on its review branch is not due again, on this machine or another,
// and a second one is refused before it writes anything.
func TestFoldWaitingForReviewIsNotDue(t *testing.T) {
	const note = "knowledge/production/refunds.md"
	refused := func(w *world, want string) {
		t.Helper()
		if out := w.ok("check"); strings.Contains(out, "fold due") || !strings.Contains(out, want) {
			t.Fatalf("check:\n%s", out)
		}
		status := git(t, w.ws, "status", "--porcelain", "tasks", "knowledge")
		for _, args := range [][]string{{"task", "fold", "--task", "maya/f", "--note", note}, {"task", "close", "--task", "maya/f"}} {
			if e := w.fail(args...); !strings.Contains(e, want) {
				t.Fatalf("%v: %s", args, e)
			}
		}
		if got := git(t, w.ws, "status", "--porcelain", "tasks", "knowledge"); got != status {
			t.Fatalf("the refusal changed files:\n%s", got)
		}
	}

	w, hub := reviewedFoldWorld(t, "maya/f")
	if out := w.ok("check"); !strings.Contains(out, "fold due") {
		t.Fatalf("due before the fold:\n%s", out)
	}
	w.ok("task", "fold", "--task", "maya/f", "--note", note)
	refused(w, "fold waiting for review")
	// Merged and pulled, the task is folded and closes.
	d := filepath.Join(t.TempDir(), "reviewer")
	git(t, w.dir, "clone", "--quiet", hub, d)
	git(t, d, "merge", "--quiet", "--no-ff", "-m", "merge the fold", "origin/cc-fold/maya/f")
	git(t, d, "push", "--quiet", "origin", "main")
	git(t, w.ws, "pull", "--quiet", "--ff-only", "origin", "main")
	if out := w.ok("check"); strings.Contains(out, "fold due") || strings.Contains(out, "fold waiting") {
		t.Fatalf("after the merge:\n%s", out)
	}
	w.ok("task", "close", "--task", "maya/f")

	// Pushed from another machine, and never fetched here.
	w, hub = reviewedFoldWorld(t, "maya/f")
	pushFoldBranch(t, w, hub, "maya/f")
	refused(w, "fold waiting for review")
	// Turned down: with the branch gone, the fold is due again.
	git(t, hub, "branch", "-D", "cc-fold/maya/f")
	if out := w.ok("check"); !strings.Contains(out, "fold due") {
		t.Fatalf("after the branch was deleted:\n%s", out)
	}
	// Committed here but never pushed.
	git(t, w.ws, "branch", "cc-fold/maya/f")
	refused(w, "fold not on origin")
}

// When Git cannot say whether a change was reverted, its state is unknown.
func TestFailedRevertReadIsUnknown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script in place of git")
	}
	w := stagingWorld(t)
	_, m := deliverToStaging(w, "maya/r", "services/api/limit.txt")
	git(t, w.server, "revert", "--no-edit", "-m", "1", m)
	git(t, w.server, "push", "--quiet", "origin", "staging")
	if s := w.state("maya/r", "staging", ""); s.State != "reverted" {
		t.Fatalf("%+v", s)
	}
	// A git that fails only when asked for reverts.
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in *'This reverts commit'*) echo 'fatal: cannot read' >&2; exit 128;; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if s := w.state("maya/r", "staging", ""); s.State != "unknown" || !strings.Contains(s.Evidence, "could not say whether it was reverted") {
		t.Fatalf("%+v", s)
	}
	if out := w.ok("task", "where", "--task", "maya/r"); !strings.Contains(out, "fatal: cannot read") {
		t.Fatalf("the reason is named:\n%s", out)
	}
	if e := w.fail("task", "confirm", "--task", "maya/r", "--env", "staging", "--text", "works, I saw the new limit"); !strings.Contains(e, "unknown in staging") {
		t.Fatalf("%s", e)
	}
}

// Runs of other workflows do not hide the deploy, and running is unknown only
// when a deploy that was not read could be the one.
func TestDeployIsFoundOnABusyBranch(t *testing.T) {
	w := stagingWorld(t)
	_, m := deliverToStaging(w, "maya/b", "services/api/limit.txt")
	before := git(t, w.server, "rev-parse", m+"^1")
	for range 120 {
		w.forge.deploy("staging", "Dependency updates", m, "success")
	}
	if s := w.state("maya/b", "staging", ""); s.State != "running" || s.Running != "yes" {
		t.Fatalf("behind other workflows: %+v", s)
	}
	w.ok("task", "confirm", "--task", "maya/b", "--env", "staging", "--text", "works, I saw the new limit")

	// So many cancelled deploys that the one that worked is out of reach.
	for range 120 {
		w.forge.deploy("staging", "deploy-staging", m, "cancelled")
	}
	w.tick(2 * time.Minute)
	if s := w.state("maya/b", "staging", ""); s.State != "confirmed" || s.Running != "unknown" {
		t.Fatalf("out of reach: %+v", s)
	}

	// Every deploy read is from before the change, so it is not deployed.
	w.forge.runs = nil
	for range 120 {
		w.forge.deploy("staging", "deploy-staging", before, "success")
	}
	w.tick(2 * time.Minute)
	if s := w.state("maya/b", "staging", ""); s.State != "merged" || s.Running != "no" {
		t.Fatalf("only older deploys: %+v", s)
	}
}
