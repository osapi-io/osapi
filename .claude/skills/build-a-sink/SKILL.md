---
name: build-a-sink
description: >-
  Build or change an osapi sink type of the audit log, the typed definition
  under internal/sinks/ of a receiver that the controller pushes each audit
  entry to, such as a webhook, a syslog server or an OTLP log receiver. Use when
  asked to send the audit log to a new receiver, to add a key to the config
  block of a sink type, or when osapi dsl sink validate or the tests of
  internal/sinks fail. Not for a sink type in a module outside osapi
  (osapi-extension).
---

# Build a sink type

The osapi binary has this skill. This file only points to it, so that the skill
has one source.

Run this command, and obey its output:

```bash
go run . skill get --name build-a-sink
```
