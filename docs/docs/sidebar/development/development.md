---
sidebar_position: 1
sidebar_label: Overview
---

# Development

[`CONTRIBUTING.md`][contributing], at the root of the repository, gives the
prerequisites, the setup, the build, the code style, the code standards, the
tests and input validation.

That file is the single source, so this page is a pointer rather than a second
copy of it.

This section has more guides. Each one is about a subject, not about how to
contribute:

- [UI Development](ui-development.md): the rules of the React dashboard, and
  where its commands are.
- [Your first behavior](your-first-behavior.md): a tutorial that builds a new
  behavior, from its types to a command that runs.
- [Building a behavior](behaviors.md): every option, tag and generated file.
- [Building an endpoint](endpoints.md): an operation of the controller itself.
- [Building a command](commands.md): a command that runs in the CLI and calls no
  API.
- [DSLs](dsl/dsl.mdx): the reference of each DSL, generated from the binary.

## Build in osapi, or in an extension

A built-in behavior, endpoint group or command is built in the osapi repository.
A behavior, an endpoint group or a reconciler of an extension is built in a
module of its own, on the extension kit, `pkg/sdk/extension`, as a built-in is.
It requires and calls a behavior of the kit with its types, from
`pkg/sdk/extension/behaviors`. `osapi extension generate` writes its generated
code, and `osapi xbuild` builds a binary with it. A command group is not a part
of an extension. [osapi#1064] has the design of extensions.

You build a built-in in an osapi checkout: a clone of `osapi-io/osapi`, whose
`go.mod` is the module `github.com/osapi-io/osapi`. `osapi dsl behavior create`
and the other `create` commands write only there, and refuse a different
directory with `is not an osapi checkout`. The pages and skills give commands
with `go run .`, `just`, `mise exec --` and `go doc`, which need the checkout.
With only the binary, `osapi dsl ... spec get`, `list`, `get` and `validate`
give the same answers, for the behaviors in the binary.

<!-- prettier-ignore-start -->
[contributing]: https://github.com/osapi-io/osapi/blob/main/CONTRIBUTING.md
[osapi#1064]: https://github.com/osapi-io/osapi/issues/1064
<!-- prettier-ignore-end -->
