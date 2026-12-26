# Create

Make a user and a random password for each osapi role.

It makes a user for each osapi role (setup, controller, agent and join), each
with a random password and the least permissions of its role. It writes
`osapi-nats.yaml`, the part of osapi.yaml with the users of the embedded server
and the auth of the controller and the agent, and `nats-server.conf`, the
authorization block of a NATS server that osapi does not run. Each file is mode
0600, and no password is on the command line. `--print` also prints the server's
block.

It refuses a directory that has a file of a setup that it would write, because
each agent of that setup would have to join again. `--force` replaces the files.

```bash
osapi nats auth password create [flags]
```

## Examples

```bash
osapi nats auth password create --dir /etc/osapi/nats
```

## Result

The command prints:

```ansi
$ osapi nats auth password create --dir /etc/osapi/nats
[1;38;2;0;213;255mNATS auth:[0m

[1;38;2;255;0;255mFiles (2):[0m
  [38;2;176;48;176mROLE    [0m[38;2;176;48;176mPATH[0m
  osapi   /etc/osapi/nats/osapi-nats.yaml
  server  /etc/osapi/nats/nats-server.conf

[1;38;2;255;209;0mNext (3):[0m
  [38;2;176;143;0mSTEP[0m
  load the authorization block of nats-server.conf into the config of the NATS s…
  give the controller its user, and the join its users, from nats-server.conf
  osapi nats setup, as the setup user
```

With `--json`, the command prints:

```json
{
  "files": [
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
      "step": "give the controller its user, and the join its users, from nats-server.conf"
    },
    {
      "step": "osapi nats setup, as the setup user"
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
