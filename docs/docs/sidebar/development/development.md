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

## Extensions are not supported yet

Build each behavior, endpoint and command in the osapi repository. osapi cannot
load a behavior or an endpoint from a different module, and the packages that
one needs are under `internal/`, which a different module cannot import.
[osapi#1064] has the design of extensions, and [osapi#1319] decides what moves
to `pkg/sdk`.

Thus you build in an osapi checkout: a clone of `osapi-io/osapi`, whose `go.mod`
is the module `github.com/osapi-io/osapi`. `osapi dsl behavior create` and the
other `create` commands write only there, and refuse a different directory with
`is not an osapi checkout`. The pages and skills give commands with `go run .`,
`just`, `mise exec --` and `go doc`, which need the checkout. With only the
binary, `osapi dsl ... spec get`, `list`, `get` and `validate` give the same
answers, for the behaviors in the binary.

<!-- prettier-ignore-start -->
[contributing]: https://github.com/osapi-io/osapi/blob/main/CONTRIBUTING.md
[osapi#1064]: https://github.com/osapi-io/osapi/issues/1064
[osapi#1319]: https://github.com/osapi-io/osapi/issues/1319
<!-- prettier-ignore-end -->
