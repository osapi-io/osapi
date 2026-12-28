# Get

Get the signature of a build.

Shows who signed the build, when, with which key, and the extension
versions that it has. --json prints the signature that osapi install
checks when it is next to the binary as &lt;binary&gt;.sig.

```bash
osapi client build signature get [flags]
```

## Examples

```bash
osapi client build signature get --sha256 9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809
```

## Result

The command prints:

```ansi
$ osapi client build signature get --sha256 9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809
[1;38;2;0;213;255mBuild:[0m
  [38;2;10;143;176mKey:[0m        2
  [38;2;10;143;176mSHA-256:[0m    9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809
  [38;2;10;143;176mRelease:[0m    not a release
  [38;2;10;143;176mSigned by:[0m  alice
  [38;2;10;143;176mSigned:[0m     2026-01-15 09:30:00

[1;38;2;255;0;255mExtensions (1):[0m
  [38;2;176;48;176mMODULE                        [0m[38;2;176;48;176mMODULE VERSION  [0m[38;2;176;48;176mSUM[0m
  github.com/acme/osapi-backup  v0.4.0          h1:2Fm3W0E0IlqmE...

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "key": 2,
  "sha256": "9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809",
  "extensions": [
    {
      "module": "github.com/acme/osapi-backup",
      "module_version": "v0.4.0",
      "sum": "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs="
    }
  ],
  "signed_by": "alice",
  "signed_at": "2026-01-15T09:30:00Z",
  "signature": null
}
```

## Permission

It needs the `build:read` permission. `osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag | Description | Default |
| --- | --- | --- |
| `--sha256` | The SHA-256 of the binary, in hex (required) |  |

## Global flags

| Flag | Description | Default |
| --- | --- | --- |
| `-d, --debug` | Enable or disable debug mode |  |
| `-j, --json` | Enable JSON output |  |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |
| `--url` | Base URL the CLI client connects to (controller.client.url) | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json` gives.
