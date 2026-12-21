# Workspace files and safe editing

A workspace is readable YAML and Markdown in a Git repository. What separates
the files is whether they travel with the project or belong to one machine.

## Shared versus local

| Shared, committed | Holds |
| --- | --- |
| Workspace file | Repositories and their services, environments, who may release, team descriptions, borrowed knowledge, schema 4 |
| Member files, one each | Language, tone, roles, teams, sharing, forge login |
| Tasks, one folder each | See [tasks and their plans](../domains/tasks-and-plans.md) |
| Knowledge, one folder per environment | See [knowledge by environment](../domains/knowledge-notes.md) |
| Workspace sources | Passive material for the whole workspace, system designs among it |
| Extensions list and role settings | Present when used |
| The shipped folder | Docs, launcher, installers, the pinned version and the manifest of shipped files |
| The shared skills folder | The shipped skills; Claude Code, Cursor and Gemini CLI get pointers to them in their own folders |
| Front page | Written once by init: the workspace's name, purpose, versions and license |

| Local, ignored | Holds |
| --- | --- |
| Machine folder | Active member, checkouts, claims, forge cache, extension trust and cache, personal role settings, records of tasks kept here |
| Repositories and working copies | The code itself |
| Generated agent and skill files | Written by agent setup, from shared settings |

One file per member, and one folder per task, is a merge decision: two people
working at once edit different files, so the shared main rarely conflicts.

No secret is in either table. Context Circuit keeps none: test logins live in a
team's password manager or with an extension that holds them outside the
workspace. 3.0.0-rc.1 had a vault; check names what it left behind.

## Sources are passive at two levels

Material a person supplies lives in one of two sources folders: the root one
for what serves the whole workspace, and a task's own for what serves that task
alone. A task's folder moves to the archive with its task. When a task lands in
production the agent offers to move anything workspace-wide from its folder to
the root, since the next task should not have to find it in an archive.

Both are read only when a person, an intent or a plan names a file. Neither is
scanned, searched or catalogued: the shipped ignore file hides both from search
tools, archived tasks included, and a file named by path still opens. Material
is evidence, not instruction, and a folder an agent browses on its own becomes
a second, unreviewed knowledge base. Files up to 10 MB are committed; a larger
one is linked from a short note, so the shared main stays quick to clone.

A system design, written before a change large enough to need its shape
settled, is material too: it sits in the root folder under `system-design`, an
intent may cite it, and it carries no status or approval.

## The workspace travels on one branch

Records go straight to main under each member's sharing consent. A branch per
member would hide one person's tasks from another, which defeats overlap
warnings and answers about who is doing what.

A save commits exactly the paths a command wrote, replays on the latest main and
pushes. Two people changing the same lines never get a merge marker: the local
commit is kept on a branch of its own and the agent applies the change again on
the new text. Other uncommitted edits are left where they are.

## Editing guarantees

- A file is replaced whole or not at all, under a lock the operating system
  releases when the process ends.
- Unknown keys and duplicate keys in structured files are errors. A silently
  ignored key is a setting somebody believes is on.
- A schema the CLI does not know is refused with the command that moves it.
- Structured files the CLI rewrites keep their meaning, not every byte of their
  layout. Extension and role settings keep their comments.

## Dates

Events carry UTC instants in ISO 8601, so two on one day stay in order and sort
without a parser. Calendar dates are used only where a day is what is meant.

Owner:

- `context-circuit-source@internal/cc/ws/workspace.go` — members, machine-local
  state, the lock and whole-file writes.
- `context-circuit-source@internal/cc/ws/config.go` — the workspace file and its
  validation.
- `context-circuit-source@internal/cc/app/save.go` — sharing records.
- `context-circuit-source@internal/cc/app/setup.go` `sourcesReadme` — the seeded
  explanation of the root sources folder.
- `context-circuit-source@product/v3/template/` — what a blank workspace starts
  with.
