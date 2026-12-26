# Create

Make an operator, an account, and a credentials file for each osapi role.

It makes an operator, its system account, and an account for osapi with
JetStream. It writes the server's resolver file (`resolver.conf`), a credentials
file for the setup, controller and agent roles, each with the least permissions
of its role, and `osapi-nats.yaml`, the part of osapi.yaml that uses them. Each
file is mode 0600.

The controller mints its users with three scoped signing keys:
`agent-signing.nk`, whose template is the agent role's permissions,
`join-signing.nk`, the join role's, and `controller-key-signing.nk`, the
permissions of the credential for one use with which a controller on a different
host from NATS sends its key. Thus the controller cannot mint a user with more
than an agent, a join user or that credential has. Keep `operator.nk` and
`account.nk` offline: they sign the accounts and the static users.

The controller cuts the NATS user of a machine that it revokes, rejects or
deletes at once. It adds the user to the revocations of osapi's account
(`account.jwt`), signs the account again with an operator signing key
(`operator-signing.nk`), and sends it to the server as a user of the system
account (`system.creds`), which may send only that update. `--print` also prints
the resolver file.

It refuses a directory that has a file of a setup that it would write, because
each agent of that setup would have to join again. `--force` replaces the files.

```bash
osapi nats auth operator create [flags]
```

## Examples

```bash
osapi nats auth operator create --dir /etc/osapi/nats
```

## Result

The command prints:

```ansi
$ osapi nats auth operator create --dir /etc/osapi/nats
[1;38;2;0;213;255mNATS auth:[0m

[1;38;2;255;0;255mFiles (14):[0m
  [38;2;176;48;176mROLE        [0m[38;2;176;48;176mPATH[0m
  controller  /etc/osapi/nats/account.jwt
  operator    /etc/osapi/nats/account.nk
  controller  /etc/osapi/nats/account.pub
  controller  /etc/osapi/nats/agent-signing.nk
  agent       /etc/osapi/nats/agent.creds
  controller  /etc/osapi/nats/controller.creds
  controller  /etc/osapi/nats/join-signing.nk
  controller  /etc/osapi/nats/operator-signing.nk
  operator    /etc/osapi/nats/operator.nk
  osapi       /etc/osapi/nats/osapi-nats.yaml
  server      /etc/osapi/nats/resolver.conf
  setup       /etc/osapi/nats/setup.creds
  operator    /etc/osapi/nats/system-signing.nk
  controller  /etc/osapi/nats/system.creds

[1;38;2;255;209;0mNext (3):[0m
  [38;2;176;143;0mSTEP[0m
  include resolver.conf in the config of the NATS server, with max_control_line:…
  merge osapi-nats.yaml into the config of the controller, without its nats.serv…
  osapi nats setup
```

With `--json`, the command prints:

```json
{
  "files": [
    {
      "role": "controller",
      "path": "/etc/osapi/nats/account.jwt"
    },
    {
      "role": "operator",
      "path": "/etc/osapi/nats/account.nk"
    },
    {
      "role": "controller",
      "path": "/etc/osapi/nats/account.pub"
    },
    {
      "role": "controller",
      "path": "/etc/osapi/nats/agent-signing.nk"
    },
    {
      "role": "agent",
      "path": "/etc/osapi/nats/agent.creds"
    },
    {
      "role": "controller",
      "path": "/etc/osapi/nats/controller.creds"
    },
    {
      "role": "controller",
      "path": "/etc/osapi/nats/join-signing.nk"
    },
    {
      "role": "controller",
      "path": "/etc/osapi/nats/operator-signing.nk"
    },
    {
      "role": "operator",
      "path": "/etc/osapi/nats/operator.nk"
    },
    {
      "role": "osapi",
      "path": "/etc/osapi/nats/osapi-nats.yaml"
    },
    {
      "role": "server",
      "path": "/etc/osapi/nats/resolver.conf"
    },
    {
      "role": "setup",
      "path": "/etc/osapi/nats/setup.creds"
    },
    {
      "role": "operator",
      "path": "/etc/osapi/nats/system-signing.nk"
    },
    {
      "role": "controller",
      "path": "/etc/osapi/nats/system.creds"
    }
  ],
  "next": [
    {
      "step": "include resolver.conf in the config of the NATS server, with max_control_line: 32KB"
    },
    {
      "step": "merge osapi-nats.yaml into the config of the controller, without its nats.server part"
    },
    {
      "step": "osapi nats setup"
    }
  ]
}
```

## Flags

| Flag      | Description                                                                                            | Default |
| --------- | ------------------------------------------------------------------------------------------------------ | ------- |
| `--dir`   | The directory that the files go to. It is made when it is not there, and gets the mode 0700 (required) |         |
| `--force` | Replace the files of a setup that the directory has. Without it, a create refuses such a directory     |         |
| `--print` | Also print the server's part: its authorization block, or its resolver file                            |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
