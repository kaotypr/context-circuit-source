package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	assets "github.com/kaotypr/context-circuit-source"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

func init() {
	register(command{name: "template export", usage: "--path NEW_DIRECTORY", summary: "write the blank workspace files this CLI holds, for a release", run: templateExport, noWorkspace: true})
}

// templateExport writes the blank template, with this CLI's version as its
// pin. A release is assembled from it.
func templateExport(c *ctx, args []string) (*Result, error) {
	fs := c.flags("template export")
	path := fs.String("path", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *path == "" {
		return nil, usage("--path names a new or empty directory")
	}
	dir := *path
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(c.Dir, dir)
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("%s is not empty; nothing was written", dir)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	files, err := assets.V3Files(c.Version)
	if err != nil {
		return nil, err
	}
	for _, p := range keys(files) {
		if err := writeTemplateFile(dir, p, files[p]); err != nil {
			return nil, err
		}
	}
	r := &Result{Data: map[string]any{"path": dir, "files": len(files)}}
	r.Say("Wrote %d template files to %s.", len(files), dir)
	return r, nil
}

// writeTemplateFile writes one shipped file; launchers and installers stay
// runnable.
func writeTemplateFile(root, path string, body []byte) error {
	full := filepath.Join(root, filepath.FromSlash(path))
	if err := ws.WriteFile(full, body); err != nil {
		return err
	}
	if strings.HasSuffix(path, "/cli") || strings.HasSuffix(path, ".sh") {
		return os.Chmod(full, 0o755)
	}
	return nil
}
