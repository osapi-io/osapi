---
sidebar_label: Verify a Release
---

# Verify a release

The release workflow of osapi signs a build provenance attestation for each
binary of a release, and for its `checksums.txt`. The attestation has the
SHA-256 of the file, the workflow that built it, and the tag and the commit that
it built from. GitHub keeps it with the repository. A file that somebody changed
or built in a different location has no attestation from that workflow.

v0.3.0 and the releases before it have no attestations.

Each release also has the attestations in a file, `attestations.jsonl`, with one
on each line. A check that reads this file needs no GitHub account.

## The check of osapi cluster apply

[`osapi cluster apply`](../../usage/cli/cluster/apply.md) verifies a release for
you. For a host of a different OS or CPU, it downloads `checksums.txt` and the
binary of the release of its own version. Before it copies the binary to a host,
it makes sure that:

- `checksums.txt` and the binary each have an attestation in
  `attestations.jsonl`, with the SHA-256 of the file.
- The release workflow of osapi made the attestation, for the tag of that
  version, and the transparency log of Sigstore has it.
- The binary has the SHA-256 that `checksums.txt` gives for its name.

The check needs two hosts: GitHub, for the files of the release, and
`tuf-repo-cdn.sigstore.dev`, for the public keys of Sigstore. When a file does
not pass, or the keys do not download, the run stops and tells the file and the
reason. No flag turns the check off. Without the network, verify the binary as
below on a different computer, and give its path in `binaries` of the cluster
file.

The output has the source of the binary of each platform. A path of `binaries`
and the binary that runs the command are `not a verified release`: the command
does not verify them. Thus verify the osapi that you run the command with.

## The check of osapi xbuild

[`osapi xbuild`](../../usage/cli/xbuild.md) downloads
`osapi_<version>_ui.tar.gz`, the UI of the release that it builds from, and
`checksums.txt`. Before it uses the UI, it makes sure that:

- `checksums.txt` has an attestation in `attestations.jsonl` that passes the
  check of `osapi cluster apply`: the release workflow of osapi made it, for the
  tag of that version, and the transparency log of Sigstore has it.
- The UI has the SHA-256 that `checksums.txt` gives for its name.

When a check does not pass, the build stops and tells the file and the reason.
The check needs GitHub and `tuf-repo-cdn.sigstore.dev`, as the check of `apply`
does. A build from a checkout, with `--with github.com/osapi-io/osapi=<dir>`,
uses the UI of the checkout and checks no attestation.

## The builds of the fleet

A build of [`osapi xbuild`](../../usage/cli/xbuild.md) has no release, so it has
no attestation. The fleet signs it instead. Each controller keeps a build key in
its key directory, beside the controller key, and makes it at its first start.
The private key does not leave the controller.

```bash
osapi xbuild --with github.com/acme/gohai-raid@v1.2.0 --sign   # writes osapi.sig beside the binary
osapi client build key list                                    # each build key, and the key that signs
osapi client build key rotate --number 2                       # a new key in place of key 2
osapi client build key revoke --number 1                       # a signature of key 1 is not valid
```

A signature covers the SHA-256 of the binary and each module that `xbuild` built
in, with its version and its `go.sum` hash. It proves that a person with
`build:sign` built this binary with these extension versions, and that an admin
approved each module at its version with its hash. It does not vouch for the
code of an extension. `osapi cluster apply` asks the controller to sign each
binary that it puts on a host, also a release, after its attestation passed.

The controller signs a build only when an admin approved each of its modules. A
module with no decision gets a pending request, with the powers that its
extensions declare, and the signature is a 409 that names the request.
[`osapi client extension approval`](../../usage/cli/client/extension/approval/approval.mdx)
lists, shows, approves and denies the requests, with `extension:approve`. Then
run `xbuild --sign` or `cluster apply` again. An approval covers the module at
the version with the hash, and the powers that it declares. It does not cover
the code: on a host, the policy of the agent holds the code to those
declarations. A relaxed setting or a root-equivalent call or step lets the code
do more than its files and programs. A module with no hash, such as a module of
a directory, has no approval: install such a build with `--allow-unsigned`.

The controller does not sign a build with the module of an extension that a
person disabled in the fleet, or that an admin denied, at the version of the
module. The 409 names the module, who disabled or denied it, when and why. Build
the binary without the extension, or with a version that is not disabled. The
controller gets the module of a disabled extension from the parts of the
request, and from the extensions that the agents and the controllers report.

A signature does not protect against a compromised controller. The controller
keeps the build key, so a person who controls it can sign each build. That
person can also already run each job as root on each agent.

Each place that puts a binary on a host checks it:

- An agent installs a binary from the object store only when a build key of the
  fleet that is not revoked signed it. Then root checks the signature again in
  the step `install` of the root broker, before it runs the binary. The build
  key of `/usr/local/bin/osapi.sig` must have signed the binary and its
  extensions. The agent cannot write that file. The step copies the binary of an
  upgrade only to `/usr/local/bin/osapi`.
- `osapi install` on a host that has osapi takes a different binary only when it
  is a release whose attestation verifies, or when the signature is beside it as
  `<binary>.sig`, and a controller key of the host endorsed its build key. The
  first install trusts the binary that you give it.
- `osapi cluster apply` signs each binary before it copies it to a host, and
  copies the signature beside it. When the controller of the config of the CLI
  does not answer, it refuses a build for a host that has osapi.

`osapi cluster apply` writes `/usr/local/bin/osapi.sig` on each host that it
reaches, before it writes the spec. On the first run, it writes the file after
the controller starts and signs the binary. A host of the plan of a rollout gets
the file too. A host that joined with no SSH gets the file from the next run of
`osapi cluster apply` that has the host. Or put the file there yourself before
`sudo osapi install`. `osapi xbuild --sign` writes it beside the binary, and
`osapi client build signature get --json` prints it:

```sh
osapi client build signature get --sha256 "$(sha256sum ./osapi | cut -d' ' -f1)" --json \
  | sudo tee /usr/local/bin/osapi.sig >/dev/null
```

Root reads no revocation of the fleet. The step `install` uses the key of
`/usr/local/bin/osapi.sig` until `osapi cluster apply` writes the file again.
Thus, after `osapi client build key revoke` or `rotate`, run
`osapi cluster apply`. It writes the file on each host that it reaches. On a
host that joined with no SSH, put the file there yourself, as above. The step
also refuses a binary that the key signed before the build of that file.

`--allow-unsigned` of each of them installs a development build with no
signature. The step `install` takes a binary from the object store with no
signature only on a host where root wrote the file
`/etc/osapi/privileged/allow-unsigned`. `sudo osapi install --allow-unsigned`
writes the file, and an install with no `--allow-unsigned` removes it.
`osapi cluster apply --allow-unsigned` writes it on each host, also on a host of
the plan of a rollout.

`osapi client agent get` shows who built the binary of a host, beside its
version: `release v1.4.0`, `built by this fleet, key 2`, or `not signed`.

## Verify a binary

Use the [GitHub CLI](https://cli.github.com), with your account signed in.
Download the binary of your platform and `checksums.txt`. This example has
v0.4.0 for Linux on amd64:

```bash
gh release download v0.4.0 --repo osapi-io/osapi \
    --pattern osapi_0.4.0_linux_amd64 --pattern checksums.txt
```

Then verify the binary:

```bash
gh attestation verify osapi_0.4.0_linux_amd64 --repo osapi-io/osapi \
    --signer-workflow osapi-io/osapi/.github/workflows/release.yml \
    --source-ref refs/tags/v0.4.0
```

The command exits with 0 when GitHub has an attestation that agrees with the
file and with each flag. If it exits with a different code, do not install the
file.

- `--signer-workflow` accepts only an attestation of the release workflow. With
  `--repo` alone, an attestation of each workflow of the repository passes.
- `--source-ref` accepts only a build of that tag. Without it, a binary of an
  older release passes too.

## Verify checksums.txt

To install on hosts that have no GitHub CLI, verify `checksums.txt` one time:

```bash
gh attestation verify checksums.txt --repo osapi-io/osapi \
    --signer-workflow osapi-io/osapi/.github/workflows/release.yml \
    --source-ref refs/tags/v0.4.0
```

Copy it to each host with the binary, and compare the two there:

```bash
sha256sum --check --ignore-missing checksums.txt
```

`checksums.txt` alone finds only a damaged download. The person who can replace
a binary of a release can also replace its `checksums.txt`. Thus verify its
attestation before you use it.
