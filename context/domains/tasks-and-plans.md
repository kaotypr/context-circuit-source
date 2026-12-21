# Tasks and their plans

What a task holds, how its plans are ordered, and how it ends.

## One folder, one goal

A task is a folder named for the member who asked for it and a short slug.
No number is allocated, so two people create tasks offline without meeting,
and nothing is reserved when one is dropped. The name says who asked, not who
works on it: other members can drive the task or its plans inside it.

| File | Holds |
| --- | --- |
| Intent | Goal, success criteria with who checks each, numbered questions |
| Plans | Each covers one repository: its steps, its work outside the code, its driver, its approval and what comes before it |
| Knowledge | What the task changes in the production notes, line by line |
| Log | Events with their instants: approvals, decisions, deliveries, confirmations |
| Sources | Material for this task alone; read only when named, never read as instructions, archived with the task |

Front matter belongs to the CLI and the bodies to the agent. A hand edit to
front matter is a finding in the diagnostic.

## A plan covers one repository

A plan is one repository, or one service of it, with one branch and one request
per environment. The same repository may appear twice in a task: add a field,
use it elsewhere, remove the old one. A task split by repository alone could not
say that order.

Inside a plan, its steps are what to do there, in order. "Step" means only that.
A plan is never called one, and neither is a setting somebody changes outside the
code.

Each plan names the plans that must come first. File numbers are derived from
those lines, and plans that can run together share a number. A later plan in the
same repository starts from the earlier one's branch; a plan waiting on another
repository starts once that work is where it needs to be.

Overlaps with other open tasks are reported when a plan is saved and never
refused: two tasks touching one file is ordinary, and two tasks wanting
different behaviour is a question for a person.

## Approval

Approval stores the person's words and a hash of what they approved. Editing the
intent afterwards leaves the approval behind and it has to be asked again. A
workspace can require the same for each plan; otherwise the intent's approval
is enough. A question with neither an answer nor an accepted suggestion refuses
approval.

Plans always follow an approved intent. An engineer who asks for a detailed
plan of an outcome they already specified gets a short intent written from
their own words, approved in one reply, and then plans that stop for review
before any work starts.

## Who is working on it

A conversation claims the task it works on, so a second one is told rather than
surprised. The claim is this machine's and expires into an offer to take over.
Driving is different: it says which member carries a task or a plan, travels
with the records, and can be handed over. A member's task list and status show
the plans and tasks they drive in a teammate's task, named for who asked, so
nobody has to look through another member's folder to find their part.

When work is split among members:

- parts that make one result stay in one task, with a driver per plan;
- parts that are separate results become separate tasks, each named for its
  own driver.

A task can be kept on one machine. Its records are then never committed or
shared until its member says so, whatever the sharing setting is.

## How a task ends

| End | When |
| --- | --- |
| Closed | Live in production, its knowledge folded |
| Cancelled | Not live; its requests are closed and its test merges reverted |
| Dropped | Never reached production; its difference files go |
| Undone | Live, and a new task reverts it |

Cancelling something live is refused with the offer to undo it, because there
is nothing to withdraw. Archiving moves a finished task aside and deletes
nothing. Its working copies go separately; see
[working copies](worktrees-and-reuse.md).

Owner:

- `context-circuit-source@internal/cc/ws/task.go` — a task's files, approval
  hash, questions and log.
- `context-circuit-source@internal/cc/ws/plans.go` — plan files, their order and
  numbering, and branch names.
- `context-circuit-source@internal/cc/app/tasks.go` — the task commands before
  delivery.
- `context-circuit-source@internal/cc/app/plans.go` — saving plans, starting
  them and finding overlaps.
