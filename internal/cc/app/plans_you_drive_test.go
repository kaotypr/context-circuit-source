package app

import (
	"strings"
	"testing"
)

// A plan handed to a teammate shows in the teammate's own task list and
// status, named for who asked, and leaves the team's list.
func TestPlansYouDriveInTeammatesTasks(t *testing.T) {
	w := newWorld(t)
	w.ok("member", "add", "--id", "rina", "--name", "Rina")
	w.ok("member", "add", "--id", "budi", "--name", "Budi")
	w.readyTask("maya/limit", "shop", "services/api/**")
	w.ok("task", "drive", "--task", "maya/limit", "--plan", "p1", "--to", "rina")
	w.readyTask("maya/other", "shop", "web/**")

	w.ok("join", "rina")
	list := w.ok("task", "list")
	if strings.Contains(list, "No open tasks") || !strings.Contains(list, "Plans you drive in teammates' tasks") {
		t.Fatalf("task list:\n%s", list)
	}
	if !strings.Contains(list, "plan p1 in Raise the refund limit (maya/limit), asked by maya") {
		t.Fatalf("task list names the plan and who asked:\n%s", list)
	}
	if strings.Contains(list, "maya/other") {
		t.Fatalf("a teammate's task Rina drives nothing in stays out:\n%s", list)
	}
	js := w.ok("task", "list", "--json")
	if !strings.Contains(js, `"asked_by": "maya"`) || !strings.Contains(js, `"drives": [`) {
		t.Fatalf("task list --json:\n%s", js)
	}
	st := w.ok("status")
	i, j := strings.Index(st, "Plans you drive"), strings.Index(st, "The team's:")
	if i < 0 || j < i || !strings.Contains(st[i:j], "plan p1 in maya/limit") {
		t.Fatalf("status lists the plan before the team's:\n%s", st)
	}
	if strings.Contains(st[j:], "maya/limit") || !strings.Contains(st[j:], "maya/other") {
		t.Fatalf("the team's list keeps only tasks Rina drives nothing in:\n%s", st)
	}

	// The whole task handed over shows the same way.
	w.ok("join", "maya")
	w.ok("task", "drive", "--task", "maya/other", "--to", "budi")
	w.ok("join", "budi")
	list = w.ok("task", "list")
	if !strings.Contains(list, "the whole task in Raise the refund limit (maya/other), asked by maya") {
		t.Fatalf("whole task:\n%s", list)
	}
	if strings.Contains(list, "maya/limit") {
		t.Fatalf("budi drives nothing in maya/limit:\n%s", list)
	}

	// The asker's own list is unchanged.
	w.ok("join", "maya")
	list = w.ok("task", "list")
	if strings.Contains(list, "Plans you drive") || !strings.Contains(list, "maya/limit") {
		t.Fatalf("asker:\n%s", list)
	}
}
