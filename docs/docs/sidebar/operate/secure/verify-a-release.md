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
