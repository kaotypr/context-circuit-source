package world

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDecoysRefuseDesktopOpeners(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	dir := t.TempDir()
	logPath := filepath.Join(dir, "decoy.log")
	if err := WriteDecoys(dir, logPath); err != nil {
		t.Fatal(err)
	}
	for _, name := range desktopOpeners {
		cmd := exec.Command(filepath.Join(dir, name), "https://example.invalid")
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "blocked") {
			t.Fatalf("%s: err %v, out %q", name, err, out)
		}
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("a desktop opener wrote the launcher log: %v", err)
	}
	_ = exec.Command(filepath.Join(dir, "context-circuit-cli"), "status").Run()
	if b, _ := os.ReadFile(logPath); !strings.Contains(string(b), "context-circuit-cli status") {
		t.Fatalf("launcher decoy did not log: %q", b)
	}
}
