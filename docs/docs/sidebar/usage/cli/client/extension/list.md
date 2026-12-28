# List

List the extensions of the fleet.

The list has one row for each version of each extension that an agent or a
controller reports, with the hosts that have it. Two versions of one extension
are two rows. osapi client agent get shows how the extensions of one agent
differ from the extensions of the controller.

```bash
osapi client extension list
```

## Examples

```bash
osapi client extension list
osapi client extension list --json
```

## Result

The command prints:

```ansi
$ osapi client extension list
[1;38;2;0;213;255mExtensions (3):[0m
  [38;2;10;143;176mNAME         [0m[38;2;10;143;176mKIND       [0m[38;2;10;143;176mVENDOR  [0m[38;2;10;143;176mMODULE                        [0m[38;2;10;143;176mMODULE VERSION  [0m[38;2;10;143;176mSUM STATUS  [0m[38;2;10;143;176mHOSTS                   [0m[38;2;10;143;176mCONTROLLERS   [0m[38;2;10;143;176mDISABLED[0m
  [1macme.backup[0m  behavior   acme    github.com/acme/osapi-backup  v0.4.0          verified    web-01                                v0.4.0 alice 2026-01-15 09:00:00 it deletes the wrong backups
  [1macme.backup[0m  behavior   acme    github.com/acme/osapi-backup  v0.5.0          verified    web-02, web-03          controller-1
  [1macme.raid[0m    collector  acme    github.com/acme/gohai-raid    v1.2.0          private     web-01, web-02, web-03  controller-1

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "items": [
    {
      "name": "acme.backup",
      "kind": "behavior",
      "vendor": "acme",
      "module": "github.com/acme/osapi-backup",
      "module_version": "v0.4.0",
      "sum": "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
      "sum_status": "verified",
      "hosts": ["web-01"],
      "disabled": {
        "name": "acme.backup",
        "version": "v0.4.0",
        "by": "alice",
        "at": "2026-01-15T09:00:00Z",
        "reason": "it deletes the wrong backups"
      }
    },
    {
      "name": "acme.backup",
      "kind": "behavior",
      "vendor": "acme",
      "module": "github.com/acme/osapi-backup",
      "module_version": "v0.5.0",
      "sum": "h1:Lr5Eq0M7Yf4rT3m6bQ2s8uV1wX9yZ0aB4cD6eF8gH1i=",
      "sum_status": "verified",
      "hosts": ["web-02", "web-03"],
      "controllers": ["controller-1"]
    },
    {
      "name": "acme.raid",
      "kind": "collector",
      "vendor": "acme",
      "module": "github.com/acme/gohai-raid",
      "module_version": "v1.2.0",
      "sum": "h1:Hq0e0ftbNvd7vCMBkD3jWl0HhD1a7rfiVnKmNDb3jHQ=",
      "sum_status": "private",
      "hosts": ["web-01", "web-02", "web-03"],
      "controllers": ["controller-1"]
    }
  ],
  "total_items": 3
}
```

## Permission

It needs the `extension:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
