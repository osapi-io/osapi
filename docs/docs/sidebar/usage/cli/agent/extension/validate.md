# Validate

Check every extension, and each schema file, against the rules, and print the
fix of each problem.

It checks the extensions of the binary, such as one that gohai xbuild built. It
exits 1 when an extension or a schema file breaks a rule.

The rules:

- `name`: The name is &lt;vendor&gt;.&lt;name&gt; in lower case, such as
  acme.raid, and no two extensions have one name. Fix: Give collector.New a name
  of your organization, a dot and the fact, such as acme.raid.
- `category`: The category is one of the collector.Category constants. Fix: Give
  collector.New one of the collector.Category constants, such as
  collector.CategoryHardware.
- `collect`: The extension has a collect function. Fix: Give collector.New the
  function that reads the fact.
- `dependency`: Each dependency is a built-in collector or another extension,
  not the extension itself, and the dependencies make no cycle. Fix: Name a
  collector that gohai collector list or gohai extension list shows in
  collector.DependsOn, or remove the dependency.
- `privilege`: The extension says what it reads that only root can read, and
  what a run that is not root gives, or that it reads nothing that only root can
  read. Fix: Give collector.New the option collector.Unprivileged() or
  collector.Privileged(needs, without, status). Run the extension as a user that
  is not root to find what it lacks.
- `panic`: The code of the extension that is not a test calls no panic and no
  helper that panics, such as regexp.MustCompile. go test checks the code with
  extensiontest.Check. Fix: Return an error from collect. Handle the error of a
  Compile or a Parse, or compile a pattern in a test.
- `host`: The code of the extension that is not a test reads the host only
  through src, so that a test can give it a fake host. go test checks the code
  with extensiontest.Check, which finds these: io/ioutil (ReadDir, ReadFile);
  net (Dial, DialIP, DialTCP, DialTimeout, DialUDP, DialUnix, InterfaceAddrs,
  InterfaceByIndex, InterfaceByName, Interfaces, Listen, ListenPacket,
  LookupAddr, LookupCNAME, LookupHost, LookupIP, LookupMX, LookupNS, LookupPort,
  LookupSRV, LookupTXT, Dialer.\*, Resolver.\*); net/http (DefaultClient,
  DefaultTransport, Get, Head, Post, PostForm, Client.\*, Transport.\*); os
  (DirFS, Lstat, Open, OpenFile, ReadDir, ReadFile, Readlink, Stat); os/exec
  (all of it); path/filepath (EvalSymlinks, Glob, Walk, WalkDir); time (Now,
  Since, Until). Fix: Read a file through src.FS, run a command through
  src.Exec, send a request through src.HTTP, look a name up through
  src.Resolver, and read the clock through src.Now.
- `fact`: The fact is a struct that has a JSON Schema, and each exported field,
  also in a nested struct, has a json tag that is not json:"-": From gives the
  fact after a JSON round trip. Fix: Give each exported field of the fact a tag
  such as json:"disks", and keep a value that JSON cannot hold out of the fact.
- `schema`: Each --schema file is a JSON Schema, and is the schema of the
  extension of its name when the binary has it. Fix: Write the file again with
  validate.WriteExtensionSchema, from go generate in the module of the
  extension.

```bash
osapi agent extension validate [flags]
```

## Examples

```bash
osapi agent extension validate
osapi agent extension validate --schema ./schemas/ --json
```

## Flags

| Flag       | Description                                                                                   | Default |
| ---------- | --------------------------------------------------------------------------------------------- | ------- |
| `--schema` | A &lt;vendor&gt;.&lt;name&gt;.schema.json file, or a directory of them, to check (repeatable) |         |

## Global flags

| Flag               | Description                                                                                                             | Default                 |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                                                            |                         |
| `-j, --json`       | Enable JSON output                                                                                                      |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults                                        | `/etc/osapi/osapi.yaml` |
| `--sysctl-dir`     | Directory the agent writes osapi's kernel parameter files to, one osapi-&lt;key&gt;.conf per key (behaviors.sysctl.dir) | `/etc/sysctl.d`         |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
