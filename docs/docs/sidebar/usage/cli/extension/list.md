# List

List the extensions: kind, module and module version.

Each extension that the binary has: each collector of gohai, then each behavior,
endpoint group and reconciler of osapi, with the module and the version of the
module that it comes from, from the build information of the binary. A module of
a directory, such as a --with &lt;package&gt;=&lt;dir&gt; of osapi xbuild, has
the version (devel). osapi version lists the same extensions.

```bash
osapi extension list
```

## Examples

```bash
osapi extension list
osapi extension list --json
```

## Result

The command prints:

```ansi
$ osapi extension list
[1;38;2;0;213;255mExtensions (4):[0m
  [38;2;10;143;176mNAME        [0m[38;2;10;143;176mKIND        [0m[38;2;10;143;176mMODULE                       [0m[38;2;10;143;176mMODULE VERSION  [0m[38;2;10;143;176mSUM STATUS[0m
  [1macme.raid[0m   collector   github.com/acme/gohai-raid   v1.2.0          verified
  [1macme.hello[0m  behavior    github.com/acme/osapi-hello  v0.4.0          verified
  [1macme.greet[0m  endpoint    github.com/acme/osapi-hello  v0.4.0          verified
  [1macme.tick[0m   reconciler  github.com/acme/osapi-hello  v0.4.0          verified
```

With `--json`, the command prints:

```json
{
  "items": [
    {
      "name": "acme.raid",
      "kind": "collector",
      "module": "github.com/acme/gohai-raid",
      "module_version": "v1.2.0",
      "sum": "h1:Hq0e0ftbNvd7vCMBkD3jWl0HhD1a7rfiVnKmNDb3jHQ=",
      "sum_status": "verified"
    },
    {
      "name": "acme.hello",
      "kind": "behavior",
      "module": "github.com/acme/osapi-hello",
      "module_version": "v0.4.0",
      "sum": "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
      "sum_status": "verified"
    },
    {
      "name": "acme.greet",
      "kind": "endpoint",
      "module": "github.com/acme/osapi-hello",
      "module_version": "v0.4.0",
      "sum": "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
      "sum_status": "verified"
    },
    {
      "name": "acme.tick",
      "kind": "reconciler",
      "module": "github.com/acme/osapi-hello",
      "module_version": "v0.4.0",
      "sum": "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
      "sum_status": "verified"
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

[Output](../output.md) tells how the result is printed, and what `--json` gives.
