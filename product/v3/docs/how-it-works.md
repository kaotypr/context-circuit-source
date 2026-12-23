# How Context Circuit 3 works

A person asks; the agent answers what is true in each environment; a change
becomes a task (an intent and one or more plans), each plan worked on its own
branch in one repository, delivered to the environment the person chooses, and
checked there. Git and the forge say where each task is; nobody updates a
status by hand. [The flow, step by step](flow.md) follows one change through
all of it.

| Where | What |
| --- | --- |
| `workspace.yaml` | repositories and their services, environments (schema 4), who may release |
| `members/<id>.yaml` | one file per member: language, tone, roles, plan review, sharing, own forge login |
| `knowledge/production/` | what is live |
| `knowledge/<env>/` | what is there and not yet live: one difference file per task, and whole notes for what no open task explains |
| `tasks/<member>/<slug>/` | intent.md, plans/, knowledge.md, log.md, sources/ (material for this task only; archived with it); `<member>` is who asked, not who works on it |
| `sources/` | material for the whole workspace, `system-design/` among it; read only when named, hidden from search, files over 10 MB linked |
| `.context-circuit/` | shipped by the template: docs, launcher, installers, CLI_VERSION, MANIFEST |
| `.agents/skills/` | the skills, read there by Codex, Antigravity and Muse Code; `.claude/` and `.cursor/` hold pointers to them |
| `extensions.yaml`, `roles.yaml` | optional: extra work around a stage, and the model each agent role uses |
| `.local/` | this machine only: active member, checkouts, claims, forge cache |

A task made with `task new --local` keeps its records on this machine: they
are never committed or shared, even with sharing on, until `task share`. A
task is claimed by the conversation working on it, named by `CC_SESSION` or
the host's own conversation id; a host that gives none makes the machine one
conversation.

A plan covers one repository, or one service of it, and lists its steps in
order. It has one branch and one request per environment:
`plans/NN-<repo>--<plan>.md`, branch `cc/<member>/<task>--<plan>`. Its `after`
line names the plans that must come first; the CLI numbers the files from it,
and plans that can run together share a number. A repository may appear twice
(add a field, use it elsewhere, remove the old one): the later plan's branch
starts from the earlier one's. A request opens once the plans before it are in
that environment. If the earlier plan was squash-merged, `task replay` first
puts the later one on top of it. A plan can be driven by another member (`driver`, or `task drive --plan P
--to M`): it shows in their own `task list` and `status`, and they work on it
in the asker's task. With `plan_approval: required` in
`workspace.yaml`, each plan waits for its own approval; otherwise the intent's
approval is enough.

Where a task is, per plan and environment: absent, requested, older
version, reverted, merged, waiting for release, deploy failed, running,
confirmed, or unknown (the evidence could not be read; the answer says what
is missing). A task is in an environment when its commits are reachable from
that environment's branch however they got there: the plan's branch tip, a
commit carrying `Task: member/slug` (and `Plan: plan` when several plans share
a repository), the forge's merge commit for its request,
or a trial merge that would change nothing.

Where production sets `after: staging`, production opens only while a person's
staging confirmation matches the current commits. A confirmation is the
person's own words: what they saw, or their acceptance of the agent's own
test recorded with `task evidence` for the same commits (shown as "confirmed
(agent-checked, accepted by NAME)"). The Git host's branch
protection is the hard stop; who may ask for production is
`release_to_production`; a person always merges production.

Each plan is worked on in its own working copy under `.worktrees/`, with the
repository's installed dependencies and environment files carried over where the
filesystem can clone them. `clean` removes a finished task's working copies and
local branches after a preview, and keeps anything not committed or not online.

An extension adds instructions or scripts before or after a stage, and may add
agent roles and skills. It cannot change approval, outward actions or the ban on
secrets, and its scripts run only after each member allows that exact version.
Borrowed knowledge is another team's repository, read here and never written.

Production notes start from what is already live: `knowledge gather` names
the production commit of each connected repository, the agent reads the code
there and writes the notes, and the same command stamps them with those
commits and saves them in one commit. After that, each task's fold keeps them
current. With `--env`, the same command keeps notes of what only a test
environment has; each stands in for the production note at its path until
`--drop` removes it.

`upgrade` moves the workspace to a newer version in one commit on its own
branch. `.context-circuit/MANIFEST` records the shipped files, so a file this workspace
edited is kept and named, not overwritten.

Context Circuit keeps no secrets. An environment's accounts reference says
which test account to use, never its password; test logins live in the team's
password manager or with an extension that holds them outside the workspace.
