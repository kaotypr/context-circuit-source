# The flow, step by step

This walks one change from the first question to a closed task, with one
example all the way through. [How Context Circuit works](how-it-works.md)
explains the parts; this shows them in order. You never type the commands
named here: the agent runs them, and each step says what it asks you.

**The example.** Maya, at a shop, wants refunds up to 5M to go through (today
the limit is 2M). The change touches two repositories: `shop/api`, which
checks the limit, and `shop/worker`, which pays refunds out. The workspace has
`staging`, where the agent merges, and `production`, which opens only after a
current staging check (`after: staging`).

## 1. Ask

Maya asks: "Can refunds go up to 5M?" The agent first says what is true now,
per environment, from the knowledge notes and the code: "In production the
limit is 2M; staging is the same." Then it offers once to write this up as a
task. A small, one-place fix can take the direct path instead, with no task
(skill: [cc-ask](../skills/cc-ask/SKILL.md),
[cc-direct](../skills/cc-direct/SKILL.md)).

If the request is really several results, or weeks of work, the agent says so
before writing anything, asks about scope, and proposes separate tasks,
smallest first.

## 2. Intent

On Maya's yes, the agent creates the task `tasks/maya/refund-limit/` (the
folder is named for who asked) and writes `intent.md`:

- **Goal:** refunds up to 5M go through.
- **Success criteria**, each marked "(you check)" or "(I check)": a 4M refund
  is accepted (you check); a 6M refund is refused with the limit named
  (I check).
- **Assumptions** and **Conflicts** with knowledge or other open tasks.
- **Questions**, numbered, each with options and a suggested answer: "1. All
  shops, or only Jakarta? Suggested: all shops."

(skill: [cc-task](../skills/cc-task/SKILL.md))

## 3. Approval

The agent shows the goal, the criteria and the questions, and offers:

1. Confirm all suggestions, then plan and do it
2. Confirm all suggestions, plan only
3. Change something first

Maya says "ok, plan only". Her words are stored with a hash of what she
approved (`task approve`). Editing the intent later asks for approval again.

**Plan first.** An engineer who already knows exactly what they want can ask
for the plan directly ("write the plan for raising the refund limit to 5M in
api and worker"). The agent writes a short intent from their words, with no
extra questions, asks one yes, and goes straight to planning. It always stops
at the plans.

## 4. Plans

The agent reads the code on each repository's start branch and splits the
work into plans. Each plan covers one repository, has its numbered steps, and
gets its own branch and request:

```
tasks/maya/refund-limit/plans/
  01-shop-api--add-limit.md       branch cc/maya/refund-limit--add-limit
  02-shop-worker--use-limit.md    branch cc/maya/refund-limit--use-limit  (after: add-limit)
```

`after` sets the order: the worker's request opens only once the api change
is in that environment. A repository can appear twice when it must change
again later. Above the size limit (more than three repositories, many plans,
a data migration, or work owed by operations) the agent suggests plan only
and waits for a yes. With `plan_approval: required`, each plan also needs its
own yes. With plan only, the agent can open a draft request so engineers
comment line by line, then waits for "start"
(skill: [cc-work](../skills/cc-work/SKILL.md)).

**Handing a plan to someone.** Maya says "Rina takes the worker part". The
agent records Rina as that plan's driver (`task drive --plan use-limit --to
rina`). The plan shows in Rina's own task list under "Plans you drive in
teammates' tasks", and her agent opens it with the goal, her steps and the
plan hers waits on. When the parts are really separate results, they become
separate tasks instead, each named for its own driver.

## 5. Work

On "start", each plan gets its own working copy and branch, cut from the
freshly fetched start branch, or from the earlier plan it builds on
(`task start`). The agent works to the goal: it makes the change, runs the
repository's checks, compares the result with each criterion, and fixes what
fails. Commits carry `Task: maya/refund-limit` and `Plan: add-limit`. It
writes `knowledge.md`, what the task changes in the production notes, line by
line:

```
## knowledge/production/domains/refunds.md
- Refund limit: 5M (production: 2M)
```

When everything passes, it reports the task ready to deliver.

## 6. Requests, one per plan, per environment

The agent asks where to deliver. `task where` lists each environment as open,
or closed with the reason (not approved, work outside the code owed, staging
not confirmed, or Maya not allowed to release). Maya picks staging.

`task deliver` returns the requests to open now: one per plan, in order. The
agent opens them with Maya's own `gh` or `glab` login and says "in review".
The worker's request waits until the api change is merged in staging, and
running where there is a deploy job; then the agent opens it without asking
again. Review comments are counted; on request the agent fixes them on that
plan's branch and replies (skill: [cc-deliver](../skills/cc-deliver/SKILL.md)).

The agent merges only where the environment says the agent merges, once the
pipeline passes. A person always merges production.

## 7. Staging knowledge

Right after where shows the task merged in staging, the agent records the
landing (`task land --env staging`). It writes
`knowledge/staging/maya--refund-limit.md`: the task's `knowledge.md` with a
short header (task, title, author, environment, time). So
`knowledge/production/` still says what is live, and `knowledge/staging/`
says only what staging adds on top. An empty folder means staging equals
production. Questions about staging are answered from both.

## 8. Running and checked

The agent re-reads `task where` for up to 30 minutes and reports "running",
or "deploy failed" naming the job and offering a fix. Where there is no deploy
job, it says that running is unknown and Maya's check is the proof.

Then it runs the checks and the "(I check)" criteria against staging's try
address, turns the "(you check)" criteria into short numbered steps, and asks
"Does it work?" once for the whole task, with no suggested answer. Maya
answers in her own words: "works, a 4M refund went through." That is recorded
for these exact commits (`task confirm`). A bare "yes" is refused.

The agent can also test it itself in staging and record what it ran and saw
(`task evidence`). Maya may accept that test in her own words; it is shown as
"confirmed (agent-checked, accepted by maya)". A new commit makes any
confirmation stale.

## 9. Production

Because production comes after staging, it opens only while Maya's staging
confirmation matches the current commits, and work outside the code is
settled there. Only members on `release_to_production` may ask for it; if
Maya may not, the agent offers to hand the task to someone who can. The
requests open the same way, and a person merges them.

## 10. Fold and close

Once where shows the task running in production, the agent folds it
(`task fold`): it edits `knowledge/production/domains/refunds.md` so it says
"Refund limit: 5M", shows Maya the before and after, deletes
`knowledge/staging/maya--refund-limit.md` and any other copies, and stamps
the task completed. It offers to move any material in the task's `sources/`
that the whole workspace needs into the root `sources/`. Then it offers to
close (`task close`), later to archive (`task archive`), and to clean this
machine's working copies after a preview (`clean`).

A task is done when it is closed: live in production, its knowledge folded.

## When it goes the other way

- **A detail changes** ("make it 4.5M"): the agent edits the intent and asks
  for approval again; the next commit makes confirmations stale.
- **Cancel**, before production (`task cancel`): the agent closes the open
  requests and opens reverts of the test merges, last plan first. Dropping the
  task (`task drop`) deletes its difference files.
- **Undo**, once live (`task undo`): a new task reverts the merge commits, and
  is delivered like any other.
- Merged but the deploy failed is never "delivered".
