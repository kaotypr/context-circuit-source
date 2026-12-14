package ws

import (
	"errors"
	"strings"
	"testing"
)

func TestSchemaFourRoundTrip(t *testing.T) {
	c := NewConfig("pickup", "Pickups")
	c.Repositories["pickup-platform"] = Repository{URL: "https://gitlab.sicepat.tech/x/pickup-platform.git", DefaultBranch: "main",
		Services: map[string]Service{
			"api":     {Path: "services/api", Environments: map[string]Target{"production": {Branch: "release/api", Deploy: "deploy-api"}}},
			"webhook": {Path: "services/webhook", Environments: map[string]Target{"production": {Branch: "master", Release: "webhook-v*"}}},
		}}
	c.SetEnv(Environment{Name: "staging", Branch: "staging", Deploy: "deploy-staging", Merge: "agent"})
	p, _ := c.Env(Production)
	p.After = "staging"
	c.SetEnv(p)
	data, err := c.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseConfig(data)
	if err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	if names := []string{back.Envs()[0].Name, back.Envs()[1].Name}; names[0] != "production" || names[1] != "staging" {
		t.Fatalf("order lost: %v", names)
	}
	api, ok := back.Resolve("production", Unit{Repo: "pickup-platform", Service: "api"})
	if !ok || api.Branch != "release/api" || api.Deploy != "deploy-api" {
		t.Fatalf("api: %+v", api)
	}
	wh, _ := back.Resolve("production", Unit{Repo: "pickup-platform", Service: "webhook"})
	if wh.Release != "webhook-v*" || wh.Deploy != "" {
		t.Fatalf("webhook: %+v", wh)
	}
	st, _ := back.Resolve("staging", Unit{Repo: "pickup-platform", Service: "api"})
	if st.Branch != "staging" || st.Deploy != "deploy-staging" {
		t.Fatalf("staging api: %+v", st)
	}
	if s := back.StartBranch(Unit{Repo: "pickup-platform", Service: "api"}); s != "release/api" {
		t.Fatalf("start defaults to the service's production branch: %s", s)
	}
	if p := back.Validate(); len(p) != 0 {
		t.Fatalf("valid config refused: %v", p)
	}
}

func TestValidateRefusals(t *testing.T) {
	c := NewConfig("x", "y")
	p, _ := c.Env(Production)
	p.Merge = "agent"
	p.After = "nowhere"
	c.SetEnv(p)
	c.Repositories["r"] = Repository{}
	got := strings.Join(c.Validate(), "\n")
	for _, want := range []string{"production cannot set merge: agent", "not a test environment", "r has no production branch"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	c.RemoveEnv(Production)
	if !strings.Contains(strings.Join(c.Validate(), "\n"), "no production environment") {
		t.Error("a file with no production is refused")
	}
}

func TestOldSchemaNamesMigrate(t *testing.T) {
	_, err := ParseConfig([]byte("version: 3\nname: x\npurpose: y\nrepositories: {}\nrelationships: []\n"))
	var old *OldSchemaError
	if !errors.As(err, &old) || !strings.Contains(err.Error(), "migrate") {
		t.Fatalf("%v", err)
	}
}

func TestQuestionsParse(t *testing.T) {
	qs := Questions("## Goal\n\nx\n\n## Questions\n\n1. All cities?\n   - Yes, all cities\n   - Jakarta only\n   Suggested: Yes, all cities\n2. Keep shifts?\n   Answer: unchanged\n3. No suggestion?\n   - a\n")
	if len(qs) != 3 || qs[0].Suggested != "Yes, all cities" || len(qs[0].Options) != 2 || qs[1].Answer != "unchanged" || qs[2].Suggested != "" {
		t.Fatalf("%+v", qs)
	}
}
