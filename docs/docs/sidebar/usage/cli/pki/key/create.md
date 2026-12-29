# Create

Make a key of the agent that is not on this host.

It makes the two keys of the agent: the signing key and the encryption key, with
mode 0600. It refuses a key that is there, because a new key in its place is a
rotation, and an admission does not match it. The agent makes its keys at its
first start, so run this to make them before then. It refuses the JetStream key:
NATS makes it at its first start, when nats.server.jetstream.key_file names a
file that does not exist. It refuses the controller key and each vault key: the
signer holds them, and makes them at the first start of the controller.

```bash
osapi pki key create [flags]
```

## Examples

```bash
osapi pki key create --name agent
```

## Result

The command prints:

```ansi
$ osapi pki key create --name agent
[1;38;2;0;213;255mCreated:[0m

[1;38;2;255;0;255mKey:[0m
  [38;2;176;48;176mName:[0m         agent
  [38;2;176;48;176mKind:[0m         signing
  [38;2;176;48;176mComponent:[0m    agent
  [38;2;176;48;176mState:[0m        ok
  [38;2;176;48;176mFile:[0m         /var/lib/osapi/agent/pki/agent.skey
  [38;2;176;48;176mAlgorithm:[0m    Ed25519 and ML-DSA-65
  [38;2;176;48;176mApproved:[0m     yes
  [38;2;176;48;176mFingerprint:[0m  SHA256:4b2a7c6d5e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b
  [38;2;176;48;176mTo admit:[0m     osapi client admission admit --machine-id d530664edc1c431eb5ef1e9dfd6617a5 --fingerprint SHA256:4b2a7c6d5e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b
  [38;2;176;48;176mMachine ID:[0m   d530664edc1c431eb5ef1e9dfd6617a5

[1;38;2;255;209;0mNext (1):[0m
  [38;2;176;143;0mSTEP[0m
  admit this machine: osapi pki key get --name agent --json gives the command
```

With `--json`, the command prints:

```json
{
  "key": {
    "name": "agent",
    "kind": "signing",
    "component": "agent",
    "state": "ok",
    "file": "/var/lib/osapi/agent/pki/agent.skey",
    "algorithm": "Ed25519 and ML-DSA-65",
    "approved": true,
    "fingerprint": "SHA256:4b2a7c6d5e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b",
    "admit": "osapi client admission admit --machine-id d530664edc1c431eb5ef1e9dfd6617a5 --fingerprint SHA256:4b2a7c6d5e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b",
    "machine_id": "d530664edc1c431eb5ef1e9dfd6617a5"
  },
  "next": [
    {
      "step": "admit this machine: osapi pki key get --name agent --json gives the command"
    }
  ]
}
```

## Flags

| Flag     | Description                                                                          | Default |
| -------- | ------------------------------------------------------------------------------------ | ------- |
| `--name` | The name of the key, as list shows it, such as jetstream or vault:default (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
