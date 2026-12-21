---
name: cc-setup
description: Create a workspace, join one, install or upgrade the pinned CLI, borrow another team's knowledge, connect repositories with their services and live branches, declare environments and the production gate, and migrate a 2.6 workspace.
---

# Setup

## Install the CLI

The launcher refuses when the pinned version is missing. Install it with
`sh .cc/install.sh --version "$(cat .cc/CLI_VERSION)"` (Windows: `.cc/install.ps1`).
No admin rights are needed. Install for the agent's own OS and architecture.

## A new workspace (maintainer)

1. Create the workspace repository from the template release (at SiCepat
   under `crews/<project>-workspace`), clone it, install the CLI.
2. `init --name N --purpose P --member ID --member-name NAME --role
   maintainer`. Ask the sharing question it returns.
3. Ask who is on the team; draft a member file each (`member add`), with
   language, tone (non-technical for people who do not read code),
   plan_review and their teams if the team works in more than one
   (`--team T`, repeatable; `team set --id T --about TEXT` describes one).
   Show them and save on yes.
4. For each repository: clone it, then `repo propose --path P` reads its
   branches, tags and pipelines. Show the proposal (services, each one's live
   branch or tag, deploy jobs, and that work starts from each service's live
   branch) and save on yes with `repo connect`. Nothing guessed is saved
   without a yes. Settle the start branch with the repository's engineers.
   Write `knowledge/production/git-flow/<repo>.md`.
5. Test environments: `env add NAME --branch B --deploy JOB --try URL
   --accounts REF`. On the first one, offer the production gate (`env set
   production --after NAME`, suggested yes). Offer to declare the test
   accounts and tokens checks need (`vault declare`); on a yes, run
   `vault key` yourself (it prints no secret), then offer a window for each
   value: `vault set ENV NAME --window` (cc-deliver, Test secrets).
6. Who may release: default the maintainers; `release set` to change it.
7. Offer to write production notes from what is live.
8. `env check` must pass. Tell the maintainer to protect each production
   branch and tag in the Git host; that is the real lock.

A workspace with production only needs no gate: delivery works as in 2.6 plus
deploy watching.

## Joining

The person needs their own GitHub or GitLab access. If `gh` or `glab` is not
signed in, start `gh auth login --web` (or `glab auth login`) yourself and tell
them to finish it in the browser window that opens. Clone the workspace,
install the pinned CLI, then `join MEMBER`: it saves their own gh or glab
login in their member file. Ask the sharing question it returns, in their
language. Then ask, skippable, "Which team are you on?", offering the teams
`team list` shows; save an answer with `member set --id MEMBER --team T`.
If `join` says the workspace has test secrets, offer to make this
computer's vault key (`vault key`), then tell them a teammate's agent will let
them in. Code repositories are cloned only when a task needs them.

A maintainer can change teams in plain words ("put Rina on the payments
team"): `member set --id rina --team payments`, repeating `--team` for each
team she keeps; `--team ""` clears them. Teams only inform the agent; they
never allow or block anything.

After joining on any machine, `agent setup` writes the role definitions and
extension skills, when the workspace uses them.

## Borrowed knowledge

`borrow add --id ID --url URL` reads another team's knowledge repository
here. It is recorded for everyone and cloned read-only; `ask` searches it and
`sync` keeps it current. On a teammate's computer that lacks it, their agent
runs `borrow clone --id ID`.
Quote it as theirs, never copy it into this workspace's notes, and never
commit in it.

## A newer 3.x

`upgrade --to VERSION` previews. If that CLI is not installed, the refusal
names the install command. On yes, `--confirm` makes one commit on branch
`cc-upgrade-VERSION` for the team to review. Files the workspace edited are
kept and listed: bring the new text into those by hand on the same branch.
After the merge each member's agent pulls and installs that version when the
launcher asks for it.

## A moved workspace

If a workspace or checkout was moved and working copies stop responding, offer
`worktree repair`.

## From 2.6

On a clean, pulled 2.6 workspace: `migrate` previews; on yes, `migrate
--confirm` makes one commit on branch `cc-migrate-3.0.0`. Ask once whether
`context/` described production, listing the notes it names. The team reviews
and merges it as one workspace request; then each member's agent installs
3.0.0 and runs `join` once on that computer.
(`upgrade` does the same there.) Role settings, extensions and borrowed
knowledge come along; scripts of extensions ask to be allowed again.
