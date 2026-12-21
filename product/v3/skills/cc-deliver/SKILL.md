---
name: cc-deliver
description: Deliver a task to the environment the person chooses, watch it to running, help them check it, record the confirmation for those exact commits, and fold knowledge once it is live in production. Also cancel, undo, close and archive.
---

# Deliver

## Choose where

`task where --task T --json` lists every environment as open or closed with
its reason (a repository cannot reach it, not approved, work outside the code
owed, a required confirmation missing or for an earlier build, a predecessor
not live, knowledge.md checked against earlier commits, or the member not on
the release list). Offer the open ones, explain the closed ones in one line
each, and suggest what its next block suggests.

Production is never suggested after a test environment. If the member may not
release, offer to hand the task to someone who can (`task drive --to M`) or to
open draft requests naming who can release.

## Outside the code

Ask for person-owned work in plain words; draft a message for the person to send
for operations-owned work. Record each with `task decide --outside ID --done
--env ENV --text "..."` (or `--waive`). Production shows its own items again.

## Request

`task deliver --task T --env ENV` records the choice and returns the requests
to open now, one per plan. Push the branches, then open each request with the
person's own `gh` or `glab` login, from the given source branch into the given
target, title and body as given. Say "in review".

A plan's request opens only once the plans before it are in that environment
(and running, where it has a deploy job). The person's choice of environment
covers every plan of the task there: after each merge, run `task deliver`
again and open what it returns, without asking again. Never open a request it
says waits, and say what it waits for.

When it asks for `task replay`, an earlier plan in the same repository was
squash-merged, and merging this plan's branch as it is could silently lose
part of it. Run the command it names, run the checks there and push.

A conflict with a test environment: cut `<the plan's branch>--to-<env>` from
the plan's tip, merge the environment branch into it, resolve, push, and open
the request from it. Never put an environment's code into a plan's own branch.

Merge only where the environment says the agent merges, once the pipeline
passes. A person always merges production.

## Watch and check

While the session is open, re-read `task where` with backoff for up to 30
minutes. Report "running", or "deploy failed" naming the job in plain words
and offering a fix (the fix lands on the same branch; delivery repeats).
Where no deploy job exists, say plainly that whether it is running is
unknown and the person's check is the proof.

Once every plan is there, run the plans' checks and the intent's checks against the environment's try address and report
what ran and what came back. Turn person criteria into short numbered instructions
using the try address and the accounts reference (never a password). In a
test environment you may drive a browser where the host has one; never in
production. Ask "Does it work?" with no suggested answer, once for the whole
task, never per plan.

Offer to test it yourself in a test environment. When you have, record what
you ran and saw with `task evidence --task T --env ENV --text "..."`, show
the person the same evidence, and ask "Does it work?": they may accept your
test in their own words (`task confirm --accept-evidence --text "..."`,
recorded as agent-checked) or try it themselves and say what they saw. A
bare yes is refused, and a test of earlier commits cannot be accepted: test
again after new commits.

## Test secrets

Logins, tokens and other values for trying work live in the workspace vault:
`vault/<env>.age`, encrypted to every member's key. `vault list` shows what
each environment has, never the values.

- Run checks that need them with `vault run --env ENV --task T -- COMMAND`.
  Each field arrives as `CC_<NAME>_<FIELD>` (a login's 2FA code as
  `CC_<NAME>_OTP`), and their values are masked in the output. Refer to the
  variables; never print them.
- For a 2FA prompt in a browser: `vault otp ENV NAME`.
- To type a password into a browser: `vault reveal ENV NAME --task T`, only
  where the environment sets `reveal: allow`. Otherwise offer `vault run`, or
  the person logs in themselves.
- A missing value: `vault declare ENV NAME --kind login|token|value --for
  TEXT`, then offer: "Shall I open a window on your computer for you to type
  it into? I won't see it." On yes, say which account it is for and run
  `vault set ENV NAME --window`. A login asks for the user name, the password
  and an optional 2FA key, one window each. It waits up to 5 minutes per
  window, so run it with a long timeout or in the background. If it reports
  that no window can open here (a remote or cloud session, or no desktop), say
  the value has to be typed on their own computer with this workspace open,
  and offer to do it there; `check` keeps it listed as missing until then.
  Never send them to a terminal. Never open a window the
  person did not say yes to. Never ask for a secret in the chat, never write one into a record
  or a code repository, and never use one in production.
- When this computer has no vault key and the workspace has test secrets
  (`join`, `check` or a vault error says so), offer to make one: `vault key`
  shows no secret. Then tell the member in plain words that a teammate's agent
  will let them in, and that they can mention it to that teammate if it is
  urgent.
- When `status` or `check` says a member is waiting for the test secrets and
  this member can open them, offer to let them in: `vault rekey`, then share
  it. When someone leaves, rekey and offer to change those test passwords.

On a stated result ("works, the 14:30 booking got today's slot"): `task
confirm --task T --env ENV --text "THEIR WORDS"`. Anything else (a problem, a
question) is logged with `task decide`, and the fix starts.

## After the merge

When where shows it merged in a test environment: `task land --task T --env
ENV` (the difference file) and offer to bring local branches up to date
(`sync`).

Review comments: `task where` counts unresolved ones. On request, or at the
next delivery, read them, fix what is clearly asked on that plan's branch,
reply on the request, update knowledge.md if the truth changed, and say so in
one sentence. A comment that changes the goal goes to the person.

## Live in production

When the person asked for production and where shows it running there (or
merged, where no deploy job exists), fold with no extra yes: edit each
production note the task's knowledge.md names so it describes the new truth,
then `task fold --task T --note knowledge/production/NOTE.md …`. It deletes
every copy and stamps completed_at, once. A note states each fact itself and
never names a file under `sources/` or the task's `sources/`. Tell the person,
per note, before and after in one line each.

If the task's `sources/` holds material the whole workspace will need again
(a system design, a domain export), offer once to move it into the root
`sources/`; move it only on a yes. Then offer to close (`task close`), and
later to archive (`task archive`), which takes the task's `sources/` with it.

After archiving, offer to clean: `clean --task T` lists the working copies and
local branches it would remove from this machine, and what it keeps because
work there is not online. Remove with `--confirm` only on a yes.

## Hard cases

- A detail inside the goal changes: edit the intent, approve again; the next
  commit makes confirmations stale.
- "Cancel this": `task cancel`; close the requests it lists and open the
  reverts it lists, in its order, last plan first (merge them only where the agent merges). If it is live in
  production the CLI refuses and offers undo.
- "Undo this": `task undo --task T`, then deliver the new task like any other.
- Merged but deploy failed is never "delivered".
