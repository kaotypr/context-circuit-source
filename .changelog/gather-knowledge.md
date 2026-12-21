---
product: both
kind: added
---

`knowledge gather` starts a workspace's production notes from repositories that already exist, as "gather project context" did in 2.6. Ask the agent to gather project context from the connected repositories: it reads each one at the commit live in production, never a branch still in development, writes notes on the architecture, domain rules, flows, integrations and vocabulary, and shows them to you. On your yes, each note is stamped with the production commits it was read from and saved in one commit, or on its own branch where the workspace reviews production notes. The setup guide and the template README describe the step.
