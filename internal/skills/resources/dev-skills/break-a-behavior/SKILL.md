---
name: break-a-behavior
description: Attack the root declarations of one osapi behavior as a taken-over agent would, to find a request that the root broker takes and that makes root do more than the call or the step is for. Use after osapi dsl behavior validate passes for a behavior with a declared call or a privileged step, when asked to break, attack, audit or review the root calls, privileged steps, sudo rules or privileges of a behavior, or to look for a way past the root broker. Not for a review of the code that runs as the agent, and not for a behavior that declares no call and no step.
---

# Break a behavior

The agent of osapi runs as the `osapi` user, with no root. The root broker runs
only what a behavior declares: a call, which is one program with the exact shape
of its arguments, or a privileged step, which is a function of osapi that checks
its input as root. A taken-over agent can send each request that the broker
takes. Thus each declaration must be safe when the checks of the agent are
skipped.

This skill looks for a way past: a request that the checks of the broker pass,
and that makes root do more than the call or the step is for. Each way past
becomes a check that fails first, then a fix of the declaration.

The broker and the tests run the same matcher, and the fake host runs a step in
the process, through the guard of its paths. Thus the skill needs no host.

## 1. Read the declarations

Read the rule first, then the declarations of the behavior on each platform:

```bash
go run . dsl behavior spec get                     # the Root and Privileged terms: the rule
go run . dsl behavior privileges get --name <name> --platform debian --json
go run . dsl behavior privileges get --name <name> --platform suse --json
go run . dsl behavior privileges get --name <name> --platform linux --json
```

A call or a step with `root_equivalent: true` gives root by its declaration.
Check that the docs page of the behavior says so, and attack only its `refuses`:
a value that no refusal names, and that also gives root, is a way past. Attack
each other call and step in full.

## 2. Attack each declared call

The probes of `RootCall.Probes()` (`internal/behavior/rootmatch.go`) already try
an extra argument, a separator, an option, a value over the bound, `../` and a
changed literal. Look past them. For each argument, find a value that the shape
matches and that root reads in a different way:

- a value of a class that names a different file, unit or item: an absolute
  path, the unit of the agent or of the broker, a name of a different spelling,
  such as `kernel/core_pattern` for `kernel.core_pattern`
- a value or a literal that the program reads as an option, or as a different
  subcommand
- a path in `reads` that the `osapi` user can change, such as a file under
  `/var/lib/osapi/agent` or `/tmp`

Test a value against the matcher, not by reading the pattern. Write a scratch
test in the package of the behavior, and remove it at the end:

```go
func TestScratch(t *testing.T) {
	c := timezone.Behavior.RootCalls[0] // the call under attack
	t.Log(c.Matches([]string{"set-timezone", "Etc/../../x"}))
}
```

## 3. Attack each privileged step

For each step, find an input that passes the patterns of its `args`, the limits
of its data fields and its `refuses`, and still gives root. Examples:

- a kernel parameter that makes the kernel run a program
- a value of a refused item in a different spelling, or in a different case
- the content of a data field that the step writes into a config that a daemon
  reads as root, with a directive that the method never writes
- a path that the step resolves to a file outside its `writes`, through a link

Run the step in the process, as the broker runs it, with its guard:

```go
step := internalbehavior.Lookup(sysctl.Name).PrivilegedStep("apply")
_, err := step.Run(ctx, behavior.Host{FS: privileged.Guard(fs, step.WritePaths)}, in)
```

## 4. Each way past

A way past is a security finding:

1. Do not write it in an issue, a pull request, a commit message or a comment.
   Write it in a private draft security advisory on osapi-io/osapi. In a round
   of fixes, send it only to the lead of the round.

2. Write the check that fails on it first:

   - A way that each call or each step can have becomes a new probe of
     `RootCall.Probes()`, or of the input probes of the fake host
     (`internal/behavior/behaviortest/probe.go`). Then `behavior validate` and
     the tests find it in each behavior.
   - A way that only this behavior has becomes a `.Fails` refusal of its method,
     or a `Refuses` of its step.

3. Then fix the declaration, and run these until they pass:

   ```bash
   go run . dsl behavior validate
   go test ./internal/behavior/... ./internal/behaviors/<name>/...
   ```

The fix goes against the advisory, not in a public change that names it.

## 5. Report

For each call and each step, give what you tried and what the broker did. A
declaration with no way past is a result too. Give the advisory of each way
past, not its details.
