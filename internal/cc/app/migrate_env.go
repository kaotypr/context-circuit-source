package app

import (
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

// migrateEnvUsage are the choices about environments that migrate takes, and
// upgrade in a 2.6 workspace.
const migrateEnvUsage = "[--test-env NAME[=BRANCH] ... | --production-only] [--production-branch REPO=BRANCH ...] [--context ENV] [--note PATH=ENV ...]"

// migrateChoices say which environments a 2.6 workspace had and which of them
// its notes describe. 2.6 recorded neither, so nothing here is guessed.
type migrateChoices struct {
	testEnvs, prodBranches, notes multi
	productionOnly                bool
	context                       string
}

func (o *migrateChoices) flags(fs *flag.FlagSet) {
	fs.Var(&o.testEnvs, "test-env", "")
	fs.BoolVar(&o.productionOnly, "production-only", false, "")
	fs.Var(&o.prodBranches, "production-branch", "")
	fs.StringVar(&o.context, "context", "", "")
	fs.Var(&o.notes, "note", "")
}

func (o *migrateChoices) any() bool {
	return len(o.testEnvs)+len(o.prodBranches)+len(o.notes) > 0 || o.productionOnly || o.context != ""
}

// isTestBranch reports whether a branch has a name teams give the branch of a
// test environment.
func isTestBranch(b string) bool {
	return slices.Contains([]string{"staging", "develop", "development", "dev", "uat", "qa"}, b)
}

// oldCheckouts finds a repository's checkout on this machine as 2.6 did: the
// recorded binding, else repositories/<id>. It returns "" when there is none.
func oldCheckouts(root string) func(repo string) string {
	var local struct {
		Bindings map[string]ws.LocalRepo `yaml:"bindings"`
	}
	if b, err := os.ReadFile(filepath.Join(root, "repositories.local.yaml")); err == nil {
		_ = yaml.Unmarshal(b, &local)
	}
	return func(repo string) string {
		dir := local.Bindings[repo].Path
		switch {
		case dir == "":
			dir = filepath.Join(root, "repositories", repo)
		case !filepath.IsAbs(dir):
			dir = filepath.Join(root, dir)
		}
		if !gitx.IsRepo(dir) {
			return ""
		}
		return dir
	}
}

// declareEnvs adds the chosen test environments and production branches to cfg,
// and records what still needs a person's choice.
func (m *migration) declareEnvs(cfg *ws.Config, o *migrateChoices, checkout func(string) string) error {
	if o.productionOnly && len(o.testEnvs) > 0 {
		return usage("use --test-env or --production-only, not both")
	}
	chosen, err := kv(o.prodBranches)
	if err != nil {
		return err
	}
	for _, id := range keys(chosen) {
		r, ok := cfg.Repositories[id]
		if !ok {
			return fmt.Errorf("--production-branch names unknown repository %q", id)
		}
		if dir := checkout(id); dir != "" && gitx.BranchRef(dir, chosen[id]) == "" {
			return fmt.Errorf("%s has no branch %s here or on origin", id, chosen[id])
		}
		r.DefaultBranch = chosen[id]
		cfg.Repositories[id] = r
	}
	found := map[string][]string{}
	for _, id := range keys(cfg.Repositories) {
		prod, dir := cfg.Repositories[id].DefaultBranch, checkout(id)
		if chosen[id] == "" && isTestBranch(prod) {
			m.undecided = append(m.undecided, fmt.Sprintf("%s: its default branch is %s, which reads as a test branch; name the branch that is live with --production-branch %s=%s", id, prod, id, orUnknown(liveBranch(dir))))
		}
		if dir == "" {
			continue
		}
		for _, b := range gitx.Branches(dir) {
			if isTestBranch(b) && b != prod {
				found[b] = append(found[b], id)
			}
		}
	}
	for _, v := range o.testEnvs {
		name, branch, ok := strings.Cut(v, "=")
		if !ok {
			branch = name
		}
		if err := ws.ValidID("environment", name); err != nil {
			return err
		}
		if _, dup := cfg.Env(name); dup || branch == "" {
			return usage("--test-env takes a new NAME, or NAME=BRANCH, not %q", v)
		}
		e := ws.Environment{Name: name, Branch: branch}
		var has, unread []string
		for _, id := range keys(cfg.Repositories) {
			dir := checkout(id)
			switch {
			case cfg.Repositories[id].DefaultBranch == branch:
				e.Exclude = append(e.Exclude, id)
			case dir == "":
				unread = append(unread, id)
			case gitx.BranchRef(dir, branch) == "":
				e.Exclude = append(e.Exclude, id)
			default:
				has = append(has, id)
			}
		}
		if len(has)+len(unread) == 0 {
			return fmt.Errorf("no repository has a branch %s beside its production branch, so %s would be empty", branch, name)
		}
		cfg.SetEnv(e)
		line := fmt.Sprintf("environment %s: branch %s in %s", name, branch, orNone(strings.Join(has, ", ")))
		if len(e.Exclude) > 0 {
			line += "; left out, with no such branch fetched here beside the live one (fetch it and preview again if there is one): " + strings.Join(e.Exclude, ", ")
		}
		if len(unread) > 0 {
			line += "; not cloned here, so not looked at: " + strings.Join(unread, ", ")
		}
		m.say("%s", line)
	}
	if len(o.testEnvs) == 0 && !o.productionOnly {
		names := keys(found)
		// The branch most repositories have is suggested first.
		slices.SortStableFunc(names, func(a, b string) int { return len(found[b]) - len(found[a]) })
		for _, b := range names {
			m.undecided = append(m.undecided, fmt.Sprintf("branch %s, as last fetched in %s, reads as a test environment; declare it with --test-env %s, or say there is none with --production-only", b, strings.Join(found[b], ", "), b))
			m.foundEnvs = append(m.foundEnvs, b)
		}
	}
	return nil
}

// liveBranch is the branch that looks live in a checkout, to suggest.
func liveBranch(dir string) string {
	if dir == "" {
		return ""
	}
	for _, b := range []string{"main", "master", "production"} {
		if gitx.BranchRef(dir, b) != "" {
			return b
		}
	}
	return ""
}

func orUnknown(b string) string {
	if b == "" {
		return "BRANCH"
	}
	return b
}

// placeNotes says which environment each file of context/ describes: as the
// person chose, else production. A note whose code a test environment changed
// is left undecided, because it may describe either.
func (m *migration) placeNotes(root string, files []string, cfg *ws.Config, o *migrateChoices, checkout func(string) string) (map[string]string, error) {
	known := func(env string) error {
		if _, ok := cfg.Env(env); !ok {
			return usage("%q is not an environment here; declare it with --test-env", env)
		}
		return nil
	}
	if o.context != "" {
		if err := known(o.context); err != nil {
			return nil, err
		}
	}
	chosen := map[string]string{}
	for _, v := range o.notes {
		i := strings.LastIndex(v, "=")
		if i < 1 {
			return nil, usage("use --note PATH=ENV, not %q", v)
		}
		p := path.Clean(filepath.ToSlash(v[:i]))
		p = strings.TrimPrefix(strings.TrimPrefix(p, "context/"), "knowledge/production/")
		if !slices.Contains(files, p) || !strings.HasSuffix(p, ".md") {
			return nil, fmt.Errorf("--note names %s, but there is no note context/%s", v[:i], p)
		}
		if err := known(v[i+1:]); err != nil {
			return nil, err
		}
		chosen[p] = v[i+1:]
	}
	placed := map[string]string{}
	for _, f := range files {
		placed[f] = ws.Production
		if !strings.HasSuffix(f, ".md") {
			continue
		}
		if env := chosen[f]; env != "" {
			placed[f] = env
			continue
		}
		if o.context != "" {
			placed[f] = o.context
			continue
		}
		body, err := os.ReadFile(filepath.Join(root, "context", filepath.FromSlash(f)))
		if err != nil {
			return nil, err
		}
		for _, e := range cfg.TestEnvs() {
			if s := codeOf(string(body), cfg, e.Name, checkout); len(s.only)+len(s.differs) > 0 {
				m.undecidedNotes = append(m.undecidedNotes, fmt.Sprintf("context/%s: %s", f, s.describe(e.Name)))
			}
		}
	}
	return placed, nil
}

// noteCode is how the code a note names compares between a test environment
// and production.
type noteCode struct {
	only    []string // only the test environment has it
	differs []string // both have it, and the test environment changed it
	same    int
	unread  int // no checkout or no branch to compare here
}

func (s noteCode) describe(env string) string {
	var res []string
	list := func(what string, anchors []string) {
		if n := len(anchors); n > 3 {
			anchors = append(slices.Clone(anchors[:3]), fmt.Sprintf("%d more", n-3))
		}
		if len(anchors) > 0 {
			res = append(res, what+" "+strings.Join(anchors, ", "))
		}
	}
	list("only "+env+" has", s.only)
	list(env+" changed", s.differs)
	return strings.Join(res, "; ")
}

var codeAnchor = regexp.MustCompile("([a-z][a-z0-9-]*)@([^\\s`)\\]]+)")

// codeOf compares, at the tips of both branches, every path a note anchors to
// as repo@path. A path with a placeholder or a glob names no one file and is
// passed over.
func codeOf(body string, cfg *ws.Config, env string, checkout func(string) string) noteCode {
	var s noteCode
	seen := map[string]bool{}
	for _, a := range codeAnchor.FindAllStringSubmatch(body, -1) {
		repo, p := a[1], strings.TrimRight(strings.TrimRight(a[2], ".,;:"), "/")
		anchor := repo + "@" + p
		if _, ok := cfg.Repositories[repo]; !ok || p == "" || seen[anchor] || strings.ContainsAny(p, "<>*{") {
			continue
		}
		seen[anchor] = true
		test, inTest := cfg.Resolve(env, ws.Unit{Repo: repo})
		prod, inProd := cfg.Resolve(ws.Production, ws.Unit{Repo: repo})
		if !inTest || !inProd {
			continue
		}
		dir := checkout(repo)
		if dir == "" {
			s.unread++
			continue
		}
		testRef, prodRef := gitx.BranchRef(dir, test.Branch), gitx.BranchRef(dir, prod.Branch)
		if testRef == "" || prodRef == "" {
			s.unread++
			continue
		}
		has := func(ref string) bool { return gitx.OK(dir, "cat-file", "-e", ref+":"+p) }
		switch {
		// The second comparison leaves out what only production changed.
		case gitx.OK(dir, "diff", "--quiet", prodRef, testRef, "--", ":(literal)"+p),
			gitx.OK(dir, "diff", "--quiet", prodRef+"..."+testRef, "--", ":(literal)"+p):
			if has(prodRef) {
				s.same++
			}
		case has(prodRef):
			s.differs = append(s.differs, anchor)
		default:
			s.only = append(s.only, anchor)
		}
	}
	return s
}

var noteLink = regexp.MustCompile(`(\]\(<?)([^)\s>#]+)`)

// rehome points a note's relative links at notes placed in another
// environment's folder.
func rehome(body, file string, placed map[string]string) string {
	from := path.Join("knowledge", placed[file], path.Dir(file))
	return noteLink.ReplaceAllStringFunc(body, func(s string) string {
		mm := noteLink.FindStringSubmatch(s)
		target := path.Join(path.Dir(file), mm[2])
		env, ok := placed[target]
		if !ok || env == placed[file] {
			return s
		}
		to, err := filepath.Rel(filepath.FromSlash(from), filepath.FromSlash(path.Join("knowledge", env, target)))
		if err != nil {
			return s
		}
		return mm[1] + filepath.ToSlash(to)
	})
}
