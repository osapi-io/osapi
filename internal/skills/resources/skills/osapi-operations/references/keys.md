# Keys

`osapi pki key` reads, makes and rotates the keys of osapi on this host. Run it
on the host; it reads the config there.

```sh
osapi pki key list --json                         # each key: kind, algorithm, state, fingerprint or ID
osapi pki key get --name agent --json             # the agent's fingerprint, and the command that admits it
osapi pki key create --name vault:default --json  # make a key that is not there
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

Each key is in the list, with a `state`: `ok`; `not made`, when its component
has not made it on this host; `off`, for a store with no `key_file`; or
`unreadable`, with the reason.

`create` refuses a key that is there. The controller and the agent make their
keys at their first start. NATS makes the JetStream key at its first start, when
`nats.server.jetstream.key_file` names a file that does not exist and the store
has no stream, so `create` refuses it.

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
the old key, with no new admission. `rotate --name controller` on the
controller's host, or `osapi client pki key rotate` from any host, starts the
rotation of the controller's key. The agents take the next key in 10 seconds.
The controller switches to it when each admitted agent that reported within
`controller.pki.rotation_grace_period` has it, or when that period ends.
`osapi client pki key get --json` shows `next` and, for each agent, `has_next`.
An agent that is away for the whole period needs a new admission.

`pki key create --json` has the key as `key`. `pki key create` and
`pki key rotate` have `next`, the steps after the command. On the controller's
host, `pki key rotate --name controller --json` also has `next_key`, the
fingerprint of the key that the controller switches to.
