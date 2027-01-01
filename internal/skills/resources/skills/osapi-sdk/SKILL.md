---
name: osapi-sdk
description: >-
  Write a Go program that calls osapi through its SDK, pkg/sdk: the client of
  the API and the types of its values. Also read the extension kit of the SDK,
  the packages that a behavior, an endpoint group or a reconciler is written
  on. Use when asked to call osapi from Go, to automate osapi in a program, or
  to read what the SDK can do. Do not use to run osapi commands by hand (the
  osapi skill) or to change the code of osapi.
---

# osapi SDK

The Go SDK has three parts. `github.com/osapi-io/osapi/pkg/sdk/client` calls the
API of the controller. `github.com/osapi-io/osapi/pkg/sdk/types` has the
vocabulary of the API: the permissions, the roles, the targets and each closed
set of values, as types with constants.
`github.com/osapi-io/osapi/pkg/sdk/extension` is the kit that the parts of osapi
are written on ([The extension kit](#the-extension-kit)).

## Rules

1. **Ask the binary, not memory.** The SDK describes itself, and the binary
   prints the description of its own build:

   - `osapi sdk spec get --json`: the packages, how a call and its errors work,
     each type for values and each service. Read it first.
   - `osapi sdk list --json`: each type and each service, by name.
   - `osapi sdk get --name <Service> --json`: each method of a service, with the
     permission that it needs, its route, its input and its result.
   - `osapi sdk get --name <Type> --json`: the values of a closed set, or the
     fields of a struct, such as `Facts`, with the JSON name, the Go type and
     the doc of each.
   - `osapi sdk get --name <package> --json`: each name of a package of the
     extension kit, with its declaration and its doc.

   A program can read the same from the SDK: `types.All()`, `client.Services()`
   and `extension.Packages()`.

2. **Use a type, never a string.** For each value of a closed set, use the
   constant of its type, such as `types.ContentRaw` or `types.TargetAll`. A
   string compiles, but nothing checks it.

3. **Check the error by type and reason.** A refused call returns a typed error:
   `*client.APIError` has `StatusCode` and `Reason`, and `NotFoundError`,
   `AuthError`, `ValidationError`, `ConflictError` and `ServerError` wrap it.
   Use `errors.As`, and branch on `Reason`. Never match the message.

4. **Check each host's row.** A method of a node answers with a `Collection`
   with one row for each host. Each row has its own status (`types.RowStatus`):
   `ok`, `failed`, `skipped`, `not_found`, `timeout` or `pending`. One host can
   fail while the others succeed. `not_found` is a read that found no item on
   the host: an answer, not a failure, as `skipped` is not.

5. **Give the token the least permission.** Each method needs one permission,
   which `osapi sdk get --name <Service>` names. Make the token of the program
   with only the roles or permissions that its calls need.

## A call

```go
// The client has no timeout of its own: give it one.
c := client.New("https://osapi.example.com", token, client.WithTimeout(10*time.Minute))

resp, err := c.Hostname.Get(ctx, string(types.TargetAll))
var apiErr *client.APIError
if errors.As(err, &apiErr) {
	return fmt.Errorf("osapi refused: %d %s", apiErr.StatusCode, apiErr.Reason)
}
if err != nil {
	return err
}
for _, row := range resp.Data.Results {
	if row.Status != types.RowStatusOK {
		// this host failed, was skipped, has no such item or did not answer
	}
}
```

## A call that does not wait

Set `NoWait: true` in the params of a method of a behavior. The API sends the
job and answers at once with the job ID and no rows. `c.Job.Wait` reads the job
until it is final. `osapi sdk spec get --json` describes both. The target is one
host.

```go
resp, err := c.Hostname.Get(ctx, "web-01", client.HostnameGetParams{NoWait: true})
if err != nil {
	return err
}
job, err := c.Job.Wait(ctx, resp.Data.JobID)
```

## A file to upload

`c.File.Upload` and `c.File.Update` stream an `io.Reader`. Give them an open
file, not its content: the client hashes it, and an unchanged file sends none of
it.

## The extension kit

The built-in behaviors, endpoint groups and reconcilers of osapi are written on
these packages. Each name is its own type, so a program outside osapi can use
each one:

- `github.com/osapi-io/osapi/pkg/sdk/extension/behavior`: the DSL of a behavior,
  its methods and examples, and the `Host` of its provider. `Host.Facts` gives
  the facts that the agent collected last as a `*types.Facts`, typed, as the
  built-in behaviors read them.

  - The chain: `Requires` declares a behavior that this one is built on,
    `Lookup` names a behavior of osapi or of a different extension by its name,
    `Require` gives its provider to the builder, and `Call` runs one of its
    methods in the span of that method. The start of osapi resolves each name of
    `Lookup`, and stops when no package registers one.
  - The privileged steps: `Privileged` declares a typed step that runs as root
    and checks its own input. A provider runs it with `Escalate`. `Root`
    declares a program that runs as root, with the exact shape of its arguments.
  - The host: `Host` also gives the object store (`Objects`), the record of each
    deployed file (`FileState`) and the providers of the required behaviors
    (`Required`). `ReadsFiles` declares what the code of a provider reads, for
    the policy of the agent. `KeepsState` declares a behavior whose providers
    keep a record in `FileState`. `Rescues` declares how the rescue of a pending
    change puts the config of a provider back.
  - The tests: `Provider` builds a provider on a `Host` that a test gives, with
    mocks of the required ones, and `Build` builds it as the agent does.

- `github.com/osapi-io/osapi/pkg/sdk/extension/endpoint`: the DSL of an endpoint
  group and its methods. A handler answers a mapped error with `Errorf`, a
  failure of the controller with `Internal`, and a status with its output with
  `Answer`.

- `github.com/osapi-io/osapi/pkg/sdk/extension/reconciler`: the DSL of a
  reconciler and its handler. `Watch` and `WatchKeys` put the keys of a bucket
  of osapi in its queue. `Fix` runs a method of a behavior as the API runs it,
  with the permissions that `Allows` gives the reconciler, and writes an audit
  entry.

- `github.com/osapi-io/osapi/pkg/sdk/extension/sink`: the kit of a sink type of
  the audit log. `Define` takes a check of the config block and `open`, which
  gives the `Sender` of one sink, with `Send(ctx, batch)` of `Entry` values.

- `github.com/osapi-io/osapi/pkg/sdk/extension/migration`: the kit of a
  migration of a release. `Define(number, name, since, doc, plan, apply, ...)`
  with `Stops`, `Reads` and `Writes`, and `Register`. `Move(File{...})` gives
  the plan and the apply of the move of a file. `Retire` keeps the number of a
  deleted migration. `Ledger`, `StatusOf` and `Gate` read the ledger of a host.
  The name of a migration of an extension is `<vendor>.<name>`, and the approval
  of the extension names its units and its files.

- `github.com/osapi-io/osapi/pkg/sdk/extension/migration/migrationtest`:
  `Run(t, m, h)` runs the plan, the apply and the apply again, and fails when
  the second apply changes something. `Check(t, vfs, dir)` fails on each rule of
  [`osapi dsl migration validate`](https://osapi-io.github.io/osapi/sidebar/usage/cli/dsl/migration/validate),
  and on a migration file with no test.

- `github.com/osapi-io/osapi/pkg/sdk/extension/vault`: the kit of a vault type,
  a backend of the secrets of the fleet. `Define` takes a check of the config
  block and `open`, which gives the `Vault` of one vault: `Get`, `Meta`, `Put`,
  `Delete` and `List` of a key. `ErrNotFound` is a key that is not there, and
  `Actor(ctx)` is who changed it.

- `github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest`: `Check(t, b)`
  fails a test with each problem of a behavior, and `Problems(b)` returns them.
  `ReadsThroughRunCmd(m)` makes the mock `Exec` of a test answer each read of
  gohai with its `RunCmd`.

- The behaviors of the kit, which a behavior requires and calls with their
  types:

  - `github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile`: a file
    that osapi manages. `Steps` declares the privileged steps that write the
    paths of the behavior, and `Through` gives the provider that writes through
    them.
  - `github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object`: an object of
    the object store of osapi.
  - `github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/netconfig`: the
    netplan or NetworkManager file of an interface.

  Each has `Behavior`, `Provider`, its methods and their types:
  `behavior.Requires(managedfile.Behavior)`,
  `behavior.Require[managedfile.Provider](h, managedfile.Behavior)` and
  `behavior.Call(ctx, managedfile.Behavior, managedfile.Update, p, in)`.

Read the names of a package from the binary, with
`osapi sdk get --name behavior --json`. Each release of osapi can change the kit
until the first version of osapi is complete.

`osapi sdk validate` checks that the SDK of the build agrees with its rules.

[references/pages.md](references/pages.md) links the page of each command that
this skill names.
