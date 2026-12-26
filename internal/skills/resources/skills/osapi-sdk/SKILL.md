---
name: osapi-sdk
description: >-
  Write a Go program that calls osapi through its SDK, pkg/sdk: the client of
  the API and the types of its values. Use when asked to call osapi from Go,
  to automate osapi in a program, or to read what the SDK can do. Do not use to
  run osapi commands by hand (the osapi skill) or to change the code of osapi.
---

# osapi SDK

The Go SDK is two packages. `github.com/osapi-io/osapi/pkg/sdk/client` calls the
API of the controller. `github.com/osapi-io/osapi/pkg/sdk/types` has the
vocabulary of the API: the permissions, the roles, the targets and each closed
set of values, as types with constants.

## Rules

1. **Ask the binary, not memory.** The SDK describes itself, and the binary
   prints the description of its own build:

   - `osapi sdk spec get --json`: the packages, how a call and its errors work,
     each type for values and each service. Read it first.
   - `osapi sdk list --json`: each type and each service, by name.
   - `osapi sdk get --name <Service> --json`: each method of a service, with the
     permission that it needs, its route, its input and its result.
   - `osapi sdk get --name <Type> --json`: the values of a type.

   A program can read the same from the SDK: `types.All()` and
   `client.Services()`.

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
c := client.New("https://osapi.example.com", token)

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

`osapi sdk validate` checks that the SDK of the build agrees with its rules.

[references/pages.md](references/pages.md) links the page of each command that
this skill names.
