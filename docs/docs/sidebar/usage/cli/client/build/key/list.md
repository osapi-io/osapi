# List

List the build keys of the fleet.

Each build key, with the controller that has its private key. SIGNS is the
key that its controller signs with. A signature of a revoked key is not
valid, and an agent does not install its build.

```bash
osapi client build key list
```

## Examples

```bash
osapi client build key list
```

## Result

The command prints:

```ansi
$ osapi client build key list
[1;38;2;0;213;255mBuilds (2):[0m
  [38;2;10;143;176mNUMBER  [0m[38;2;10;143;176mFINGERPRINT          [0m[38;2;10;143;176mCONTROLLER  [0m[38;2;10;143;176mSIGNS  [0m[38;2;10;143;176mCREATED              [0m[38;2;10;143;176mREVOKED              [0m[38;2;10;143;176mREVOKED BY[0m
  1       a1b2c3d4e5f60718...  ops-01      no     [38;2;138;138;138m2026-01-02 09:00:00[0m  2026-01-15 08:00:00  alice
  2       3f9a0c1d5e7b2a4c...  ops-01      yes    [38;2;138;138;138m2026-01-15 09:00:00[0m                       

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "items": [
    {
      "number": 1,
      "fingerprint": "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90",
      "controller": "ops-01",
      "signs": false,
      "created_at": "2026-01-02T09:00:00Z",
      "revoked_at": "2026-01-15T08:00:00Z",
      "revoked_by": "alice",
      "public_key": null
    },
    {
      "number": 2,
      "fingerprint": "3f9a0c1d5e7b2a4c6e8f0a1b3c5d7e9f1a2b4c6d8e0f2a3b5c7d9e1f3a5b7c9d",
      "controller": "ops-01",
      "signs": true,
      "created_at": "2026-01-15T09:00:00Z",
      "public_key": null
    }
  ],
  "total_items": 2
}
```

## Permission

It needs the `build:read` permission. `osapi controller role get --name <role>` shows what a role grants.

## Global flags

| Flag | Description | Default |
| --- | --- | --- |
| `-d, --debug` | Enable or disable debug mode |  |
| `-j, --json` | Enable JSON output |  |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |
| `--url` | Base URL the CLI client connects to (controller.client.url) | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json` gives.
