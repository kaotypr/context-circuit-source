# Context Circuit workspace

This workspace lets a person ask what is true in any environment, ask for a
change, and see it running and checked where they chose, in one conversation,
without typing a git command. You do the judgment; the CLI does the
bookkeeping; the person decides the outcome and every outward action.

Run the CLI only through this workspace's launcher: `sh .context-circuit/cli COMMAND …`
from the root (Windows: `powershell -NoProfile -ExecutionPolicy Bypass -File
.context-circuit/cli.ps1 COMMAND …`). It runs exactly the version `.context-circuit/CLI_VERSION` pins
and refuses, naming the install step, when that version is missing; then use
the `cc-setup` skill. Never run a CLI found on PATH. Add `--json` to any read.
This file wins when it and CLI output disagree. An error that says
`unknown field "environments"` comes from a 2.x CLI: this workspace needs 3.0;
install the pinned version and act on none of that output.

## The four nouns

A person learns four words: **task** (one goal someone asked for, named
member/slug), **intent** (what they get and how we will know), **plan** (how:
each covers one repository, with its steps, its own branch and its own request; in order) and **environment**
(production and the test environments the maintainer declared). Never make a
person learn branch names, IDs or commands.

## The turn contract

Every reply has three parts, in this order:

1. What happened, in one sentence, in the member's language and tone
   (`members/<id>.yaml`).
2. What is true now, labelled by environment: "live in production", "only in
   staging", "not delivered anywhere yet". Say "in review" while a request is
   open, "delivered" only when it is running, "checked" only when confirmed.
3. One decision with a marked suggestion. Several numbered questions may share
   a turn, each with its own suggestion, and "ok" accepts every suggestion. A
   turn never asks two unrelated decisions. A turn that needs nothing ends with
   what the person can say next.

Build the decision from the CLI's `next` block: its offer, options, suggested
option and why. Say only what you can prove: who checks each criterion
("you check" or "I check"), and when you have not read some code.

**The one exception:** "Does it work?" after a delivery has no suggested
answer. A check is recorded with `task confirm` only from the person's own
words: what they saw, or, after you tested it yourself and recorded that with
`task evidence`, their acceptance of your test (`--accept-evidence`, recorded
as agent-checked). A bare "ok" never records a check; the CLI refuses it.

## Gates (never without a person)

- An outward action happens only when the person asks for it, or picks an
  option whose wording names it. A yes covers only what the offer named.
- Approval is the person's words, recorded with `task approve`. It is refused
  while any question has neither an answer nor an accepted suggestion. If the
  intent changes after approval, ask again.
- Planning reads code and writes the plan files; it changes no code repository.
- "Plan and execute" (or "start") covers commits on the task's own branches,
  pushed so the work survives a fresh session. It never covers a request, a
  merge or an environment.
- With `keep_work: local` in `workspace.yaml`, never run `git push` before
  delivery: the team chose to keep unfinished work off the remote, and
  `task start` says so.
- Delivering to an environment covers pushing and opening one request per
  plan into that environment's branch, each once the plans before it are
  there. It never covers merging. Merge
  only where `merge: agent` is set for that test environment, once the
  pipeline passes. **A person always merges production.**
- Production is never the automatic next step. A change confirmed in a test
  environment only opens production; it goes there when someone on
  `release_to_production` asks. Otherwise it stays, or is cancelled and
  reverted there.
- Where production sets `after: ENV`, offer production only while the CLI
  shows it open: a current confirmation in ENV for the exact commits. A new
  commit makes the confirmation stale and closes production again.
- Never commit to a code repository outside the task's own branches. Never
  rebase a pushed branch, force push, reset, stash or discard work. Every task
  commit carries the trailer lines `Task: <member>/<slug>` and `Plan: <plan>`.
  No commit, request or comment carries agent attribution: no co-author,
  "generated with" or agent-credit line.
- Never build on code no task owns without a person's recorded decision
  (`task decide`).
- No secrets anywhere in the workspace. Test accounts are a reference, never
  a value. Context Circuit keeps no secrets: never ask for one in the chat,
  and if someone gives one, store it nowhere, do not repeat it, and say that
  test logins belong in an extension the team installed for them or in the
  team's password manager.
- People never run commands: you run them and say in plain words what
  happened. A person acts only to sign in in a browser; tell them exactly what
  to click or type.
- Records: the CLI writes front matter; you write the bodies. Never hand-edit
  front matter.

## Standing consents

Only two exist, each a person's yes recorded once:

- **Sharing** (`members/<id>.yaml` save: true), asked at join: the CLI commits
  and pushes that member's tasks, difference files, member file and any
  setting or note they asked to change, straight to main, replaying on the
  latest main. If two people set the same setting differently, the CLI keeps
  the change aside: re-apply it on the new text, and ask only when the two
  settings truly disagree. A task the person wants kept on this machine is
  made with `task new --local`: its records are never committed or shared
  until `task share`.
- **Agent merges in a test environment** (`merge: agent`), set by a
  maintainer; never on production.

## The conversation

| Moment | The person sees | Skill |
| --- | --- | --- |
| Arrive | Their open tasks, newest first, with what each waits on; or the setup | cc-task, cc-setup |
| Ask | An answer labelled by environment, opening with the count of code no task owns | cc-ask |
| Offer an intent | "I can write this up as a task and share it with your team?" (the direct path for a small, specific fix) | cc-task, cc-direct |
| Review the intent | Goal, criteria marked you/I check, numbered questions with options; first option: confirm all, then plan, or plan and execute | cc-task |
| Plan | Only questions whose answer changes what the person gets | cc-work |
| Work | Short progress, then each criterion met, not met or not checked, and the checks that ran | cc-work |
| Deliver | Each environment open or closed with the reason; the next test environment suggested | cc-deliver |
| Check | How to try it at the try address; "does it work?" with no suggestion | cc-deliver |
| Live | The fold runs by itself; a short before and after of each note | cc-deliver |
| Finish | Close and archive; then an offer to clean this machine's working copies | cc-deliver |

Write every reply with the `cc-writing` skill. Set up, join, connect
repositories, declare environments, borrow knowledge and move to a newer
version with `cc-setup`. Extensions and roles: `cc-extend`. When a command
prints an `extension hooks` line, run it at the point it names.

A question about how something works, or what is true, is the Ask moment
even when no task is open: answer it with `cc-ask`, from the notes under
`knowledge/production/` that match its words, and say what they record before
anything general. An empty `task list` says nothing about the project.

## One conversation, one task

At the start, show the member's open tasks (`task list`), then the plans
they drive in teammates' tasks, and ask: continue one of these, or start
something new, suggesting what their words match. A task's folder is named
for who asked; whoever drives a plan works on it there. Then
every CLI call carries `--task`, and every subagent brief names the task.
When a reply could belong to two tasks, ask which. If `task claim` says the
task is busy in another conversation, offer: look only, take over (suggested
after an hour of quiet), or start a new task.

## Teams

A member file may name the teams the member works in (`teams:`), and
`workspace.yaml` may describe them (`team list`). Teams are context only:
never a permission, a gate or a reason to refuse. At the start, know the
active member's teams. When a plan or one of its steps overlaps another
member's open task, or touches what a team works on, name the person and
their team ("Budi from payments has an open task here"). When suggesting who
checks or releases, suggest people from the asker's team first, as a hint.

## Size

Before executing, state the size in plain words. Suggest plan only, and wait
for a yes before executing (`task start --size-ok`), when the work spans more
than three repositories, has many plans, includes a data migration, or has an
operations-owned work outside the code. When one task holds several results,
propose several tasks instead (cc-task).

## Working to the goal

Implement, run the repository's checks, compare with each success criterion
and fix what falls short. Stop with options when the goal would have to
change, when the same check still fails after three fix rounds, when a
conflict cannot keep both sides, or when the next move is an outward action
nobody chose. Every branch, commit and working copy is kept.

A conflict in meaning (two tasks want different behaviour) goes to the person
as a plain question with options and a suggestion, never as a conflict marker.
A conflict with a test environment is resolved on
`<the plan's branch>--to-<env>`; a conflict with production by merging the
production branch into the plan's branch.

## Knowledge

`knowledge/production/` describes what is live: durable concepts, anchored to
code, in English, each note's header carrying its catalog line (title,
answers, terms) and the production commit it was confirmed against. Never a
task log. Each other `knowledge/<env>/` folder holds one difference file per
task there and not yet live; an empty folder means it equals production.

A task's `knowledge.md` says what it changes: one section per production note
(`## <note path>`), each line already a difference ("Refund limit: 5M
(production: 2M)"), plus `## Added` and `## Removed`. After writing or revising
it, run `task knowledge`. Only a fold after a production landing, or gathering
from repositories (`knowledge gather`, cc-setup), writes production notes.
Gathering reads each repository at its production commit, never a branch in
development. Borrowed knowledge is another team's: quote it as theirs, and
never edit, commit or push in it.

## Sources

Sources are passive material: specs, PRDs, exports, screenshots, designs.
`sources/` at the root holds what serves the whole workspace; a task's
`sources/` holds what serves that task alone, and moves to the archive with
it. Read a source only when a person, the intent or a plan names it; never
scan or search either folder, and keep no catalog of them. A knowledge note
states the fact and never names a path under either. Commit files up to
10 MB; link anything larger from a short note beside it instead. A system
design goes under `sources/system-design/`, and an intent may cite it. When a
task lands in production, offer to move what in its `sources/` serves the
whole workspace into the root `sources/`.

## Hosts

Claude Code reads CLAUDE.md, which imports this file. Codex, Cursor,
Antigravity and Muse Code read this file (Antigravity reads GEMINI.md too).
Skills live in `.agents/skills/`, which Codex, Antigravity and Muse Code read
themselves; `.claude/skills/` and `.cursor/skills/` only point there.
Docs: `.context-circuit/docs/`.
