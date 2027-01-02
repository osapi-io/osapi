# Rotate

Rotate the build key of the controller.

Makes a new build key in place of the key that the controller signs with.
The new key signs each build from now on. The signatures of the old key
stay valid: revoke it to make them not valid. The step install of a host
takes a build of the new key after osapi cluster apply writes
/usr/local/bin/osapi.sig on it again.

```bash
osapi client build key rotate [flags]
```

## Examples

```bash
osapi client build key rotate --number 1
```

## Result

The command prints:

```ansi
$ osapi client build key rotate --number 1
[1;38;2;0;213;255mBuild:[0m
  [38;2;10;143;176mNumber:[0m       2
  [38;2;10;143;176mFingerprint:[0m  3f9a0c1d5e7b2a4c6e8f0a1b3c5d7e9f1a2b4c6d8e0f2a3b5c7d9e1f3a5b7c9d
  [38;2;10;143;176mController:[0m   ops-01
  [38;2;10;143;176mSigns:[0m        yes
  [38;2;10;143;176mCreated:[0m      2026-01-15 09:00:00

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "number": 2,
  "fingerprint": "3f9a0c1d5e7b2a4c6e8f0a1b3c5d7e9f1a2b4c6d8e0f2a3b5c7d9e1f3a5b7c9d",
  "controller": "ops-01",
  "signs": true,
  "created_at": "2026-01-15T09:00:00Z",
  "public_key": null
}
```

## Permission

It needs the `build:write` permission. `osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag | Description | Default |
| --- | --- | --- |
| `--number` | The number of the build key that the controller signs with, as osapi client build key list gives it (required) |  |

## Global flags

| Flag | Description | Default |
| --- | --- | --- |
| `-d, --debug` | Enable or disable debug mode |  |
| `-j, --json` | Enable JSON output |  |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |
| `--url` | Base URL the CLI client connects to (controller.client.url) | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json` gives.
