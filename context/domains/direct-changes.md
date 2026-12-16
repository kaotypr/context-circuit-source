# Changing something directly

The lane a person takes when their request is already the specification.

## Why the path exists to be skipped

The intent gate protects against one specific risk: an agent's reading of a
request drifting from what the person meant. Writing the outcome down and having
it approved is how that drift is caught before any code is touched.

Where the request already fixes the outcome — rename this flag, raise this
timeout, correct this message — nothing was derived, so there is nothing derived
to approve. That path then buys protection against a risk that is not
present, and the cost is real: a candidate released with only the planned path
made small changes annoying enough to avoid, which is how a product stops being
used for the work it should be easiest at.

## Two lanes, one difference

| | Planned path | Direct lane |
| --- | --- | --- |
| What approves it | The person approves the written intent | The request itself, because nothing was derived |
| Records | A task folder | None |
| Where it runs | A working copy on each plan's branch | One branch, named for the member and the change |
| How it is recognised later | Branch, trailer lines, request | Branch, trailer line, request |
| Knowledge | Difference landed, then folded | The same, when a note's meaning changes |

Every other gate is identical: where it goes, the merge, and whether it works
each still need a person, and production stays closed until the gate before it is
met.

## The person routes, not the agent

The agent may offer the lane where a request is already its own specification. It
never takes it unasked.

That asymmetry is deliberate. An agent weighing ceremony against convenience
mid-task reliably chooses less ceremony. Leaving the routing with the person keeps the bypass a
decision someone made rather than a habit an agent formed.

## Where it stops

The lane fits a change whose outcome is settled. It stops as soon as that is no
longer true:

- the change reaches a second repository, or must be coordinated with planned
  work;
- settling it needs a decision the person has not made;
- the fix reveals the real problem is somewhere else;
- the reading needed to make it safely is large enough to have been a plan.

Stopping means saying what was found and offering the intent, with correct work
left in place. A change that grew past the lane and was carried through anyway is
an unrecorded feature nobody approved — the exact outcome the gate exists to
prevent, reached by the route that was supposed to be cheap.

Owner:

- `context-circuit-source@product/v3/skills/cc-direct/SKILL.md` — the procedure
  and where it stops.
- `context-circuit-source@product/v3/AGENTS.md.in` — the offer, which is never
  taken unasked.
