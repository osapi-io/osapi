---
name: build-a-vault
description: >-
  Build or change an osapi vault type, the typed definition of a backend that
  keeps the secrets of the fleet, such as the built-in nats in
  internal/secret/vault/natsvault. Use when asked to keep the secrets in a new
  backend, to add a key to the config block of a vault type, or when osapi dsl
  vault validate or the tests of a vault type fail. Not for a vault type in a
  module outside osapi (osapi-extension).
---

# Build a vault type

The osapi binary has this skill. This file only points to it, so that the skill
has one source.

Run this command, and obey its output:

```bash
go run . skill get --name build-a-vault
```
