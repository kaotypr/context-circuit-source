# Shared product knowledge

This optional catalog points to durable architecture, conventions, decisions,
terminology, domain rules, and repository relationships. Retrieve relevant
entries instead of scanning every note.

## Writing an entry

One note is one entry, and an entry is one unwrapped line. Retrieval matches
whole lines, so a wrapped entry returns a fragment carrying no link. The line
holds everything needed to choose the note without opening it:

```
- [Invoice lifecycle](domains/billing/invoice-lifecycle.md) {REPOSITORY} — when an invoice is voided rather than credited · invoices, invoicing, dunning, proration · reviewed 2026-02-04
```

Title and relative link, then the repositories the note applies to in braces,
then the question the note answers in a few words, then the terms a reader
would actually search for, then the date the note was last confirmed against
the code. A real entry names real repositories; the placeholder above cannot
collide with one, because a repository ID is always lowercase. Matching is
plain case-insensitive substring: a line holding `invoices` already answers a
search for `invoice`, and the braces stop `{api}` from also matching
`{api-gateway}`. Choose terms that separate a note from its neighbours, since a
word carried by every entry narrows nothing. When a note changes, rewrite its
terms against what it now says rather than adding to them, and split a note
whose entry would need a very long list.

Group entries under headings and order them within a group. A reader searches
this catalog for the few entries a task needs rather than reading it whole, and
the grouping keeps it easy to browse when they do. A note absent from here is reachable only by someone who already knows its
filename, and an entry naming a note that is not there is a confident miss, so
the entry and the note are written in the same edit. The `check` diagnostic
reports either half when it is missing.

## Where a note lives

A note goes in a directory named for the concern it belongs to, and its entry
sits under a heading for that same concern, so the directory listing and this
catalog tell one story rather than two. `architecture/`, `domains/`, `product/`,
`operations/`, and `references/` are a usual starting set; prefer the names this
project's own concerns suggest, and add a directory when a concern earns one
rather than in advance.

`INDEX.md` and `glossary.md` stay at the top level, because they describe the
whole project rather than one part of it. Everything else earns a directory. A
flat `context/` is what a project looks like before it has concerns to separate,
and it stops being readable well before this catalog does — which is the failure
this layout exists to postpone, since a reader who cannot guess where a note
lives is back to scanning.

## Durable content only

A note describes the project, not the machinery that produced it. Never name a
plan record, an intent record, or a file of raw supplied evidence. Those are
archived and rewritten while knowledge is meant to outlast them, and a recorded
evidence path becomes a standing invitation to read material that is supposed
to stay passive. Anchor to code instead, with the logical repository ID from
`workspace.yaml`, exact or patterned: `api@internal/billing/dunning/`, or
`web@src/features/<feature>/`.

An anchor earns its place by saying what it anchors. The readability check
accepts one in two places only: the note's closing `Owner:` block, or a table
row that pairs a path with what it owns. An anchor in a running sentence is
reported. The `Owner:` block names where the note's subject lives, one bullet per
anchor, each saying what that path owns:

```
Owner:

- `api@internal/billing/dunning/` — the retry schedule and its wind-down.
- `api@internal/billing/invoice.go` `Void` — the one path that voids rather
  than credits.
```

Use that heading and no other, so a reader learns the shape once and finds it in
every note that has one. A run of paths separated by commas is the shape to
avoid: it reads as a string rather than a list, nothing says which path answers
which question, and a reader who cannot tell them apart opens all of them, which
is the scanning a note exists to prevent.

Link freely to other notes here. Which record or which evidence produced a note
belongs in that plan record. The `check` diagnostic reports any line in a note
that crosses this boundary.

## Knowledge units

*Everything this source records about the product it builds. Groups appear here
as concerns earn them, each with its own scope line.*

- [Glossary](glossary.md) — project vocabulary and the code identifiers implementing it · glossary, terminology, vocabulary, term, jargon, naming

### The product

*What Context Circuit is for, who it serves, and the decisions behind it. How it
is built is `architecture/`.*

- [What Context Circuit is](product/what-context-circuit-is.md) {context-circuit-source} — what the product is for, the four words a person learns, and what changed from 2.6 · product, purpose, knowledge circuit, thesis, task, environment, v3, 3.0, why · reviewed 2026-12-16
- [Two products and their version lines](product/two-products-and-versioning.md) {context-circuit-source} — why the template and the CLI release separately and how a workspace pins one · version, release, pinning, version store, install, seed, migration, publication target, publication order, release request, release repository, precedence, behind, outdated cli, schema 3, cut-over, template delta, launcher, release line, variant label, GitLab, pin switch, pin guard, command name, change file, release branch · reviewed 2026-12-16
- [What each product is licensed under](product/licensing.md) {context-circuit-source} — which terms cover the CLI, which cover a workspace, why a workspace holds no license file, and where the CLI archives carry the copyright notice · license, licensing, apache, 0bsd, attribution, notice, copyright, third-party notices, archive inventory, landing page, contributing, security, code of conduct, badge, export-ignore, gitattributes · reviewed 2026-12-16

### Architecture

*How the product is built and why it is shaped that way — the seam between CLI
and agent, the command surface, the instruction layers, the file contract.*

- [The CLI and agent seam](architecture/cli-and-agent-seam.md) {context-circuit-source} — which work belongs to the Go CLI and which to the agent · seam, boundary, cli, refusals, model-blind, judgment, mechanism, packages · reviewed 2026-12-16
- [Command surface and output contract](architecture/command-surface.md) {context-circuit-source} — what the CLI exposes and how its output and failures behave · command, json, flags, help, next block, refusal, documentation parity, exit status, lock · reviewed 2026-12-16
- [How workspace behavior is taught](architecture/instruction-layers.md) {context-circuit-source} — which layer a rule belongs in and what brings it back when it applies · instruction, entry instruction, skill, layering, trigger, prohibition, turn contract, host pointer, line budget, cc-writing, gemini · reviewed 2026-12-16
- [Workspace files and safe editing](architecture/workspace-files.md) {context-circuit-source} — which files are shared, which are machine-local, and how edits and saves stay safe · file contract, shared, ignored, schema 4, save, replay, conflict, cc-unsaved, lock, atomic, dates, sources, system design, ignore, passive material, 10 MB · reviewed 2026-12-18

### Actors

*Who deals with this project, and what each one needs from it. What the product
does for them is `domains/`.*

- [Maintainer](actors/maintainer.md) {context-circuit-source} — who owns this checkout and what they need from it · actor, maintainer, ships, release, manifest, validation, versioning · reviewed 2026-12-16
- [Workspace member](actors/workspace-member.md) {context-circuit-source} — who asks, decides and checks, and what they need · actor, member, user, team, non-technical, joining, tone · reviewed 2026-12-16
- [Coding agent](actors/coding-agent.md) {context-circuit-source} — what the agent reading a workspace needs in order to act correctly · actor, agent, host, brief, refusal, output · reviewed 2026-12-16

### Coordination domains

*What the product does for a project, and the rules that govern each area. Who
it does that for is `actors/`.*

- [Tasks and their plans](domains/tasks-and-plans.md) {context-circuit-source} — what a task holds, how its plans are ordered, who carries it and how it ends · task folder, plan file, numbering, after, stack, approval hash, plan_approval, claim, driver, local task, overlap, cancel, undo, drop, archive, task sources · reviewed 2026-12-18
- [Environments and delivery](domains/environments-and-delivery.md) {context-circuit-source} — how the product knows where a change is and how it gets to the next place · staging, production, service, release tag, deploy job, running, merged, unknown, squash, trailer, gate, confirmation, evidence, request, replay, forge, gh, glab · reviewed 2026-12-16
- [Authorization boundaries](domains/authorization.md) {context-circuit-source} — which actions need a person and what one yes covers · approval, consent, gate, push, merge, start, standing consent, sharing, force push, trailer, attribution, release_to_production · reviewed 2026-12-16
- [Grounding an intent and its open questions](domains/intent-grounding.md) {context-circuit-source} — what an intent is written against and how unsettled decisions reach the person · intent, questions, options, suggested, answer, criteria, builds on, system design, cite · reviewed 2026-12-18
- [Knowledge by environment](domains/knowledge-notes.md) {context-circuit-source} — what is recorded as live, what each test environment adds, and how one becomes the other · note, production notes, difference file, knowledge.md, land, fold, stale, catalog line, terms, anchor, ask, sources warning · reviewed 2026-12-18
- [Borrowed knowledge](domains/borrowed-knowledge.md) {context-circuit-source} — how another team's knowledge repository is read without copying it · borrow, shared knowledge, read-only, mounted, push disabled, sheknows · reviewed 2026-12-16
- [Test secrets in the vault](domains/vault.md) {context-circuit-source} — where test logins and tokens live, who can read them and how they are used · vault, secret, password, age, key, rekey, 2FA, totp, otp, mask, reveal · reviewed 2026-12-16
- [Working copies and environment reuse](domains/worktrees-and-reuse.md) {context-circuit-source} — how each plan gets an isolated working copy, what is carried into it, and how it is cleaned up · worktree, branch, start branch, prepare, repair, clean, unpushed, copy-on-write, dependency, node_modules, .env · reviewed 2026-12-16
- [Subagent roles and host settings](domains/subagent-roles.md) {context-circuit-source} — what each role may do, how a brief is composed, and how model and effort reach the coding host · role, explorer, planner, worker, reviewer, model, effort, dispatch, brief, prompt, integration, review, commit, attribution, settings.local.json, roles.yaml, extensions section, extension role, role addition · reviewed 2026-12-16
- [Workspace extensions](domains/extensions.md) {context-circuit-source} — how a workspace adds work before and after stages, and agent roles, skills, and named stages beside the shipped ones, without changing them · extension, extensions.yaml, extension.yaml, manifest, hook, hook point, before, after, stage, instructions, skip, stopped, member switch, required, opt-in, default-on, remote source, pinned commit, cache, sync, ref moved, requires_cli, unchecked, extension hooks, script, run_windows, extension allow, trust, extension-trust.yaml, folder hash, consent, standing, each-time, confirm, confirmation_required, on_failure, ran, outside the lock, extension role, x- role, role_additions, like, access, returns, agent setup, override, overrides, extension skill, x- skill, skills, named stage, stage declaration, extension_skills, named_stages, skill wrapper · reviewed 2026-12-16
- [Fixed rules and overridable defaults](domains/customization.md) {context-circuit-source} — which rules an extension may change once a person allows it, and how the CLI enforces that · override, overridable default, fixed rule, repair-loop, repair loop, verify-during-execution, risk-review, delegation, extension override, allow, revoke, rounds, round limit, verifier, --override, --round, overrides block, closed list, customization · reviewed 2026-12-16
- [Changing something directly](domains/direct-changes.md) {context-circuit-source} — when a person skips the task folder, and what still holds when they do · direct, small change, quick fix, bypass, routing · reviewed 2026-12-16
- [Moving between versions](domains/upgrade-and-migration.md) {context-circuit-source} — how a workspace takes a newer 3.x, how 2.6 becomes 3.0, and what 2.6 code remains · upgrade, migrate, MANIFEST, pin, edited file, schema 4, hand-off, downgrade, legacy, 2.x · reviewed 2026-12-16

### Maintaining this source

*How this checkout is laid out, validated, and released. Not what the product
does once installed.*

- [Source layout and what ships](maintenance/source-layout.md) {context-circuit-source} — which component owns what, and what never leaves this checkout · layout, ownership, manifest, ships, embed, seed, packaging, history, knowledge tree, maintainer skills · reviewed 2026-12-16
- [Validation and release checks](maintenance/validation-and-release.md) {context-circuit-source} — how a change here is proven before it is published, and what is and is not established by tests · test, vet, format, ci, release check, build output, publish, destination-owned, knowledge tree, host behavior, change file, release branch · reviewed 2026-12-16
- [Agent tests: what agent behavior is measured](maintenance/agent-tests.md) {context-circuit-source} — what is measured about coding-agent behavior, where, why it is not CI, and what it does not prove · agent tests, scenarios, hosts, design case, surface diff, baseline, refresh, host behavior, measured · reviewed 2026-12-16
