# Environments and delivery

How the product knows where a change is, and how it gets to the next place.

## What an environment is

Production always exists. A maintainer declares any test environment beside it,
each with its branches, its deploy job, its try address and who merges there.
A repository holding several services gives each its own live branch or release
tag, so a plan names a service where the repository has them.

An environment is a branch or tag a deployment follows, not a machine. That is
what lets one question, "is this commit reachable from there", answer for every
host and pipeline.

## Where a plan is

| Answer | Evidence |
| --- | --- |
| absent | Nothing of the plan is reachable from that environment's branch |
| requested | An open request targets it |
| older version | An earlier state of the plan is there; newer commits are not |
| reverted | Its merge is there, and so is a revert of it |
| merged | Its commits are there, and no deploy job says more |
| waiting for release | Merged, where a release tag is what deploys |
| deploy failed | The deploy job for it ended in failure |
| running | The deploy job for it, or a later one holding it, succeeded |
| confirmed | A person said it works, for exactly these commits |
| unknown | The evidence could not be read; the answer names what is missing |

Reachability is judged four ways, because teams merge in different ways:

- the branch tip is an ancestor;
- a commit carries the task's trailer lines;
- the forge names the merge commit of its request;
- a trial merge would change nothing.

A squash or a rebase leaves the tip unreachable, and the last three catch it.

Code there that no task owns is counted and said, since an answer about an
environment that leaves it out is incomplete.

## The gate before production

Production may name a test environment that has to come first. It then opens
only while a confirmation there matches the current commits; a new commit makes
the confirmation stale and closes production again. Without that line the gate
is absent and each environment is simply offered.

Production is never suggested as the next step. A change confirmed in a test
environment may be meant to stay there, so the person allowed to release asks.
Who that is lives in the workspace, and the forge's branch protection is the
hard stop behind it: the CLI refuses, it does not enforce.

## Confirmation

A confirmation is bound to commits and to a person's words. A bare "ok" is
refused, because "ok" also accepts whatever was suggested last. An agent may
test a change in a test environment itself and record what it ran and saw; the
person can then accept that test, and the result is shown as agent-checked with
their name. A test of earlier commits cannot be accepted.

## One choice, several requests

The person chooses an environment once for the task. Each plan's request opens
when the plans before it are there, so a change can go through one repository,
then another, then the first again. The CLI returns the requests to open; the
agent opens them with the person's own login.

When an earlier plan in the same repository landed as a squash, merging the
later branch as it stands can silently lose part of it. Delivery asks for a
replay first, which puts only the later plan's commits on top of what landed.

A conflict with a test environment is resolved on a separate branch made for
that environment. Its code never enters the plan's own branch, or it would ride
along to production.

Owner:

- `context-circuit-source@internal/cc/where/` — the evidence and the state it
  adds up to.
- `context-circuit-source@internal/cc/forge/` — requests, pipelines and merge
  commits, read through the member's own GitHub or GitLab login.
- `context-circuit-source@internal/cc/app/delivery.go` — deliver, replay,
  confirm, evidence, land, fold, cancel and undo.
- `context-circuit-source@internal/cc/ws/config.go` — environments, services and
  what makes a declaration invalid.
