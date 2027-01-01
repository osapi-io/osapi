---
sidebar_position: 6.1
title: Add a behavior extension
---

# Add an osapi behavior extension

A behavior extension is a behavior of a module outside osapi, such as
`acme.hello`. An osapi binary that has the extension serves the behavior as it
serves a built-in: its route, its command, its permission, its part of the API
spec and its audit entries. This page tells how to start the module, write and
test the behavior, build osapi with it, put the build on the hosts and run the
behavior. [Add a gohai extension to osapi](add-a-gohai-extension.md) tells the
same for the fact of a gohai extension.

The `osapi-extension` skill, which [`osapi skill install`](../agents.md)
installs, has the same steps for an agent. It also has the steps of an endpoint
group and of a reconciler.

## Start the module

Install [Go](https://go.dev/dl) first: the commands of an extension run the go
command. Then write the module:

```bash
osapi extension create --name acme.hello --kind behavior --module github.com/acme/osapi-hello
```

```text
Create:
  Name:    acme.hello
  Kind:    behavior
  Module:  github.com/acme/osapi-hello
  Dir:     acme-hello
  Files:   .github/workflows/test.yml, extension.go, go.mod, hello/hello.go, hello/hello_public_test.go

Next (4):
  STEP
  cd acme-hello && go tool osapi extension generate
  go test ./...
  git add each file, and commit
  osapi xbuild --with github.com/acme/osapi-hello=/home/alice/acme-hello
```

The name is `<vendor>.<name>`: your organization, a dot, and the behavior. The
module has these files:

```
acme-hello/
  go.mod                      the module, with a tool directive that pins osapi
  extension.go                the package that imports each part, for osapi xbuild --with
  hello/hello.go              the definition of the behavior, its types and its provider
  hello/hello_public_test.go  the test, which calls extensiontest.Check
  .github/workflows/test.yml  CI: it fails on stale generated code, then runs go test ./...
```

The module requires the version of the osapi that runs `create`. In the module,
`go tool osapi` runs that version. A development build of osapi has no version
that `go get` can fetch: give `--osapi-version` for a release, or `--osapi-path`
for a checkout of osapi.

## Write the behavior

`hello/hello.go` has the definition, on the extension kit,
`github.com/osapi-io/osapi/pkg/sdk/extension/behavior`, as a built-in has:

```go
var Behavior = behavior.Register(behavior.Define(
	"acme.hello", "The hello of the host",
	behavior.Node,
	behavior.API,
	behavior.CLI,
	behavior.Area(types.AreaConfig),
	behavior.Platform(behavior.PlatformLinux, newLinux),
	behavior.Read("get", Get).
		Describe("Get the hello of the host").
		Example("A host with a hello", GetInput{}, Entry{Text: "hello\n"},
			behavior.Exists(path, "hello\n"),
		).
		Example("A host with no hello", GetInput{}, Entry{}),
))
```

Change the definition, the types and the provider to yours.
`go tool osapi dsl behavior spec get` has each option, method, example part and
field tag ([Behavior DSL](../development/dsl/behavior.md)). Each example is a
test: `extensiontest.Check` runs it on a fake host, with the provider of each
platform. Declare each program that a method runs as root, with `Root` or
`Privileged`. Declare each file that a provider reads with `ReadsFiles`. The
policy of the agent lets it read only the files that the behavior declares, and
the fake host does not find a read that the behavior does not declare. A
behavior can require a behavior of the kit, such as `managedfile`, and call it
with its types.

## Generate the code and test it

```bash
cd acme-hello
go tool osapi extension generate
go test ./...
```

```text
Generate:
  Module:     github.com/acme/osapi-hello
  Dir:        /home/alice/acme-hello
  osapi:      v1.4.0
  Generated:  github.com/acme/osapi-hello/hello/gen, github.com/acme/osapi-hello/gen/step

Parts (1):
  KIND      NAME
  behavior  acme.hello

Next (3):
  STEP
  go test ./...
  git add each gen directory, go.mod and go.sum, and commit
  osapi xbuild --with github.com/acme/osapi-hello=/home/alice/acme-hello

?   	github.com/acme/osapi-hello	[no test files]
?   	github.com/acme/osapi-hello/gen/step	[no test files]
ok  	github.com/acme/osapi-hello/hello	0.336s
ok  	github.com/acme/osapi-hello/hello/gen	0.336s
```

[`osapi extension generate`](../usage/cli/extension/generate.md) writes
`hello/gen`: the endpoint group of the behavior, its spec, its routes, its
decoders, its commands and their tests. Run it again after each change to the
behavior, and commit `hello/gen`. The CI of the module fails when `hello/gen` is
not current. Then tag the module, such as `v0.1.0`, and push the tag.

It also writes `gen/step`: a typed step of
[osapi-orchestrator](https://github.com/osapi-io/osapi-orchestrator) for each
method of the behavior, such as `AcmeHelloGet`. The step of a list also takes
its params, such as `AcmeItemListParams`, with `Limit` and `Match`. The package
imports osapi-orchestrator, thus generate runs `go mod tidy`, and the module
then requires osapi-orchestrator. Commit `gen/step`, `go.mod` and `go.sum` too.
The tidy takes the latest release of osapi-orchestrator. When that release
requires a newer osapi, the module then requires that osapi too. Then generate
again, with that osapi.

## Build osapi with the extension

[`osapi xbuild`](../usage/cli/xbuild.md) builds an osapi binary with the
extension compiled in. Build one binary for each platform of the hosts:

```bash
GOOS=linux GOARCH=amd64 osapi xbuild --with github.com/acme/osapi-hello@v0.1.0 \
  -o ./dist/osapi-linux-amd64 --sign
GOOS=linux GOARCH=arm64 osapi xbuild --with github.com/acme/osapi-hello@v0.1.0 \
  -o ./dist/osapi-linux-arm64 --sign
```

`--with` takes the package of the extension, as for a gohai extension
([Build osapi with the extension](add-a-gohai-extension.md#build-osapi-with-the-extension)
tells about a private module and a development build). `--sign` asks the
controller of the config of the CLI to sign the SHA-256 of the binary and the
module of each extension. It needs `build:sign`, and writes the signature beside
the binary as `<path>.sig`. An agent installs only a release or a build that a
key of the fleet signed
([The builds of the fleet](secure/verify-a-release.md#the-builds-of-the-fleet)).

## Approve the extension

The controller signs a build only when an admin approved each of its modules at
its version with its `go.sum` hash. The first `--sign` of `v0.1.0` fails with a
409, which names the ID of a pending request. The request has the powers that
the extension declares, which `xbuild` reads from the binary: the files that it
reads and writes, the programs that it runs as the agent and as root, the
capabilities, the settings of the sandbox that it turns off, the groups, the
privileged steps, the calls and the steps that are root-equivalent, the domain
and the profile of each other call, and its routes and permissions. The steps,
the calls and the groups include those that the extension gets from the
behaviors that it requires, such as `managedfile/write`, the root-equivalent
`write` step of `managedfile`. The settings include those that a required
behavior turns off for the steps and the calls that it grants. To read them,
`xbuild` runs the code of the extension on this computer, before an admin
approved it. That run gets `PATH`, a `HOME` of its own and `GOSUMDB=off`, and no
other variable of your shell, such as a token of the CLI. Thus build only with a
module that you trust. An admin reads the powers, then approves or denies the
request:

```bash
osapi client extension approval list --state pending
osapi client extension approval get --id 3f2a9c1d0b7e4a56
osapi client extension approval approve --id 3f2a9c1d0b7e4a56
```

Then run the two `xbuild --sign` commands again. The approvals cover each module
at its version and hash, so the controller signs the new binaries. Fleet >
Extensions of the UI has the same requests, with Approve and Deny, and the
dashboard counts them.

A fleet with more than one admin can make a second admin approve each extension.
Set `controller.extensions.separate_approver: true` in the config of the
controller, or in `config` of the cluster file. Then the controller refuses an
approval by the person who asked for the signature, with a 400 that names that
person and the setting. A deny by that person is not refused. The setting is off
by default, because a fleet with one admin cannot then sign a build with an
extension.

An approval covers the module at the version with the hash, and the powers that
it declares. It does not cover the code itself: the policy of the agent and the
root broker hold the code to its declarations on each host. The policy makes the
domain and the profile of each call and each step from the files that it writes,
the programs that it runs and its capabilities, as for a built-in call
([The policy of a call and of a step](secure/least-privilege.md#the-policy-of-a-call-and-of-a-step)).
Thus `confined` names what holds each one. A relaxed setting or a
root-equivalent call or step gets a broad domain, which lets the code do more
than its files and programs, so read those rows first. A new version, or a new
hash of the same version, is a new request. A module of a directory has no hash,
and no approval covers it: install such a build with `--allow-unsigned`. `deny`
takes a reason, and the fleet disables the extensions of a denied module at the
version, as the kill switch does.

## Check the build

Build the binary for this computer too, with no `GOOS` and `GOARCH`. Then run
the commands of the extension with it:

```bash
osapi xbuild --with github.com/acme/osapi-hello@v0.1.0 -o ./dist/osapi
./dist/osapi extension list
./dist/osapi extension validate
./dist/osapi extension get --name acme.hello
```

```text
Extensions (1):
  NAME        KIND      MODULE                       MODULE VERSION  SUM STATUS
  acme.hello  behavior  github.com/acme/osapi-hello  v0.1.0          verified

Validation:
  Extensions:  1
  Valid:       yes

Extension:
  Name:            acme.hello
  Kind:            behavior
  Module:          github.com/acme/osapi-hello
  Module version:  v0.1.0
  Sum status:      verified
  Privileged:      no

More (2):
  STEP
  osapi dsl behavior get --name acme.hello
  osapi dsl behavior privileges get --name acme.hello
```

`SUM STATUS` is `verified` when the public log of the Go checksum database has
the hash of the module, and `private` for a module of `GOPRIVATE`.
`extension validate` exits 1 when the behavior breaks a rule, with each problem
and its fix. `Privileged` is `yes` when the behavior runs a program as root.

## Put the build on the hosts

The controller and each agent run the same build. Give the path of the build of
each platform of the hosts in `binaries` of the cluster file, then run
`osapi cluster apply` ([Run the fleet](fleet.md)):

```yaml
binaries:
  {
    linux/amd64: ./dist/osapi-linux-amd64,
    linux/arm64: ./dist/osapi-linux-arm64
  }
```

A release does not have the extension. Thus `apply` refuses a platform with no
path in `binaries`, and downloads no release for it. When the controller
answers, `apply` asks it to sign each build before the copy. Then check that
each host has the extension at the version of the controller:

```bash
osapi client extension list
```

```text
Extensions (1):
  NAME        KIND      VENDOR  MODULE                       MODULE VERSION  SUM STATUS  HOSTS           CONTROLLERS   DISABLED
  acme.hello  behavior  acme    github.com/acme/osapi-hello  v0.1.0          verified    web-01, web-02  controller-1
```

[`osapi client agent get`](../usage/cli/client/agent/get.md) shows how the
extensions of one host differ from those of the controller.

## Run the behavior

```bash
osapi client node acme.hello get --target web-01
```

```text
Results:
  HOSTNAME  STATUS  TEXT
  web-01    ok      hello

  1 host: 1 ok   job 550e8400-e29b-41d4-a716-446655440000   trace 26e448c9dbe1c4a8d216a98c675079c9
```

A plan of osapi-orchestrator calls the typed step of `gen/step` as it calls a
built-in step. The step has the kind of the method, `Read` here, and a host
result for each row:

```go
o := orchestrator.New(url, token)
step.AcmeHelloGet(o, "web-01", hello.GetInput{})
report, err := o.Run(ctx)
```

The permission of the behavior is `acme.hello:read`, and the API writes an audit
entry for each request, as for a built-in. The controller sends the job only to
the agents that have the extension at its own module version. A target with an
agent that does not have it is a 400 that names each such agent. A behavior that
runs a program as root runs it only on a host where
`sudo osapi agent privileged enable --name acme.hello` enabled it
([Enable a behavior](secure/least-privilege.md#enable-a-behavior)).

[`osapi client extension disable`](../usage/cli/client/extension/disable.md) is
the kill switch of the extension in the fleet. The controller refuses its routes
and its jobs. The code stays in the binary. To remove the extension, build a
binary without it, and put that binary on the hosts. The deny list of the switch
is the denied side of the approval list.
