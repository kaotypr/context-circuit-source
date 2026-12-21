---
name: cc-task
description: Turn a request into a task: offer to write it up, write intent.md, review it with numbered questions and suggestions, and record approval with plan or plan and execute; or, for an engineer who asks for a detailed plan, write a thin intent from their words and go straight to planning. Also lists open tasks and binds the conversation to one.
---

# Task

## Arriving

Run `task list --json`. Show the member's open tasks by title, newest first,
each with its stage and what it waits on, then the rows with `asked_by`: the
plans they drive (`drives`), or whole tasks (`drives_task`), in a teammate's
task, each with who asked. Ask: continue one, or start something new,
suggesting what their words match. Bind the conversation with
`task claim --task T`. Every later call carries `--task T`.

## Driving a plan in a teammate's task

The task's folder is named for who asked; the member works on their plan
there, and the asker stays the one who approves the intent and confirms the
result. Do not walk them through the whole intent or review it again. Run
`task show --task T --json` and `task order --task T --json`, then say in a
few lines: the goal, the success criteria their plan serves, their plan's
steps, and the plans theirs waits on (its `after`), with who drives each and
whether it is there yet. Name who asked as the person to ask when the intent
is unclear. Then work only that plan with cc-work (`task start --task T
--plan P`). A question that changes what the asker gets goes to the asker:
say so, and record their answer with `task decide`.

## Offering

When the person asks for a change, first say what is true now (cc-ask), then
offer once: "I can write this up as a task and share it with your team?"
(suggested: yes). For a small, specific, one-place fix offer the direct path
instead (cc-direct). Never write a task unasked.

On yes: `task new --task <member>/<slug> --title "TITLE"`. The member is the
active member; the slug is two to four words from the request. Add
`--builds-on TASK` when it changes another task's unreleased work, or
`--bound-to ENV` when it builds on code no task owns in that environment
(after the person's recorded decision). Add `--local` when the person wants
the task kept on this machine ("keep it local"): its records are never
committed or shared, even with sharing on, until `task share --task T`.
Status and the task list show it as kept local. Never block pushes another
way.

## Plan first

When the person asks for a detailed plan of an outcome they have already
specified ("plan this", "write the plan for ..."), or brings their own plan,
they want to steer the steps, not review a write-up. Skip the offer and the
review round, not the records:

1. `task new` as above, and write intent.md from their words alone: the goal,
   the success criteria they named, and only the assumptions you must state.
   Add no question they did not leave open. Material they bring, their own
   plan included, goes in the task's `sources/` and is named in the intent.
2. In one turn, show the goal and criteria in a few lines and offer: approve
   this and plan only (suggested), or change something first. On their yes:
   `task approve --task T --text "THEIR WORDS" --proceed plan --accept-all`.
3. Plan with cc-work at the detail an engineer reviews line by line, and stop
   at plan only whatever the size. Their edits to a plan's steps are welcome;
   an edited plan is shown again before "start". Their yes to start is
   recorded first: `task approve --task T --text "THEIR WORDS" --proceed
   execute`; `task start` refuses a plan-only approval.

Never treat their request for a plan as a request to execute it.

## Too big for one task

One task is one result a person can check at once. When the request holds
several, or would take weeks, say so before writing anything, and ask about
scope first: who it is for, what the first release includes, what is out.
Give these questions no suggested answer, so a bare "ok" cannot approve a
guess. Then propose separate tasks in order, the smallest useful one first,
and write only that one; link a later one with `--builds-on` when it needs
unreleased code.

## Splitting among members

When the person asks to split work among teammates, first ask whether the
parts make one result checked together, or separate results each checked on
its own, with no suggested answer. One result: keep one task and hand each
plan to its driver (`task drive --task T --plan P --to M`); the person names
who takes each plan. Separate results: propose separate tasks as above; each
driver asks for their own, so it is named for them, and links it to the
first with `--builds-on` when it needs that one's unreleased code.

## Material and designs

Material the person brings for this task (a PRD, an export, screenshots) goes
in the task's `sources/`; material that serves the whole workspace goes in the
root `sources/`. Commit files up to 10 MB; for a larger one, write a short note
with its link instead. Read a source only when someone names it.

When a change is large enough that its shape must be settled and read before
anyone plans it (several services, a new data model, a flow across teams),
offer to write a system design first, at `sources/system-design/<slug>/`:
`design.md` with the context, the parts and how they talk, the data, the
decisions with the options weighed, and what stays open, with diagrams beside
it when they help. A design is material, not a stage: it carries no status
and no approval, and a bounded change needs none.

## Writing intent.md

Write the body below the front matter, in the member's language:

- `## Goal`: one or two sentences, what the person gets.
- `## Success criteria`: one line each, ending "(you check)" or "(I check)".
- `## Assumptions`, `## Conflicts` (with knowledge or another open task).
- `## Design`: only when the outcome rests on one, the path of the system
  design under `sources/system-design/`. The intent still states its goal and
  criteria in its own words.
- `## Questions`: numbered, only questions whose answer changes what the
  person gets, phrased as effect or cost. Under each: indented options as
  `- option`, then `Suggested: option`. Every question has a suggestion;
  `check` reports one without.

## Reviewing

Run `task show --task T --json` and present: the goal, the criteria with who
checks each, and the questions. Its next block offers, in one turn:

1. Confirm all suggestions, then plan and do it, saving the work to its own
   branch online
2. Confirm all suggestions, plan only
3. Change something first

The suggestion follows the member's `plan_review` (non-technical: plan and
do), switched to plan only above the size limit. Say "Not delivered anywhere
yet."

On the person's answer: `task approve --task T --text "THEIR WORDS" --proceed
execute|plan --accept-all` (or `--accept N` for the ones they took). A member
who said no to sharing gets "approve and share with the team" inside the
options; add `--share` when they pick it.

If the person changes a detail later ("make it 15:30"), edit the intent, show
it, and approve again: the CLI already treats the old approval as changed.
If the goal itself changes, offer a new task and keep or drop the old one.

Then continue with cc-work.
