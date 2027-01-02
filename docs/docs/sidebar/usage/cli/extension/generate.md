# Generate

Run the generators of osapi in an extension module.

An extension module defines its behaviors and its endpoint groups on
pkg/sdk/extension, as osapi defines its own. The generators of osapi write the
gen package of each: the endpoint group of a behavior, its spec, its routes, its
decoders, its commands and their tests. Run it in the directory of the go.mod of
the module, and commit what it writes, as osapi commits its own generated code.

The first pass also writes the package gen/step of the module. It has a typed
step of osapi-orchestrator for each method of each behavior with an API, such as
AcmeHelloGet for the method get of acme.hello. A plan calls it as it calls a
built-in step. The package imports osapi-orchestrator, thus after the passes the
command runs go mod tidy in the module. Sometimes go mod tidy cannot get a
module that the code imports, such as osapi-orchestrator with no module proxy.
Then the command exits 1 with the error of go mod tidy.

A generator sees only the parts that its own program links. Thus the command
builds a program of the generators that links each package of the module, with
the builder of osapi xbuild, and runs it. It runs two passes, because the second
reads the endpoint group of each behavior, which the gen package of the first
registers. The program links the osapi that the module requires: its version, or
the directory of a replace. Thus the module pins osapi with a tool directive,
and runs go tool osapi extension generate. The go command must be on PATH.

The first pass links each package of the module that imports no gen package of
the module, such as the package of a behavior. The second pass also links the
gen packages that the first wrote. Neither links a package that imports a gen
package, such as the package that osapi xbuild --with names.

It refuses a module that registers no part. A module whose parts have no
generated code, such as one with only a reconciler, has nothing to generate, and
gets only the step of osapi xbuild.

It prints the module, the osapi that it generated with, the parts of the module,
each gen package, and the steps after it. It writes no audit entry: it changes
no host and no store of osapi. With tracing on, the run is a span
extension.generate, with a span for each run of the go command and each pass.

```bash
osapi extension generate [flags]
```

## Examples

```bash
osapi extension generate
osapi extension generate --dir ../osapi-hello --json
```

## Result

The command prints:

```ansi
$ osapi extension generate
[1;38;2;0;213;255mGenerate:[0m
  [38;2;10;143;176mModule:[0m     github.com/acme/osapi-hello
  [38;2;10;143;176mDir:[0m        /home/alice/osapi-hello
  [38;2;10;143;176mosapi:[0m      v1.4.0
  [38;2;10;143;176mGenerated:[0m  github.com/acme/osapi-hello/greet/gen, github.com/acme/osapi-hello/hello/gen, github.com/acme/osapi-hello/gen/step

[1;38;2;255;0;255mParts (3):[0m
  [38;2;176;48;176mKIND        [0m[38;2;176;48;176mNAME[0m
  behavior    [1macme.hello[0m
  endpoint    [1macme.greet[0m
  reconciler  [1macme.tick[0m

[1;38;2;255;209;0mNext (3):[0m
  [38;2;176;143;0mSTEP[0m
  go test ./...
  git add each gen directory, go.mod and go.sum, and commit
  osapi xbuild --with github.com/acme/osapi-hello=/home/alice/osapi-hello
```

With `--json`, the command prints:

```json
{
  "module": "github.com/acme/osapi-hello",
  "dir": "/home/alice/osapi-hello",
  "osapi": "v1.4.0",
  "parts": [
    {
      "kind": "behavior",
      "name": "acme.hello"
    },
    {
      "kind": "endpoint",
      "name": "acme.greet"
    },
    {
      "kind": "reconciler",
      "name": "acme.tick"
    }
  ],
  "generated": [
    "github.com/acme/osapi-hello/greet/gen",
    "github.com/acme/osapi-hello/hello/gen",
    "github.com/acme/osapi-hello/gen/step"
  ],
  "next": [
    {
      "step": "go test ./..."
    },
    {
      "step": "git add each gen directory, go.mod and go.sum, and commit"
    },
    {
      "step": "osapi xbuild --with github.com/acme/osapi-hello=/home/alice/osapi-hello"
    }
  ]
}
```

## Flags

| Flag    | Description                                                              | Default |
| ------- | ------------------------------------------------------------------------ | ------- |
| `--dir` | A directory of the extension module, such as the directory of its go.mod | `.`     |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
