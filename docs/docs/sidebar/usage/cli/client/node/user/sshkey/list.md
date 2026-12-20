# List

List the authorized SSH keys of a user.

Reads ~/.ssh/authorized_keys of the user, and gives the type, the SHA256
fingerprint, the comment and the options of each key, with the value of a
command= or an environment= option removed. Root reads the file of a user whose
home is in /home, such as /home/osapitest, in the privileged step keys, which
gives only the public keys, so a file that only the user can read has its keys
here. The step refuses root and each user with uid 0. For each other user, the
agent reads the file through gohai, not as root, so a file that only the user
can read has no keys there, and each key it reads carries a warning that says
so. A user with no file has no keys. A user that the host does not have is not
found.

```bash
osapi client node user sshkey list [flags]
```

## Examples

```bash
# A user with keys
osapi client node user sshkey list --target web-01 --name osapitest

# A user outside /home with keys, read as the agent
osapi client node user sshkey list --target web-01 --name osapitest

# A user with no keys
osapi client node user sshkey list --target web-01 --name osapitest

# A host key that gohai cannot read
osapi client node user sshkey list --target web-01 --name osapitest
```

## Result

A user with keys, on one host:

```ansi
$ osapi client node user sshkey list --target web-01 --name osapitest
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mTYPE         [0m[38;2;10;143;176mFINGERPRINT                                         [0m[38;2;10;143;176mCOMMENT            [0m[38;2;10;143;176mOPTIONS              [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh-ed25519[0m  SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk  osapitest@example                       -
  [38;2;138;138;138mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh-ed25519[0m  SHA256:a5CeY6Lh3ZXkJOqGyuwb24kQeVjgag1gc9ujzv++nhE  other@example      from="192.0.2.0/24"  -

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node user sshkey list --target _all --name osapitest
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mTYPE         [0m[38;2;10;143;176mFINGERPRINT                                         [0m[38;2;10;143;176mCOMMENT            [0m[38;2;10;143;176mOPTIONS              [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh-ed25519[0m  SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk  osapitest@example                       -
  [38;2;138;138;138mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh-ed25519[0m  SHA256:a5CeY6Lh3ZXkJOqGyuwb24kQeVjgag1gc9ujzv++nhE  other@example      from="192.0.2.0/24"  -
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mssh-ed25519[0m  SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk  osapitest@example                       -
  [38;2;138;138;138mweb-02[0m    [38;2;103;234;147mok[0m      [1mssh-ed25519[0m  SHA256:a5CeY6Lh3ZXkJOqGyuwb24kQeVjgag1gc9ujzv++nhE  other@example      from="192.0.2.0/24"  -

  3 hosts: [38;2;103;234;147m2 ok[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "comment": "osapitest@example",
      "fingerprint": "SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk",
      "hostname": "web-01",
      "status": "ok",
      "type": "ssh-ed25519"
    },
    {
      "comment": "other@example",
      "fingerprint": "SHA256:a5CeY6Lh3ZXkJOqGyuwb24kQeVjgag1gc9ujzv++nhE",
      "hostname": "web-01",
      "options": "from=\"192.0.2.0/24\"",
      "status": "ok",
      "type": "ssh-ed25519"
    }
  ]
}
```

A user outside /home with keys, read as the agent, on one host:

```ansi
$ osapi client node user sshkey list --target web-01 --name osapitest
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mTYPE         [0m[38;2;10;143;176mFINGERPRINT                                         [0m[38;2;10;143;176mCOMMENT            [0m[38;2;10;143;176mOPTIONS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh-ed25519[0m  SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk  osapitest@example           the agent does not run as root, so the default AuthorizedKeysFile, and only th…

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node user sshkey list --target _all --name osapitest
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mTYPE         [0m[38;2;10;143;176mFINGERPRINT                                         [0m[38;2;10;143;176mCOMMENT            [0m[38;2;10;143;176mOPTIONS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh-ed25519[0m  SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk  osapitest@example           the agent does not run as root, so the default AuthorizedKeysFile, and only th…
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mssh-ed25519[0m  SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk  osapitest@example           the agent does not run as root, so the default AuthorizedKeysFile, and only th…

  3 hosts: [38;2;103;234;147m2 ok[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "comment": "osapitest@example",
      "fingerprint": "SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk",
      "hostname": "web-01",
      "status": "ok",
      "type": "ssh-ed25519",
      "warnings": [
        "the agent does not run as root, so the default AuthorizedKeysFile, and only the authorized_keys files that the user can read"
      ]
    }
  ]
}
```

A user with no keys, on one host:

```ansi
$ osapi client node user sshkey list --target web-01 --name osapitest
[1;38;2;0;213;255mResults:[0m
  [38;2;138;138;138mNone.[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node user sshkey list --target _all --name osapitest
[1;38;2;0;213;255mResults:[0m

  1 host: [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": []
}
```

A host key that gohai cannot read, on one host:

```ansi
$ osapi client node user sshkey list --target web-01 --name osapitest
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mTYPE         [0m[38;2;10;143;176mFINGERPRINT                                         [0m[38;2;10;143;176mCOMMENT            [0m[38;2;10;143;176mOPTIONS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh-ed25519[0m  SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk  osapitest@example           the agent does not run as root, so the default AuthorizedKeysFile, and only th…

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node user sshkey list --target _all --name osapitest
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mTYPE         [0m[38;2;10;143;176mFINGERPRINT                                         [0m[38;2;10;143;176mCOMMENT            [0m[38;2;10;143;176mOPTIONS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mssh-ed25519[0m  SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk  osapitest@example           the agent does not run as root, so the default AuthorizedKeysFile, and only th…
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mssh-ed25519[0m  SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk  osapitest@example           the agent does not run as root, so the default AuthorizedKeysFile, and only th…

  3 hosts: [38;2;103;234;147m2 ok[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "comment": "osapitest@example",
      "fingerprint": "SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk",
      "hostname": "web-01",
      "status": "ok",
      "type": "ssh-ed25519",
      "warnings": [
        "the agent does not run as root, so the default AuthorizedKeysFile, and only the authorized_keys files that the user can read"
      ]
    }
  ]
}
```

The command fails in these cases:

| Call                               | Flags                                      | Fails with |
| ---------------------------------- | ------------------------------------------ | ---------- |
| A user that the host does not have | `--name nobody`                            | not found  |
| A name that is not a user name     | `--name 'Bad;name'`                        | name       |
| A name over 32 characters          | `--name aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa` | max        |

## Permission

It needs the `user:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--limit`      | The most items for each host; 100 when it is not set                                                                         |         |
| `--name`       | The user, such as alice (required)                                                                                           |         |
| `--no-wait`    | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `-T, --target` | Target: _all, _any, hostname, or label (group:web.dev) (required)                                                            |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../../output.md) tells how the result is printed, and what
`--json` gives.
