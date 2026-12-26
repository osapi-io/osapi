# Create

Write an extension module: the extension, its test, and what an agent needs to
work on it.

create writes three kinds of file, and says which each one is:

author go.mod and the Go files: the extension, which reads a file and gives its
lines as the fact, and its test. Change them to your fact. create refuses when
one of them is there. seeded README.md, AGENTS.md, .golangci.yml, .gitignore and
a CI workflow. create writes each one that is not there, and keeps one that is.
managed the skills, and the gohai section of AGENTS.md and CLAUDE.md. go tool
gohai skill install writes them; run it again after an upgrade of gohai.

gohai is a tool of the module (the tool directive of go.mod), so go tool gohai
runs the gohai that the module requires. create runs go mod tidy and go tool
gohai skill install in the module, so the go command must be on PATH. Then go
test ./... passes with no change. It prints each file, then the steps to run
next.

The module requires the version of this gohai. go get cannot fetch the version
of a development or snapshot build of gohai: give --gohai-path for a checkout of
gohai, or --gohai-version for a release, such as v1.21.0.

```bash
osapi agent extension create [flags]
```

## Examples

```bash
osapi agent extension create --name acme.raid
osapi agent extension create --name acme.raid --module github.com/acme/gohai-raid --dir ./gohai-raid
osapi agent extension create --name acme.raid --json
```

## Flags

| Flag              | Description                                                                                       | Default |
| ----------------- | ------------------------------------------------------------------------------------------------- | ------- |
| `--dir`           | The directory to write, new or a repository with no go.mod (default: &lt;vendor&gt;-&lt;name&gt;) |         |
| `--gohai-path`    | A checkout of gohai, which the module uses with a replace directive                               |         |
| `--gohai-version` | The version of gohai that the module requires (default: the version of this gohai)                |         |
| `--module`        | The module path of the extension (default: example.com/&lt;vendor&gt;/gohai-&lt;name&gt;)         |         |
| `--name`          | The name of the extension, &lt;vendor&gt;.&lt;name&gt;, such as acme.raid (required)              |         |

## Global flags

| Flag               | Description                                                                                                             | Default                 |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                                                            |                         |
| `-j, --json`       | Enable JSON output                                                                                                      |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults                                        | `/etc/osapi/osapi.yaml` |
| `--sysctl-dir`     | Directory the agent writes osapi's kernel parameter files to, one osapi-&lt;key&gt;.conf per key (behaviors.sysctl.dir) | `/etc/sysctl.d`         |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
