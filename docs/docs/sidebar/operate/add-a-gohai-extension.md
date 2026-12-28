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
[Add an osapi behavior extension](add-a-behavior-extension.md) tells the same
for a behavior of a module outside osapi.

## Write the extension

The gohai docs have the steps. Do them first:

- [The page of gohai extensions](https://github.com/osapi-io/gohai/blob/main/docs/extensions.md)
  writes and tests an extension.
- [Start an extension](https://github.com/osapi-io/gohai/blob/main/docs/extensions.md#start-an-extension)
  tells how to use `gohai extension create`.
  `osapi extension create --kind collector` writes the same module.
- [Build a gohai binary with it](https://github.com/osapi-io/gohai/blob/main/docs/extensions.md#build-a-gohai-binary-with-it)
  tells how to try the extension with `gohai xbuild`.

## Build osapi with the extension

[`osapi xbuild`](../usage/cli/xbuild.md) builds an osapi binary with the
extension compiled in. It runs the go command, so install
[Go](https://go.dev/dl) first. Build one binary for each platform of the hosts:

```bash
GOOS=linux GOARCH=amd64 osapi xbuild --with github.com/acme/gohai-raid@v1.2.0 \
  -o ./dist/osapi-linux-amd64
GOOS=linux GOARCH=arm64 osapi xbuild --with github.com/acme/gohai-raid@v1.2.0 \
  -o ./dist/osapi-linux-arm64
```

`--with` takes the package of the extension, as `gohai xbuild` does:
`<package>`, `<package>@<version>`, or `<package>=<dir>` for a module in a
directory. Give `--with` one time for each extension. For a private module, set
`GOPRIVATE`, such as `GOPRIVATE=github.com/acme/*`. Then the go command gets the
module from git, with the credentials of git.

The binary builds from the version of the osapi that runs `xbuild`, with the
flags of its release. It has the UI of that release: `xbuild` downloads the UI
of the release, and checks it against `checksums.txt` of the release and its
attestation ([Verify a release](secure/verify-a-release.md)). The output has the
path of the binary, its SHA-256 and the steps after it.

A development build of osapi has no release to build from. In a checkout of
osapi, run `just react-build`, then give the checkout as a `--with`:

```bash
osapi xbuild --with github.com/acme/gohai-raid=../gohai-raid \
  --with github.com/osapi-io/osapi=. -o ./dist/osapi
```

The binary then has the UI of the checkout. With no `ui/dist`, it has no UI, and
the output says so.

## Check the build

Build the binary for this computer too, with no `GOOS` and `GOARCH`. Then run
the commands of the extension with it. They read the extensions of the binary
that runs them:

```bash
osapi xbuild --with github.com/acme/gohai-raid@v1.2.0 -o ./dist/osapi
./dist/osapi version
./dist/osapi extension list
./dist/osapi extension get --name acme.raid
./dist/osapi extension validate --json
./dist/osapi dsl behavior validate --json
```

`version` lists the extensions of the binary, with the module and the version of
each.

`extension validate` exits 1 when the extension breaks a rule of gohai, with
each problem and its fix. `get` shows the fields of the fact, and the files and
the commands that the extension reads, also the reads that it declares for a
host with content. The policy of the agent lets it read them
([The policy of the agent](secure/least-privilege.md#the-policy-of-the-agent)).
`dsl behavior validate` exits 1 when the policy cannot have a read, such as a
path with no SELinux label. The problem of the rule `policy` names the extension
and the path.

## Put the build on the hosts

Each host of the fleet runs the same build. Give the path of the build of each
platform of the hosts in `binaries` of the cluster file, then run
`osapi cluster apply` ([Run the fleet](fleet.md)):

```yaml
binaries:
  {
    linux/amd64: ./dist/osapi-linux-amd64,
    linux/arm64: ./dist/osapi-linux-arm64
  }
```

A release does not have the extension. Thus `apply` that a binary with
extensions runs refuses a platform with no path in `binaries`, and downloads no
release for it. A build of `xbuild` is not a verified release.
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
