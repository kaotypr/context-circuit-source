# Coding agent

Reads the instruction, runs the CLI, and does the work a member asked for.

## [How workspace behavior is taught](../architecture/instruction-layers.md)

1. **As the agent, I want the rules that must always hold to be always
   loaded,** so that a prohibition does not depend on my having recognized the
   moment it applies.
2. **As the agent, I want each moment's procedure reachable by the words a
   person actually uses,** so that a skill arrives when it is needed.

## [Command surface and output contract](../architecture/command-surface.md)

1. **As the agent, I want every stage to hand me the next decision,** so that I
   ask one clear question rather than composing the options from memory.
2. **As the agent, I want a refusal to say what it needs,** so that a failure is
   an instruction rather than a dead end I work around.
3. **As the agent, I want "could not be read" to be a value,** so that I do not
   report an absence nobody established.

## [Environments and delivery](../domains/environments-and-delivery.md)

1. **As the agent, I want to be told which requests open now and which wait,**
   so that I do not open one whose dependency is not there yet.
2. **As the agent, I want to record my own test and have a person accept it,**
   so that checking does not need them to repeat what I did.

## [Subagent roles and host settings](../domains/subagent-roles.md)

1. **As the agent, I want a brief that carries its task in full,** so that a
   delegate starts from what it was handed.
2. **As the agent, I want to integrate from what a worker reported,** so that
   delegation stays cheaper than doing the work myself.
3. **As the agent, I want a written role definition reported as written rather
   than loaded,** so that I do not claim a capability the host has not
   registered.

Owner:

- `context-circuit-source@product/v3/AGENTS.md.in` — what this actor always has.
- `context-circuit-source@product/v3/skills/` — what it opens per moment.
- `context-circuit-source@internal/cc/app/app.go` — the next block and the shape
  of every result.
