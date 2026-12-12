---
name: break-a-behavior
description: Attack the root declarations of one osapi behavior as a taken-over agent would, to find a request that the root broker takes and that makes root do more than the call or the step is for. Use after osapi dsl behavior validate passes for a behavior with a declared call or a privileged step, when asked to break, attack, audit or review the root calls, privileged steps, sudo rules or privileges of a behavior, or to look for a way past the root broker. Not for a review of the code that runs as the agent, and not for a behavior that declares no call and no step.
---

# Break a behavior

The osapi binary has this skill. This file only points to it, so that the skill
has one source.

Run this command, and obey its output:

```bash
go run . skill get --name break-a-behavior
```
