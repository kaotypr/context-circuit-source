package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kaotypr/context-circuit-source/internal/cc/app"
)

// A workspace on 2.6 keeps its own commands under a 3.x CLI; moving it to 3.0
// and everything in a v3 workspace is v3's.
func TestWhichCommandsRun26(t *testing.T) {
	dir := t.TempDir()
	write := func(schema string) {
		if err := os.WriteFile(filepath.Join(dir, "workspace.yaml"), []byte("version: "+schema+"\nname: x\npurpose: y\nrepositories: {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		schema string
		args   []string
		want   bool
	}{
		{"3", []string{"status"}, true},
		{"3", []string{"record", "list"}, true},
		{"3", []string{"migrate"}, false},
		{"3", []string{"upgrade", "--confirm"}, false},
		{"3", []string{"version"}, false},
		{"3", nil, false},
		{"4", []string{"status"}, false},
		{"4", []string{"record", "list"}, false},
	} {
		write(tc.schema)
		args := tc.args
		if args != nil {
			args = append([]string{"--workspace", dir}, args...)
		}
		if got := app.For26(args); got != tc.want {
			t.Errorf("schema %s %v: %v", tc.schema, tc.args, got)
		}
	}
}
