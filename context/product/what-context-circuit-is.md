# What Context Circuit is

Context Circuit is a shared workspace for AI-assisted work across one or more
Git repositories, for one person or a team. A person asks what is true, asks
for a change, and sees it running and checked where they chose, in one
conversation, without typing a Git command.

The reason it exists is the knowledge circuit: what is known to be live grounds
the next change, and what that change altered returns to the notes once it is
live. Everything else serves that loop; see
[knowledge by environment](../domains/knowledge-notes.md).

## The claim underneath

> A system's own records prove only that the system wrote them. The branch, the
> diff, the passing check, and what a person actually said are what can be
> trusted.

Four consequences shape the product:

1. **Git and the forge are authoritative.** Where a task stands is read from
   branches, requests and pipelines every time. Nobody updates a status by hand,
   and no file claims one. See
   [environments and delivery](../domains/environments-and-delivery.md).
2. **Mechanism splits from judgment.** Work that must happen identically every
   time lives in the CLI; everything interpretive stays with the agent, where a
   person can see it. See
   [the CLI and agent seam](../architecture/cli-and-agent-seam.md).
3. **"Merged" is not "works".** In review, merged, running and confirmed are
   different words for different evidence, and only a person's own words confirm.
4. **What could not be read is said.** A forge that does not answer gives
   "unknown", never a guess in either direction.

## Four words a person learns

| Word | Meaning |
| --- | --- |
| Task | One goal somebody asked for, named member and slug |
| Intent | What they get, and how anyone will know |
| Plan | How: it covers one repository and lists its steps, with its own branch and request |
| Environment | Production, and each test environment the maintainer declared |

Branch names, commands and file paths are the agent's business.

## What belongs to a person

The outcome, every outward action, where a change goes next, and whether it
works. [Authorization boundaries](../domains/authorization.md) holds the list.
Whether a small change needs a task at all is theirs too; see
[changing something directly](../domains/direct-changes.md).

## What it deliberately does not have

It has no status field to maintain, no consequence tiers, no automatic
promotion between environments, no agent merge into production, and no model
catalog. A background service is absent as well: everything runs when somebody
is in a conversation, so a deploy that finishes overnight is noticed at the next
one.

## What changed from 2.6

2.6 tracked an intent and its numbered plans up to the merge, with one knowledge
tree that described no environment in particular. Two failures led to 3.0: a
change merged to a test branch read as true everywhere, and nobody could say
whether a merged change was running. Numbered records, reservation files and
allocation bands went with it, because a task named by its member needs no
shared number.

[Moving between versions](../domains/upgrade-and-migration.md) covers how a 2.6
workspace crosses over, and what of 2.6 the CLI still carries.

Owner:

- `context-circuit-source@product/v3/AGENTS.md.in` — the rules every generated
  workspace loads.
- `context-circuit-source@product/v3/docs/how-it-works.md` — the explanation
  shipped to a workspace.
