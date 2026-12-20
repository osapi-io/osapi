---
name: build-a-reconciler
description: >-
  Build or change an osapi reconciler, the typed definition under
  internal/reconcilers/<name>/ of a loop of the controller, of an agent or of
  the NATS server that makes the observed state of osapi equal to a desired
  state. Use when asked to add a reconciler, to move a background loop to the
  reconciler framework, or when osapi dsl reconciler validate or the tests of
  internal/reconcilers fail. Not for a change on a host (build-a-behavior) or an
  API route (build-an-endpoint).
---

# Build a reconciler

The osapi binary has this skill. This file only points to it, so that the skill
has one source.

Run this command, and obey its output:

```bash
go run . skill get --name build-a-reconciler
```
