package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	assets "github.com/kaotypr/context-circuit-source"
	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
	"github.com/kaotypr/context-circuit-source/internal/cli"
)

func init() {
	register(command{name: "upgrade", usage: "[--to VERSION] [--confirm] [--author MEMBER]", summary: "preview, then make one commit on its own branch moving the workspace to this CLI's version (or --to): a 2.6 workspace is migrated, a 3.x one gets the new template files and pin", run: upgrade, noWorkspace: true})
}

// installedCLI and handOff are replaced by tests.
var installedCLI, handOff = cli.InstalledCLI, cli.HandOff

func upgrade(c *ctx, args []string) (*Result, error) {
	fs := c.flags("upgrade")
	to := fs.String("to", "", "")
	confirm := fs.Bool("confirm", false, "")
	author := fs.String("author", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	root, err := c.root()
	if err != nil {
		return nil, err
	}
	*to = strings.TrimPrefix(*to, "v")
	if *to != "" && *to != c.Version {
		return upgradeWith(c, root, *to, args)
	}
	data, err := os.ReadFile(filepath.Join(root, "workspace.yaml"))
	if err != nil {
		return nil, err
	}
	var head struct {
		Version int `yaml:"version"`
	}
	if err := yaml.Unmarshal(data, &head); err != nil {
		return nil, fmt.Errorf("workspace.yaml: %w", err)
	}
	if head.Version < ws.Schema {
		rest := []string{}
		if *confirm {
			rest = append(rest, "--confirm")
		}
		if *author != "" {
			rest = append(rest, "--author", *author)
		}
		return migrate(c, rest)
	}
	if *author != "" {
		return nil, usage("--author is for a 2.6 workspace, whose records may name none")
	}
	if err := c.open(); err != nil {
		return nil, err
	}
	defer c.close()
	return upgradeFiles(c, *confirm)
}

var upgradeTarget = regexp.MustCompile(`^3\.\d+\.\d+(-[a-z]+\.\d+)?$`)

// upgradeWith hands the upgrade to the version it moves to, because only that
// version holds its own template. A version that is not installed is named with
// the command that installs it; nothing is downloaded here.
func upgradeWith(c *ctx, root, to string, args []string) (*Result, error) {
	if !upgradeTarget.MatchString(to) {
		return nil, usage("--to takes a 3.x version, such as 3.1.0")
	}
	if cli.HandedOff() {
		return nil, fmt.Errorf("CLI %s was started for %s; the installed files do not match their version", c.Version, to)
	}
	target := installedCLI(to, c.Version)
	if target == "" {
		installer := ".context-circuit/install.sh"
		if !fileExists(filepath.Join(root, ".context-circuit", "install.sh")) {
			return nil, fmt.Errorf("CLI %s is not installed on this machine; install it first, then run upgrade with it", to)
		}
		return nil, fmt.Errorf("CLI %s is not installed on this machine; install it with sh %s --version %s (Windows: .context-circuit/install.ps1 -Version %s), using the cli_registry in workspace.yaml when it has one, then run upgrade --to %s again", to, installer, to, to, to)
	}
	call := append([]string{"--workspace", root}, "upgrade")
	if c.json {
		call = append(call, "--json")
	}
	if c.offline {
		call = append(call, "--offline")
	}
	code, err := handOff(target, append(call, args...), c.Version, c.Out, c.Env.Err)
	if err != nil {
		return nil, fmt.Errorf("CLI %s could not be started: %w; nothing was changed", to, err)
	}
	return &Result{Exit: code}, nil
}

// upgradeFiles moves a 3.x workspace to this CLI's template and pin.
func upgradeFiles(c *ctx, confirm bool) (*Result, error) {
	pin, root := c.pin(), c.w.Root
	files, err := assets.V3Files(c.Version)
	if err != nil {
		return nil, err
	}
	next := strings.TrimSpace(string(files[".context-circuit/CLI_VERSION"]))
	if next != c.Version && releasedVersion.MatchString(c.Version) {
		return nil, fmt.Errorf("this CLI reports version %s, which is not a 3.x release", c.Version)
	}
	if pin != "" && versionLess(next, pin) {
		return nil, fmt.Errorf("this workspace pins CLI %s, which is newer than %s; run upgrade with a newer CLI, as upgrade --to VERSION", pin, next)
	}
	u, err := planUpgrade(c, files)
	if err != nil {
		return nil, err
	}
	r := &Result{Data: u}
	if len(u.Write)+len(u.Remove) == 0 {
		r.Say("This workspace is already on %s.", next)
		u.sayKept(r)
		return r, nil
	}
	if pin == next {
		r.Say("The pin stays %s; %s of the template differ from it:", next, count(len(u.Write)+len(u.Remove), "file"))
	} else {
		r.Say("Upgrade from CLI %s to %s:", orNone(pin), next)
	}
	for _, p := range u.Write {
		r.Say("  write %s", p)
	}
	for _, p := range u.Remove {
		r.Say("  remove %s, which %s no longer ships", p, next)
	}
	if u.NoRecord {
		r.Say("This workspace has no record of the files it started with, so an edit of a template file cannot be told apart and is replaced. Look for yours in the commit's diff.")
	}
	u.sayKept(r)
	branch := "cc-upgrade-" + next
	isRepo := gitx.IsRepo(root)
	if !confirm {
		r.Next = &Next{Offer: "Make this one commit on its own branch, for the team to review and merge as one workspace request?",
			Options: []Option{{Label: "Yes", Covers: "upgrade --confirm: a branch " + branch + " with one commit"}, {Label: "Not now"}},
			Why:     "nothing is rewritten in place on main"}
		return r, nil
	}
	if isRepo && !gitx.Clean(root) {
		return nil, errors.New("the workspace has uncommitted changes; commit or put them aside, pull, and run upgrade again")
	}
	if isRepo && gitx.Resolve(root, "refs/heads/"+branch) != "" {
		return nil, fmt.Errorf("branch %s already exists; merge it, or delete it and run upgrade again", branch)
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if isRepo {
		if _, err := gitx.Run(root, "switch", "--quiet", "-c", branch); err != nil {
			return nil, err
		}
	}
	for _, p := range u.Write {
		if err := writeTemplateFile(root, p, u.body[p]); err != nil {
			return nil, err
		}
	}
	for _, p := range u.Remove {
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(p))); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		removeEmptyDirs(filepath.Join(root, filepath.FromSlash(filepath.ToSlash(filepath.Dir(p)))))
	}
	removeEmptyDirs(filepath.Join(root, ".cc"))
	if !isRepo {
		r.Say("Done. This folder is not a Git repository, so nothing was committed.")
		return r, nil
	}
	// The workspace was clean, so this is the upgrade and nothing else.
	if _, err := gitx.Run(root, "add", "-A"); err != nil {
		return nil, err
	}
	if _, err := gitx.Run(root, "commit", "--quiet", "--no-verify", "-m", "upgrade: move the workspace to Context Circuit "+next); err != nil {
		return nil, err
	}
	r.Say("Done: one commit on branch %s. Open a workspace request for the team to review; going back is reverting that commit.", branch)
	r.Say("After it is merged, each member's agent pulls and installs CLI %s when the launcher asks for it.", next)
	return r, nil
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// upgradePlan is what an upgrade writes, removes and leaves.
type upgradePlan struct {
	Write  []string `json:"write"`
	Remove []string `json:"remove,omitempty"`
	// Kept are shipped files this workspace edited and the new version also
	// changed, so a person has to bring the two together.
	Kept []string `json:"kept,omitempty"`
	// NoRecord is set when the workspace has no manifest to compare with.
	NoRecord bool `json:"no_record,omitempty"`
	body     map[string][]byte
}

func (u *upgradePlan) sayKept(r *Result) {
	if len(u.Kept) == 0 {
		return
	}
	r.Say("Kept as they are, because this workspace edited them and the new version changed them too:")
	for _, p := range u.Kept {
		r.Say("  %s", p)
	}
	r.Say("To bring the new text in: template export --path NEW_DIRECTORY writes the new files, then compare and edit these by hand.")
}

func planUpgrade(c *ctx, files map[string][]byte) (*upgradePlan, error) {
	root := c.w.Root
	u := &upgradePlan{Write: []string{}, body: map[string][]byte{}}
	read := func(p string) []byte {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			return nil
		}
		return b
	}
	put := func(p string, b []byte) {
		if cur := read(p); cur == nil || assets.V3Hash(cur) != assets.V3Hash(b) {
			u.Write, u.body[p] = append(u.Write, p), b
		}
	}
	old := readManifest(read(assets.V3Manifest))
	if old == nil {
		// 3.0.0-rc.1 kept its files under .cc/; what it shipped there is removed
		// below like any file a version no longer ships.
		old = readManifest(read(rc1Manifest))
	}
	now := readManifest(files[assets.V3Manifest])
	u.NoRecord = old == nil
	for p, want := range now {
		cur := read(p)
		if cur == nil {
			if _, shipped := old[p]; shipped {
				// The workspace deleted it; that is an edit too.
				if old[p] != want {
					u.Kept = append(u.Kept, p)
				}
				continue
			}
			put(p, files[p])
			continue
		}
		have := assets.V3Hash(cur)
		switch {
		case have == want:
		case u.NoRecord || have == old[p]:
			put(p, files[p])
		case old[p] == want:
			// Edited here, and the same as before in the new version.
		default:
			u.Kept = append(u.Kept, p)
		}
	}
	for p, was := range old {
		if _, still := now[p]; still {
			continue
		}
		if cur := read(p); cur != nil {
			if assets.V3Hash(cur) == was {
				u.Remove = append(u.Remove, p)
			} else {
				u.Kept = append(u.Kept, p)
			}
		}
	}
	for _, p := range []string{".context-circuit/VERSION", ".context-circuit/CLI_VERSION", assets.V3Manifest} {
		put(p, files[p])
	}
	// rc.1's version files and its record, which no manifest lists.
	for _, p := range []string{".cc/VERSION", ".cc/CLI_VERSION", rc1Manifest} {
		if read(p) != nil {
			u.Remove = append(u.Remove, p)
		}
	}
	// Files the workspace owns only gain what is missing.
	gi := read(".gitignore")
	if merged := addIgnores(gi, ignoreLines(files[".gitignore"])); !bytes.Equal(merged, gi) {
		put(".gitignore", merged)
	}
	if cur := read(".claude/settings.json"); cur == nil {
		put(".claude/settings.json", files[".claude/settings.json"])
	} else if merged, err := mergeClaudeSettings(cur, files[".claude/settings.json"]); err != nil {
		return nil, fmt.Errorf(".claude/settings.json: %w", err)
	} else if !sameJSON(cur, merged) {
		put(".claude/settings.json", merged)
	}
	// Gemini CLI's settings are the workspace's once written; only a workspace
	// without them gets the template's.
	if read(".gemini/settings.json") == nil {
		put(".gemini/settings.json", files[".gemini/settings.json"])
	}
	if cur := read(".tembiter/config.json"); cur != nil {
		out, _, err := setTembiterVersion(cur, "v"+strings.TrimSpace(string(files[".context-circuit/VERSION"])))
		if err != nil {
			return nil, fmt.Errorf(".tembiter/config.json: %w", err)
		}
		if out != nil {
			put(".tembiter/config.json", out)
		}
	}
	sort.Strings(u.Write)
	sort.Strings(u.Remove)
	sort.Strings(u.Kept)
	return u, nil
}

// rc1Manifest is where 3.0.0-rc.1 recorded the files it shipped.
const rc1Manifest = ".cc/MANIFEST"

// readManifest reads path to hash, nil when there is none.
func readManifest(b []byte) map[string]string {
	var out map[string]string
	for _, l := range strings.Split(string(b), "\n") {
		hash, p, ok := strings.Cut(strings.TrimRight(l, "\r"), "  ")
		if !ok || len(hash) != 64 || !filepath.IsLocal(filepath.FromSlash(p)) {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[p] = hash
	}
	return out
}

// addIgnores appends the lines a .gitignore lacks.
func addIgnores(cur []byte, lines []string) []byte {
	have := map[string]bool{}
	for _, l := range ignoreLines(cur) {
		have[strings.TrimPrefix(l, "/")] = true
	}
	add := ""
	for _, l := range lines {
		if !have[strings.TrimPrefix(l, "/")] {
			add += l + "\n"
		}
	}
	if add == "" {
		return cur
	}
	if len(cur) > 0 && !bytes.HasSuffix(cur, []byte("\n")) {
		add = "\n" + add
	}
	return append(append([]byte{}, cur...), add...)
}

// versionLess orders versions. alpha, beta and rc come before the release they
// lead to; any other label is a variant built on it, so it comes after.
func versionLess(a, b string) bool {
	x, y := versionKey(a), versionKey(b)
	for i := range x {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return false
}

func versionKey(v string) [5]int {
	var k [5]int
	base, label, _ := strings.Cut(v, "-")
	for i, p := range strings.SplitN(base, ".", 3) {
		k[i], _ = strconv.Atoi(p)
	}
	name, n, _ := strings.Cut(label, ".")
	rank, pre := map[string]int{"alpha": -4, "beta": -3, "rc": -2, "dev": -1}[name]
	switch {
	case pre:
		k[3] = rank
	case name != "":
		k[3] = 1
	}
	k[4], _ = strconv.Atoi(n)
	return k
}

func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
