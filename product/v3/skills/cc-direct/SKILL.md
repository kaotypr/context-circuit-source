---
name: cc-direct
description: Make a small, already-specific change on a task-named branch with no task folder, when the person said yes to the direct path.
---

# Direct change

Offer the direct path only for a small, specific change in one place (a typo,
a label, one constant), and never take it unasked: "It's a one-word text fix
in pickup-dashboard. Make it as a direct change, with no task folder?"

On yes:

1. Branch `cc/<member>/<slug>` from the freshly fetched start branch of that
   repository or service (`repo list` names it; `repo clone` when absent).
2. Make the change, run the repository's checks, commit with the trailer
   `Task: <member>/<slug>`, push.
3. If it changes what a production note means, write the difference as a
   knowledge.md would and land it like any task.
4. Stop and offer the intent (cc-task) as soon as the change needs a goal
   nobody approved, touches more than one place, or needs a decision.
5. Ask where it should go; delivery is the same as for a task (cc-deliver),
   and production stays closed until it is confirmed where the gate says.
