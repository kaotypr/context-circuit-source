---
product: both
kind: fixed
---

`task start` no longer starts work after an approval for planning only. It refuses until the person's yes to start is recorded with `task approve --proceed execute`, which keeps the suggestions they already accepted. It also refuses a plan still at its empty skeleton, before any branch or working copy is made. The skills record that yes before they start.
