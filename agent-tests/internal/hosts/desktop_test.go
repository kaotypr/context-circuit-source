package hosts

import (
	"path/filepath"
	"testing"
)

// No host may open a password window or a browser on the machine running
// the tests, whatever the caller's environment says.
func TestEveryHostRunsOffTheDesktop(t *testing.T) {
	for _, name := range []string{"claude", "codex", "cursor", "antigravity"} {
		h, err := ForName(name)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		in := LaunchInput{
			Prompt: "hi", Workspace: filepath.Join(root, "ws"), RunRoot: root, DecoyDir: filepath.Join(root, "decoy"),
			SessionID: "00000000-0000-4000-8000-000000000000",
			Cfg:       HostConfig{Name: name, Command: name, Model: "m"},
			Caller:    map[string]string{"PATH": "/usr/bin", "SSH_CONNECTION": "", "BROWSER": "firefox", "DISPLAY": ":0"},
		}
		l, err := h.Build(in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := envMap(t, l.Env)
		for k, v := range NoDesktop {
			if got[k] != v {
				t.Fatalf("%s: %s = %q, want %q", name, k, got[k], v)
			}
		}
		if _, ok := got["DISPLAY"]; ok {
			t.Fatalf("%s: DISPLAY passed through", name)
		}
	}
}
