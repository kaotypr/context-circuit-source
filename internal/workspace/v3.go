package workspace

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
)

// Extensions, agent roles and dispatch are the same machinery in a schema 4
// workspace as in a 2.x one: the manifests, the trust in an exact version, the
// confinement of every path and the briefs do not change. What changes is where
// the files live, what the stages are called, and what a record is. A Store
// with V3 set answers those for schema 4; everything else in this package still
// reads only 2.x workspaces.

// V3 is what a schema 4 workspace tells the Store. The v3 commands read it from
// workspace.yaml, members/ and .local/.
type V3 struct {
	// Member is the active member, "" when none is selected here.
	Member string
	// Languages is each member's language, by ID. It is also the roster.
	Languages map[string]string
	// Repositories are the connected repository IDs.
	Repositories []string
	// Shared and Personal are the role settings of roles.yaml and of
	// .local/local.yaml. Personal answers one host and role at a time.
	Shared, Personal RoleTiering
}

// V3Stages are the stages of a schema 4 task that a hook binds to.
var V3Stages = []string{"intent", "plan", "work", "review", "deliver", "land", "close", "archive"}

// V3FiredStages are the stages a v3 command fires itself, at both points.
var V3FiredStages = map[string]string{
	"land":    "task land` or `task fold",
	"close":   "task close` or `task drop",
	"archive": "task archive",
}

// v3Points is where a 2.x hook point falls in a v3 task. A 2.x intent was
// approved and a worktree prepared as stages of their own; in v3 the first
// closes the intent stage and the second opens the work.
var v3Points = map[string]string{
	"before approve":   "after intent",
	"after approve":    "before plan",
	"before prepare":   "before work",
	"after prepare":    "before work",
	"before implement": "before work",
	"after implement":  "after work",
	"before complete":  "before close",
	"after complete":   "after close",
}

// v3StageNames is v3Points for a place that names a stage without a point.
var v3StageNames = map[string]string{"approve": "intent", "prepare": "work", "implement": "work", "complete": "close"}

func v3Stage(stage string) string {
	if name, ok := v3StageNames[stage]; ok {
		return name
	}
	return stage
}

// stages are the stages a manifest in this workspace may name.
func (s *Store) stages() []string {
	if s.V3 != nil {
		return V3Stages
	}
	return ExtensionStages
}

// workStage is the stage in which code is written.
func (s *Store) workStage() string {
	if s.V3 != nil {
		return "work"
	}
	return "implement"
}

// firedBy is the command that fires a stage itself, or false when an agent does.
func (s *Store) firedBy(stage string) (string, bool) {
	fired := CLIFiredStages
	if s.V3 != nil {
		fired = V3FiredStages
	}
	command, ok := fired[stage]
	return command, ok
}

// localPath is a machine-local file of this package.
func (s *Store) localPath(name string) string {
	if s.V3 != nil {
		return ".local/" + name
	}
	return ".context-circuit/local/" + name
}

// launcher is the workspace's own CLI launcher, relative to its root; 2.6 and
// 3.x keep it in the same place.
func (s *Store) launcher() string {
	return ".context-circuit/cli"
}

// cliSkill is the skill that installs and upgrades the CLI.
func (s *Store) cliSkill() string {
	if s.V3 != nil {
		return ".agents/skills/cc-setup/SKILL.md"
	}
	return ".agents/skills/cc-cli/SKILL.md"
}

// aliasManifest rewrites a manifest's 2.x stage names to the v3 ones, so an
// extension written for 2.6 works unchanged. Several 2.x points can fall on one
// v3 point; their hooks then run there in the manifest's order. Two scripts
// that each ask for a yes may not, because one yes must cover one action.
func aliasManifest(m *Manifest) error {
	asking, seen := map[string]string{}, map[string]bool{}
	for i := range m.Hooks {
		hook := &m.Hooks[i]
		written := strings.Join(strings.Fields(hook.At), " ")
		if seen[written] {
			return fmt.Errorf("%s appears twice; each point appears at most once", written)
		}
		seen[written] = true
		point := written
		if v3, ok := v3Points[written]; ok {
			point = v3
		}
		if hook.Script != nil && hook.Script.Consent == "each-time" {
			if other, ok := asking[point]; ok && other != written {
				return fmt.Errorf("%s and %s are both %s in 3.0, and each has a script that asks before it runs; its author must join them, so that one yes covers one action", other, written, point)
			}
			asking[point] = written
		}
		hook.At = point
	}
	for i := range m.Roles {
		for j, stage := range m.Roles[i].Stages {
			m.Roles[i].Stages[j] = v3Stage(stage)
		}
		m.Roles[i].Stages = unique(m.Roles[i].Stages)
	}
	for i := range m.Overrides {
		m.Overrides[i].Stage = v3Stage(m.Overrides[i].Stage)
	}
	return nil
}

// members and config answer for a schema 4 workspace from what its commands
// already read, so nothing here opens members.yaml or a schema 3 file.
func (v *V3) members() Members {
	members := Members{Members: map[string]Member{}}
	for id, language := range v.Languages {
		members.Members[id] = Member{Name: id, Language: language}
	}
	return members
}

func (v *V3) config() Config {
	cfg := Config{Repositories: map[string]Repository{}}
	for _, id := range v.Repositories {
		cfg.Repositories[id] = Repository{}
	}
	return cfg
}

func (v *V3) activeMember() (string, error) {
	if v.Member == "" {
		return "", errors.New("no active member on this machine; run join with your member name")
	}
	return v.Member, nil
}

// tiering merges a member's own settings over the team's. A personal setting
// may name a host the team has not set.
func (v *V3) tiering() (RoleTiering, []string, error) {
	merged := RoleTiering{Hosts: map[string]map[string]AgentSetting{}}
	var personal []string
	for _, layer := range []struct {
		from   string
		values RoleTiering
	}{{"roles.yaml", v.Shared}, {".local/local.yaml", v.Personal}} {
		for _, host := range slices.Sorted(maps.Keys(layer.values.Hosts)) {
			if err := validHost(host); err != nil {
				return merged, nil, fmt.Errorf("%s: %s: %w", layer.from, host, err)
			}
			if merged.Hosts[host] == nil {
				merged.Hosts[host] = map[string]AgentSetting{}
			}
			for role, setting := range layer.values.Hosts[host] {
				if err := ValidRoleSetting(host, role, setting); err != nil {
					return merged, nil, fmt.Errorf("%s: %s on %s: %w", layer.from, role, host, err)
				}
				merged.Hosts[host][role] = setting
				if layer.from != "roles.yaml" {
					personal = append(personal, host+"/"+role)
				}
			}
		}
	}
	slices.Sort(personal)
	return merged, personal, nil
}

// ValidRoleSetting checks one role's model and effort on one host.
func ValidRoleSetting(host, role string, setting AgentSetting) error {
	if err := validHost(host); err != nil {
		return err
	}
	if !tieringRole(role) {
		return fmt.Errorf("unknown agent role: %s", role)
	}
	return validateSetting(host, setting)
}

// KnownRole reports a role that can be configured or dispatched here.
func (s *Store) KnownRole(name string) error {
	_, err := s.resolveRole(name)
	return err
}

// HookPointFor checks a stage and when against this workspace's stages. A 2.x
// name is read as the v3 point it became.
func (s *Store) HookPointFor(stage, when string) (HookPoint, error) {
	if s.V3 != nil {
		if v3, ok := v3Points[when+" "+stage]; ok {
			return ParseHookPoint(v3)
		}
	}
	point, err := NewHookPoint(stage, when)
	if err != nil {
		return HookPoint{}, err
	}
	if _, _, named := point.Named(); !named && !slices.Contains(s.stages(), stage) {
		return HookPoint{}, fmt.Errorf("unknown stage %q; the stages are %s, or a named stage <extension>/<stage> a skill declares", stage, strings.Join(s.stages(), ", "))
	}
	return point, nil
}

// Findings reports what is wrong with the workspace's extensions, and the
// remote ones this machine has not fetched.
func (s *Store) ExtensionFindings() (issues, unchecked []Finding) { return s.extensionIssues() }

// Assignment is one role's work on a v3 task.
type Assignment struct {
	Host, Role string
	// Task is the task's name. Records are quoted in the brief whole.
	Task string
	// Plan is the plan's name, "" for work that belongs to the whole task.
	Plan string
	// Repositories the work touches: the plan's one, or the task's.
	Repositories []string
	// Intent and PlanText are the records' bodies; IntentFile and PlanFile
	// where they are.
	Intent, IntentFile string
	PlanText, PlanFile string
	// Branch is the branch of the plan's working copy.
	Branch string
	// Checks are the plan's checks, each as "id: command".
	Checks []string
	// Copies are the working copies the task's plans have on this machine.
	Copies []WorkingCopy
	// Words are the assignment in the coordinator's words, "" where the plan
	// or the intent is the whole assignment.
	Words string
	// Directory is the working copy, or the checkout a reader reads.
	Directory string
	// Author is the member whose language the records are in.
	Author          string
	Shared          bool
	ReviewRequested bool
	Override        DispatchOverride
	// Record is the ID an extension's instruction means by the plan's or the
	// intent's ID, as `extension hooks` gives it.
	Record string
}

// WorkingCopy is where one plan's work is on this machine.
type WorkingCopy struct{ Plan, Repository, Branch, Path string }

// DispatchTask writes the brief one role gets on a v3 task. The rules for who
// may be dispatched for what are the ones a 2.x plan has.
func (s *Store) DispatchTask(a Assignment) (Dispatch, error) {
	if s.V3 == nil {
		return Dispatch{}, errors.New("not a schema 4 workspace")
	}
	if err := validHost(a.Host); err != nil {
		return Dispatch{}, err
	}
	r, err := s.resolveRole(a.Role)
	if err != nil {
		return Dispatch{}, err
	}
	setting, err := s.agentSetting(a.Host, a.Role, r)
	if err != nil {
		return Dispatch{}, err
	}
	var unlocked *HookOverride
	if a.Override.Name == "" && a.Override.Round != 0 {
		return Dispatch{}, errors.New("--round goes with --override")
	}
	if a.Override.Name != "" {
		if a.Plan == "" {
			return Dispatch{}, fmt.Errorf("--override %s runs inside a plan's work: pass --plan", a.Override.Name)
		}
		resolved, err := s.dispatchOverride(a.Override.Name, a.Role, a.Repositories)
		if err != nil {
			return Dispatch{}, err
		}
		unlocked = &resolved
		if err := checkOverrideUse(a.Role, r, resolved, a.Words, a.Plan, a.Override.Round); err != nil {
			return Dispatch{}, err
		}
	}
	switch {
	case a.Words != "" && Text(a.Words) != nil:
		return Dispatch{}, Text(a.Words)
	case a.Role == "reviewer" && !a.ReviewRequested && unlocked == nil:
		return Dispatch{}, errors.New("a review runs only when the person asked for one: pass --review-requested for that request, or --override with an override this workspace allowed")
	case a.Role == "planner" && a.Plan != "":
		return Dispatch{}, errors.New("a planner proposes the plans of a whole task, so it takes no --plan")
	case r.edits(a.Role) && a.Plan == "":
		return Dispatch{}, fmt.Errorf("%s changes code, so it works on one plan in its working copy: pass --plan", a.Role)
	case a.Shared && !r.edits(a.Role):
		return Dispatch{}, errors.New("--shared describes workers sharing one working copy")
	case a.Role == "explorer" && a.Words == "":
		return Dispatch{}, errors.New("an explorer needs its question: pass --text")
	case r.Extension != "" && a.Plan == "" && a.Words == "":
		return Dispatch{}, fmt.Errorf("%s needs --plan, or --text naming its assignment", a.Role)
	}
	work, err := Open(a.Directory)
	if err != nil {
		return Dispatch{}, err
	}
	prompt := "# Working directory\n\n" + work.Root + "\n\nWorkspace root: " + s.Root
	if a.Task != "" {
		prompt += "\nTask: " + a.Task
	}
	prompt += "\n\n# Ownership\n\n" + ownershipBrief(r, a.Shared)
	if a.Plan != "" {
		prompt += "\n\n# Plan " + a.Plan + " of " + a.Task + "\n\nFile: " + a.PlanFile + "\nRepository: " + strings.Join(a.Repositories, ", ") + "\nBranch: " + a.Branch +
			quoted(a.PlanText, "The plan follows and is authoritative. You do not need to open the file.")
	}
	if a.Intent != "" && (a.Plan == "" || a.Role == "reviewer" || a.Role == "worker") {
		prompt += "\n\n# Intent of " + a.Task + "\n\nFile: " + a.IntentFile + quoted(a.Intent, "The full intent follows: what the person gets, and how it will be checked.")
	}
	if len(a.Checks) > 0 {
		prompt += "\n\n# Checks\n\nRun these in the working directory, and report what each one printed, not only whether it passed.\n\n- " + strings.Join(a.Checks, "\n- ")
	}
	if a.Plan == "" && len(a.Copies) > 0 {
		prompt += "\n\n# Where the work is\n"
		for _, c := range a.Copies {
			prompt += "\n- plan " + c.Plan + ": " + c.Repository + ", branch " + c.Branch + ", at " + c.Path
		}
	}
	if a.Role == "planner" {
		prompt += "\n\n# Saving\n\nPropose the plans; do not write them. The coordinator saves them with `task plan`, which names and numbers the files."
	}
	if r.edits(a.Role) {
		prompt += "\n\n# Commits\n\nCommit on " + a.Branch + " only, and end every commit message with these two lines:\n\n```text\nTask: " + a.Task + "\nPlan: " + a.Plan + "\n```\n\nThe CLI finds the task's commits by them; they are not attribution, which stays out of every commit. Never rebase, force, reset, stash or discard. The coordinator pushes the branch."
	}
	if a.Words != "" {
		prompt += "\n\n# Assignment\n\n" + a.Words
	}
	if unlocked != nil {
		prompt += "\n\n" + s.overrideBrief(*unlocked, a.Override.Round)
	}
	additions := s.roleAdditions(s.V3.Member, a.Role, a.Repositories, a.Role == "planner")
	if section := s.extensionBrief(a.Role, r, a.Repositories, additions); section != "" {
		prompt += "\n\n" + section
		if a.Record != "" {
			prompt += "\n\nWhere an instruction names a record, a plan's ID or an intent's ID, it is " + a.Record + "."
		}
	}
	prompt += "\n\n# Limits\n\nNever put a secret in a file, a commit or your report. Open no request, merge nothing, deploy nothing, and message nobody. Work on no other task."
	prompt += "\n\n" + languageBrief(s.authorLanguage(a.Author))
	prompt += "\n\n# What to return\n\n" + returnSection(r, additions)
	definition, _, err := s.roleFile(a.Host, a.Role, r, setting)
	if err != nil {
		return Dispatch{}, err
	}
	installed, setup := s.definitionState(a.Host, definition)
	return Dispatch{a.Host, a.Role, agentType(a.Host, a.Role), setting, work.Root, r.ReadOnly, prompt, true, definition, installed, setup, reportLine(r)}, nil
}

// quoted fences a record's body so its own headings never read as the brief's.
func quoted(body, intro string) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	fence := strings.Repeat("`", max(3, longestRun(body, '`')+1))
	return "\n\n" + intro + "\n\n" + fence + "markdown\n" + body + "\n" + fence
}

// Applies reports whether an extension that is on for the active member has an
// instruction, a script or an allowed override at a point, for work in these
// repositories. It reads only what is on this machine and runs nothing. An
// extension that cannot be read counts, because resolving the point says why.
func (s *Store) Applies(point HookPoint, repositories []string) bool {
	file, present, err := s.Extensions()
	if err != nil || !present {
		return err != nil
	}
	for index, entry := range file.Extensions {
		loaded := s.loadExtension(entry, index)
		if loaded.Fault != extensionUsable {
			return true
		}
		if on, _ := loaded.memberState(s.V3.Member); !on {
			continue
		}
		if len(entry.Repositories) > 0 && len(repositories) > 0 && !overlaps(entry.Repositories, repositories) {
			continue
		}
		if len(pointOverrides(loaded, point, s.workStage())) > 0 {
			return true
		}
		for _, hook := range loaded.Manifest.Hooks {
			if at, _ := ParseHookPoint(hook.At); at == point {
				return true
			}
		}
	}
	return false
}

// readInventory reads what setup wrote last. On a machine that used this
// workspace before its migration, that is the 2.x inventory: without it, setup
// would take its own older files for ones a person edited.
func (s *Store) readInventory(path string, old *agentInventory) error {
	err := s.YAML(path, old)
	if os.IsNotExist(err) && s.V3 != nil {
		err = s.YAML(".context-circuit/local/"+strings.TrimPrefix(path, ".local/"), old)
	}
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// CheckRemote refuses a clone URL Git should not be given: one with a password
// in it, or one it would read as an option or a helper.
func CheckRemote(url string) error { return checkRemote(url) }

// BorrowedIndex is the file that maps a borrowed repository, or "".
func BorrowedIndex(root string) string { return detectKnowledgeIndex(root) }

// v3Planner is what a planner answers for a task. In 2.6 it listed the tasks
// inside one plan; here a task is what it plans, its plans each cover one
// repository, and steps are the items inside a plan.
var v3Planner = Role{
	Description: "Propose the plans of one task, and each plan's steps, using repository evidence.",
	Instructions: `Read the approved intent above and the relevant code. Then answer under these headings:

- Verdict: feasible, feasible-with-changes, or not-feasible.
- Approach: how the outcome is reached.
- Plans and steps: each plan covers one repository, or one service of it. Give its repository, its paths, the plans that must come before it, and its steps in order. A repository that must change again after another one gets a second plan.
- Risks and checks: the check commands and where they are defined.
- Plan shape: single, or the split you propose with reasons.

Run no tests, linters, or builds: a check you name is one you read, never one you saw pass.
Not-feasible is a complete answer: return it with its reasons instead of plans.
The coordinator decides the split and saves the plans, so none exists yet and none is yours to number.
Do not implement, do not request approval, do not edit files, and do not launch other agents.`,
	ReadOnly: true,
	Headings: []string{"Verdict", "Approach", "Plans and steps", "Risks and checks", "Plan shape"},
}

// shippedRole is a shipped role as this workspace's schema words it.
func (s *Store) shippedRole(name string) Role {
	if s.V3 != nil && name == "planner" {
		return v3Planner
	}
	return Roles[name]
}
