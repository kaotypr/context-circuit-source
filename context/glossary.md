# Glossary

Words this project uses with a specific meaning, and where each one lives in
code. Add a term the first time someone has to ask what it means. Keep rows
alphabetical, so two members adding terms from separate clones conflict on one
row rather than on one section.

Keep a meaning to a single sentence. A term needing more than that belongs in
its own note, linked from the catalog, with the row pointing there. Write code
anchors with the logical repository ID from `workspace.yaml`, never a local
checkout path, and name the identifier whenever the code calls the thing
something else. That mapping is the reason this file exists: a reader searching
the repositories for the business word finds nothing without it.

| Term | Meaning | Code |
| --- | --- | --- |
| Borrowed knowledge | Another team's knowledge repository read here and never written | `context-circuit-source@internal/cc/app/borrow.go` |
| Claim | This machine's mark that one conversation is working on a task | `context-circuit-source@internal/cc/app/tasks.go` `claimTTL` |
| Confirmation | A person's own words that a change works, bound to exact commits and one environment | `context-circuit-source@internal/cc/app/delivery.go` |
| Coordinator | The main agent session that interprets, dispatches, integrates and reports | `context-circuit-source@product/v3/AGENTS.md.in` |
| Copy-on-write reuse | Cloning a checkout's ignored runtime entries into a new working copy by filesystem cloning | `context-circuit-source@internal/workspace/reuse.go` |
| Difference file | What one task changes in the production notes, copied to each test environment it is in | `context-circuit-source@internal/cc/app/knowledge.go` `diffPath` |
| Dispatch brief | The whole prompt for one subagent, which the CLI writes and never launches | `context-circuit-source@internal/workspace/v3.go` `DispatchTask` |
| Driver | The member who carries a task or a plan, recorded and shared, unlike a claim | `context-circuit-source@internal/cc/ws/plans.go` `Plan` |
| Environment | Production or a declared test environment: a branch or tag a deployment follows | `context-circuit-source@internal/cc/ws/config.go` `Environment` |
| Evidence | The agent's own recorded test of exact commits, which a person may accept as their confirmation | `context-circuit-source@internal/cc/app/delivery.go` |
| Extension | A folder with a manifest that adds instructions and scripts before and after stages | `context-circuit-source@internal/workspace/extensions.go` `Manifest` |
| Fold | Writing a live task's differences into the production notes and deleting every copy, once | `context-circuit-source@internal/cc/app/delivery.go` |
| Gate | The test environment production requires a current confirmation in before it opens | `context-circuit-source@internal/cc/ws/config.go` `Environment` |
| Hook point | A stage's before or after moment where extensions add work, written "after work" | `context-circuit-source@internal/workspace/v3.go` `V3Stages` |
| Intent | The goal, success criteria and questions a person approves before code is read | `context-circuit-source@internal/cc/ws/task.go` |
| Land | Copying a task's difference file to an environment once Git finds the task there | `context-circuit-source@internal/cc/app/delivery.go` |
| Local task | A task whose records stay on this machine until its member shares it | `context-circuit-source@internal/cc/app/save.go` `localTaskOf` |
| Next block | The offer, options, suggested option and reason each stage ends with | `context-circuit-source@internal/cc/app/app.go` `Next` |
| Pin | The CLI version a workspace records and its launcher runs | `context-circuit-source@internal/cc/app/pin.go` |
| Plan | The part of a task that covers one repository: its steps, its own branch and one request per environment | `context-circuit-source@internal/cc/ws/plans.go` `Plan` |
| Replay | Putting only a later plan's commits on top of an earlier one that landed as a squash | `context-circuit-source@internal/cc/where/where.go` `ReplayOf` |
| Sharing | A member's standing consent for their workspace records to be committed and pushed | `context-circuit-source@internal/cc/app/save.go` `Save` |
| Step | One item of work inside a plan, in order; nothing else is called a step | `context-circuit-source@internal/cc/ws/plans.go` `StepsHeadings` |
| Task | One goal somebody asked for, a folder named for its member and a slug | `context-circuit-source@internal/cc/ws/task.go` `TaskName` |
| Trailer lines | The two lines in a task commit that let it be recognised after a squash or rebase | `context-circuit-source@internal/cc/where/where.go` `planCommits` |
| Unit | A repository, or one service of it, that a plan works on and an environment deploys | `context-circuit-source@internal/cc/ws/config.go` `Unit` |
| Unowned code | Commits in an environment that no task accounts for | `context-circuit-source@internal/cc/where/where.go` `UnownedCode` |
| Vault | Test secrets of one environment in a committed file encrypted to every member | `context-circuit-source@internal/cc/vault/vault.go` |
| Working copy | The Git worktree one plan is worked on in | `context-circuit-source@internal/cc/app/clean.go` `taskCopies` |

A word meaning different things in different repositories keeps one row per
repository, so the collision stays visible instead of resolving to whichever
row was written first.

| Term | Repository | Meaning |
| --- | --- | --- |

No term currently means different things in different repositories; this
workspace binds one.

Leave out general English, generic technology vocabulary, and the coordination
words this workspace product defines for itself.

_Reviewed: 2026-12-16._
