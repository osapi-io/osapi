# Keys

`osapi pki key` reads, makes and rotates the keys of osapi on this host. Run it
on the host; it reads the config there.

```sh
osapi pki key list --json                         # each key: kind, algorithm, state, fingerprint or ID
osapi pki key get --name agent --json             # the agent's fingerprint, and the command that admits it
osapi pki key create --name agent --json          # make the keys of the agent before its start
osapi pki key rotate --name vault:default --json  # a new vault key; each value is encrypted again
sudo osapi pki key rotate --name jetstream --key-file jetstream.new --json  # copy the NATS store to a new key
osapi pki list --json                             # each key and each certificate, in one list
osapi client pki key get --json                   # the controller's key, and its rotation: the agents that the switch waits for
osapi client pki key rotate --json                # rotate the controller's key, from any host, with no new admission
```

The keys are `controller` (Ed25519 and ML-DSA-65, signs jobs), `agent` (Ed25519
and ML-DSA-65) and `agent-encryption` (HPKE MLKEM768-P256, then AES-256-GCM) of
the agent, `jetstream` (the key of the NATS store, AES-256-GCM), and
`vault:<name>` (AES-256-GCM) for each vault of type nats. A public key shows its
fingerprint; a secret key shows its ID, the first 16 hex digits of its SHA-256,
never the key. The agent's fingerprint covers both of its keys, as its admission
does.

The signer holds the controller key, the build key and each vault key, in
`signer.key_dir` (`/var/lib/osapi/signer`). It is a process of its own, the
service `osapi-signer`, as the user `osapi-signer`. The controller runs the code
of each extension, so it cannot read the keys: it asks the signer for each use,
on the socket of `signer.socket`. The signer answers only the user of
`signer.peer`, `osapi-controller`, and refuses each other process. The admin
reads the key files through the group `osapi-admin`, as `pki key list` does.

```sh
osapi controller signer start --json   # run the signer; its unit runs this, with logs as JSON
journalctl --namespace osapi -u osapi-signer   # one record of each request: op, key, peer_uid, code
```

Each request of the controller has the audit entry `signer.<op>`, such as
`signer.sign` or `signer.seal`, of the actor `system` and the user `controller`,
with the key or `vault:<name>` as its target, the result as its code (200, 400,
403 or 500), and the span `signer.<op>`. A request that makes a key is
`key.create`. No entry and no span has a key, a signature or a value. When the
signer does not answer, the controller does not start, and a job, a build
signature or a secret fails with `reach the signer on <socket>`.

Each key is in the list, with a `state`: `ok`; `not made`, when its component
has not made it on this host; `off`, for a store with no `key_file`; or
`unreadable`, with the reason.

`create` refuses a key that is there. The agent makes its keys at its first
start. The signer makes the controller key, the build key and each vault key at
the first start of the controller, so `create` refuses them. NATS makes the
JetStream key at its first start, when `nats.server.jetstream.key_file` names a
file that does not exist and the store has no stream, so `create` refuses it.

`rotate --name vault:<name>` runs as root on the host of the controller. It
writes the key file in `signer.key_dir`, and the signer reads it at its next
call.

`rotate --name jetstream` runs on the host of the embedded NATS server, with
sudo. Write the new key first, with
`umask 077 && openssl rand -hex 32 > jetstream.new`, and give the file with
`--key-file`. The command stops `osapi-nats`, copies each stream and KV bucket
with its consumers to a new store with the new key, compares the counts of
messages and consumers, writes the new key to `key_file`, and starts
`osapi-nats`. The output has `streams`, `messages` and `consumers`. Each
connection to NATS stops until NATS starts again. When a step fails, the command
puts back the old key and the old store. The command refuses a file with no key
of 32 bytes as hex, the key that the store has now, a store with no key, a host
where `osapi-nats` does not run, a file system with less free space than the
store, and a store with a `rotate/` directory of a rotation that did not
complete.

`rotate --name agent` sends the agent's new keys to the controller, signed with
the old key, with no new admission. `rotate --name controller` refuses: the
signer holds the key. `osapi client pki key rotate` from any host starts the
rotation of the controller's key, which the controller does through the signer.
The agents take the next key in 10 seconds. The controller switches to it when
each admitted agent that reported within `controller.pki.rotation_grace_period`
has it, or when that period ends. `osapi client pki key get --json` shows `next`
and, for each agent, `has_next`. An agent that is away for the whole period
needs a new admission.

`pki key create --json` has the key as `key`. `pki key create` and
`pki key rotate` have `next`, the steps after the command.

## Build keys

A build key signs the builds of the fleet. Each controller keeps its build key
in its key directory, beside the controller key, and makes it at its first
start. The private key does not leave the controller.

```sh
osapi client build key list --json                # each build key: its number, its controller, signs, revoked_at
osapi client build key create --json              # a key, when the controller has none that signs
osapi client build key rotate --number 2 --json   # a new key in place of key 2, which the controller signs with
osapi client build key revoke --number 1 --json   # a signature of key 1 is not valid after it
osapi client build signature get --sha256 <sha256> --json > osapi.sig  # the signature that osapi install checks
```

`signs` is true for the key that its controller signs with. `rotate` keeps the
old key in the list, and its signatures stay valid until a person revokes it.
`revoke` keeps the first revocation of a key, with `revoked_by` and
`revoked_at`. `create` refuses a controller that has a key that signs: rotate
it. A signature needs `build:sign`, which only the admin role has.
`osapi client build signature get --json` has `public_key` and `endorsement`,
the signature of the controller key over the build key, so a host that trusts
the controller key can check the signature with no request. A signature of a
revoked key is a 409.

The controller does not sign a build with the module of an extension that a
person disabled in the fleet, at the version of the module: `xbuild --sign` and
`cluster apply` get a 409 that names the module, who disabled the extension,
when and why. The controller gets the module from the extensions that the hosts
report, so a disabled extension that no host has does not stop a signature. A
signature does not protect against a compromised controller. The controller
keeps the build key, and it can already run each job as root on each agent.

The pages:
[`osapi client build key list`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/build/key/list),
[`create`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/build/key/create),
[`rotate`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/build/key/rotate),
[`revoke`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/build/key/revoke)
and
[`osapi client build signature get`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/build/signature/get).
