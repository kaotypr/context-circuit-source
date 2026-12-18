package app

import (
	"testing"

	"github.com/goccy/go-yaml"
)

func TestOldRolesTurnRound(t *testing.T) {
	p := t.TempDir() + "/role-tiering.yaml"
	writeFile(t, p, "hosts:\n  codex:\n    worker: {model: inherit, effort: inherit}\n    reviewer: {model: gpt-x, effort: high}\n  cursor:\n    reviewer: {model: inherit, effort: low}\n")
	roles, err := oldRoles(p)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := yaml.Marshal(roles)
	var got roleSettings
	if err := yaml.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["reviewer"]["codex"].Model != "gpt-x" || got["reviewer"]["cursor"].Effort != "low" {
		t.Fatalf("%s", b)
	}
	if none, err := oldRoles(p + ".missing"); err != nil || none != nil {
		t.Fatal(none, err)
	}
}
