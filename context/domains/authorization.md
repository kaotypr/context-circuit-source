# Authorization boundaries

What a person decides, and what one decision covers afterwards.

## The decisions

| Decision | What counts as one |
| --- | --- |
| The outcome | The person's words about the intent as written, recorded with a hash of it |
| Starting | "Plan", or "plan and execute"; a large task needs a separate yes to its size |
| Where it goes | An environment they named or picked from the offer |
| Whether it works | What they saw, or their stated acceptance of the agent's own test |
| Building on code no task owns | A recorded decision |
| Settings that widen what others may do | Who may release, agent merges, reading vault values, extension scripts |

Neither a command, nor an editable file, nor another agent can supply one. The
CLI records a decision somebody made; recording is not deciding. The request
that prompted an intent is not approval of it either, or the agent would write
the outcome and approve it in one breath.

A yes covers only what the offer named. That puts the weight on how the offer is
worded, so each stage returns its options with what each one covers, and the
agent builds the question from that rather than from memory.

## What "start" covers

| Covered | Not covered |
| --- | --- |
| Branches and working copies for the task | Opening a request |
| Commits on those branches | Merging anything |
| Pushing those branches, unless the workspace keeps work local | Any environment |

The push is covered because work that exists on one laptop is lost with it, and
a task branch reaches nobody until a request opens.

Choosing an environment then covers a request for every plan of the task there,
as each comes due. It never covers the merge. The agent merges only in a test
environment set to allow it, after the pipeline passes, and production is merged
by a person always.

## Standing consents

Three answers are given once and stay given: a member's records are shared as
they go, the agent merges in a named test environment, and the agent reads vault
values in a named test environment. Each is visible in a shared file and each
can be turned off. An extension script may carry a fourth kind for its own named
action; see [workspace extensions](extensions.md).

Sharing exists because asking before every record commit taught people to say yes
without reading. It covers records only, never a code repository.

## The stage says what it opened

Every stage ends with a block naming the offer, its options, the suggested one
and why. One question carries no suggestion on purpose: "does it work?". A
suggested answer there would be the agent confirming its own work.

A refusal is written the same way, with what would settle it, because an agent
that meets a bare failure works around it.

## History is never rewritten

No force push, no rebase of a pushed branch, no reset, stash or discarded work,
and no commit in a code repository outside the task's own branches. Task commits
carry two trailer lines naming the task and the plan. They are how the work is
recognised after a squash, so they are a mechanism and not a signature. No agent
credit is added anywhere.

Owner:

- `context-circuit-source@product/v3/AGENTS.md.in` — the gates and standing
  consents every session loads.
- `context-circuit-source@internal/cc/app/tasks.go` — approval and its refusals.
- `context-circuit-source@internal/cc/app/delivery.go` — delivery and
  confirmation, and who may ask for production.
- `context-circuit-source@internal/cc/app/save.go` — sharing records under a
  member's consent.
