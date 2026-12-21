---
product: both
kind: added
---

A member can belong to one or more teams (`member add` or `member set --team T`, repeatable; `--team ""` clears them), and `team set --id T --about TEXT` describes a team in `workspace.yaml`. `team list` shows every team, what it works on and who is on it, and `member list` shows each member's teams. Teams are context for the agent only and never allow or block anything: it names the person and team behind an overlapping task ("Budi from payments has an open task here") and suggests people from your own team first when someone should check or release. When you join, the agent asks which team you are on; you can skip it.
