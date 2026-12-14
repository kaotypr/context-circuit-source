# How Context Circuit 3 works

A person asks; the agent answers what is true in each environment; a change
becomes a task (intent, plan) that is worked on its own branch in every
repository it touches, delivered to the environment the person chooses, and
checked there. Git and the forge say where each task is; nobody updates a
status by hand.

| Where | What |
| --- | --- |
| `workspace.yaml` | repositories and their services, environments (schema 4), who may release |
| `members/<id>.yaml` | one file per member: language, tone, roles, plan review, sharing, own forge login |
| `knowledge/production/` | what is live |
| `knowledge/<env>/` | one difference file per task there and not yet live |
| `tasks/<member>/<slug>/` | intent.md, plan.md, knowledge.md, log.md, sources/ |
| `.cc/` | shipped by the template: skills, docs, launcher, installers, CLI_VERSION |
| `.local/` | this machine only: active member, checkouts, claims, forge cache |

Where a task is, per repository and environment: absent, requested, older
version, reverted, merged, waiting for release, deploy failed, running,
confirmed, or unknown (the evidence could not be read; the answer says what
is missing). A task is in an environment when its commits are reachable from
that environment's branch however they got there: the task branch tip, a
commit carrying `Task: member/slug`, the forge's merge commit for its request,
or a trial merge that would change nothing.

Where production sets `after: staging`, production opens only while a person's
staging confirmation matches the current commits. The Git host's branch
protection is the hard stop; who may ask for production is
`release_to_production`; a person always merges production.
