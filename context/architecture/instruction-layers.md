# How workspace behavior is taught

A generated workspace teaches its agent through three layers. Which layer a
rule belongs in is decided by one question: **what will bring this rule back at
the moment it applies?**

## The three layers

| Layer | Carries | Reached by |
| --- | --- | --- |
| Entry instruction | The turn contract, the gates, the standing consents, what is never done | Always loaded |
| Skills | One per moment of the conversation: task, work, deliver, ask, direct, setup, extend, writing | The moment, named in the entry instruction's table |
| Command output | The next decision, and the line to run for an extension | Running the command that makes it due |

The last one is the strongest. A pointer that arrives in output the agent is
about to act on is followed more often than a rule read at session start, so a
step that can be printed by the command before it is.

## Why a prohibition never becomes a skill

A skill is retrieved by an agent that has recognized its moment. That works for
procedure and fails for prohibitions, because nothing makes an agent load a
do-not-push skill before pushing. So gates stay resident, and a skill may repeat
one but is never the only place it is written.

## The turn contract

Every reply says what happened, what is true now by environment, and one
decision with a marked suggestion. It is resident because it shapes every turn.
Its one exception, that "does it work?" carries no suggestion, is next to it for
the same reason.

## Writing for the person

One skill crosses every moment: how to write what a person reads. It holds
per-language and per-tone files the agent opens only for the member it is
writing to, so a tone not in use costs nothing. Gates, commands and headings stay
English whatever the language.

## The host constraint

Hosts find skills in different folders. The shipped bodies sit in
`.agents/skills/`, which Codex, Gemini CLI and Muse Code read themselves, and
Claude Code, Cursor and Gemini CLI get a small pointer each in their own folder,
generated from the skill's own name and description, so the pointers cannot
drift from it. Gemini CLI prefers `.agents/skills/` when both hold a skill, so
its pointers only make the folder discoverable. Claude Code and Gemini CLI read
the entry instruction through an import in a file of their own; Codex, Cursor
and Muse Code read it directly.

The entry instruction has a line budget held by a test, because everything in it
is paid for in every session.

Owner:

- `context-circuit-source@product/v3/AGENTS.md.in` — the entry instruction.
- `context-circuit-source@product/v3/skills/` — the skill bodies.
- `context-circuit-source@product/v3/docs/` — the explanation and the command
  reference.
- `context-circuit-source@scripts/release-manifest-v3.txt` — where each file
  lands in a workspace.
- `context-circuit-source@assets_v3.go` — the generated host pointers.
