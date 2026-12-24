<p align="center">
  <img src="assets/readme/context-circuit-logo.webp" alt="Context Circuit" width="480">
</p>

<h1 align="center">Context Circuit</h1>

<p align="center">
  <strong>Ask what is true in any environment, ask for a change, and see it running where you chose, in one conversation with your coding agent.</strong>
</p>

<!-- Each product's release badge reads the repository that publishes it: the
     template here, the CLI where its source is built. Publication fills the
     release badges and links, and the license link, for the forge that
     published this template. On GitHub, date ordering avoids a semver sort that
     cannot parse a prefixed tag. -->
<p align="center">
  <a href="__TEMPLATE_RELEASES_URL__"><img alt="Workspace template release" src="__TEMPLATE_RELEASE_BADGE__"></a>
  <a href="__CLI_RELEASES_URL__"><img alt="CLI release" src="__CLI_RELEASE_BADGE__"></a>
  <a href="__TEMPLATE_LICENSE_URL__"><img alt="License" src="https://img.shields.io/badge/license-0BSD-2f855a"></a>
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#how-a-change-moves">How a change moves</a> ·
  <a href="#what-stays-yours">What stays yours</a> ·
  <a href="#workspace-layout">Workspace layout</a> ·
  <a href="#documentation">Documentation</a>
</p>

Coding agents are good at changing code. The harder problem is knowing what is
live, what is only in staging, what the change was for, and who decided it,
across sessions, repositories and people.

Context Circuit gives an agent a shared workspace for that. You ask in plain
words; the agent reads the project's knowledge and code, writes down what you
will get, does the work on its own branches, delivers it to the environment you
choose, and tells you what is true there. The CLI does the bookkeeping, and you
decide the outcome and every outward action.

## The four words

| Word | Meaning |
| --- | --- |
| Task | One goal someone asked for |
| Intent | What you get, and how we will know it works |
| Plan | How: each covers one repository, with its steps, its own branch and its own request |
| Environment | Production, and the test environments your project declares |

You never need branch names, IDs or commands.

## Quick start

### 1. Create the workspace

Use [Tembiter](https://www.npmjs.com/package/tembiter) to create a clean project
from a tagged release of this template. Take the tag from the releases page:

```sh
npx tembiter init \
  --template __TEMPLATE_REPO_URL__ \
  --tag v__TEMPLATE_VERSION__ \
  --target acme-workspace

cd acme-workspace
```

It copies the workspace files without this repository's history. This page, the
license and the changelog stay here. It needs Node.js 20 or later.

### 2. Ask the agent to set it up

Open the folder in Claude Code, Codex, Cursor, Antigravity or Muse Code and say:

```text
Install Context Circuit and set up this workspace for me.
```

The agent installs the CLI version this workspace pins, without admin rights,
asks for the project's name, purpose and people, then connects your
repositories. It reads each one's branches and pipelines, shows what it
proposes, and saves only what you confirm.

### 3. Gather what the project already knows

Before the first change, ask the agent to learn what is already live in every
connected repository:

```text
Gather project context from all connected repositories and write it down as
production knowledge.
```

It reads each repository at the commit running in production, never a branch
still in development, and writes notes on the architecture, domain rules,
flows, integrations and vocabulary under `knowledge/production/`. You see
them before they are saved, and each note records the production commit it
was read from. Later tasks start from these notes instead of rediscovering
the product from code, and every change that goes live keeps them current.

If another team keeps knowledge your project relies on, the agent can borrow
it instead of copying it: say which repository it is.

### 4. Join an existing workspace

Clone it, open it in your agent and say who you are:

```text
Set me up in this workspace. I am Maya.
```

### 5. Ask for something

```text
What is the refund limit in production?
Raise the refund limit to 5 million.
Where are we?
```

## How a change moves

1. **Intent.** The agent reads the project's knowledge and code, then writes the
   goal, how it will be checked, its assumptions, and numbered questions with a
   suggested answer each. Nothing starts until you approve it.
2. **Plans.** Each covers one repository and lists its steps. They run in order where order matters and in
   parallel where it does not.
3. **Work.** Each plan runs in its own working copy on its own branch. The agent
   runs the repository's checks and compares the result with each criterion.
4. **Delivery.** One request per plan into the environment you chose. The agent
   watches the pipeline and tells you when the change is really running.
5. **Check.** You try it and say what you saw. Where production waits for a test
   environment, only a current check there opens production.
6. **Live.** The project's knowledge is updated from what went live.

A question about any environment is answered from that environment, so a change
that is only in staging is never described as live.

## What stays yours

- Approving a goal, and answering its open questions.
- Every request, merge, revert and deletion. A person always merges production.
- Whether your task records are shared with the team as you go.
- Secrets. Context Circuit keeps none: test logins stay in your password
  manager, or with an extension your team installs for them.

## Workspace layout

```text
workspace.yaml        repositories, services, environments, who may release
members/              one file per person: language, tone, roles
knowledge/
  production/         what is live, with a glossary
  <environment>/      what differs there, while a task is not yet live
tasks/<member>/<slug>/  intent, plans, knowledge change, log, sources
sources/              reference material for the whole workspace
roles.yaml            optional settings for the agent roles
extensions.yaml       optional extra work before or after each stage
.context-circuit/     shipped files: docs, launcher, installers, pin
.agents/skills/       the agent skills; .claude/ and .cursor/ point here
.local/               this machine only, ignored by Git
repositories/         code checkouts, ignored by Git
.worktrees/           working copies per task and plan, ignored by Git
```

Everything shared is ordinary Markdown and YAML in Git.

## Newer versions

Ask the agent to upgrade. It shows what will change, then makes one commit on
its own branch for the team to review. Files your team edited are kept and
listed, never overwritten.

## From 2.6

On a clean, pulled 2.6 workspace, install the 3.x CLI and ask the agent to
migrate. It shows what will move first, asks which test environments you have
and which notes describe work that is not live yet, then makes one commit on its
own branch for the team to review. Nothing on the main branch is rewritten in place.
Extensions, role settings and borrowed knowledge come along.

## Documentation

Inside a workspace: [`.context-circuit/docs/flow.md`](.context-circuit/docs/flow.md) walks one change
from request to close, `.context-circuit/docs/how-it-works.md` explains the model, and
`.context-circuit/docs/commands.md` lists every command. Guides are on the
[website](https://context-circuit.kaotypr.com).

## License

This template is licensed under [0BSD](__TEMPLATE_LICENSE_URL__), which asks
nothing of the project it is copied into. The CLI is released separately under
the Apache License 2.0.
