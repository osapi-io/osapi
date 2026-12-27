---
sidebar_position: 7.1
---

# Building an endpoint

An endpoint is one operation of the controller itself, such as `GET /api/agent`
or `POST /api/job/{id}/retry`. It runs on the controller, in the request. It has
no target and no result for each host. An operation that changes or reads a host
is a [behavior](behaviors.md), not an endpoint. Work that spans hosts or orders
several steps is an osapi-orchestrator workflow.

A group of endpoints is one directory, `internal/controller/endpoints/<group>/`,
and one import in `internal/controller/endpoints/all`. A group is written on
`pkg/sdk/extension/endpoint`, the endpoint package of the extension kit, which
forwards to the DSL in `internal/controller/endpoint`. From the definition,
osapi makes the routes, the request decoders, the part of the OpenAPI spec, and
the CLI commands of the group. The handlers are typed Go functions.
`internal/controller/endpoints/agent` is a complete group.

## Steps

Build a built-in group in an osapi checkout, as these steps do. A group of an
extension is built in a module of its own, on the same kit
([Build in osapi, or in an extension](development.md#build-in-osapi-or-in-an-extension)).
`osapi` is the installed binary, and `go run .` is the build of the checkout.
Only the build of the checkout has the new group. Thus each step that writes,
generates, checks or tests the group runs in the checkout.

1. Write the layout: `go run . dsl endpoint create --name <group>`.
2. Read the [Endpoint DSL](dsl/endpoint.md) reference, or
   `osapi dsl endpoint spec get`. It lists each part of the DSL, what it does
   and when to use it.
3. Change the definition, the types and the handlers.
4. Run `just generate`.
5. Run `go run . dsl endpoint validate`. Each problem ends with its fix, and
   `--help` lists each rule.
6. Run the tests of the group.

`osapi dsl endpoint get --name <group>` shows the routes, permissions and
operationIds of a group. `osapi dsl endpoint openapi get --name <group>` shows
the spec that the definition makes. For the new group, run them with `go run .`
in the checkout.

The `build-an-endpoint` [skill](skills.md) gives the same steps to an agent.

## Settings of a group

A setting that only one group reads, such as a limit of its handlers, is the
group's own. The group declares it with its default, as a behavior does:

```go
type Settings struct {
    Limit int `mapstructure:"limit" doc:"The most items that list gives." validate:"min=1"`
}

endpoint.Define("job", ..., endpoint.Config(Settings{Limit: 20}), ...)
```

The settings are in the osapi config under `controller.endpoints.<group>`.
`osapi config list` shows them, `OSAPI_CONTROLLER_ENDPOINTS_<GROUP>_<FIELD>`
sets them, and `config validate` checks their `validate` tags. A handler reads
them with `endpoint.Settings[Settings](Group)`. Thus a new group does not add
its settings to `internal/config`. A value that changes with each request goes
in the input of the method.
