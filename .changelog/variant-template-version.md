---
product: cli
kind: fixed
---

A workspace made by or moved to a variant build, such as `3.0.0-acme.1`, now records the variant's own template version. Migrating from 2.6 used to record plain `3.0.0`, and a new workspace was offered an upgrade that only changed its template version to `3.0.0`. Workspaces on the public releases are not affected.
