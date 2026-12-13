# List

List the keys, with their state, algorithm and fingerprint or ID.

Run this on the host. It reads each key of osapi that the config names: the
controller's Ed25519 signing key in controller.pki.key_dir, the agent's Ed25519
signing key and P-256 encryption key in agent.pki.key_dir, the key of the
JetStream store in nats.server.jetstream.key_file, and the key of each vault of
type nats. A public key shows its fingerprint, and a secret key shows its ID:
never the key. A component that has not started on this host made no key: its
state is not made. A file that you cannot read is in the list with the state no
access. The agent's fingerprint and its public encryption key come from
agent.pub and agent.epub, so a person in the group of the key directory sees
them without the private keys.

```bash
osapi pki key list
```

## Examples

```bash
osapi pki key list
```

## Result

The command prints:

```ansi
$ osapi pki key list
[1;38;2;0;213;255mKeys (5):[0m
  [38;2;10;143;176mNAME              [0m[38;2;10;143;176mKIND        [0m[38;2;10;143;176mCOMPONENT   [0m[38;2;10;143;176mSTATE  [0m[38;2;10;143;176mALGORITHM    [0m[38;2;10;143;176mAPPROVED  [0m[38;2;10;143;176mKEY ID[0m
  [1mcontroller[0m        signing     controller  ok     Ed25519      yes       [38;2;138;138;138m[0m
  [1magent[0m             signing     agent       ok     Ed25519      yes       [38;2;138;138;138m[0m
  [1magent-encryption[0m  encryption  agent       ok     ECDH P-256   yes       [38;2;138;138;138m[0m
  [1mjetstream[0m         encryption  nats        ok     AES-256-GCM  yes       [38;2;138;138;138m7f3a9c1e5b2d8f40[0m
  [1mvault:default[0m     encryption  vault       ok     AES-256-GCM  yes       [38;2;138;138;138mb8e14a2c9d3f6071[0m
```

With `--json`, the command prints:

```json
{
  "items": [
    {
      "name": "controller",
      "kind": "signing",
      "component": "controller",
      "state": "ok",
      "file": "/var/lib/osapi/controller/pki/controller.key",
      "algorithm": "Ed25519",
      "approved": true,
      "fingerprint": "SHA256:9c1f2e3d4b5a69788796a5b4c3d2e1f0a9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4"
    },
    {
      "name": "agent",
      "kind": "signing",
      "component": "agent",
      "state": "ok",
      "file": "/var/lib/osapi/agent/pki/agent.key",
      "algorithm": "Ed25519",
      "approved": true,
      "fingerprint": "SHA256:4b2a7c6d5e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b",
      "admit": "osapi client admission admit --machine-id d530664edc1c431eb5ef1e9dfd6617a5 --fingerprint SHA256:4b2a7c6d5e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b",
      "machine_id": "d530664edc1c431eb5ef1e9dfd6617a5"
    },
    {
      "name": "agent-encryption",
      "kind": "encryption",
      "component": "agent",
      "state": "ok",
      "file": "/var/lib/osapi/agent/pki/agent.ekey",
      "algorithm": "ECDH P-256",
      "approved": true,
      "public_key": "BH0Fq2u2_BBIGuYw6KRZYg4I1pT5DACIZUCrhDK5Y7Phpl1MRex_y4Y60InurvbYIiZDQ2MHIcmOXF8SfLlA5fs"
    },
    {
      "name": "jetstream",
      "kind": "encryption",
      "component": "nats",
      "state": "ok",
      "file": "/var/lib/osapi/nats/pki/jetstream/jetstream.key",
      "algorithm": "AES-256-GCM",
      "approved": true,
      "key_id": "7f3a9c1e5b2d8f40"
    },
    {
      "name": "vault:default",
      "kind": "encryption",
      "component": "vault",
      "state": "ok",
      "file": "/var/lib/osapi/controller/secrets.key",
      "algorithm": "AES-256-GCM",
      "approved": true,
      "key_id": "b8e14a2c9d3f6071",
      "keys": 1
    }
  ]
}
```

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
