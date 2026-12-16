package app

import (
	"strings"
	"testing"
)

func stagingWorld(t *testing.T) *world {
	w := newWorld(t)
	w.ok("env", "add", "staging", "--branch", "staging", "--deploy", "deploy-staging", "--try", "https://staging.example")
	w.ok("env", "set", "production", "--deploy", "deploy-prod", "--after", "staging")
	return w
}

func TestWhereLadder(t *testing.T) {
	w := stagingWorld(t)
	wt := w.readyTask("maya/refund-limit", "shop", "services/api/**")
	if s := w.state("maya/refund-limit", "staging", ""); s.State != "absent" {
		t.Fatalf("before any commit: %+v", s)
	}
	tip := w.commit(wt, "maya/refund-limit", "services/api/limit.txt", "5M\n")
	if s := w.state("maya/refund-limit", "staging", ""); s.State != "absent" {
		t.Fatalf("committed, not requested: %+v", s)
	}
	w.forge.addPull(1, "cc/maya/refund-limit--p1", "staging", tip, "", false, true)
	if s := w.state("maya/refund-limit", "staging", ""); s.State != "requested" {
		t.Fatalf("open request: %+v", s)
	}
	m := w.merge("cc/maya/refund-limit--p1", "staging", "merge")
	w.forge.requests = nil
	w.forge.addPull(1, "cc/maya/refund-limit--p1", "staging", tip, m, true, false)
	s := w.state("maya/refund-limit", "staging", "")
	if s.State != "merged" || s.Running != "no" {
		t.Fatalf("merged, no deploy yet: %+v", s)
	}
	w.forge.deploy("staging", "deploy-staging", m, "failure")
	s = w.state("maya/refund-limit", "staging", "")
	if s.State != "deploy failed" || s.Job != "deploy-staging" {
		t.Fatalf("failed deploy names its job: %+v", s)
	}
	w.forge.deploy("staging", "deploy-staging", m, "success")
	if s := w.state("maya/refund-limit", "staging", ""); s.State != "running" {
		t.Fatalf("deploy succeeded: %+v", s)
	}
	// Production is closed: not confirmed in staging.
	out := w.ok("task", "where", "--task", "maya/refund-limit")
	if !strings.Contains(out, "production is closed: it needs a current confirmation in staging first") {
		t.Fatalf("production should be closed:\n%s", out)
	}
	// A new commit makes an older version.
	w.commit(wt, "maya/refund-limit", "services/api/limit.txt", "5.5M\n")
	if s := w.state("maya/refund-limit", "staging", ""); s.State != "older version" {
		t.Fatalf("new tip not on staging: %+v", s)
	}
}

func TestWhereSquashReadsMerged(t *testing.T) {
	w := stagingWorld(t)
	wt := w.readyTask("maya/sq", "shop", "services/api/**")
	w.commit(wt, "maya/sq", "services/api/limit.txt", "5M\n")
	w.merge("cc/maya/sq--p1", "staging", "squash-trailer")
	if s := w.state("maya/sq", "staging", ""); s.State != "merged" {
		t.Fatalf("squash with trailer: %+v", s)
	}
	// A squash that dropped the trailer is found by the forge's merge commit.
	wt2 := w.readyTask("maya/sq2", "shop", "services/web/**")
	tip := w.commit(wt2, "maya/sq2", "services/web/page.txt", "hi\n")
	m := w.merge("cc/maya/sq2--p1", "staging", "squash")
	w.forge.addPull(7, "cc/maya/sq2--p1", "staging", tip, m, true, false)
	if s := w.state("maya/sq2", "staging", ""); s.State != "merged" || !strings.Contains(s.Evidence, "request !7") {
		t.Fatalf("squash via forge: %+v", s)
	}
	// With no forge record, the trial merge still finds it.
	wt3 := w.readyTask("maya/sq3", "shop", "docs/**")
	w.commit(wt3, "maya/sq3", "docs/a.txt", "a\n")
	w.merge("cc/maya/sq3--p1", "staging", "squash")
	if s := w.state("maya/sq3", "staging", ""); s.State != "merged" || !strings.Contains(s.Evidence, "trial merge") {
		t.Fatalf("squash via trial merge: %+v", s)
	}
}

func TestWhereResetRevertPromotion(t *testing.T) {
	w := stagingWorld(t)
	wt := w.readyTask("maya/r", "shop", "services/api/**")
	w.commit(wt, "maya/r", "services/api/limit.txt", "5M\n")
	m := w.merge("cc/maya/r--p1", "staging", "merge")
	if s := w.state("maya/r", "staging", ""); s.State != "merged" {
		t.Fatalf("merged: %+v", s)
	}
	// Revert reads reverted.
	git(t, w.server, "revert", "--no-edit", "-m", "1", m)
	git(t, w.server, "push", "--quiet", "origin", "staging")
	if s := w.state("maya/r", "staging", ""); s.State != "reverted" {
		t.Fatalf("revert: %+v", s)
	}
	// Reset reads absent.
	git(t, w.server, "push", "--quiet", "--force", "origin", "main:staging")
	if s := w.state("maya/r", "staging", ""); s.State != "absent" {
		t.Fatalf("reset: %+v", s)
	}
	// Promotion: merged to staging, then staging promoted to main.
	w.merge("cc/maya/r--p1", "staging", "merge")
	w.merge("staging", "main", "merge")
	if s := w.state("maya/r", "production", ""); s.State != "merged" {
		t.Fatalf("promotion into production: %+v", s)
	}
}

func TestWhereNoLoginAndNoDeployJob(t *testing.T) {
	w := newWorld(t)
	w.ok("env", "add", "staging", "--branch", "staging")
	wt := w.readyTask("maya/n", "shop", "services/api/**")
	w.commit(wt, "maya/n", "services/api/limit.txt", "5M\n")
	w.merge("cc/maya/n--p1", "staging", "merge")
	s := w.state("maya/n", "staging", "")
	if s.State != "merged" || s.Running != "unknown" || !strings.Contains(s.Evidence, "no deploy job") {
		t.Fatalf("no deploy job: %+v", s)
	}
	w.ok("env", "set", "staging", "--deploy", "deploy-staging")
	w.forge.noLogin = true
	s = w.state("maya/n", "staging", "")
	if s.Running != "unknown" || s.State != "merged" {
		t.Fatalf("no login: %+v", s)
	}
}

func TestWhereServicesPerProductionBranch(t *testing.T) {
	w := newWorld(t)
	git(t, w.server, "push", "--quiet", "origin", "main:release/api", "main:release/web")
	w.ok("repo", "connect", "--id", "shop", "--path", "repositories/shop", "--url", "https://github.com/acme/shop.git", "--production-branch", "main",
		"--service", "api=services/api", "--service", "web=services/web",
		"--service-branch", "api:production=release/api", "--service-branch", "web:production=release/web",
		"--service-start", "api=release/api", "--service-start", "web=release/web")
	w.fetchRepo()
	wt := w.readyTask("maya/svc", "shop/api", "services/api/**")
	w.commit(wt, "maya/svc", "services/api/limit.txt", "5M\n")
	w.merge("cc/maya/svc--p1", "release/api", "merge")
	if s := w.state("maya/svc", "production", "shop/api"); s.State != "merged" {
		t.Fatalf("api in its own production branch: %+v", s)
	}
	var cells []map[string]any
	_ = cells
	out := w.ok("env", "list")
	if !strings.Contains(out, "shop/api: branch release/api") || !strings.Contains(out, "shop/web: branch release/web") {
		t.Fatalf("services per branch:\n%s", out)
	}
}

func TestCodeNoTaskOwns(t *testing.T) {
	w := stagingWorld(t)
	git(t, w.server, "fetch", "--quiet")
	git(t, w.server, "checkout", "--quiet", "-B", "staging", "origin/staging")
	writeFile(t, w.server+"/hand.txt", "by hand\n")
	git(t, w.server, "add", ".")
	git(t, w.server, "commit", "--quiet", "-m", "hand fix")
	git(t, w.server, "push", "--quiet", "origin", "staging")
	w.fetchRepo()
	var data struct {
		Unowned int `json:"unowned_code"`
	}
	w.jsonOf(&data, "ask", "--env", "staging")
	if data.Unowned != 1 {
		t.Fatalf("unowned = %d", data.Unowned)
	}
	out := w.ok("ask", "--env", "staging")
	if !strings.Contains(out, "Code no task owns in staging: 1 commit") {
		t.Fatalf("ask opens with the count:\n%s", out)
	}
}
