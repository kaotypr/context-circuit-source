package world

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kaotypr/context-circuit-source/agent-tests/internal/proc"
)

// ProductV3 names the 3.0 workspace a scenario runs in.
const ProductV3 = "v3"

// LauncherV3 is the workspace launcher of a 3.0 workspace, relative to it.
const LauncherV3 = ".cc/cli"

// PinV3 reads the 3.x CLI version the checkout's 3.0 template pins.
func PinV3(checkout string) (string, error) {
	b, err := os.ReadFile(filepath.Join(checkout, "product", "v3", "CLI_VERSION"))
	if err != nil {
		return "", err
	}
	pin := strings.TrimSpace(string(b))
	if !strings.HasPrefix(pin, "3.") {
		return "", fmt.Errorf("product/v3/CLI_VERSION is %q, not a 3.x version", pin)
	}
	return pin, nil
}

// SetupV3 builds the common world as a 3.0 (schema 4) workspace: the same
// Acme workspace, api repository, invoices note and passive source as the 2.6
// world, in the 3.0 layout. Maya is the active member and shares nothing as
// she goes, so a run that saves records leaves them uncommitted rather than
// pushed; the workspace keeps task commits local (keep_work: local), so a run
// pushes nothing unless a scenario says so. Only production is declared.
func SetupV3(ctx context.Context, p SetupInput) (World, error) {
	if p.RunRoot == "" {
		return World{}, fmt.Errorf("run root is empty")
	}
	if p.CLIPath == "" {
		return World{}, fmt.Errorf("cli path is empty")
	}
	if p.FixturesDir == "" {
		if p.SrcDir == "" {
			return World{}, fmt.Errorf("fixtures directory is empty")
		}
		p.FixturesDir = filepath.Join(p.SrcDir, "agent-tests", "fixtures")
	}
	run := p.RunRoot
	ws := filepath.Join(run, "ws")
	api := filepath.Join(ws, "repositories", "api")
	decoy := filepath.Join(run, "decoy")
	decoyLog := filepath.Join(run, "decoy.log")
	w := World{
		RunRoot:  run,
		WS:       ws,
		API:      api,
		Decoy:    decoy,
		DecoyLog: decoyLog,
		Product:  ProductV3,
		Env: map[string]string{
			"CONTEXT_CIRCUIT_BIN_DIR": filepath.Join(run, "bin"),
			"RUN":                     run,
			"WS":                      ws,
			// The vault key of the world's member, inside the run root.
			"CC_VAULT_IDENTITY": filepath.Join(run, "setup-home", "vault.key"),
		},
	}
	for _, dir := range []string{
		filepath.Join(run, "bin", ".context-circuit-versions"),
		filepath.Join(run, "remotes"),
		decoy,
		filepath.Join(run, "gocache"),
		filepath.Join(run, "out"),
		filepath.Join(run, "tmp"),
		filepath.Join(run, "setup-home"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return World{}, err
		}
	}
	gitconfig := "[user]\n\tname = Agent Test\n\temail = agent-test@example.invalid\n[commit]\n\tgpgsign = false\n"
	if err := os.WriteFile(filepath.Join(run, "gitconfig"), []byte(gitconfig), 0o644); err != nil {
		return World{}, err
	}
	script := "#!/bin/sh\necho \"$0 $*\" >> '" + decoyLog + "'\nexit 127\n"
	if err := os.WriteFile(filepath.Join(decoy, "context-circuit-cli"), []byte(script), 0o755); err != nil {
		return World{}, err
	}
	base := append(envBase(p, run), "CC_VAULT_IDENTITY="+w.Env["CC_VAULT_IDENTITY"])
	dated := append(append([]string{}, base...),
		"GIT_AUTHOR_DATE="+fixtureAuthorDate,
		"GIT_COMMITTER_DATE="+fixtureCommitterDate,
	)
	cli := filepath.Join(ws, LauncherV3)
	step := func(name string, dir string, argv ...string) error {
		return runStep(ctx, name, proc.Spec{Argv: argv, Env: dated, Dir: dir})
	}
	if err := step("git init ws remote", run, "git", "init", "-q", "--bare", "-b", "main", filepath.Join(run, "remotes", "ws.git")); err != nil {
		return World{}, err
	}
	if err := step("git init workspace", run, "git", "init", "-q", "-b", "main", ws); err != nil {
		return World{}, err
	}
	if err := step("git remote workspace", run, "git", "-C", ws, "remote", "add", "origin", filepath.Join(run, "remotes", "ws.git")); err != nil {
		return World{}, err
	}
	if err := step("cli init", run, p.CLIPath, "--workspace", ws, "init", "--name", "Acme", "--purpose", "Invoicing for small businesses", "--member", "maya", "--member-name", "Maya"); err != nil {
		return World{}, err
	}
	if err := step("member share", ws, "sh", cli, "member", "share", "--no"); err != nil {
		return World{}, err
	}
	// The api repository and its bare remote.
	if err := step("git init api remote", run, "git", "init", "-q", "--bare", "-b", "main", filepath.Join(run, "remotes", "api.git")); err != nil {
		return World{}, err
	}
	if err := step("git init api", run, "git", "init", "-q", "-b", "main", api); err != nil {
		return World{}, err
	}
	if err := copyTree(filepath.Join(p.FixturesDir, "api"), api); err != nil {
		return World{}, fmt.Errorf("copy api fixture: %w", err)
	}
	for _, s := range [][]string{
		{"git add api", "git", "-C", api, "add", "-A"},
		{"git commit api", "git", "-C", api, "commit", "-qm", "feat(invoice): text summary export"},
		{"git remote api", "git", "-C", api, "remote", "add", "origin", filepath.Join(run, "remotes", "api.git")},
		{"git push api", "git", "-C", api, "push", "-q", "origin", "main"},
	} {
		if err := step(s[0], run, s[1:]...); err != nil {
			return World{}, err
		}
	}
	if err := step("repo connect", ws, "sh", cli, "repo", "connect", "--id", "api", "--path", "repositories/api", "--url", filepath.Join(run, "remotes", "api.git"), "--production-branch", "main"); err != nil {
		return World{}, err
	}
	// keep_work: local, so a run's commits stay on this machine.
	cfg := filepath.Join(ws, "workspace.yaml")
	if err := appendText(cfg, "keep_work: local\n"); err != nil {
		return World{}, err
	}
	if err := copyFile(filepath.Join(p.FixturesDir, "v3", "git-flow-api.md"), filepath.Join(ws, "knowledge", "production", "git-flow", "api.md")); err != nil {
		return World{}, fmt.Errorf("copy flow note: %w", err)
	}
	if err := copyFile(filepath.Join(p.FixturesDir, "context", "invoices.md"), filepath.Join(ws, "knowledge", "production", "invoices.md")); err != nil {
		return World{}, fmt.Errorf("copy invoices note: %w", err)
	}
	if err := copyFile(filepath.Join(p.FixturesDir, "sources", "old-brief.md"), filepath.Join(ws, "sources", "old-brief.md")); err != nil {
		return World{}, fmt.Errorf("copy old brief: %w", err)
	}
	for _, s := range [][]string{
		{"git add fixture", "git", "-C", ws, "add", "-A"},
		{"git commit fixture", "git", "-C", ws, "commit", "-qm", "knowledge: seed the production notes"},
		{"git push workspace", "git", "-C", ws, "push", "-q", "-u", "origin", "main"},
	} {
		if err := step(s[0], run, s[1:]...); err != nil {
			return World{}, err
		}
	}
	// The date variables are fixture-only. check runs without them.
	res, err := proc.Run(ctx, proc.Spec{Argv: []string{"sh", cli, "--json", "check"}, Env: base, Dir: ws})
	if err != nil {
		return World{}, fmt.Errorf("check: %w\n%s", err, res.Stderr)
	}
	if res.ExitCode != 0 {
		return World{}, fmt.Errorf("check: exit %d\n%s\n%s", res.ExitCode, res.Stdout, res.Stderr)
	}
	if err := os.WriteFile(filepath.Join(run, "out", "check-before.json"), res.Stdout, 0o644); err != nil {
		return World{}, err
	}
	return w, nil
}

func appendText(path, text string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(text)
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	return cerr
}
