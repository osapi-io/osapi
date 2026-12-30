---
name: build-a-vault
description: Build or change an osapi vault type, the typed definition of a backend that keeps the secrets of the fleet, such as the built-in nats in internal/secret/vault/natsvault. Use when asked to keep the secrets in a new backend, to add a key to the config block of a vault type, or when osapi dsl vault validate, osapi config validate on controller.secrets.vaults or the tests of a vault type fail. Not for a vault type in a module outside osapi, which the osapi-extension skill covers, and not for the references, the limits of use, the spans, the audit or the health of a vault, which osapi keeps for each type.
---

# Build a vault type

A vault type is a backend of the secrets of the fleet. A vault of
`controller.secrets.vaults` names its type and has the config block of the type.
osapi gives each vault the references, the limits of use, the audit entries, a
span for each operation and the condition `VaultUnreachable`. A type only opens
a vault and reads and writes its keys. A built-in type imports
`pkg/sdk/extension/vault`, the vault package of the extension kit, as the type
of an extension does.

This skill gives a procedure and decisions. It is not a catalog. The binary
tells about the DSL:

- `dsl vault spec get` tells each part of the DSL and when to use it.
- `dsl vault validate --help` tells each rule, with its fix.
- `dsl vault list` and `dsl vault get` tell what each type has.

Ask these tools. Do not use your memory. If a tool and this skill do not agree,
the tool is correct.

The design is `components/osapi/vaults.md` in osapi-io/specs. Read it first.

## A built-in type or an extension

| The backend                                       | It is                                       |
| ------------------------------------------------- | ------------------------------------------- |
| The bus of osapi, each value sealed               | No new type: a vault of the type `nats`     |
| A store outside osapi, such as HashiCorp Vault    | An extension: use the osapi-extension skill |
| A new store on the bus of osapi, for each install | A built-in type: this skill                 |

## Procedure

1. Write the package of the type with
   `var Type = vault.Register(vault.Define(name, does, check, open))`. The name
   of a built-in type has no dot. `does` names the backend.
2. Write the config struct. Give each field a `mapstructure` name, a `doc` tag
   and its `validate` rules.
3. Write `check` only for a rule that no `validate` tag has, such as a rule
   across two keys. Join each problem with `errors.Join`.
4. Write `open`. It parses the block and returns the `Vault`. It does not wait
   for the backend. A built-in type gets `Env.Store`: the bus, the bucket and
   the signer.
5. Write `Get`, `Meta`, `Put`, `Delete` and `List`. Return `vault.ErrNotFound`
   for a key that is not there. Keep `vault.Actor(ctx)` as the `By` of a `Put`.
   Put no value in an error, and make no span: osapi makes the span of each
   call.
6. Write the test of the type: call `Open`, then each method on a test backend,
   and check what it keeps.
7. Run `go run . dsl vault validate`, `go run . dsl vault get --name <name>`,
   and the tests of the package of the type.

## Decisions

- **A default for a key.** A vault is an item of a list, and an item has no flag
  that can give a default. Thus a key has no default. A key that the block does
  not set is the zero value of its field.
- **A check of the backend in open.** Do not connect in `open`. A backend that
  does not answer is the condition of the controller, and the controller starts.
- **A part that the DSL does not have.** Stop and say so. A type of an extension
  gets only its config block and the name of its vault. A change to that is a
  platform change, and a person decides it.
