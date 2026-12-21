package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Repository is the shared description of one logical repository: where it
// lives and which branch it defaults to. Where a machine keeps its checkout,
// and which branch that machine starts work from, belong to the local binding
// in repositories.local.yaml instead, because both differ per machine.
type Repository struct {
	URL           string `yaml:"url,omitempty" json:"url,omitempty"`
	DefaultBranch string `yaml:"default_branch" json:"default_branch"`
}
type Relationship struct {
	From        string `yaml:"from" json:"from"`
	To          string `yaml:"to" json:"to"`
	Description string `yaml:"description" json:"description"`
}

// WorkspaceRepository describes the Git repository carrying this workspace
// itself. It sits beside `repositories` rather than inside it because every
// consumer of that map treats an entry as somewhere work happens: a plan names
// repositories, a relationship joins two, and a worktree is cut from one. The
// workspace is none of those — a worktree of it would duplicate the records the
// CLI is reading — so it is described separately and reported separately.
// KnowledgeRepository is a repository of knowledge this workspace reads but
// does not own: an organization's knowledge center, shared by many workspaces
// and changed through its own repository. It sits beside `repositories` for the
// same reason `workspace_repository` does — every consumer of that map treats an
// entry as somewhere work happens, and a plan, a relationship, or a worktree cut
// from a knowledge repository is never what the caller meant.
//
// Index names the file that maps its contents, the way `context/INDEX.md` maps
// this workspace's own notes. It is recorded because a borrowed repository
// chooses its own entry point and nothing here may rename it.
type KnowledgeRepository struct {
	URL           string `yaml:"url,omitempty" json:"url,omitempty"`
	DefaultBranch string `yaml:"default_branch" json:"default_branch"`
	Index         string `yaml:"index,omitempty" json:"index,omitempty"`
}
type Config struct {
	Version               int                            `yaml:"version" json:"version"`
	Name                  string                         `yaml:"name" json:"name"`
	Purpose               string                         `yaml:"purpose" json:"purpose"`
	WorkspaceRepository   *Repository                    `yaml:"workspace_repository,omitempty" json:"workspace_repository,omitempty"`
	Repositories          map[string]Repository          `yaml:"repositories" json:"repositories"`
	KnowledgeRepositories map[string]KnowledgeRepository `yaml:"knowledge_repositories,omitempty" json:"knowledge_repositories,omitempty"`
	// KnowledgeReviewDays reports a note that anchors to no code and has gone
	// this long unconfirmed. It is off unless a workspace sets it, because age
	// alone is evidence of nothing: a note whose anchors nobody touched is not
	// stale however old it is, and that case is answered from the code instead.
	KnowledgeReviewDays int            `yaml:"knowledge_review_days,omitempty" json:"knowledge_review_days,omitempty"`
	Relationships       []Relationship `yaml:"relationships" json:"relationships"`
	// CLIRegistry names where this workspace's CLI releases are published. It
	// is absent in a workspace whose CLI comes from the public repository the
	// installer already defaults to. A workspace published from anywhere else
	// records it, because nothing on a developer's machine could otherwise
	// know: the publishing pipeline is told its own address by the forge
	// running it, and that knowledge reaches a workspace only if it is written
	// down here.
	CLIRegistry *CLIRegistry `yaml:"cli_registry,omitempty" json:"cli_registry,omitempty"`
}

// CLIRegistry is the release registry the cc-cli skill installs from.
type CLIRegistry struct {
	Source     string `yaml:"source" json:"source"`
	Repository string `yaml:"repository" json:"repository"`
	// API is the forge's API base. A gitlab registry needs one because a
	// self-managed instance has no address anyone could assume.
	API string `yaml:"api,omitempty" json:"api,omitempty"`
}

// Band is the member's allocation block index. Every member holds exactly one,
// and members holding distinct bands allocate from disjoint numeric ranges, so
// two clones that cannot see each other still never choose the same ID. Band 0
// is a real band like any other, covering i001-i099 and p0001-p0999, so it is
// stored as a pointer: nil is a member with no band at all, which only a roster
// written before every member needed one can hold, and setup is incomplete
// until that member is given one.
//
// Language names the language this member's intents and plans are written in,
// as a person would say it rather than as a tag, because the only reader is a
// dispatch brief quoting it into a sentence. A tag would need a table mapping
// it to a name, and that table is wrong for the first language it omits. Unset
// means English, which is what every record written before this field assumed.
//
// Tone is the register that language is written in, recorded the same way and
// for the same reason: it is quoted into the instruction that writes a record,
// never parsed. It exists because naming a language settles which words are
// used and nothing about how they are put together, and an agent composing in
// English and translating produces prose that is grammatical, stiff, and
// formal in a way nobody chose. A team says what it wants once —
// "semi-formal; keep technical terms in English" — instead of reading it back
// in every record, or picks one of the named presets in tone.go, which records
// that preset's line in this same field. Unset means the default preset,
// colleague, which the cc-writing skill applies.
//
// Roles says what a member contributes, such as maintainer or docs, so people
// reading the roster can see who works on what. It is informational and decides
// nothing: approval, allocation, deletion, and dispatch never read it, and it is
// not the subagent role a dispatch names. A role is one line of free text with no list
// of allowed values. Roles are written only at schema 3, so a CLI too old to know
// the field has already refused the workspace by its schema.
type Member struct {
	Name     string   `yaml:"name" json:"name"`
	Band     *int     `yaml:"band,omitempty" json:"band,omitempty"`
	Language string   `yaml:"language,omitempty" json:"language,omitempty"`
	Tone     string   `yaml:"tone,omitempty" json:"tone,omitempty"`
	Roles    []string `yaml:"roles,omitempty" json:"roles,omitempty"`
}
type Members struct {
	Members map[string]Member `yaml:"members" json:"members"`
}
type Identity struct {
	Member string `yaml:"member" json:"member"`
}

// Binding is this machine's checkout of a repository: its path, and the branch
// work starts from here. A binding written before the base moved here records
// no base and resolves to the shared default.
type Binding struct {
	Path       string `yaml:"path" json:"path"`
	BaseBranch string `yaml:"base_branch,omitempty" json:"base_branch,omitempty"`
}

// Workspace is this machine's binding for the workspace repository itself. It
// is separate from the map for the same reason the shared record is, and it
// carries a path because a workspace need not sit at its repository's root: a
// workspace kept in a subdirectory records the containing root as `..`.
// Knowledge holds this machine's checkout of each borrowed knowledge
// repository. A knowledge binding records a path and no base branch: work never
// starts here, so there is no branch to start it from. The tracked branch is the
// shared `default_branch`, because every member reads the same knowledge and a
// machine reading another branch of it is reading something nobody else has.
type Bindings struct {
	Workspace *Binding           `yaml:"workspace,omitempty" json:"workspace,omitempty"`
	Bindings  map[string]Binding `yaml:"bindings" json:"bindings"`
	Knowledge map[string]Binding `yaml:"knowledge,omitempty" json:"knowledge,omitempty"`
}

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)

func Name(value string) error {
	if !namePattern.MatchString(value) || len(value) > 100 {
		return fmt.Errorf("use a lowercase ID/slug with hyphens, up to 100 characters: %q", value)
	}
	return nil
}
func Text(value string) error {
	if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\r\n\x00") {
		return errors.New("provide nonempty single-line text")
	}
	return nil
}

// MemberRoles checks each role like any other free-text roster field and drops
// exact repeats, keeping the order given. A role is shown wherever the roster
// is, so a blank or multi-line one reads as a broken roster.
func MemberRoles(roles []string) ([]string, error) {
	var out []string
	for _, role := range roles {
		if err := Text(role); err != nil {
			return nil, fmt.Errorf("role %q: %w", role, err)
		}
		if !slices.Contains(out, role) {
			out = append(out, role)
		}
	}
	return out, nil
}

// RolesCall refuses a `member roles` call that names neither roles nor --clear,
// or both. It is separate so the CLI can refuse before any change is made.
func RolesCall(roles []string, clear bool) error {
	if len(roles) == 0 && !clear {
		return errors.New("name a role with --role, repeated for several, or pass --clear")
	}
	if len(roles) > 0 && clear {
		return errors.New("pass --role or --clear, not both")
	}
	return nil
}

func (s *Store) Config() (Config, error) {
	if s.V3 != nil {
		return s.V3.config(), nil
	}
	var cfg Config
	if err := s.YAML("workspace.yaml", &cfg); err != nil {
		// Candidates through 2.0.0-rc.6 recorded base_branch here, where one
		// value described every machine at once. The decoder can only report an
		// unknown key, which reads as a corrupt file, so name the move.
		if strings.Contains(err.Error(), "base_branch") {
			return cfg, fmt.Errorf("%w; base_branch now belongs to this machine's binding in repositories.local.yaml, and a repository here records url and default_branch", err)
		}
		return cfg, err
	}
	// Separate the two reasons a version does not match, as initialization
	// already does: a higher schema is this CLI being old, and answering it with
	// migration advice sends the reader to rewrite a workspace that is fine.
	// Schema 2 is still read: it is the shared ID file layout, which the first
	// changing command splits into member files and moves to schema 3.
	if cfg.Version > CurrentSchema {
		return cfg, fmt.Errorf("workspace schema %d requires a newer CLI; this CLI supports schemas 2 and %d", cfg.Version, CurrentSchema)
	}
	if cfg.Version < 2 || cfg.Name == "" {
		return cfg, errors.New("initialize a fresh v2 workspace first; v1 migration is not automatic")
	}
	if cfg.Repositories == nil || cfg.Relationships == nil {
		return cfg, errors.New("workspace.yaml needs repositories and relationships collections")
	}
	if err := checkCLIRegistry(cfg.CLIRegistry); err != nil {
		return cfg, err
	}
	for id, repo := range cfg.Repositories {
		if err := Name(id); err != nil {
			return cfg, err
		}
		if err := Text(repo.DefaultBranch); err != nil {
			return cfg, err
		}
		if repo.URL != "" {
			if err := checkRemote(repo.URL); err != nil {
				return cfg, fmt.Errorf("%s: %w", id, err)
			}
		}
	}
	return cfg, nil
}

// checkCLIRegistry validates the registry the installer downloads the CLI from.
// A workspace without one uses the installer's default.
func checkCLIRegistry(registry *CLIRegistry) error {
	if registry == nil {
		return nil
	}
	if err := Text(registry.Repository); err != nil {
		return fmt.Errorf("cli_registry repository: %w", err)
	}
	switch registry.Source {
	case "github":
	case "gitlab":
		// Without it the installer has no host to ask, and a registry that
		// cannot be reached is worse than none: the default it would
		// otherwise have used is a registry that works.
		if registry.API == "" {
			return errors.New("cli_registry: a gitlab source needs api")
		}
	default:
		return fmt.Errorf("cli_registry: unknown source %q; expected github or gitlab", registry.Source)
	}
	if registry.API != "" {
		if err := Text(registry.API); err != nil {
			return fmt.Errorf("cli_registry api: %w", err)
		}
		// The installer refuses a plain-HTTP download, so an api recorded
		// here that it would refuse is a workspace that cannot install.
		if !strings.HasPrefix(registry.API, "https://") {
			return errors.New("cli_registry api must be an https URL")
		}
	}
	return nil
}

// conflictMarker matches a line Git leaves behind when a merge of two clones'
// edits to the same lines was not resolved.
var conflictMarker = regexp.MustCompile(`(?m)^(<{7}|={7}|>{7})( |$)`)

func (s *Store) Members() (Members, error) {
	if s.V3 != nil {
		return s.V3.members(), nil
	}
	var members Members
	if err := s.YAML("members.yaml", &members); err != nil {
		// A merge left unresolved is the likeliest way a roster stops parsing,
		// and the decoder reports it as a syntax error at some line. Name it.
		if data, readErr := s.Read("members.yaml"); readErr == nil && conflictMarker.Match(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))) {
			return members, errors.New("members.yaml holds unresolved Git conflict markers")
		}
		return members, err
	}
	if members.Members == nil {
		return members, errors.New("members.yaml needs a members mapping")
	}
	bands := map[int]string{}
	// Walk the IDs in order so the pair a duplicate band names is the same on
	// every run and every machine.
	for _, id := range members.IDs() {
		member := members.Members[id]
		if err := Name(id); err != nil {
			return members, err
		}
		if err := Text(member.Name); err != nil {
			return members, err
		}
		if member.Band == nil {
			continue
		}
		if err := Band(*member.Band); err != nil {
			return members, fmt.Errorf("%s: %w", id, err)
		}
		// Two members sharing a band share a range, which defeats the only
		// thing a band is for. Refuse to allocate until it is resolved.
		if other, taken := bands[*member.Band]; taken {
			return members, fmt.Errorf("members %s and %s both hold band %d", other, id, *member.Band)
		}
		bands[*member.Band] = id
	}
	return members, nil
}

// IDs lists the roster's member IDs in order.
func (m Members) IDs() []string {
	ids := slices.Sorted(maps.Keys(m.Members))
	return ids
}

// BandOf returns a band as the stored value, so band 0 is written as `band: 0`
// rather than omitted as if no band were held.
func BandOf(band int) *int { return &band }

// Language is quoted into a brief, so it is one short line of prose naming a
// language, not free text carrying instructions of its own.
func Language(language string) error {
	if language == "" {
		return nil
	}
	if err := Text(language); err != nil {
		return err
	}
	if len(language) > 40 {
		return errors.New("name the language as a person would say it, such as English or Bahasa Indonesia")
	}
	return nil
}

// Tone is quoted into the instruction that writes a record, so it is one line
// of prose describing a register, not free text carrying instructions of its
// own. It is allowed more room than a language name because naming a register
// usually takes a clause and an example rather than a word.
func Tone(tone string) error {
	if tone == "" {
		return nil
	}
	if err := Text(tone); err != nil {
		return err
	}
	if len(tone) > 200 {
		return errors.New("describe the register in one line of at most 200 characters, or pick a preset with --preset")
	}
	return nil
}

// Band validates an allocation block index. Zero is a band like any other.
func Band(band int) error {
	if band < 0 || band > 9999 {
		return errors.New("band must be between 0 and 9999")
	}
	return nil
}

func (s *Store) Bindings() (Bindings, error) {
	bindings := Bindings{Bindings: map[string]Binding{}}
	err := s.YAML("repositories.local.yaml", &bindings)
	if os.IsNotExist(err) {
		return bindings, nil
	}
	if err == nil && bindings.Bindings == nil {
		err = errors.New("local bindings must be a mapping")
	}
	return bindings, err
}

// BaseBranch reports the branch work starts from for one repository on this
// machine: the binding's own base when it records one, and the repository's
// shared default otherwise.
func (b Bindings) BaseBranch(cfg Config, id string) string {
	if binding, ok := b.Bindings[id]; ok && binding.BaseBranch != "" {
		return binding.BaseBranch
	}
	return cfg.Repositories[id].DefaultBranch
}

// WorkspaceBase reports the branch workspace edits start from on this machine,
// falling back to the shared default the same way a repository's does.
func (b Bindings) WorkspaceBase(cfg Config) string {
	if b.Workspace != nil && b.Workspace.BaseBranch != "" {
		return b.Workspace.BaseBranch
	}
	if cfg.WorkspaceRepository != nil {
		return cfg.WorkspaceRepository.DefaultBranch
	}
	return ""
}

// ErrIdentityRequired reports a machine that has not said which member is
// working, including in a workspace whose roster lists nobody yet. Every
// workspace has a roster, a person working alone included, so there is always
// someone to select.
var ErrIdentityRequired = errors.New("select a workspace member: this machine has selected no member of this workspace's roster; run `member use --id ID`, after `member add --id ID --name NAME --band N` if the person is not on the roster")

// ErrBandRequired reports a roster with a member who holds no band, which only
// a roster written before every member needed one can have.
var ErrBandRequired = errors.New("give every member a band")

// ActiveMember returns this machine's member. Selection is a statement, not a
// proof: nothing here verifies that the person is who member.local.yaml says,
// because a roster is for attribution and allocation, and neither is a security
// boundary.
func (s *Store) ActiveMember() (string, error) {
	members, err := s.Members()
	if err != nil {
		return "", err
	}
	return s.activeMember(members)
}

func (s *Store) activeMember(members Members) (string, error) {
	if s.V3 != nil {
		return s.V3.activeMember()
	}
	if len(members.Members) == 0 {
		return "", fmt.Errorf("this workspace lists no members: %w", ErrIdentityRequired)
	}
	var local Identity
	if err := s.YAML("member.local.yaml", &local); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", ErrIdentityRequired
		}
		return "", fmt.Errorf("member.local.yaml: %w", err)
	}
	if _, ok := members.Members[local.Member]; !ok {
		return "", fmt.Errorf("active member %q is absent from members.yaml: %w", local.Member, ErrIdentityRequired)
	}
	return local.Member, nil
}

// SetupState is what a change needs settled before it is made: a readable
// roster, this machine's member on it, and a band for every member.
type SetupState struct {
	Members  Members
	Active   string
	Unbanded []string
}

// Setup reads the workspace's setup and returns the first thing left
// outstanding, naming the step that settles it. The state carries whatever
// could be read, so a caller reporting setup can still show it.
func (s *Store) Setup() (SetupState, error) {
	state := SetupState{Members: Members{Members: map[string]Member{}}}
	members, err := s.Members()
	if err != nil {
		return state, fmt.Errorf("%w; a person repairs members.yaml by hand, and `check` names what is wrong", err)
	}
	state.Members = members
	for _, id := range members.IDs() {
		if members.Members[id].Band == nil {
			state.Unbanded = append(state.Unbanded, id)
		}
	}
	if state.Active, err = s.activeMember(members); err != nil {
		return state, err
	}
	if len(state.Unbanded) > 0 {
		return state, fmt.Errorf("%w: without a band: %s; run `member band --id ID --band N` for each%s",
			ErrBandRequired, strings.Join(state.Unbanded, ", "), s.suggestionText(state.Unbanded))
	}
	return state, nil
}

// suggestionText names the bands Setup would offer, or nothing when they cannot
// be worked out, since the refusal is still right without them.
func (s *Store) suggestionText(unbanded []string) string {
	suggestions, err := s.SuggestBands()
	if err != nil {
		return ""
	}
	parts := make([]string, 0, len(unbanded))
	for _, id := range unbanded {
		parts = append(parts, fmt.Sprintf("%s band %d", id, suggestions.Members[id]))
	}
	return "; suggested: " + strings.Join(parts, ", ")
}

// RequireSetup refuses a change until setup is complete. Every changing command
// passes through it, because a change made before anyone is selected carries no
// author, and one made before every member holds a band can hand two clones the
// same number.
func (s *Store) RequireSetup() error {
	_, err := s.Setup()
	return err
}

// Init writes a new workspace and its first member, who is selected on this
// machine. A person working alone is a team of one: the roster is never empty,
// so nobody is asked later who they are and every record carries an author.
func (s *Store) Init(files map[string][]byte, readme []byte, name, purpose, member, display string, band int, roles []string) error {
	for _, value := range []string{name, purpose} {
		if err := Text(value); err != nil {
			return err
		}
	}
	if member == "" || display == "" {
		return errors.New("pass --member and --member-name: every workspace lists its members, one person working alone included")
	}
	if err := MemberID(member); err != nil {
		return err
	}
	if err := Text(display); err != nil {
		return err
	}
	if err := Band(band); err != nil {
		return err
	}
	if cleaned, err := MemberRoles(roles); err != nil {
		return err
	} else {
		roles = cleaned
	}
	for _, rel := range []string{"member.local.yaml", "repositories.local.yaml"} {
		p, err := s.Path(rel)
		if err != nil {
			return err
		}
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			return fmt.Errorf("existing local state: %s", rel)
		}
	}
	// The front page is written last, after every other file. A README it could
	// not read then (a symlink, a directory, an oversized file) has to stop
	// initialization here, while nothing is written yet.
	if _, err := s.Read("README.md"); err != nil && !os.IsNotExist(err) {
		return err
	}
	// A previously exported blank seed is also supported, but only identical seed
	// text files may already occupy generated destinations. Treat Git's CRLF/LF
	// checkout conversion as equivalent, but never overwrite content edits.
	blank, existingSeed, err := s.blankSeed()
	if err != nil {
		return err
	}
	missing, err := s.missingSeedFiles(files, existingSeed)
	if err != nil {
		return err
	}
	if paths, err := s.RecordPaths(true); err != nil {
		return err
	} else if len(paths) != 0 {
		return errors.New("existing intent or plan records; initialization stopped")
	}
	// Initialization replaces the seed's data, not the registry a published
	// template recorded about itself. That value describes where this workspace
	// came from, which initializing it does not change — and losing it here
	// would strand the workspace with no way to install the CLI it pins.
	cfg := Config{Version: CurrentSchema, Name: name, Purpose: purpose, Repositories: map[string]Repository{}, Relationships: []Relationship{}, CLIRegistry: blank.CLIRegistry}
	if err := s.Export(missing); err != nil {
		return err
	}
	if err := s.WriteYAML("workspace.yaml", cfg, 0644); err != nil {
		return err
	}
	roster := map[string]Member{member: {Name: display, Band: BandOf(band), Roles: roles}}
	if err := s.WriteYAML("members.yaml", Members{roster}, 0644); err != nil {
		return err
	}
	if err := s.WriteYAML("repositories.local.yaml", Bindings{Bindings: map[string]Binding{}}, 0600); err != nil {
		return err
	}
	if err := s.WriteYAML("member.local.yaml", Identity{member}, 0600); err != nil {
		return err
	}
	// A seed exported before schema 3 carries an empty shared ID file. Splitting
	// it here, rather than on the first change, means a new workspace never
	// holds one; with no seed file it just writes the member's own.
	if _, err := s.SplitIDLedger(member); err != nil {
		return err
	}
	// A seed that still carries an empty archive/ folder starts with _archive/
	// instead, so a new workspace never holds the legacy name.
	if _, err := s.RenameLegacyArchives(); err != nil {
		return err
	}
	// The README travels with the workspace, so it carries the workspace's name
	// and the versions it received rather than the product's newest release. It
	// is written here rather than exported, because a blank seed has no name to
	// carry and a front page belongs to a workspace, not to the template.
	if err := s.WriteReadme(readme, name, purpose); err != nil {
		return err
	}
	// Write role definitions for every host now, from this CLI, rather than
	// leaving a setup step between a new workspace and its first delegation.
	// Seeding them from the template instead would ship files no inventory
	// records, which a later version reads as a customization and refuses to
	// replace. These carry the shipped inherit settings; `agent configure`
	// still needs `agent setup` afterwards.
	if _, err := s.SetupAgents(""); err != nil {
		return fmt.Errorf("workspace initialized, but agent setup failed: %w; resolve it, then run `agent setup`", err)
	}
	return nil
}

// blankSeed reads the workspace.yaml of an exported blank template, if any. The
// template and CLI have independent versions, so a blank compatible template
// owns its own instructions and initialization changes its data only.
func (s *Store) blankSeed() (blank Config, existingSeed bool, err error) {
	if err := s.YAML("workspace.yaml", &blank); err == nil {
		// Separate the two reasons a template cannot be initialized. An
		// incompatible schema is a CLI problem; data is a workspace problem.
		// A seed exported before schema 3 is still blank, and initializing it
		// moves it forward like any other schema 2 workspace.
		if blank.Version != 2 && blank.Version != CurrentSchema {
			return blank, false, fmt.Errorf("workspace schema %d requires a newer CLI; this CLI supports schemas 2 and %d", blank.Version, CurrentSchema)
		}
		if blank.Name != "" || blank.Purpose != "" || blank.WorkspaceRepository != nil || len(blank.Repositories) != 0 || len(blank.Relationships) != 0 {
			return blank, false, errors.New("existing workspace data; initialization stopped")
		}
		var members Members
		if err := s.YAML("members.yaml", &members); err != nil {
			return blank, false, err
		}
		if len(members.Members) != 0 {
			return blank, false, errors.New("existing members; initialization stopped")
		}
		existingSeed = true
	} else if !os.IsNotExist(err) {
		return blank, false, err
	}
	return blank, existingSeed, nil
}

// missingSeedFiles returns the seed files not yet on disk, refusing any that
// exist with different content. An already exported seed needs none.
func (s *Store) missingSeedFiles(files map[string][]byte, existingSeed bool) (map[string][]byte, error) {
	missing := map[string][]byte{}
	for rel, seed := range files {
		if existingSeed {
			continue
		}
		current, err := s.Read(rel)
		if os.IsNotExist(err) {
			missing[rel] = seed
		} else if err != nil {
			return nil, err
		} else if !bytes.Equal(bytes.ReplaceAll(current, []byte("\r\n"), []byte("\n")), bytes.ReplaceAll(seed, []byte("\r\n"), []byte("\n"))) {
			return nil, fmt.Errorf("initialization would overwrite existing data: %s", rel)
		}
	}
	return missing, nil
}

func (s *Store) AddMember(id, name string, band int, language, tone string, roles []string) error {
	if _, err := s.Config(); err != nil {
		return err
	}
	if len(roles) > 0 {
		if err := s.requireRolesSchema(); err != nil {
			return err
		}
	}
	if err := Name(id); err != nil {
		return err
	}
	if err := Text(name); err != nil {
		return err
	}
	if err := Band(band); err != nil {
		return err
	}
	roles, err := MemberRoles(roles)
	if err != nil {
		return err
	}
	if err := Language(language); err != nil {
		return err
	}
	if err := Tone(tone); err != nil {
		return err
	}
	members, err := s.Members()
	if err != nil {
		return err
	}
	if existing, ok := members.Members[id]; ok {
		return checkExistingMember(existing, id, name, language, tone, roles, band)
	}
	// A new member's ID becomes the name of their ID file on every clone.
	if err := MemberID(id); err != nil {
		return err
	}
	if err := s.freeBand(members, id, band); err != nil {
		return err
	}
	return s.Update("members.yaml", []string{"members", id}, Member{Name: name, Band: BandOf(band), Language: language, Tone: tone, Roles: roles}, 0644)
}

// checkExistingMember accepts a repeated add only when it restates what the
// roster already records.
func checkExistingMember(existing Member, id, name, language, tone string, roles []string, band int) error {
	if existing.Name != name {
		return fmt.Errorf("member %s already has another name", id)
	}
	if language != "" && existing.Language != language {
		return fmt.Errorf("member %s already writes in %s; use member language to change it", id, existingLanguage(existing))
	}
	if tone != "" && existing.Tone != tone {
		return fmt.Errorf("member %s already records a tone; use member tone to change it", id)
	}
	if len(roles) > 0 && !slices.Equal(existing.Roles, roles) {
		return fmt.Errorf("member %s already records roles; use member roles to change them", id)
	}
	if existing.Band == nil {
		return fmt.Errorf("member %s holds no band yet; use member band to give it one", id)
	}
	if *existing.Band == band {
		return nil
	}
	return fmt.Errorf("member %s already holds band %d; use member band to change it", id, *existing.Band)
}

// requireRolesSchema refuses to write roles below schema 3. A 2.3.0 CLI reads the
// roster strictly and stops at a field it does not know, so roles are written
// only where its schema check has already sent that teammate to upgrade. In a
// schema 2 workspace the first changing command after setup moves it to schema
// 3, so the only way to arrive here at schema 2 is with setup unfinished.
func (s *Store) requireRolesSchema() error {
	cfg, err := s.Config()
	if err != nil {
		return err
	}
	if cfg.Version >= CurrentSchema {
		return nil
	}
	return fmt.Errorf("roles need workspace schema %d and this workspace is at schema %d, so nothing was changed; finish setup without roles, and the next changing command moves the workspace to schema %d; then set them with `member roles --id ID --role ROLE`", CurrentSchema, cfg.Version, CurrentSchema)
}

// existingLanguage names what a member writes in, including the unset case, so
// a refusal says what is already recorded rather than leaving a blank.
func existingLanguage(member Member) string {
	if member.Language == "" {
		return "English"
	}
	return member.Language
}

// SetMemberLanguage records the language a member's intents and plans are
// written in. Knowledge is English whatever this says: a note outlives the
// member who wrote it and anchors to code, while an intent is approved by a
// person who has to understand it.
func (s *Store) SetMemberLanguage(id, language string) error {
	if err := Language(language); err != nil {
		return err
	}
	if language == "" {
		return errors.New("name the language, such as English or Bahasa Indonesia")
	}
	members, err := s.Members()
	if err != nil {
		return err
	}
	if _, ok := members.Members[id]; !ok {
		return fmt.Errorf("unknown member: %s", id)
	}
	// Only the field changes, so the rest of the entry keeps its comments.
	return s.Update("members.yaml", []string{"members", id, "language"}, language, 0644)
}

// SetMemberTone records the register a member's intents and plans are written
// in, whether a line the team wrote or a preset's line. It is set and cleared
// rather than only set, because a team that recorded a register and changed its
// mind wants the default back.
func (s *Store) SetMemberTone(id, tone string, clear bool) error {
	if err := Tone(tone); err != nil {
		return err
	}
	if tone == "" && !clear {
		return errors.New("pick a preset with --preset, describe the register with --tone, or pass --clear")
	}
	if tone != "" && clear {
		return errors.New("pass --tone or --clear, not both")
	}
	members, err := s.Members()
	if err != nil {
		return err
	}
	member, ok := members.Members[id]
	if !ok {
		return fmt.Errorf("unknown member: %s", id)
	}
	if clear {
		// Clearing removes the key, which only a rewrite of the entry can do.
		member.Tone = ""
		return s.Update("members.yaml", []string{"members", id}, member, 0644)
	}
	return s.Update("members.yaml", []string{"members", id, "tone"}, tone, 0644)
}

// SetMemberRoles records what a member contributes, replacing any roles already
// recorded, or clears them. Roles are informational: nothing reads them to
// decide who may do what, so any single line of text is accepted, and a role
// given twice is kept once.
func (s *Store) SetMemberRoles(id string, roles []string, clear bool) error {
	if err := RolesCall(roles, clear); err != nil {
		return err
	}
	roles, err := MemberRoles(roles)
	if err != nil {
		return err
	}
	members, err := s.Members()
	if err != nil {
		return err
	}
	member, ok := members.Members[id]
	if !ok {
		return fmt.Errorf("unknown member: %s", id)
	}
	if len(roles) == 0 {
		// Clearing removes the key, which only a rewrite of the entry can do.
		member.Roles = nil
		return s.Update("members.yaml", []string{"members", id}, member, 0644)
	}
	if err := s.requireRolesSchema(); err != nil {
		return err
	}
	// Only the field changes, so the rest of the entry keeps its comments.
	return s.Update("members.yaml", []string{"members", id, "roles"}, roles, 0644)
}

// SetMemberBand assigns or moves an existing member's allocation band. There is
// no clearing one: every member holds a band, and band 0 is one of them.
// Records already allocated keep their IDs and their reservations: a band
// decides which numbers come next, never which numbers were right.
func (s *Store) SetMemberBand(id string, band int) error {
	if err := Band(band); err != nil {
		return err
	}
	members, err := s.Members()
	if err != nil {
		return err
	}
	if _, ok := members.Members[id]; !ok {
		return fmt.Errorf("unknown member: %s", id)
	}
	if err := s.freeBand(members, id, band); err != nil {
		return err
	}
	return s.Update("members.yaml", []string{"members", id, "band"}, band, 0644)
}

func (s *Store) freeBand(members Members, id string, band int) error {
	for _, other := range members.IDs() {
		if held := members.Members[other].Band; other != id && held != nil && *held == band {
			return fmt.Errorf("band %d already belongs to member %s", band, other)
		}
	}
	return nil
}

func (s *Store) UseMember(id string) error {
	members, err := s.Members()
	if err != nil {
		return err
	}
	if _, ok := members.Members[id]; !ok {
		return fmt.Errorf("unknown member: %s", id)
	}
	return s.WriteYAML("member.local.yaml", Identity{id}, 0600)
}

func (s *Store) Relate(from, to, description string) error {
	cfg, err := s.Config()
	if err != nil {
		return err
	}
	if from == to {
		return errors.New("a relationship needs two distinct repositories")
	}
	for _, id := range []string{from, to} {
		if _, ok := cfg.Repositories[id]; !ok {
			return fmt.Errorf("unknown repository: %s", id)
		}
	}
	if err := Text(description); err != nil {
		return err
	}
	relation := Relationship{from, to, description}
	if slices.Contains(cfg.Relationships, relation) {
		return nil
	}
	return s.Update("workspace.yaml", []string{"relationships"}, append(cfg.Relationships, relation), 0644)
}
