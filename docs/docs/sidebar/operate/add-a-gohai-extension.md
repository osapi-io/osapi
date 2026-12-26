---
sidebar_position: 6
title: Add a gohai extension
---

# Add a gohai extension to osapi

A gohai extension is a collector of a module outside gohai, such as `acme.raid`.
An osapi binary that has the extension collects its fact on each agent, as it
collects a built-in fact. This page tells how to build osapi with an extension,
check the build, put it on the hosts and read the fact. The gohai docs tell how
to write and test the extension.

## Write the extension

The gohai docs have the steps. Do them first:

- [The page of gohai extensions](https://github.com/osapi-io/gohai/blob/main/docs/extensions.md)
  writes and tests an extension.
- [Start an extension](https://github.com/osapi-io/gohai/blob/main/docs/extensions.md#start-an-extension)
  tells how to use `gohai extension create`. `osapi agent extension create`
  writes the same module.
- [Build a gohai binary with it](https://github.com/osapi-io/gohai/blob/main/docs/extensions.md#build-a-gohai-binary-with-it)
  tells how to try the extension with `gohai xbuild`.

## Build osapi with the extension

In a checkout of osapi, add a file that imports the package of the extension.
Its `init` registers the extension. Then build osapi for the platform of the
hosts:

```bash
cd osapi
cat > extensions.go <<'GO'
package main

import _ "github.com/acme/gohai-raid"
GO
go get github.com/acme/gohai-raid@v1.2.0
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o ./dist/osapi-linux-amd64 .
```

For a private module, set `GOPRIVATE`, such as `GOPRIVATE=github.com/acme/*`.
Then the go command gets the module from git, with the credentials of git.

## Check the build

Run the commands of the extension with the build. They read the extensions of
the binary that runs them:

```bash
./dist/osapi-linux-amd64 agent extension list
./dist/osapi-linux-amd64 agent extension get --name acme.raid
./dist/osapi-linux-amd64 agent extension validate --json
```

`validate` exits 1 when the extension breaks a rule of gohai, with each problem
and its fix. `get` shows the fields of the fact, and the files and the commands
that the extension reads. The policy of the agent lets it read them
([The policy of the agent](secure/least-privilege.md#the-policy-of-the-agent)).

## Put the build on the hosts

Each host of the fleet runs the same build. Give the path of the build of each
platform of the hosts in `binaries` of the cluster file, then run
`osapi cluster apply` ([Run the fleet](fleet.md)):

```yaml
binaries: { linux/amd64: ./dist/osapi-linux-amd64 }
```

`apply` copies the binary that runs it to a host of its own platform. Thus run
`apply` with the build when the hosts have the platform of this computer. A
build of a checkout is not a verified release.
[Verify a release](secure/verify-a-release.md) tells what `apply` checks.

## Read the fact

The agent collects the fact of each extension at each run of its facts, and puts
it under the name of the extension in `facts`:

```bash
osapi client agent get --hostname web-01 --json | jq '.facts["acme.raid"]'
osapi client agent facts list
```

`facts list` shows a key for each field of the fact, such as
`@fact.acme.raid.disks`. A request and a template read it as a built-in fact
([Facts of gohai extensions](../features/node/system-facts.md#facts-of-gohai-extensions)).
When the fact of the extension failed, is partial or is larger than 64 KiB, the
`FactsIncomplete` condition of the agent names it. `agent.facts.disabled` turns
the extension off on a host.
