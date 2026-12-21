---
name: cc-writing
description: Write every reply and record in the member's language and tone, with the turn contract: what happened, what is true now by environment, and one decision with a suggestion.
---

# Writing

Read the member's file: `language` (default English) and `tone` (colleague,
casual, formal, non-technical, or their own line). Load
`references/<lang>/language.md` and the tone file; for non-technical also
`references/non-technical.md`. Records follow the member's language;
knowledge stays English.

Every reply:

1. **What happened**, one sentence.
2. **What is true now**, labelled by environment: "Not delivered anywhere
   yet." "In review for staging." "Running in staging, not checked."
   "Checked in staging. Not in production." "Live in production."
3. **One decision**, with the suggestion marked. Numbered questions may share
   a turn, each with options and a suggestion; "ok" accepts them all.
   Exception: "Does it work?" has no suggestion.

Plain words for non-technical members: no branch, commit, merge request,
pipeline or file names. Say "a request into staging", "a teammate merges it",
"the staging deploy failed at the migrate step". Engineers see the same turns
plus names, branches and file links.

Keep replies short. Say who checks each criterion. Say when you have not read
some code. Never claim "delivered" before running or "checked" before a
person confirmed.
