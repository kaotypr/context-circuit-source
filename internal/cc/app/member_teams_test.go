package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

func TestMemberTeams(t *testing.T) {
	w := newWorld(t)
	// Old files with no teams still load and list.
	if out := w.ok("member", "list"); strings.Contains(out, "teams:") {
		t.Fatalf("no teams yet:\n%s", out)
	}
	if out := w.ok("team", "list"); !strings.Contains(out, "No teams yet") {
		t.Fatalf("%s", out)
	}

	out := w.ok("member", "add", "--id", "budi", "--name", "Budi", "--team", " payments ", "--team", "payments", "--team", "ops")
	if !strings.Contains(out, "teams: payments, ops") {
		t.Fatalf("add with teams:\n%s", out)
	}
	w.ok("member", "set", "--id", "maya", "--team", "checkout")
	data, _ := os.ReadFile(filepath.Join(w.ws, "members", "budi.yaml"))
	if !strings.Contains(string(data), "teams:") {
		t.Fatalf("member file:\n%s", data)
	}

	// member set without --team keeps them.
	w.ok("member", "set", "--id", "budi", "--language", "id")
	var ms []ws.Member
	w.jsonOf(&ms, "member", "list")
	for _, m := range ms {
		switch m.ID {
		case "budi":
			if !slices.Equal(m.Teams, []string{"payments", "ops"}) {
				t.Fatalf("budi teams: %v", m.Teams)
			}
		case "maya":
			if !slices.Equal(m.Teams, []string{"checkout"}) {
				t.Fatalf("maya teams: %v", m.Teams)
			}
		}
	}
	if out := w.ok("member", "list"); !strings.Contains(out, "budi: Budi, teams: payments, ops") {
		t.Fatalf("list text:\n%s", out)
	}

	// A described team, a team only members name, and a team with nobody.
	w.ok("team", "set", "--id", "payments", "--about", "Payment gateway and invoices")
	w.ok("team", "set", "--id", "data", "--about", "Reports")
	cfg, _ := os.ReadFile(filepath.Join(w.ws, "workspace.yaml"))
	if !strings.Contains(string(cfg), "teams:") || !strings.Contains(string(cfg), "Payment gateway and invoices") {
		t.Fatalf("workspace.yaml:\n%s", cfg)
	}
	text := w.ok("team", "list")
	for _, want := range []string{"payments: Payment gateway and invoices (budi)", "ops (budi)", "checkout (maya)", "data: Reports (no members yet)"} {
		if !strings.Contains(text, want) {
			t.Fatalf("team list missing %q:\n%s", want, text)
		}
	}
	var teams []TeamInfo
	w.jsonOf(&teams, "team", "list")
	if len(teams) != 4 || teams[0].ID != "checkout" || teams[3].ID != "payments" || teams[3].About == "" || !slices.Equal(teams[3].Members, []string{"budi"}) {
		t.Fatalf("team list json: %+v", teams)
	}

	// --team "" clears.
	w.ok("member", "set", "--id", "budi", "--team", "")
	m, err := (&ws.Workspace{Root: w.ws}).Member("budi")
	if err != nil || len(m.Teams) != 0 {
		t.Fatalf("cleared: %v %v", m.Teams, err)
	}
	if out := w.ok("team", "list"); !strings.Contains(out, "payments: Payment gateway and invoices (no members yet)") {
		t.Fatalf("%s", out)
	}

	w.fail("team", "set", "--id", "x")
	w.fail("team", "set", "--about", "y")
}

func TestTeamsParseAndOldFilesStillLoad(t *testing.T) {
	base := "version: 4\nname: shop\npurpose: Sell\nrepositories: {}\nenvironments:\n  production: {}\n"
	if _, err := ws.ParseConfig([]byte(base)); err != nil {
		t.Fatalf("no teams: %v", err)
	}
	c, err := ws.ParseConfig([]byte(base + "teams:\n  payments:\n    about: Payments\n  ops: {}\n"))
	if err != nil {
		t.Fatalf("teams: %v", err)
	}
	if c.Teams["payments"].About != "Payments" {
		t.Fatalf("%+v", c.Teams)
	}
	if _, ok := c.Teams["ops"]; !ok {
		t.Fatalf("%+v", c.Teams)
	}
	if _, err := ws.ParseConfig([]byte(base + "teams:\n  payments:\n    owner: x\n")); err == nil {
		t.Fatal("unknown team field should be refused")
	}
}
