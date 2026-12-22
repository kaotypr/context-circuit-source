# Command surface and output contract

The seam made concrete. A person never types these commands; the agent learns
them from the shipped reference, so one that drifts from it is a command the
agent will get wrong.

## Shape

Commands are grouped by the moment in a conversation that needs them:

| Moment | Commands |
| --- | --- |
| Arrive | `status`, `task list`, `join` |
| Ask | `ask`, `check`, `sync` |
| Write it up | `task new`, `show`, `approve`, `decide` |
| Plan and work | `task plan`, `order`, `start`, `report`, `overlaps`, `claim`, `drive`, `knowledge` |
| Deliver and check | `task where`, `deliver`, `replay`, `confirm`, `evidence`, `land`, `fold` |
| End | `task cancel`, `undo`, `close`, `drop`, `archive`; `clean` |
| Set up | `init`, `member`, `repo`, `env`, `release`, `borrow`, `knowledge gather`, `agent`, `extension` |
| Versions | `upgrade`, `migrate`, `version` |

Global flags go before the command or after it, because a caller adding one to a
line already typed puts it at the end.

## Properties that make it usable by an agent

**Every stage ends with a next block.** It holds the offer, the options with
what each covers, the suggested one and why. Composing that in each skill let
the wording drift from what the command would do.

**Structured output on demand.** Errors go to the error stream with a nonzero
exit and never mix into a structured result.

**One bounded operation each.** Starting cuts branches and makes working copies
and runs no install. Delivering records a choice and returns the requests, and
opens none.

**Refusals are explicit.** Each names its reason and what settles it. A refusal
whose answer is a list still returns the list.

**Doubt is a value.** A failed fetch or a forge that did not answer is reported
beside the result it weakens, and never read as "not there".

**The caller's own work comes first**, newest first, with what each task waits
on.

**Reading takes no lock.** Writing does, for the workspace as a whole.

## Extension points

Landing, folding, closing and archiving fire their own extension points, because
the CLI sees them happen. The others belong to work only the agent sees, so the
command before each one prints the line to run. See
[workspace extensions](../domains/extensions.md).

## Documentation parity

The shipped reference is the CLI's own help text. A test compares them, so a
command cannot change without its documentation.

Owner:

- `context-circuit-source@internal/cc/app/app.go` — the command table, global
  flags, and the result and next-block shapes.
- `context-circuit-source@product/v3/docs/commands.md` — the reference shipped to
  a workspace.
- `context-circuit-source@internal/cc/app/` — one file per group of commands.
