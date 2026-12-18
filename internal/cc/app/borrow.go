package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
	"github.com/kaotypr/context-circuit-source/internal/workspace"
)

func init() {
	register(
		command{name: "borrow add", usage: "--id ID --url URL [--branch B] [--index FILE]", summary: "read another team's knowledge repository here: record it for everyone and clone it on this machine, read-only", run: borrowAdd},
		command{name: "borrow clone", usage: "--id ID", summary: "clone a borrowed repository this machine does not have yet", run: borrowClone},
		command{name: "borrow list", summary: "borrowed repositories, and whether this machine has each", run: borrowList},
		command{name: "borrow remove", usage: "--id ID", summary: "stop borrowing; the checkout stays on disk", run: borrowRemove},
	)
}

// noPush replaces a borrowed checkout's push URL, so a push fails instead of
// changing somebody else's repository.
const noPush = "READ-ONLY-BORROWED-KNOWLEDGE"

// borrowedPath is a borrowed repository's checkout on this machine, whether or
// not it is there.
func (c *ctx) borrowedPath(id string) string {
	if lr, ok := c.w.Local.Knowledge[id]; ok && lr.Path != "" {
		if filepath.IsAbs(lr.Path) {
			return lr.Path
		}
		return c.w.Path(lr.Path)
	}
	return c.w.Path("repositories", id)
}

func borrowAdd(c *ctx, args []string) (*Result, error) {
	fs := c.flags("borrow add")
	id := fs.String("id", "", "")
	url := fs.String("url", "", "")
	branch := fs.String("branch", "", "")
	index := fs.String("index", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if *id == "" || *url == "" {
		return nil, usage("--id and --url are required")
	}
	if err := ws.ValidID("knowledge repository", *id); err != nil {
		return nil, err
	}
	if _, ok := c.w.Config.Repositories[*id]; ok {
		return nil, fmt.Errorf("%s already names a repository where work happens; give the borrowed one another ID", *id)
	}
	if _, ok := c.w.Config.Knowledge[*id]; ok {
		return nil, fmt.Errorf("%s is already borrowed; borrow clone gets it on this machine", *id)
	}
	if *index != "" && !filepath.IsLocal(filepath.FromSlash(*index)) {
		return nil, fmt.Errorf("name the index as a file inside the borrowed repository: %s", *index)
	}
	dir, err := cloneBorrowed(c, *id, *url, *branch)
	if err != nil {
		return nil, err
	}
	if *branch == "" {
		if *branch = gitx.CurrentBranch(dir); *branch == "" {
			return nil, errors.New("name the branch to read with --branch; the repository has no default one")
		}
	}
	if *index == "" {
		*index = workspace.BorrowedIndex(dir)
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if c.w.Config.Knowledge == nil {
		c.w.Config.Knowledge = map[string]ws.KnowledgeRepository{}
	}
	c.w.Config.Knowledge[*id] = ws.KnowledgeRepository{URL: *url, DefaultBranch: *branch, Index: *index}
	if err := c.w.SaveConfig(); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("Borrowing %s, branch %s, at %s. It is read-only: ask searches it, sync keeps it current, and nothing from it is copied into this workspace's notes.", *id, *branch, rel(c, dir))
	save(c, r, "workspace.yaml", "borrow: add "+*id, []string{"workspace.yaml"})
	return r, nil
}

// cloneBorrowed clones into repositories/<id>, beside the working ones, which
// Git ignores here. Its push URL is turned off.
func cloneBorrowed(c *ctx, id, url, branch string) (string, error) {
	if err := workspace.CheckRemote(url); err != nil {
		return "", err
	}
	dir := c.borrowedPath(id)
	if _, err := os.Lstat(dir); err == nil {
		if gitx.IsRepo(dir) && gitx.RemoteURL(dir) == url {
			return dir, readOnly(dir)
		}
		return "", fmt.Errorf("%s already exists and is not a checkout of %s; move it aside first", rel(c, dir), url)
	}
	args := []string{"clone", "--quiet"}
	if branch != "" {
		args = append(args, "--branch", branch)
	}
	if _, err := gitx.Run(c.w.Root, append(args, "--", url, dir)...); err != nil {
		return "", err
	}
	return dir, readOnly(dir)
}

func readOnly(dir string) error {
	if !gitx.HasOrigin(dir) {
		return nil
	}
	_, err := gitx.Run(dir, "remote", "set-url", "--push", "origin", noPush)
	return err
}

func borrowClone(c *ctx, args []string) (*Result, error) {
	fs := c.flags("borrow clone")
	id := fs.String("id", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	k, ok := c.w.Config.Knowledge[*id]
	if !ok {
		return nil, fmt.Errorf("this workspace borrows no %q; borrow list names what it does", *id)
	}
	if k.URL == "" {
		return nil, fmt.Errorf("%s has no URL to clone from", *id)
	}
	dir, err := cloneBorrowed(c, *id, k.URL, k.DefaultBranch)
	if err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("%s is at %s, read-only.", *id, rel(c, dir))
	return r, nil
}

func borrowList(c *ctx, args []string) (*Result, error) {
	if err := parse(c.flags("borrow list"), args); err != nil {
		return nil, err
	}
	type row struct {
		ws.KnowledgeRepository
		Path string `json:"path,omitempty"`
	}
	rows := map[string]row{}
	r := &Result{Data: rows}
	for _, id := range keys(c.w.Config.Knowledge) {
		k := c.w.Config.Knowledge[id]
		at := ""
		if dir := c.borrowedPath(id); gitx.IsRepo(dir) {
			at = dir
		}
		rows[id] = row{k, at}
		where := "not on this machine; borrow clone --id " + id + " gets it"
		if at != "" {
			where = rel(c, at)
		}
		line := fmt.Sprintf("%s: branch %s (%s)", id, k.DefaultBranch, where)
		if k.Index != "" {
			line += ", index " + k.Index
		}
		r.Say("%s", line)
	}
	if len(rows) == 0 {
		r.Say("This workspace borrows no knowledge.")
	}
	return r, nil
}

func borrowRemove(c *ctx, args []string) (*Result, error) {
	fs := c.flags("borrow remove")
	id := fs.String("id", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	if _, ok := c.w.Config.Knowledge[*id]; !ok {
		return nil, fmt.Errorf("this workspace borrows no %q", *id)
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	dir := c.borrowedPath(*id)
	delete(c.w.Config.Knowledge, *id)
	if err := c.w.SaveConfig(); err != nil {
		return nil, err
	}
	if _, ok := c.w.Local.Knowledge[*id]; ok {
		delete(c.w.Local.Knowledge, *id)
		if err := c.w.Local.Save(); err != nil {
			return nil, err
		}
	}
	r := &Result{}
	r.Say("%s is no longer borrowed.", *id)
	if gitx.IsRepo(dir) {
		r.Say("Its checkout is left at %s; delete the folder if nobody needs it.", rel(c, dir))
	}
	save(c, r, "workspace.yaml", "borrow: remove "+*id, []string{"workspace.yaml"})
	return r, nil
}
