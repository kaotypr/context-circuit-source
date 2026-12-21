package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A before script runs outside the lock so that it may use the CLI. What it
// records in the task stays once the command writes the task's log.
func TestWhatABeforeScriptRecordsStays(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	w := newWorld(t)
	logPath := filepath.Join(w.ws, "tasks", "maya", "limit", "log.md")
	m := "id: note\nmembers: default-on\nhooks:\n"
	files := map[string]string{}
	for _, at := range []string{"before land", "before close"} {
		f := strings.ReplaceAll(at, " ", "-") + ".sh"
		m += "  - at: " + at + "\n    script:\n      run: [./" + f + "]\n      on_failure: stop\n"
		// What task decide would write: one more line in the log.
		files[f] = "#!/bin/sh\ncat >/dev/null\nn=$(grep -c 'recorded by the script' '" + logPath + "')\necho \"- recorded by the script at " + at + " $n\" >> '" + logPath + "'\nprintf '{\"status\":\"ok\"}\\n'\n"
	}
	w.extension("note", m, files)
	w.ok("extension", "allow", "--id", "note")
	w.ok("env", "add", "staging", "--branch", "staging")
	wt := w.readyTask("maya/limit", "shop", "services/api/**")
	branch := branchOf(t, wt)
	w.commit(wt, "maya/limit", "services/api/limit.txt", "5M\n")
	w.ok("task", "report", "--task", "maya/limit", "--state", "ready", "--text", "done")
	w.ok("task", "deliver", "--task", "maya/limit", "--env", "staging")
	w.merge(branch, "staging", "merge")
	w.fetchRepo()

	logHas := func(want string) {
		t.Helper()
		b, _ := os.ReadFile(logPath)
		if !strings.Contains(string(b), want) {
			t.Fatalf("log.md lost %q:\n%s", want, b)
		}
	}
	w.ok("task", "land", "--task", "maya/limit", "--env", "staging")
	logHas("recorded by the script at before land 0")
	logHas("landed in staging")

	w.ok("task", "deliver", "--task", "maya/limit", "--env", "production")
	w.merge(branch, "main", "merge")
	w.fetchRepo()
	w.ok("task", "fold", "--task", "maya/limit")
	logHas("recorded by the script at before land 1")
	logHas("folded into")

	w.ok("task", "close", "--task", "maya/limit")
	logHas("recorded by the script at before close 2")
	b, _ := os.ReadFile(logPath)
	if !strings.Contains(string(b), "closed") {
		t.Fatalf("close was not recorded:\n%s", b)
	}
}
