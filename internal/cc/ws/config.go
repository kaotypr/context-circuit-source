// Package ws holds the v3 workspace on disk: workspace.yaml at schema 4, the
// member files, the machine-local .local/ folder and the task folders. It
// writes records deterministically and never calls a model.
package ws

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"
)

// Schema is the workspace.yaml version this CLI reads and writes.
const Schema = 4

// Production is the one environment every workspace has. It cannot be renamed.
const Production = "production"

// Config is workspace.yaml at schema 4.
type Config struct {
	Version  int    `yaml:"version" json:"version"`
	Name     string `yaml:"name" json:"name"`
	Purpose  string `yaml:"purpose" json:"purpose"`
	Template string `yaml:"template,omitempty" json:"template,omitempty"`
	// WorkspaceRepository is the Git repository holding this workspace.
	WorkspaceRepository *RepoRemote                    `yaml:"workspace_repository,omitempty" json:"workspace_repository,omitempty"`
	Repositories        map[string]Repository          `yaml:"repositories" json:"repositories"`
	Relationships       []Relationship                 `yaml:"relationships,omitempty" json:"relationships,omitempty"`
	Knowledge           map[string]KnowledgeRepository `yaml:"knowledge_repositories,omitempty" json:"knowledge_repositories,omitempty"`
	// Environments are ordered as written; production is always present.
	Environments yaml.MapSlice `yaml:"environments" json:"-"`
	// ReleaseToProduction lists members or roles (role:NAME) who may ask for
	// a production delivery. Empty means the maintainers.
	ReleaseToProduction []string `yaml:"release_to_production,omitempty" json:"release_to_production,omitempty"`
	// SizeLimit changes when the agent suggests plan only.
	SizeLimit *SizeLimit `yaml:"size_limit,omitempty" json:"size_limit,omitempty"`
	// PlanApproval required makes each plan wait for its own approval before
	// it starts. Default: the intent's approval is enough.
	PlanApproval string `yaml:"plan_approval,omitempty" json:"plan_approval,omitempty"`
	// FixRounds lowers the number of fix rounds on one failing check.
	FixRounds int `yaml:"fix_rounds,omitempty" json:"fix_rounds,omitempty"`
	// KeepWork local keeps task commits on this machine until delivery.
	KeepWork string `yaml:"keep_work,omitempty" json:"keep_work,omitempty"`
	// CLIRegistry names where this workspace's CLI releases are published,
	// carried over unchanged from schema 3.
	CLIRegistry map[string]string `yaml:"cli_registry,omitempty" json:"cli_registry,omitempty"`
	// ProductionKnowledge request makes the fold arrive as a workspace request.
	ProductionKnowledge string `yaml:"production_knowledge,omitempty" json:"production_knowledge,omitempty"`
	// Teams describe the teams members name in their member files. A team
	// needs no entry here; it is context for the agent and never a gate.
	Teams map[string]Team `yaml:"teams,omitempty" json:"teams,omitempty"`

	envs []Environment `yaml:"-"`
}

// RepoRemote is where a shared repository lives.
type RepoRemote struct {
	URL           string `yaml:"url,omitempty" json:"url,omitempty"`
	DefaultBranch string `yaml:"default_branch,omitempty" json:"default_branch,omitempty"`
}

// Repository is a code repository the workspace works in.
type Repository struct {
	URL           string `yaml:"url,omitempty" json:"url,omitempty"`
	DefaultBranch string `yaml:"default_branch" json:"default_branch"`
	// Forge is github or gitlab; worked out from the URL when empty.
	Forge string `yaml:"forge,omitempty" json:"forge,omitempty"`
	// Start is the branch work starts from. Default: the production branch.
	Start    string             `yaml:"start,omitempty" json:"start,omitempty"`
	Services map[string]Service `yaml:"services,omitempty" json:"services,omitempty"`
}

// Service is one deployable part of a repository with its own branches.
type Service struct {
	Path  string `yaml:"path" json:"path"`
	Start string `yaml:"start,omitempty" json:"start,omitempty"`
	// Environments overrides branch, release and deploy per environment.
	Environments map[string]Target `yaml:"environments,omitempty" json:"environments,omitempty"`
}

// Target is how one environment is reached in one repository or service.
type Target struct {
	Branch  string `yaml:"branch,omitempty" json:"branch,omitempty"`
	Release string `yaml:"release,omitempty" json:"release,omitempty"`
	Deploy  string `yaml:"deploy,omitempty" json:"deploy,omitempty"`
	// Exclude leaves this repository or service out of the environment.
	Exclude bool `yaml:"exclude,omitempty" json:"exclude,omitempty"`
}

// Relationship says how two repositories relate.
type Relationship struct {
	From        string `yaml:"from" json:"from"`
	To          string `yaml:"to" json:"to"`
	Description string `yaml:"description" json:"description"`
}

// KnowledgeRepository is borrowed, read-only knowledge.
type KnowledgeRepository struct {
	URL           string `yaml:"url,omitempty" json:"url,omitempty"`
	DefaultBranch string `yaml:"default_branch" json:"default_branch"`
	Index         string `yaml:"index,omitempty" json:"index,omitempty"`
}

// Team is one team that works in the workspace.
type Team struct {
	// About says what the team owns or works on.
	About string `yaml:"about,omitempty" json:"about,omitempty"`
}

// CleanTeams trims team names, drops empty ones and duplicates, keeping order.
func CleanTeams(in []string) []string {
	var res []string
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		res = append(res, t)
	}
	return res
}

// SizeLimit is when plan only is suggested.
type SizeLimit struct {
	Repositories int `yaml:"repositories,omitempty" json:"repositories,omitempty"`
}

// Environment is one declared environment.
type Environment struct {
	Name     string            `yaml:"-" json:"name"`
	Branch   string            `yaml:"branch,omitempty" json:"branch,omitempty"`
	Branches map[string]string `yaml:"branches,omitempty" json:"branches,omitempty"`
	Release  string            `yaml:"release,omitempty" json:"release,omitempty"`
	Deploy   string            `yaml:"deploy,omitempty" json:"deploy,omitempty"`
	// Deploys names the deploy job per repository where it differs.
	Deploys  map[string]string `yaml:"deploys,omitempty" json:"deploys,omitempty"`
	Merge    string            `yaml:"merge,omitempty" json:"merge,omitempty"`
	After    string            `yaml:"after,omitempty" json:"after,omitempty"`
	Try      string            `yaml:"try,omitempty" json:"try,omitempty"`
	Accounts string            `yaml:"accounts,omitempty" json:"accounts,omitempty"`
	// Exclude lists repositories (or repo/service) that cannot reach here.
	Exclude []string `yaml:"exclude,omitempty" json:"exclude,omitempty"`
	// Vault declares the test secrets this environment needs. Only names,
	// kinds and purposes live here; the values live encrypted in
	// vault/<env>.age.
	Vault map[string]VaultEntry `yaml:"vault,omitempty" json:"vault,omitempty"`
	// Reveal allow is the standing consent for the agent to read a vault
	// value itself (to type a password into a browser). Absent means never.
	Reveal string `yaml:"reveal,omitempty" json:"reveal,omitempty"`
}

// VaultEntry is one declared test secret.
type VaultEntry struct {
	// Kind is login (user, password, optional totp), token or value.
	Kind string `yaml:"kind" json:"kind"`
	// For says what the account or secret is for.
	For string `yaml:"for,omitempty" json:"for,omitempty"`
}

// VaultFields are the fields each kind of entry holds; the first is required
// and the ones after it are optional only for login's totp.
var VaultFields = map[string][]string{
	"login": {"user", "password", "totp"},
	"token": {"token"},
	"value": {"value"},
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)

// ValidID checks a member, repository, environment or slug name.
func ValidID(kind, v string) error {
	if !idPattern.MatchString(v) || len(v) > 64 {
		return fmt.Errorf("%s %q: use lowercase letters, digits and single hyphens, up to 64 characters", kind, v)
	}
	return nil
}

// ParseConfig decodes and validates workspace.yaml.
func ParseConfig(data []byte) (*Config, error) {
	var probe struct {
		Version int `yaml:"version"`
	}
	if err := yaml.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("workspace.yaml: %w", err)
	}
	if probe.Version != Schema {
		if probe.Version > 0 && probe.Version < Schema {
			return nil, &OldSchemaError{Version: probe.Version}
		}
		return nil, fmt.Errorf("workspace.yaml has schema %d; this CLI reads schema %d", probe.Version, Schema)
	}
	var c Config
	if err := yaml.NewDecoder(bytes.NewReader(data), yaml.DisallowUnknownField()).Decode(&c); err != nil {
		return nil, fmt.Errorf("workspace.yaml: %w", err)
	}
	if err := c.load(); err != nil {
		return nil, err
	}
	return &c, nil
}

// OldSchemaError is a 2.x workspace that needs cc migrate.
type OldSchemaError struct{ Version int }

func (e *OldSchemaError) Error() string {
	return fmt.Sprintf("workspace.yaml is schema %d (Context Circuit 2.x); run migrate to move it to schema %d", e.Version, Schema)
}

func (c *Config) load() error {
	if c.Repositories == nil {
		c.Repositories = map[string]Repository{}
	}
	c.envs = nil
	seen := map[string]bool{}
	for _, item := range c.Environments {
		name, ok := item.Key.(string)
		if !ok {
			return errors.New("workspace.yaml: environment names must be text")
		}
		if seen[name] {
			return fmt.Errorf("workspace.yaml: environment %q is declared twice", name)
		}
		seen[name] = true
		raw, err := yaml.Marshal(item.Value)
		if err != nil {
			return err
		}
		var e Environment
		if item.Value != nil {
			if err := yaml.NewDecoder(bytes.NewReader(raw), yaml.DisallowUnknownField()).Decode(&e); err != nil {
				return fmt.Errorf("workspace.yaml: environment %s: %w", name, err)
			}
		}
		e.Name = name
		c.envs = append(c.envs, e)
	}
	return nil
}

// sync writes the typed environments back into the ordered map.
func (c *Config) sync() {
	var ms yaml.MapSlice
	for _, e := range c.envs {
		ms = append(ms, yaml.MapItem{Key: e.Name, Value: e})
	}
	c.Environments = ms
}

// Envs returns the environments in declared order.
func (c *Config) Envs() []Environment { return slices.Clone(c.envs) }

// Env returns one environment.
func (c *Config) Env(name string) (Environment, bool) {
	for _, e := range c.envs {
		if e.Name == name {
			return e, true
		}
	}
	return Environment{}, false
}

// SetEnv adds or replaces an environment, keeping its place.
func (c *Config) SetEnv(e Environment) {
	for i := range c.envs {
		if c.envs[i].Name == e.Name {
			c.envs[i] = e
			c.sync()
			return
		}
	}
	c.envs = append(c.envs, e)
	c.sync()
}

// RemoveEnv deletes a test environment.
func (c *Config) RemoveEnv(name string) {
	c.envs = slices.DeleteFunc(c.envs, func(e Environment) bool { return e.Name == name })
	c.sync()
}

// TestEnvs are every environment but production, in order.
func (c *Config) TestEnvs() []Environment {
	var res []Environment
	for _, e := range c.envs {
		if e.Name != Production {
			res = append(res, e)
		}
	}
	return res
}

// Marshal encodes the config.
func (c *Config) Marshal() ([]byte, error) {
	c.sync()
	return yaml.MarshalWithOptions(c, yaml.IndentSequence(true))
}

// Unit is a repository, or one service of it: the thing a branch, a request
// and a deploy belong to.
type Unit struct {
	Repo    string `json:"repo"`
	Service string `json:"service,omitempty"`
}

func (u Unit) String() string {
	if u.Service == "" {
		return u.Repo
	}
	return u.Repo + "/" + u.Service
}

// ParseUnit reads repo or repo/service.
func ParseUnit(s string) Unit {
	repo, svc, _ := strings.Cut(s, "/")
	return Unit{Repo: repo, Service: svc}
}

// Units lists every repository, or each of its services, in name order.
func (c *Config) Units() []Unit {
	var res []Unit
	for _, id := range sortedKeys(c.Repositories) {
		r := c.Repositories[id]
		if len(r.Services) == 0 {
			res = append(res, Unit{Repo: id})
			continue
		}
		for _, s := range sortedKeys(r.Services) {
			res = append(res, Unit{Repo: id, Service: s})
		}
	}
	return res
}

// Resolve returns how env is reached for a unit, and false when the unit
// cannot reach it.
func (c *Config) Resolve(env string, u Unit) (Target, bool) {
	e, ok := c.Env(env)
	if !ok {
		return Target{}, false
	}
	repo, ok := c.Repositories[u.Repo]
	if !ok {
		return Target{}, false
	}
	for _, x := range e.Exclude {
		if x == u.Repo || x == u.String() {
			return Target{}, false
		}
	}
	t := Target{Branch: e.Branch, Release: e.Release, Deploy: e.Deploy}
	if b, ok := e.Branches[u.Repo]; ok {
		t.Branch = b
	}
	if d, ok := e.Deploys[u.Repo]; ok {
		t.Deploy = d
	}
	if t.Branch == "" && env == Production {
		t.Branch = repo.DefaultBranch
	}
	if u.Service != "" {
		svc, ok := repo.Services[u.Service]
		if !ok {
			return Target{}, false
		}
		if o, ok := svc.Environments[env]; ok {
			if o.Exclude {
				return Target{}, false
			}
			if o.Branch != "" {
				t.Branch = o.Branch
			}
			if o.Release != "" {
				t.Release = o.Release
			}
			if o.Deploy != "" {
				t.Deploy = o.Deploy
			}
		}
	}
	if t.Branch == "" {
		return Target{}, false
	}
	return t, true
}

// StartBranch is where work starts for a unit: its start, else its
// production branch.
func (c *Config) StartBranch(u Unit) string {
	repo := c.Repositories[u.Repo]
	if u.Service != "" {
		if s := repo.Services[u.Service].Start; s != "" {
			return s
		}
	}
	if repo.Start != "" && u.Service == "" {
		return repo.Start
	}
	if t, ok := c.Resolve(Production, u); ok {
		return t.Branch
	}
	return repo.DefaultBranch
}

// ForgeOf names the forge for a repository: github, gitlab or "".
func (c *Config) ForgeOf(repo string) string {
	r := c.Repositories[repo]
	if r.Forge != "" {
		return r.Forge
	}
	return ForgeFromURL(r.URL)
}

// ForgeFromURL guesses github or gitlab from a remote URL.
func ForgeFromURL(u string) string {
	l := strings.ToLower(u)
	switch {
	case strings.Contains(l, "github"):
		return "github"
	case strings.Contains(l, "gitlab"):
		return "gitlab"
	}
	return ""
}

// Validate reports every problem env check refuses a file for, without
// reading Git.
func (c *Config) Validate() []string {
	var p []string
	prod, ok := c.Env(Production)
	if !ok {
		p = append(p, "workspace.yaml has no production environment")
	}
	if prod.Merge == "agent" {
		p = append(p, "production cannot set merge: agent; a person always merges production")
	}
	if prod.After != "" {
		if _, ok := c.Env(prod.After); !ok || prod.After == Production {
			p = append(p, fmt.Sprintf("production's after names %q, which is not a test environment", prod.After))
		}
	}
	for _, e := range c.envs {
		if err := ValidID("environment", e.Name); err != nil {
			p = append(p, err.Error())
		}
		if e.Name != Production && e.After != "" {
			p = append(p, fmt.Sprintf("%s sets after; only production can require a confirmation first", e.Name))
		}
		if e.Merge != "" && e.Merge != "agent" && e.Merge != "person" {
			p = append(p, fmt.Sprintf("%s: merge must be agent or person", e.Name))
		}
		if e.Name == Production && len(e.Vault) > 0 {
			p = append(p, "production cannot have a vault; test secrets belong to test environments only")
		}
		if e.Name == Production && e.Reveal != "" {
			p = append(p, "production cannot set reveal")
		}
		if e.Reveal != "" && e.Reveal != "allow" {
			p = append(p, fmt.Sprintf("%s: reveal may only be allow", e.Name))
		}
		for _, name := range sortedKeys(e.Vault) {
			if err := ValidID("vault entry", name); err != nil {
				p = append(p, fmt.Sprintf("%s: %v", e.Name, err))
			}
			if _, ok := VaultFields[e.Vault[name].Kind]; !ok {
				p = append(p, fmt.Sprintf("%s: vault entry %s: kind must be login, token or value", e.Name, name))
			}
		}
		if e.Release != "" {
			if _, err := filepath.Match(e.Release, "x"); err != nil {
				p = append(p, fmt.Sprintf("%s: release pattern %q is not a valid glob", e.Name, e.Release))
			}
		}
		for repo := range e.Branches {
			if _, ok := c.Repositories[repo]; !ok {
				p = append(p, fmt.Sprintf("%s: branches names unknown repository %q", e.Name, repo))
			}
		}
	}
	for _, id := range sortedKeys(c.Repositories) {
		if err := ValidID("repository", id); err != nil {
			p = append(p, err.Error())
		}
		r := c.Repositories[id]
		for _, sid := range sortedKeys(r.Services) {
			s := r.Services[sid]
			if s.Path == "" {
				p = append(p, fmt.Sprintf("%s/%s: a service needs a path", id, sid))
			}
			for env := range s.Environments {
				if _, ok := c.Env(env); !ok {
					p = append(p, fmt.Sprintf("%s/%s: unknown environment %q", id, sid, env))
				}
			}
		}
		for _, u := range c.unitsOf(id) {
			if _, ok := c.Resolve(Production, u); !ok {
				p = append(p, fmt.Sprintf("%s has no production branch", u))
			}
		}
	}
	if c.PlanApproval != "" && c.PlanApproval != "required" && c.PlanApproval != "optional" {
		p = append(p, "plan_approval must be required or optional")
	}
	if c.KeepWork != "" && c.KeepWork != "local" {
		p = append(p, "keep_work may only be local")
	}
	if c.ProductionKnowledge != "" && c.ProductionKnowledge != "request" && c.ProductionKnowledge != "direct" {
		p = append(p, "production_knowledge must be direct or request")
	}
	return p
}

func (c *Config) unitsOf(repo string) []Unit {
	var res []Unit
	for _, u := range c.Units() {
		if u.Repo == repo {
			res = append(res, u)
		}
	}
	return res
}

// UnitsOf lists the units of one repository.
func (c *Config) UnitsOf(repo string) []Unit { return c.unitsOf(repo) }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// SortedKeys returns a map's keys in order.
func SortedKeys[V any](m map[string]V) []string { return sortedKeys(m) }

// NewConfig is a fresh schema 4 workspace with production only.
func NewConfig(name, purpose string) *Config {
	c := &Config{Version: Schema, Name: name, Purpose: purpose, Repositories: map[string]Repository{}}
	c.SetEnv(Environment{Name: Production})
	return c
}

// ReadConfig reads root/workspace.yaml.
func ReadConfig(root string) (*Config, error) {
	data, err := os.ReadFile(filepath.Join(root, "workspace.yaml"))
	if err != nil {
		return nil, err
	}
	return ParseConfig(data)
}
