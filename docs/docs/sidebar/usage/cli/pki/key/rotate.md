# Rotate

Rotate the agent's keys, the controller's key, the key of a vault or the
JetStream key.

For the agent, it makes two new keys beside the old ones and sends them to the
controller over NATS, as the agent connects, signed with the old signing key and
the new one. The controller takes them in place of the admitted keys, with no
new admission, and keeps the old signing key valid for
controller.pki.rotation_grace_period. Then it moves the new keys in place, and a
running agent reads them in 10 seconds. A refusal removes the new keys. When the
controller does not answer, the new keys stay, and a second rotation sends them
again.

For a vault of type nats, it adds a new key to its key_file, encrypts each value
of the vault again with it, then drops the old key. It connects to NATS as the
controller does. A running controller reads the new key at its next call. A
rotation that stops leaves the old key in the file, and a second rotation
completes it.

For the controller, on the controller's host, it makes the next key beside the
current one, and writes a record that the current key signs to the state bucket.
Each agent takes the next key in 10 seconds. The controller switches to it when
each admitted agent has it, or when controller.pki.rotation_grace_period ends,
with no new admission. osapi client pki key rotate does the same from any host,
through the API.

For the JetStream key, on the host of the embedded NATS server, write the new
key to a file first, then give the file with --key-file and run it with sudo:

- `umask 077 && openssl rand -hex 32 > jetstream.new`
- `sudo osapi pki key rotate --name jetstream --key-file jetstream.new`

It stops osapi-nats, copies each stream and KV bucket with its consumers to a
new store with the new key, and compares the counts of messages and consumers.
Then it writes the new key to nats.server.jetstream.key_file and starts
osapi-nats. The old store stays in rotate/ of store_dir until NATS runs on the
new store. When a step fails, it puts back the old key and the old store. Each
connection to NATS stops until NATS starts again, and the file system of
store_dir needs free space for a second copy of the store. Keep a copy of the
new key apart from the backup of the store.

```bash
osapi pki key rotate [flags]
```

## Examples

```bash
osapi pki key rotate --name vault:default
```

## Result

The command prints:

```ansi
$ osapi pki key rotate --name vault:default
[1;38;2;0;213;255mRotated:[0m
  [38;2;176;48;176mValues:[0m  12

[1;38;2;255;0;255mKey:[0m
  [38;2;176;48;176mName:[0m       vault:default
  [38;2;176;48;176mKind:[0m       encryption
  [38;2;176;48;176mComponent:[0m  vault
  [38;2;176;48;176mState:[0m      ok
  [38;2;176;48;176mFile:[0m       /var/lib/osapi/controller/secrets.key
  [38;2;176;48;176mAlgorithm:[0m  AES-256-GCM
  [38;2;176;48;176mApproved:[0m   yes
  [38;2;176;48;176mKey ID:[0m     b8e14a2c9d3f6071
  [38;2;176;48;176mKeys:[0m       1

[1;38;2;255;209;0mNext (1):[0m
  [38;2;176;143;0mSTEP[0m
  keep a copy of the new key apart from the backup of the values
```

With `--json`, the command prints:

```json
{
  "key": {
    "name": "vault:default",
    "kind": "encryption",
    "component": "vault",
    "state": "ok",
    "file": "/var/lib/osapi/controller/secrets.key",
    "algorithm": "AES-256-GCM",
    "approved": true,
    "key_id": "b8e14a2c9d3f6071",
    "keys": 1
  },
  "values": 12,
  "next": [
    {
      "step": "keep a copy of the new key apart from the backup of the values"
    }
  ]
}
```

## Flags

| Flag         | Description                                                                                                            | Default |
| ------------ | ---------------------------------------------------------------------------------------------------------------------- | ------- |
| `--key-file` | The file of the new JetStream key, 32 bytes as hex, as openssl rand -hex 32 writes it. Only the jetstream key takes it |         |
| `--name`     | The name of the key, as list shows it: agent, controller, jetstream, or a vault key such as vault:default (required)   |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
