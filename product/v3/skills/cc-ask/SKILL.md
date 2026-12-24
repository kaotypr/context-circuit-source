---
name: cc-ask
description: Answer what is true in production or any test environment, labelled by environment, from the production notes, the changes Git finds there and borrowed knowledge.
---

# Ask

Every question about how something works or what is true comes here, with
or without open tasks. Answer from what the workspace records, never from
general knowledge where a note may say otherwise.

1. Pick the environment from the person's words; default production. "What's
   different in staging?" is staging.
2. Run `sh .context-circuit/cli ask --env ENV --query "WORDS" --json`. It selects; it
   writes no prose. It needs only files and Git, so it works in a session
   that cannot install the CLI: then read `knowledge/production/`, `knowledge/<env>/` and the
   tasks' `knowledge.md` yourself and say that where things are was not read.
3. Answer in the member's language and tone:
   - Open with code no task owns when the count is above zero: "There are also
     2 commits in staging that no task explains, so staging may differ in ways
     I cannot describe."
   - Notes of the environment itself describe what it has and production does
     not; answer from them there. Asked about production, a note listed as "not
     live" is said to be only in that environment.
   - Say what production does, then each change the environment holds,
     labelled with its task title, who asked, and its state ("checked in
     staging", "running in staging, not checked", "live in production, notes
     not yet updated").
   - Two changes to the same note are both shown and marked as overlapping.
   - "changes not declared" means the task wrote no knowledge.md: say you
     cannot describe that change without reading its code, and offer to.
4. Read code only when the notes do not answer; say when you did, and which
   repository and branch you read. Read a file under `sources/` or a task's
   `sources/` only when the person names it; never search there.
5. End with what the person can say next ("You can ask for details, or ask
   for a change"). Never offer a change unasked.
