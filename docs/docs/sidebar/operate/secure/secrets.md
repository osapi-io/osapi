# Secrets

A secret is a value such as an API token, a password or a private key. This page
tells what osapi does with a secret now.

## What osapi does now

A behavior input that holds a secret, such as the `--env` of
`osapi client node docker create`, stays out of the audit log and the traces. It
also stays out of NATS: the controller seals the value to each agent that the
target names, and only those agents can open it. [Sealed values](#sealed-values)
has how. No setting sends a secret in plain text.

A password is the exception. `osapi client node user create` and
`osapi client node user password update` send the password to the controller,
which hashes it before it queues the job. The job and NATS have only the hash.

The flag of a secret does not take the value. The shell history keeps a flag,
and `ps` shows it to each user of the host. Give `-`, and send the value on
standard input:

```bash
osapi client node user password update --target web-01 \
    --name deploy --password - < password.txt
```

The flag also takes a reference, `secret://<vault>/<key>`. The flag of a map of
secrets, such as `--env` of `osapi client node docker create`, takes only
`NAME=secret://<vault>/<key>`:

```bash
osapi client node docker create --target web-01 --name app --image app:1 \
    --env API_TOKEN=secret://default/api-token
```

The controller reads the value of each reference from the vault that it names,
before it queues the job. It refuses the request when one of these is false:

| Condition                                               | Refusal |
| ------------------------------------------------------- | ------- |
| The vault exists in `controller.secrets.vaults`.        | 400     |
| The token has the permission `secret:use`.              | 403     |
| The target is in the `targets` of the vault, if it has. | 403     |
| The vault has the key.                                  | 400     |
| The value obeys the rules of its field.                 | 400     |

The target scope of the token applies too, as to each request. A vault with
`targets` gives its secrets to one host or to a label, such as `group:prod`. A
label covers a host only by a label of its join token or of the controller's
config of the agent, not by a label that only the agent reports. A target such
as `_all` is not in them, so give the host or the label.

A reference keeps the value out of the request, the shell history and the audit
log. The controller then seals the value in the job, as it seals a value that
you give.

The audit log records a reference as it is, so an entry shows which secret a
request used, on which target. It records `[redacted]` in place of a value.

The settings that are secrets, such as the JWT signing keys and the NATS
passwords, are in `osapi.yaml` or in the environment. `osapi config list` and
`osapi config get` print them as `********`. Refer to
[Configuration](../plan.md#the-config-file).

The controller accepts tokens from more than one signing key. Each token has the
`id` of its key in its `kid` header. To change the key, put a new key first in
`controller.api.security.signing_keys`, then remove the old key when its tokens
expire. [Authentication](authentication.md#change-the-signing-key) has the
steps.

The controller has vaults, which keep secrets encrypted in NATS. With no config,
it has the vault `default`, and it makes the key of that vault at its first
start. [Configuration](../controller.md#secrets-vault) tells how to add a vault.
A signing key and the bearer token can be a reference to a key in a vault, such
as `secret://default/jwt-signing-key`.
[References in the config](../controller.md#secrets-vault) tells which settings
take one.

## Write and read a secret

`osapi client secret` writes the value of a key, and reads the metadata of each
key: its version, when it changed and who changed it. Only
`osapi client secret reveal` gives a value. Give the value on standard input:

```bash
osapi client secret create --vault default --key registry-token --value - < token.txt
osapi client secret update --vault default --key registry-token --value - < new-token.txt
osapi client secret list --vault default
osapi client secret vault list
```

`create` makes a key, as version 1. A create of a key that exists is refused
with 409, whatever its value. `update` writes the next version of a key that
exists, and a key that is not there is refused with 404.
`osapi client secret delete` deletes a key. The Secrets page of the UI, in the
Security group, lists the keys of a vault, writes a value with a password field
and deletes a key.

The permissions:

| Permission      | Built-in roles                            | Lets a token                           |
| --------------- | ----------------------------------------- | -------------------------------------- |
| `secret:read`   | `admin`, `operator`, `automation`, `read` | list the vaults and the keys of each   |
| `secret:write`  | `admin`, `automation`                     | write and delete a key                 |
| `secret:use`    | `admin`, `automation`                     | give a reference to a secret in a call |
| `secret:reveal` | `admin`                                   | print the value of a key               |

A reference as the value of `osapi client secret create` or
`osapi client secret update` resolves too, so it copies the value of that key.
It needs `secret:use`, as each reference does.

A tool that needs the value itself, such as ansible, reads it with `reveal`. It
needs `secret:reveal`, which only `admin` has. It prints only the value, for a
pipe, and `--json` prints `{"value": "..."}`. The audit log records each call,
with the caller, the vault and the key, and never the value. The UI has no
button for it:

```bash
osapi client secret reveal --vault default --key registry-token
```

On the Plans page of the UI, a secret field of a step has a key button that
lists the reference of each key. A plan holds only references: Export YAML
writes `<secret>` for a value that you typed.

## Sealed values

The controller seals each secret of a job before it stores the job.
`osapi client job get` then shows each secret as `sealed:` and ciphertext, and
the job has a `sealed_keys` map with one entry for each agent that can open it.
The job data in JetStream and in the job KV never has the value.

The controller seals the job to each agent that the target names when it queues
the job, and that has an encryption key:

- An agent that joins after that has no key in the job. It fails the job with
  the reason `the job was not sealed to this agent`, and does not run it. Run
  the job again.
- An agent that was admitted with an older key, before osapi-io/osapi#2171, has
  no key of a suite in its admitted record. The controller cannot seal the job
  to it, and the job fails with `seal the job key`. Admit the agent again, as
  [Agent identity](../../architecture/agent-identity.md#an-agent-admitted-with-an-x25519-key)
  tells.

The seal uses only FIPS 140-3 approved algorithms. [FIPS 140-3 mode](fips.md)
tells which algorithms, and how the binary starts in FIPS 140-3 mode.

A password is not sealed: the controller hashes it, and the job has only the
hash.

## A vault in a different backend

Each vault of `controller.secrets.vaults` has a type. osapi ships the type
`nats`, which keeps each value sealed in the bus. A vault type of an extension
keeps the secrets in a different backend, such as HashiCorp Vault, a cloud
secrets manager or 1Password. Build osapi with the extension. Then give the
vault its type and the config block of the type:

```yaml
controller:
  secrets:
    vaults:
      - name: default
        type: nats
      - name: prod
        type: acme.store
        targets: [group:prod]
        config:
          dir: /var/lib/osapi/store
```

`osapi dsl vault list` shows each vault type of the binary.
`osapi dsl vault get --name <type>` shows each key of the config block of a
type, and `osapi config validate` checks the block. A reference names the vault,
not the type, so a reference stays the same when the keys move to a different
type.

The approval of an extension with a vault type shows the power `stores_secrets`.
A vault of the type stores and reads the secrets of the fleet in the backend
that the type names.

At each heartbeat, the controller reads the health of each vault for at most
`controller.secrets.timeout`, 3s by default. A vault that does not answer sets
the condition `VaultUnreachable` of the controller, with the name of the vault.
The Health page and `osapi client health status` show it.
`osapi client secret vault list` shows whether each vault answers.

## What comes next

More parts of the secrets are in progress, in
[osapi #1065](https://github.com/osapi-io/osapi/issues/1065). This page tells
how to use each part when it is built.
