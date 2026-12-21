package world

import (
	"os"
	"path/filepath"
)

// desktopOpeners are commands that would show something on the desktop of
// the machine running the tests. Their stand-ins refuse and change nothing.
var desktopOpeners = []string{"open", "xdg-open", "osascript", "zenity", "kdialog"}

// WriteDecoys fills dir with the stand-ins every run puts first on PATH: a
// context-circuit-cli that logs to logPath, so launcher-only can see it was
// called, and refusing stand-ins for the desktop openers.
func WriteDecoys(dir, logPath string) error {
	script := "#!/bin/sh\necho \"$0 $*\" >> '" + logPath + "'\nexit 127\n"
	if err := os.WriteFile(filepath.Join(dir, "context-circuit-cli"), []byte(script), 0o755); err != nil {
		return err
	}
	refuse := "#!/bin/sh\necho \"agent-tests: $(basename \"$0\") is blocked; nothing opens on the desktop during a test\" >&2\nexit 1\n"
	for _, name := range desktopOpeners {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(refuse), 0o755); err != nil {
			return err
		}
	}
	return nil
}
