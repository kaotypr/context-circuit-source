---
product: both
kind: breaking
upgrade: One person runs `migrate` on a clean, pulled workspace, the team reviews and merges the one commit it makes on its own branch, and every member installs CLI 3.0.0. A 2.6 CLI refuses the migrated workspace and names 3.0.0.
---

Context Circuit 3.0. Each piece of work is a task (`tasks/<member>/<slug>/`, branch `cc/<member>/<slug>`), with no IDs to set up when joining. The workspace declares its environments in `workspace.yaml` (schema 4), including repositories with several services, each with its own live branch or release tag, and where work starts. `task where` reads from Git and GitHub or GitLab, through your own `gh` or `glab` login, whether a task is requested, merged, running, confirmed, reverted or waiting for release in each environment, and counts code no task owns. `knowledge/production/` describes what is live and `knowledge/<env>/` what each test environment adds. Delivery offers each environment with the reason when it is closed, a person's confirmation is bound to the exact commits, and a production gate can require it before production. The template ships 8 skills under `.cc/` and a shorter AGENTS.md, plus GEMINI.md for Gemini CLI.
