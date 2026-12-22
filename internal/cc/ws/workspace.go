package ws

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/gofrs/flock"
)

// Workspace is an opened v3 workspace.
type Workspace struct {
	Root   string
	Config *Config
	Local  *Local
	// Now is the clock; tests replace it.
	Now func() time.Time
}

// Find walks up from dir to the folder holding workspace.yaml.
func Find(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "workspace.yaml")); err == nil {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("no workspace.yaml in %s or any folder above it", abs)
		}
	}
}

// Open reads the workspace at root.
func Open(root string) (*Workspace, error) {
	cfg, err := ReadConfig(root)
	if err != nil {
		return nil, err
	}
	local, err := ReadLocal(root)
	if err != nil {
		return nil, err
	}
	return &Workspace{Root: root, Config: cfg, Local: local, Now: time.Now}, nil
}

// Path joins a workspace-relative path.
func (w *Workspace) Path(rel ...string) string {
	return filepath.Join(append([]string{w.Root}, rel...)...)
}

// SaveConfig writes workspace.yaml.
func (w *Workspace) SaveConfig() error {
	data, err := w.Config.Marshal()
	if err != nil {
		return err
	}
	return WriteFile(w.Path("workspace.yaml"), data)
}

// Lock takes the workspace lock that serializes two sessions in one checkout.
func (w *Workspace) Lock() (func(), error) {
	if err := os.MkdirAll(w.Path(".local"), 0o755); err != nil {
		return nil, err
	}
	l := flock.New(w.Path(".local", "workspace.lock"))
	deadline := time.Now().Add(20 * time.Second)
	for {
		ok, err := l.TryLock()
		if err != nil {
			return nil, err
		}
		if ok {
			return func() { _ = l.Unlock() }, nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New("another session holds the workspace lock; try again in a moment")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// WriteFile writes atomically, creating parent folders.
func WriteFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Member is members/<id>.yaml.
type Member struct {
	ID       string   `yaml:"-" json:"id"`
	Name     string   `yaml:"name" json:"name"`
	Language string   `yaml:"language,omitempty" json:"language,omitempty"`
	Tone     string   `yaml:"tone,omitempty" json:"tone,omitempty"`
	Roles    []string `yaml:"roles,omitempty" json:"roles,omitempty"`
	// Teams name the teams this member works in, for example payments. They
	// are context for the agent only and never grant or block anything.
	Teams []string `yaml:"teams,omitempty" json:"teams,omitempty"`
	// PlanReview is plan (review plans before execution) or execute (plan
	// and execute in one go). Empty follows the tone: non-technical means
	// execute, any other means plan.
	PlanReview string `yaml:"plan_review,omitempty" json:"plan_review,omitempty"`
	// Save is the standing consent to commit and push this member's task
	// folders, difference files, member file and requested settings and notes
	// to the workspace main branch. nil means not asked yet.
	Save *bool `yaml:"save,omitempty" json:"save,omitempty"`
	// Logins are the member's own forge logins, read from gh or glab at join.
	Logins map[string]string `yaml:"logins,omitempty" json:"logins,omitempty"`
	// OldVaultKey is the public key 3.0.0-rc.1 kept for its test-secret
	// vault, which Context Circuit no longer has. It is read so such a member
	// file still opens, and check names it for removal.
	OldVaultKey string `yaml:"vault_key,omitempty" json:"-"`
}

// NonTechnical reports the non-technical tone preset.
func (m Member) NonTechnical() bool { return m.Tone == "non-technical" }

// Maintainer reports the maintainer role.
func (m Member) Maintainer() bool {
	for _, r := range m.Roles {
		if r == "maintainer" {
			return true
		}
	}
	return false
}

// DefaultProceed is the plan_review choice offered first.
func (m Member) DefaultProceed() string {
	switch m.PlanReview {
	case "plan", "execute":
		return m.PlanReview
	}
	if m.NonTechnical() {
		return "execute"
	}
	return "plan"
}

// Members reads every member file.
func (w *Workspace) Members() (map[string]Member, error) {
	dir := w.Path("members")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]Member{}, nil
	}
	if err != nil {
		return nil, err
	}
	res := map[string]Member{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".yaml") {
			continue
		}
		id := strings.TrimSuffix(name, ".yaml")
		m, err := w.Member(id)
		if err != nil {
			return nil, err
		}
		res[id] = m
	}
	return res, nil
}

// Member reads one member file.
func (w *Workspace) Member(id string) (Member, error) {
	data, err := os.ReadFile(w.Path("members", id+".yaml"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Member{}, fmt.Errorf("no member %q; members/%s.yaml does not exist", id, id)
		}
		return Member{}, err
	}
	var m Member
	if err := yaml.NewDecoder(bytes.NewReader(data), yaml.DisallowUnknownField()).Decode(&m); err != nil {
		return Member{}, fmt.Errorf("members/%s.yaml: %w", id, err)
	}
	m.ID = id
	return m, nil
}

// SaveMember writes members/<id>.yaml.
func (w *Workspace) SaveMember(m Member) error {
	if err := ValidID("member", m.ID); err != nil {
		return err
	}
	data, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	return WriteFile(w.Path("members", m.ID+".yaml"), data)
}

// Active returns the active member on this machine.
func (w *Workspace) Active() (Member, error) {
	if w.Local.Member == "" {
		return Member{}, errors.New("no active member on this machine; run join with your member name")
	}
	return w.Member(w.Local.Member)
}

// MayRelease reports whether a member may ask for a production delivery.
func (w *Workspace) MayRelease(m Member) bool {
	list := w.Config.ReleaseToProduction
	if len(list) == 0 {
		return m.Maintainer()
	}
	for _, entry := range list {
		if role, ok := strings.CutPrefix(entry, "role:"); ok {
			for _, r := range m.Roles {
				if r == role {
					return true
				}
			}
			continue
		}
		if entry == m.ID {
			return true
		}
	}
	return false
}

// ReleaseList names who may release, for messages.
func (w *Workspace) ReleaseList() string {
	if len(w.Config.ReleaseToProduction) == 0 {
		return "the maintainers"
	}
	return strings.Join(w.Config.ReleaseToProduction, ", ")
}

// MemberByLogin finds a member by a forge login.
func (w *Workspace) MemberByLogin(login string) (Member, bool) {
	ms, _ := w.Members()
	ids := make([]string, 0, len(ms))
	for id := range ms {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		for _, l := range ms[id].Logins {
			if strings.EqualFold(l, login) {
				return ms[id], true
			}
		}
	}
	return Member{}, false
}

// Local is .local/local.yaml: this machine's state, never committed.
type Local struct {
	Member       string               `yaml:"member,omitempty" json:"member,omitempty"`
	Repositories map[string]LocalRepo `yaml:"repositories,omitempty" json:"repositories,omitempty"`
	Knowledge    map[string]LocalRepo `yaml:"knowledge,omitempty" json:"knowledge,omitempty"`
	Roles        map[string]any       `yaml:"roles,omitempty" json:"roles,omitempty"`
	Allowed      map[string]string    `yaml:"allowed_extensions,omitempty" json:"allowed_extensions,omitempty"`
	Extra        map[string]any       `yaml:",inline" json:"-"`
	root         string
}

// LocalRepo is a checkout on this machine.
type LocalRepo struct {
	Path string `yaml:"path" json:"path"`
}

// ReadLocal reads .local/local.yaml, empty when absent.
func ReadLocal(root string) (*Local, error) {
	l := &Local{root: root}
	data, err := os.ReadFile(filepath.Join(root, ".local", "local.yaml"))
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(data, l); err != nil {
		return nil, fmt.Errorf(".local/local.yaml: %w", err)
	}
	l.root = root
	return l, nil
}

// Save writes .local/local.yaml.
func (l *Local) Save() error {
	data, err := yaml.Marshal(l)
	if err != nil {
		return err
	}
	return WriteFile(filepath.Join(l.root, ".local", "local.yaml"), data)
}

// RepoPath is the checkout of a repository on this machine, or "".
func (w *Workspace) RepoPath(id string) string {
	if r, ok := w.Local.Repositories[id]; ok && r.Path != "" {
		if filepath.IsAbs(r.Path) {
			return r.Path
		}
		return w.Path(r.Path)
	}
	p := w.Path("repositories", id)
	if st, err := os.Stat(p); err == nil && st.IsDir() {
		return p
	}
	return ""
}
