# Create

Write an extension module: the part, its test, a tool directive and CI.

It writes a module with one part of the kind: go.mod, with a tool directive that
pins osapi, the definition of the part and its test, a package that imports the
part, for osapi xbuild --with, and a CI workflow that fails on stale generated
code. Then it runs go mod tidy, so the go command must be on PATH. It refuses a
directory that has one of the files. Then run go tool osapi extension generate,
and go test ./... passes with no change.

The module requires the version of this osapi. go get cannot fetch the version
of a development build of osapi: give --osapi-path for a checkout of osapi, or
--osapi-version for a release.

A collector is a gohai extension, so gohai extension create writes its module,
which pins gohai. A sink is a sink type of the audit log, which a sink of
controller.audit.sinks names. A vault is a vault type, a backend of the secrets
of the fleet, which a vault of controller.secrets.vaults names. A migration
moves a state of the module on a host, in the file of its number: osapi install
runs it in a unit of its own domain.

```bash
osapi extension create [flags]
```

## Examples

```bash
osapi extension create --name acme.hello --kind behavior
osapi extension create --name acme.tick --kind reconciler --module github.com/acme/osapi-tick --dir ./osapi-tick --json
osapi extension create --name acme.relay --kind sink --dir ./osapi-relay --json
osapi extension create --name acme.store --kind vault --dir ./osapi-store --json
osapi extension create --name acme.shift --kind migration --dir ./osapi-shift --json
```

## Result

The command prints:

```ansi
$ osapi extension create --name acme.hello --kind behavior
[1;38;2;0;213;255mCreate:[0m
  [38;2;10;143;176mName:[0m    acme.hello
  [38;2;10;143;176mKind:[0m    behavior
  [38;2;10;143;176mModule:[0m  example.com/acme/osapi-hello
  [38;2;10;143;176mDir:[0m     acme-hello
  [38;2;10;143;176mFiles:[0m   .github/workflows/test.yml, extension.go, go.mod, hello/hello.go, hello/hello_public_test.go

[1;38;2;255;0;255mNext (4):[0m
  [38;2;176;48;176mSTEP[0m
  cd acme-hello && go tool osapi extension generate
  go test ./...
  git add each file, and commit
  osapi xbuild --with example.com/acme/osapi-hello=/home/alice/acme-hello
```

With `--json`, the command prints:

```json
{
  "name": "acme.hello",
  "kind": "behavior",
  "module": "example.com/acme/osapi-hello",
  "dir": "acme-hello",
  "files": [
    ".github/workflows/test.yml",
    "extension.go",
    "go.mod",
    "hello/hello.go",
    "hello/hello_public_test.go"
  ],
  "next": [
    {
      "step": "cd acme-hello \u0026\u0026 go tool osapi extension generate"
    },
    {
      "step": "go test ./..."
    },
    {
      "step": "git add each file, and commit"
    },
    {
      "step": "osapi xbuild --with example.com/acme/osapi-hello=/home/alice/acme-hello"
    }
  ]
}
```

## Flags

| Flag              | Description                                                                                                                      | Default |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--dir`           | The directory to write, which has no go.mod (default: &lt;vendor&gt;-&lt;name&gt;)                                               |         |
| `--kind`          | The kind of the extension (collector, behavior, endpoint, reconciler, sink, vault, migration) (required)                         |         |
| `--module`        | The module path of the extension (default: example.com/&lt;vendor&gt;/osapi-&lt;name&gt;, or gohai-&lt;name&gt; for a collector) |         |
| `--name`          | The name of the extension, &lt;vendor&gt;.&lt;name&gt;, such as acme.hello (required)                                            |         |
| `--osapi-path`    | A checkout of osapi, which the module uses with a replace directive                                                              |         |
| `--osapi-version` | The version of osapi that the module requires (default: the version of this osapi)                                               |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
