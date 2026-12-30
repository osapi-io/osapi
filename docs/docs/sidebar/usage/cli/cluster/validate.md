# Validate

Check a cluster file before osapi cluster apply runs it.

Run this on your computer. It reads the cluster file and checks it with each
rule that apply checks before it connects to a host, and changes nothing. For
each host that stays and each of its components, it builds the config that the
Cluster reconciler gives the host: the defaults, then the config of the file
with the keys of tracing and of tls.api, then the config of the host. Then it
checks each key, and runs the rules of osapi config validate on the config. The
rule file is of the file on the host, so the install on the host checks it. The
command exits 1 when the file is not valid, and lists each problem with its
host, its component, its rule, its key and its message, then the fix of each
rule. Each problem in `--json` has `host`, `component`, `rule`, `key` (when the
problem is about one key), `message` and `fix`. With no --file, the file is
osapi-cluster.yaml in the directory of the osapi config file.

The rules:

- `cluster`: The cluster file exists, is YAML with the fields of a cluster file,
  one host has NATS and one has the controller, each host has an agent, and no
  address is in it two times. Fix: Correct the file at the line or the host that
  the message names. osapi cluster apply --help describes the file.
- `spec`: Each key of config, of the file and of a host, is a key of the
  component, of the type of its key, and passes its rule. A key that can cut a
  host from the cluster stays in the file of the host, and a secret is a
  reference, secret://&lt;vault&gt;/&lt;key&gt;. The config of a host has only
  the components that the host runs. Fix: Correct or remove the key that the
  message names. osapi config get --key &lt;key&gt; shows its type and its rule.
- `parse`: The file is YAML, and each value has the type of its key. Fix:
  Correct the YAML at the line that the message names. osapi config list shows
  the type of each key.
- `value`: Each value passes the validate rule of its key, with the defaults and
  the environment applied. Fix: Set the key to a value that its rule allows.
  osapi config get --key &lt;key&gt; shows its rule, type and default.
- `setting`: Each setting of a behavior, under behaviors.&lt;name&gt;, passes
  its validate rule. Fix: Set the key to a value that its rule allows. osapi dsl
  behavior get --name &lt;name&gt; lists the settings of the behavior.
- `bucket`: Each NATS bucket has its own name. A shared bucket mixes the keys of
  two roles. Fix: Give one of the two keys that the message names a different
  bucket.
- `urls`: Each list of NATS URLs, controller.nats.urls, agent.nats.urls and
  controller.join.urls, has one scheme. tls:// goes with tls.enabled: true of
  its connection. A URL has no user and no password. Fix: Give each URL of the
  list the scheme of the others, set tls.enabled to agree with it, and give a
  user or a password in auth.
- `vault`: Each vault of controller.secrets.vaults has its own name and its own
  key_file, a type of vault that osapi knows, a config block that its type
  takes, and what its type needs, such as the key of a nats vault. Fix: Correct
  the vault that the message names. osapi config get --key
  controller.secrets.vaults describes a vault, and the message names the types
  and the settings that there are.
- `sink`: Each sink of controller.audit.sinks has its own name of lower case
  letters, digits and hyphens, an audit log to push, nats.audit.stream, a type
  of the build, and a start, new or all. Each prefix of its actions is letters,
  digits, ., _ and -, once. Its config block has only the keys of its type,
  passes their rules and the check of the type, and each reference in it,
  secret://&lt;vault&gt;/&lt;key&gt;, names a vault of
  controller.secrets.vaults. A webhook has an https:// URL with no user and a
  secret that is a reference. The waits of the delivery, controller.audit.wait,
  timeout and retry_min, are above 0, and retry_max is not below retry_min. Fix:
  Correct the sink or the key that the message names. osapi config get --key
  controller.audit.sinks describes a sink, and osapi dsl sink get --name
  &lt;type&gt; describes the config block of its type. Put a secret of a sink in
  a vault with osapi client secret create, and give its reference.
- `reference`: Each reference, secret://&lt;vault&gt;/&lt;key&gt;, is in a
  secret field that can take one, and names a vault of controller.secrets.vaults
  and a key of 1 to 128 letters, digits, - or _. A NATS password cannot be a
  reference, because osapi needs it to connect to NATS before it can read a
  vault. Fix: Add the vault that the reference names to
  controller.secrets.vaults, or correct the reference. For a NATS password, put
  the value in the file or in its environment variable.
- `key`: Each key of the file is a key of osapi, as osapi config list shows
  them. A misspelled key, or a key that a release removed, would do nothing, so
  a start refuses it. Fix: Correct the name of the key, or remove it. osapi
  config list shows each key.

```bash
osapi cluster validate [flags]
```

## Examples

```bash
osapi cluster validate --file osapi-cluster.yaml

# A file whose config of a host breaks two rules exits 1.
osapi cluster validate --file osapi-cluster.yaml --json
```

## Result

The command prints:

```ansi
$ osapi cluster validate --file osapi-cluster.yaml
[1;38;2;0;213;255mCluster file:[0m
  [38;2;10;143;176mFile:[0m   osapi-cluster.yaml
  [38;2;10;143;176mValid:[0m  yes

[1;38;2;255;0;255mProblems (0):[0m
  [38;2;138;138;138mNone.[0m
```

With `--json`, the command prints:

```json
{
  "file": "osapi-cluster.yaml",
  "valid": true,
  "problems": []
}
```

A file whose config of a host breaks two rules exits 1.:

```ansi
$ osapi cluster validate --file osapi-cluster.yaml --json
[1;38;2;0;213;255mCluster file:[0m
  [38;2;10;143;176mFile:[0m   osapi-cluster.yaml
  [38;2;10;143;176mValid:[0m  no

[1;38;2;255;0;255mProblems (2):[0m
  [38;2;176;48;176mHOST        [0m[38;2;176;48;176mCOMPONENT   [0m[38;2;176;48;176mRULE   [0m[38;2;176;48;176mKEY                          [0m[38;2;176;48;176mMESSAGE[0m
  192.0.2.10  controller  value  controller.api.tls.key_file  breaks its rule "required_with=CertFile"
  192.0.2.11  agent       spec   agent.max_jobs               is not of the type int

[1;38;2;255;209;0mFixes:[0m
  [38;2;176;143;0mspec:[0m   Correct or remove the key that the message names. osapi config get --key <key> shows its type and its rule.
  [38;2;176;143;0mvalue:[0m  Set the key to a value that its rule allows. osapi config get --key <key> shows its rule, type and default.
```

With `--json`, the command prints:

```json
{
  "file": "osapi-cluster.yaml",
  "valid": false,
  "problems": [
    {
      "host": "192.0.2.10",
      "component": "controller",
      "rule": "value",
      "key": "controller.api.tls.key_file",
      "message": "breaks its rule \"required_with=CertFile\"",
      "fix": "Set the key to a value that its rule allows. osapi config get --key \u003ckey\u003e shows its rule, type and default."
    },
    {
      "host": "192.0.2.11",
      "component": "agent",
      "rule": "spec",
      "key": "agent.max_jobs",
      "message": "is not of the type int",
      "fix": "Correct or remove the key that the message names. osapi config get --key \u003ckey\u003e shows its type and its rule."
    }
  ],
  "fixes": {
    "spec": "Correct or remove the key that the message names. osapi config get --key \u003ckey\u003e shows its type and its rule.",
    "value": "Set the key to a value that its rule allows. osapi config get --key \u003ckey\u003e shows its rule, type and default."
  }
}
```

## Flags

| Flag     | Description                                                                                                          | Default |
| -------- | -------------------------------------------------------------------------------------------------------------------- | ------- |
| `--file` | The cluster file of osapi cluster apply. The default is osapi-cluster.yaml in the directory of the osapi config file |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
