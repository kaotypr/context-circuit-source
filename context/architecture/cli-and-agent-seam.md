# The CLI and agent seam

The division the product is built on.

> Anything that must happen identically every time belongs to the CLI.
> Anything requiring interpretation belongs to the agent, in the conversation,
> where a person can see it.

Neither side crosses. The CLI does not interpret; the agent does not improvise
what the CLI owns, such as a branch name, a plan's number, or whether a change
is running.

## What the CLI owns

| Concern | Owner |
| --- | --- |
| Commands, refusals and the decision each stage ends with | `context-circuit-source@internal/cc/app/` |
| Workspace, member, task and plan files | `context-circuit-source@internal/cc/ws/` |
| Where each plan is, from Git and the forge | `context-circuit-source@internal/cc/where/` |
| Requests and pipelines, through the member's own login | `context-circuit-source@internal/cc/forge/` |
| Git calls, with inherited repository variables stripped | `context-circuit-source@internal/cc/gitx/` |
| Test secrets | `context-circuit-source@internal/cc/vault/` |
| Extensions, roles, dispatch and locking, shared with 2.6 | `context-circuit-source@internal/workspace/` |
| Runtime reuse by filesystem cloning | `context-circuit-source@internal/cow/` |
| The blank workspace it holds | `context-circuit-source@assets_v3.go` |

## What it refuses

The refusals are the product boundary, not gaps waiting to be filled:

- It calls no model and holds no model credential.
- It launches no agent. A dispatch brief says a launch is still required and is
  never evidence that one ran.
- In a code repository it creates branches and working copies for a task. It
  never commits work there and never pushes.
- It never opens, merges or closes a request, and never deploys. It returns the
  request to open and the agent opens it.
- The only push it makes is of workspace records, under the member's own
  consent.
- A confirmation, an approval and a decision are recorded from a person's words.

Replaying a plan after a squash is the one place it writes commits to a code
branch: the same changes, put on top of what landed, on a branch made for that
environment.

Naming what would settle a refusal is not a crossing. The remedy is fixed by the
fault, and where no fixed remedy exists the CLI says a person is needed.

## What the agent owns

Understanding the request and choosing what to ask. Writing the goal, the
criteria, the plans and the knowledge. Reading code, implementing, running and
interpreting checks. Opening requests, and merging where an environment allows
it. Turning each stage's next block into one plain question.

It also owns the honesty that cannot be compiled in: saying what was tested and
what was not, which criterion the person has to check, and never calling its own
inspection an independent review.

## Why a compiled CLI

One static binary per platform needs no runtime, cross-compiles to six targets,
reaches each platform's native cloning call, and has tests that use real files
and real Git. The shell runtime it replaced offered none of that.
