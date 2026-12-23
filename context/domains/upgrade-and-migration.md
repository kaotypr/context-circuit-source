# Moving between versions

How a workspace takes a newer version, and how a 2.6 workspace becomes a 3.0
one.

## One commit, reviewed like any change

Both moves preview first and write nothing. On a person's yes the CLI makes one
commit on a branch of its own, and the team reviews and merges it. Nothing is
pushed. The workspace has to be clean and up to date first, so the commit holds
the move and nothing else.

## Between 3.x versions

The shipped files carry a manifest of their hashes. Comparing it with the
workspace tells three cases apart:

| File | What happens |
| --- | --- |
| As it shipped | Replaced with the new one |
| Edited here | Kept and named, for someone to bring the new text in |
| No longer shipped | Removed if it was never edited, else kept and named |

Records, settings and notes are the workspace's and are never touched. The
pinned CLI version moves in the same commit, so the files and the CLI that
understands them arrive together. A downgrade is refused. Asking for a version
other than the running CLI's hands over to that CLI when it is installed, and
names the install step when it is not: only the target version knows its files.

## From 2.6

Migration rewrites the workspace to schema 4. Open work becomes tasks, finished
records go to the archive as they were, knowledge notes become the production
notes, and role settings, extensions and borrowed knowledge bindings come
along.

2.6 had one set of notes and never said which environment they described, so
migration asks instead of guessing. A branch with a test environment's name has
to be declared or declined, and a default branch with such a name has to be
replaced by the live one or confirmed. Then each note naming code that a test
environment changed has to be placed, since recording it as live would make
every later answer wrong. The CLI compares the anchored code on both branches;
the agent reads it and the person decides. Until then `--confirm` refuses. A
repository not cloned on the machine cannot be compared, and the preview says so.

Every member's agent installs the new CLI after the merge. An older CLI refuses schema
4 with an error about a field it does not know, which is why the pin and the
launcher move in the same commit.

## What of 2.6 the CLI still carries

A 3.x CLI started in a workspace still on 2.6 runs the 2.6 commands there. The
reason is the launcher: such a workspace pins a 2.6 version, and a person whose
newest CLI is 3.x must still be handed to the pin rather than refused. Everywhere
else only the 3.x commands answer.

That code also serves 3.0 directly: extension hooks, agent roles and dispatch,
locking and filesystem cloning are one implementation with two file layouts.

Owner:

- `context-circuit-source@internal/cc/app/upgrade.go` — the preview, the commit,
  and the hand-over to another version.
- `context-circuit-source@internal/cc/app/migrate.go` — schema 4 from a 2.6
  workspace, and early 3.0 plan files.
- `context-circuit-source@internal/cc/app/migrate_env.go` — environments, live
  branches and which environment each note describes.
- `context-circuit-source@assets_v3.go` — the shipped files and their manifest.
- `context-circuit-source@cmd/context-circuit/main.go` — which command set
  answers in a given folder.
- `context-circuit-source@internal/cli/` — the 2.6 command surface, and the pin
  hand-off both lines use.
