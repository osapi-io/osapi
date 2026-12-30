# Validate

Check a config file before osapi starts with it.

The command starts nothing. It exits 1 when the config is not valid, and lists
each problem with its rule, the key and the message, then the fix of each rule.
Each problem in `--json` has `rule`, `key` (when the problem is about one key),
`message` and `fix`. `osapi config list` shows each key, with its type, rule and
default.

The rules:

- `file`: The config file exists, and osapi can read it. Fix: Give the path with
  -f, or put the file at /etc/osapi/osapi.yaml. Check that the user that runs
  osapi can read it.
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
osapi config validate
```

## Examples

```bash
osapi config validate
osapi config validate -f ./osapi.yaml --json
```

## Result

The command prints:

```ansi
$ osapi config validate
[1;38;2;0;213;255mConfig:[0m
  [38;2;10;143;176mFile:[0m   /etc/osapi/osapi.yaml
  [38;2;10;143;176mValid:[0m  yes

[1;38;2;255;0;255mProblems (0):[0m
  [38;2;138;138;138mNone.[0m
```

With `--json`, the command prints:

```json
{
  "file": "/etc/osapi/osapi.yaml",
  "valid": true,
  "problems": []
}
```

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
