# Xbuild

Build an osapi binary with extensions compiled in.

An extension is a Go module whose init registers it, such as a gohai extension,
whose init calls gohai.Register. xbuild writes a main.go that runs osapi, an
extensions.go that imports each --with, and a go.mod, and runs the go command to
build them, so the go command must be on PATH. The build has the flags of a
release: CGO_ENABLED=0, the GOFIPS140 of the environment or of this osapi, and
the version. GOOS and GOARCH of the environment select the platform.

Give --with for each package whose init registers an extension: &lt;package&gt;
for the latest version of its module, &lt;package&gt;@&lt;version&gt; for that
version, or &lt;package&gt;=&lt;dir&gt; for the module in a directory, such as
one that you change. For a private module, set GOPRIVATE, such as
GOPRIVATE=github.com/acme/\*.

The binary builds from the version of this osapi, and has the UI of that
release: xbuild downloads osapi_&lt;version&gt;_ui.tar.gz of the release, checks
it against checksums.txt of the release, and puts it in a copy of the osapi
module. checksums.txt must have an attestation of the release workflow of osapi,
as osapi cluster apply checks a release, so a download needs GitHub and
tuf-repo-cdn.sigstore.dev. A development build of osapi has no version that go
get can fetch: give --with github.com/osapi-io/osapi=&lt;dir&gt; for a checkout,
whose ui/dist the binary gets. Run just react-build there first. With no
ui/dist, the binary has no UI, and the output says so.

The build information of the binary keeps each --with, so a signature of the
build can name the module of each. --sign asks the controller of the config of
the CLI to sign the build, which needs build:sign, and writes the signature
beside the binary as &lt;output&gt;.sig. An agent installs only a release or a
build that the fleet signed, and osapi install checks the file. osapi cluster
apply also signs each binary that it puts on a host.

The binary also keeps the powers that each extension declares: xbuild runs osapi
extension list and get of the binary, or of a build of the same source for this
computer when GOOS or GOARCH is another platform, and links the binary again
with them. Thus xbuild runs the code of each extension on this computer, before
an admin approved it: build only with a module that you trust. That run gets
PATH, a HOME of its own and GOSUMDB=off, and no other variable of this process,
such as a token of controller.client. The controller signs a build only when an
admin approved each module at its version with its go.sum hash. A module with no
decision gets a request with those powers, and --sign fails with the ID of the
request. An admin approves it with osapi client extension approval approve --id
&lt;id&gt;. Then run xbuild --sign again: the approval covers each module at its
version and hash, so the controller signs the new build. A module of a directory
has no hash, and no approval covers it: install such a build with
--allow-unsigned.

It prints the path of the binary, its SHA-256, its platform, each --with,
whether it has the UI, the build key that signed it, and the steps after it. It
writes no audit entry: it changes no host and no store of osapi, and the
controller audits the signature. With tracing on, the build is a span
xbuild.build, with a span for each run of the go command, each download, the
read of the powers, xbuild.parts, and the signature, xbuild.sign.

```bash
osapi xbuild [flags]
```

## Examples

```bash
osapi xbuild --with github.com/acme/gohai-raid@v1.2.0
osapi xbuild --with github.com/acme/gohai-raid@v1.2.0 -o ./dist/osapi-linux-arm64 --sign --json
osapi xbuild --with github.com/acme/gohai-raid --with github.com/osapi-io/osapi=. --dir ./build
```

## Result

The command prints:

```ansi
$ osapi xbuild --with github.com/acme/gohai-raid@v1.2.0
[1;38;2;0;213;255mBuild:[0m
  [38;2;10;143;176mPath:[0m       /home/alice/osapi
  [38;2;10;143;176mSHA-256:[0m    9f2b4c7e1d0a8b3c6e5f4a2d1c0b9e8f7a6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b
  [38;2;10;143;176mPlatform:[0m   linux/amd64
  [38;2;10;143;176mWith:[0m       github.com/acme/gohai-raid@v1.2.0
  [38;2;10;143;176mUI:[0m         yes
  [38;2;10;143;176mUI from:[0m    the release v1.4.0
  [38;2;10;143;176mBuild key:[0m  not signed
  [38;2;10;143;176mSignature:[0m  not signed

[1;38;2;255;0;255mNext (3):[0m
  [38;2;176;48;176mSTEP[0m
  /home/alice/osapi version
  /home/alice/osapi extension validate
  put linux/amd64: /home/alice/osapi in binaries, then osapi cluster apply
```

With `--json`, the command prints:

```json
{
  "path": "/home/alice/osapi",
  "sha256": "9f2b4c7e1d0a8b3c6e5f4a2d1c0b9e8f7a6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b",
  "platform": "linux/amd64",
  "with": ["github.com/acme/gohai-raid@v1.2.0"],
  "ui": true,
  "ui_from": "the release v1.4.0",
  "next": [
    {
      "step": "/home/alice/osapi version"
    },
    {
      "step": "/home/alice/osapi extension validate"
    },
    {
      "step": "put linux/amd64: /home/alice/osapi in binaries, then osapi cluster apply"
    }
  ]
}
```

## Flags

| Flag           | Description                                                                                                                                          | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--dir`        | Write the source of the binary in this directory, and keep it (default: a temporary directory)                                                       |         |
| `-o, --output` | The path of the binary to write, which xbuild replaces when it is there                                                                              | `osapi` |
| `--sign`       | Ask the controller of the config of the CLI to sign the build, with build:sign, and write the signature beside the binary as &lt;output&gt;.sig      |         |
| `--with`       | A package whose init registers an extension: &lt;package&gt;, &lt;package&gt;@&lt;version&gt; or &lt;package&gt;=&lt;dir&gt; (repeatable) (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](output.md) tells how the result is printed, and what `--json` gives.
