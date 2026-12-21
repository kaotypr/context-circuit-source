# Workspace member

Asks, decides and checks, in a workspace of one or of many. May never have
opened a terminal.

## [Grounding an intent and its open questions](../domains/intent-grounding.md)

1. **As a member, I want the outcome written down before code is read,** so that
   I approve what the agent understood rather than what I happened to type.
2. **As a member, I want questions numbered with a suggestion each,** so that I
   can say "ok" to the rest and answer only the one I care about.

## [Authorization boundaries](../domains/authorization.md)

1. **As a member, I want one "start" to cover the setup it obviously needs,** so
   that I am not asked four times for one decision.
2. **As a member, I want where a change goes and every production merge to stay
   with people,** so that nothing reaches others without one of us.

## [Environments and delivery](../domains/environments-and-delivery.md)

1. **As a member, I want to hear "in review", "running" and "checked" as
   different things,** so that I do not tell a customer something is live when it
   was only merged.
2. **As a member, I want steps to try the change and a question with no
   suggested answer,** so that my confirmation means I looked.
3. **As a member who may not release, I want to be told who can,** so that a
   closed door comes with a name.
4. **As a member of one of several teams in a workspace, I want the agent to
   name whose open task my plan overlaps and which team they are on,** so that
   I know who to talk to. Teams are context only; they never allow or block
   anything.

## [Tasks and their plans](../domains/tasks-and-plans.md)

1. **As a member, I want my open tasks and what each waits on when I arrive,** so
   that I can continue without remembering where I stopped.
2. **As a member, I want a task kept on my machine until I share it,** so that I
   can try an idea without the team reading it.

## [Knowledge by environment](../domains/knowledge-notes.md)

1. **As a member, I want an answer to say where it is true,** so that I do not
   describe a test environment to somebody using production.
2. **As a member, I want to read another team's knowledge here without copying
   it,** so that nobody maintains a second version that drifts.
3. **As a member who writes in my own language, I want replies in it and in the
   tone I chose,** so that they read like my team wrote them.

## [Test secrets in the vault](../domains/vault.md)

1. **As a member, I want to give the agent a test login without writing it in
   the chat,** so that it can check the change and nobody reads the password
   later.

## [Working copies and environment reuse](../domains/worktrees-and-reuse.md)

1. **As a member, I want my own uncommitted files left alone,** so that letting
   the agent work in this workspace is not a gamble.

Owner:

- `context-circuit-source@product/v3/AGENTS.md.in` — the turn contract and the
  gates this actor relies on.
- `context-circuit-source@internal/cc/app/` — the refusals that protect their
  decisions.
