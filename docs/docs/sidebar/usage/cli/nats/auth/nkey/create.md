# Create

Make an nkey for each osapi role.

It makes an nkey for the setup, controller and agent roles, and writes the seed
of each (`setup.nk`, `controller.nk`, `agent.nk`), `osapi-nats.yaml`, the part
of osapi.yaml with the nkeys of the embedded server and their roles
(`nkey_roles`), and `nats-server.conf`, the authorization block of a NATS server
that osapi does not run, with the least permissions of each role. Each file is
mode 0600. A join over NATS needs a password or a JWT for its bootstrap user:
use `password create` or `operator create` for it. `--print` also prints the
server's block.

It refuses a directory that has a file of a setup that it would write, because
each agent of that setup would have to join again. `--force` replaces the files.

```bash
osapi nats auth nkey create [flags]
```

## Examples

```bash
osapi nats auth nkey create --dir /etc/osapi/nats
```

## Result

The command prints:

```ansi
$ osapi nats auth nkey create --dir /etc/osapi/nats
[1;38;2;0;213;255mNATS auth:[0m

[1;38;2;255;0;255mFiles (5):[0m
  [38;2;176;48;176mROLE        [0m[38;2;176;48;176mPATH[0m
  setup       /etc/osapi/nats/setup.nk
  controller  /etc/osapi/nats/controller.nk
  agent       /etc/osapi/nats/agent.nk
  osapi       /etc/osapi/nats/osapi-nats.yaml
  server      /etc/osapi/nats/nats-server.conf

[1;38;2;255;209;0mNext (3):[0m
  [38;2;176;143;0mSTEP[0m
  load the authorization block of nats-server.conf into the config of the NATS s…
  give the controller controller.nk, as osapi-nats.yaml shows
  osapi nats setup, with setup.nk
```

With `--json`, the command prints:

```json
{
  "files": [
    {
      "role": "setup",
      "path": "/etc/osapi/nats/setup.nk"
    },
    {
      "role": "controller",
      "path": "/etc/osapi/nats/controller.nk"
    },
    {
      "role": "agent",
      "path": "/etc/osapi/nats/agent.nk"
    },
    {
      "role": "osapi",
      "path": "/etc/osapi/nats/osapi-nats.yaml"
    },
    {
      "role": "server",
      "path": "/etc/osapi/nats/nats-server.conf"
    }
  ],
  "next": [
    {
      "step": "load the authorization block of nats-server.conf into the config of the NATS server"
    },
    {
      "step": "give the controller controller.nk, as osapi-nats.yaml shows"
    },
    {
      "step": "osapi nats setup, with setup.nk"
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
