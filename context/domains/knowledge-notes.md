# Knowledge by environment

What is known to be live, what each test environment adds, and how one becomes
the other.

## Two kinds of file

| Folder | Holds | Written by |
| --- | --- | --- |
| Production | Durable notes describing what is live | A fold after a production landing, or gathering from repositories |
| Each test environment | One difference file per task there and not yet live | Landing, which copies it from the task |
| Each test environment | Whole notes for what is there and no open task explains | Migration from 2.6, or gathering with an environment named |

A whole note stands in for the production note at the same path. It exists
because work can reach a test environment before the workspace records tasks:
without it such work is either called live or known to nobody. A difference file
whose task is archived counts as one too, since no answer reads that task. The diagnostic
says when production has caught up with the code it names, and gathering the
production note can drop it in the same commit.

An empty test folder means that environment equals production. A single tree for
everything was what 2.6 had, and a change merged to a test branch then read as
true for everybody.

## The life of a difference

1. While working, the task writes what it changes, one section per production
   note, each line already a comparison: the new value with production's beside it.
2. The CLI stamps it against the branch tips it was checked against. New commits
   make the stamp stale, and delivery says so.
3. When the task is merged in a test environment, the file is copied there.
4. When it is live in production, the agent edits each named note to describe the
   new truth. The fold then deletes every copy and stamps the notes, once.
5. A cancelled or dropped task takes its copies with it.

The fold needs no extra yes, because the person asked for production and the
notes only catch up with it. What changed is told to them per note, before and
after.

## Starting from repositories that already exist

A new workspace has code but no notes. Gathering turns what is live into notes
without a task:

1. The CLI names each repository's production branch and the commit there.
2. The agent reads the code at that commit and writes the notes.
3. After the person's yes, the CLI stamps each note with those commits.
4. It saves them in one knowledge commit, on its own branch where the
   workspace reviews production notes.

The CLI writes no prose, and never reads a branch in development as live.
Naming a test environment reads that environment's commit instead, for its own
notes.
2.6 asked for the same thing in plain words. 3.0 gives it a command, so the
stamp and the commit message are the ones check accepts.

## A question is answered per environment

An answer starts from the production notes, with the environment's own notes in
place of those at the same path, and adds the differences Git still finds
there. An answer about production names a matching note that only a test
environment has, as not live. The copy alone is not trusted: if its
task was reverted there, it is left out. Code no task owns is counted, since it
may change the answer in a way no note describes.

## What makes a good note

- It describes the project, never a task. Task folders are archived and
  rewritten, and a citation to one rots.
- It states the fact it needs, never pointing into either sources folder:
  material is passive and moves with its task. The diagnostic warns about a
  note that names either path.
- It carries its own catalog line in its header: title, the question it answers,
  and the terms a reader would search for. There is no separate catalog file to
  fall out of step or conflict on.
- It anchors to code, and to the production commit it was confirmed against.
  Code that moved since is a reason to look again, reported and never blocking.
- Most tasks change few notes. Recording that nothing durable changed is a
  normal outcome.

Terms are rewritten when a note changes, not appended. A note needing a very
long list of them usually covers two topics.

## This source tree is different

The notes you are reading follow the 2.6 layout, with a catalog in one file and
code anchors in a closing block. This checkout has one environment and no
generated workspace around it, and the test that validates the notes uses that
layout's diagnostic.

Owner:

- `context-circuit-source@internal/cc/app/knowledge.go` — asking, gathering, the
  note findings, and stamps.
- `context-circuit-source@internal/cc/app/delivery.go` — landing and folding.
- `context-circuit-source@internal/workspace/inspect.go` — the diagnostic these
  source notes are checked with.
- `context-circuit-source@product/v3/skills/cc-ask/SKILL.md` — how an answer is
  composed.
- `context-circuit-source@product/v3/skills/cc-setup/SKILL.md` — how notes are
  gathered from existing repositories.
