# Install

Install osapi on this host as services.

Run this as root on a Linux host with systemd. It runs the install behavior in
this process: the groups, the users, the directories, the configs and the units
of each component, then it starts them. With no flag but --url it installs NATS,
the controller and the agent, and the agent joins the controller of this host
with a join token of one use. --url is where a person reaches the controller:
its API and its UI. An https URL keeps the TLS of the controller, with a
certificate that names its host. An http URL turns TLS off. With --url, NATS
listens on each interface on port 4222, so that the agents of other hosts join
it. With no --url, it listens on loopback. With --agent it installs only the
agent, with the join string that --join - reads from standard input, so ps does
not show it. To run NATS and the controller on two hosts, run it with --nats on
the one, and then with --controller on the other, each with the same --nats-url.
--nats-auth - reads the files that the controller takes from the host of NATS,
as one JSON object. The install writes them in
/var/lib/osapi/controller/nats-auth, and the certificate of NATS as nats-ca.pem
in the key directory of the controller. osapi cluster apply runs both for you.
The install writes the content of the config of NATS and of the controller only
when the host does not have it. In the config of the agent that the host has, it
sets the labels of --labels and removes each other label. It sets the owner and
the mode of each config on each run. A second run changes only what drifted, and
restarts a component only when its unit, its config or this binary changed. To
upgrade, replace the binary and run it again. The first install trusts this
binary. When the host has an install of a different binary, this binary must be
a release whose attestation verifies, as osapi cluster apply checks a release,
or have the signature of the fleet beside it as &lt;binary&gt;.sig, which a
controller key of the host endorsed: osapi xbuild --sign writes it, and osapi
cluster apply copies it. --allow-unsigned installs a development build with
neither, and writes /etc/osapi/privileged/allow-unsigned, so the agent also
takes a later upgrade with no signature. An install with no --allow-unsigned
removes that file. --tracing is the OTLP endpoint, host:port, that NATS, the
controller and the agent send their traces to, and --tracing-tls,
--tracing-server-name and --tracing-ca-file are the TLS of that connection, as
telemetry.tracing.tls of the config of each component has them. --dry-run prints
each step that it would change, and changes nothing. With --tls-credentials, the
steps have the change of the TLS keys of each config that the host has.

```bash
osapi install [flags]
```

## Examples

```bash
osapi install --url https://ops.example.com
osapi install --agent --join - --privileged sysctl,hostname
osapi install --nats --nats-url tls://192.0.2.10:4222
osapi install --controller --url https://ops.example.com --nats-url tls://192.0.2.10:4222 --nats-auth -
osapi install --url https://ops.example.com --dry-run
osapi install --url https://ops.example.com --allow-unsigned
```

## Result

The command prints:

```ansi
$ osapi install --url https://ops.example.com
[1;38;2;0;213;255mInstall:[0m
  [38;2;10;143;176mChanged:[0m    yes
  [38;2;10;143;176mRestarted:[0m  none
  [38;2;10;143;176mUI:[0m         https://hub.example.com:8080
  [38;2;10;143;176mNext:[0m       sudo osapi controller token generate -f /etc/osapi/controller.yaml --subject admin --roles admin

[1;38;2;255;0;255mSteps (5):[0m
  [38;2;176;48;176mBEHAVIOR  [0m[38;2;176;48;176mMETHOD  [0m[38;2;176;48;176mITEM        [0m[38;2;176;48;176mCHANGED[0m
  group     [1mcreate[0m  osapi-nats  yes
  user      [1mcreate[0m  osapi-nats  yes
  service   [1mstart[0m   nats        yes
  service   [1mstart[0m   controller  yes
  service   [1mstart[0m   agent       yes

[1;38;2;255;209;0mLimits (0):[0m
  [38;2;138;138;138mNone.[0m

[1;38;2;69;174;23mMigrations (0):[0m
  [38;2;138;138;138mNone.[0m
```

With `--json`, the command prints:

```json
{
  "changed": true,
  "restarted": [],
  "steps": [
    {
      "behavior": "group",
      "method": "create",
      "item": "osapi-nats",
      "changed": true
    },
    {
      "behavior": "user",
      "method": "create",
      "item": "osapi-nats",
      "changed": true
    },
    {
      "behavior": "service",
      "method": "start",
      "item": "nats",
      "changed": true
    },
    {
      "behavior": "service",
      "method": "start",
      "item": "controller",
      "changed": true
    },
    {
      "behavior": "service",
      "method": "start",
      "item": "agent",
      "changed": true
    }
  ],
  "limits": null,
  "migrations": null,
  "ui": "https://hub.example.com:8080",
  "next": "sudo osapi controller token generate -f /etc/osapi/controller.yaml --subject admin --roles admin"
}
```

## Flags

| Flag                    | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                          | Default |
| ----------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--agent`               | Install only the agent, which joins the controller of --join                                                                                                                                                                                                                                                                                                                                                                                                         |         |
| `--allow-unsigned`      | Put this binary in place of the osapi of the host when it is not a release whose attestation verifies, and has no signature of the fleet beside it: a development build                                                                                                                                                                                                                                                                                              |         |
| `--controller`          | Install only the controller and the agent of its host, with NATS on another host                                                                                                                                                                                                                                                                                                                                                                                     |         |
| `--dry-run`             | Print each step that the install would change, and change nothing                                                                                                                                                                                                                                                                                                                                                                                                    |         |
| `--join`                | The NATS join string (nats:// or tls://) that osapi controller join token create printed, with --agent. The install refuses an osapi:// join string. Give - to read it from standard input (a secret: secret://&lt;vault&gt;/&lt;key&gt;, or - to read it from standard input)                                                                                                                                                                                       |         |
| `--labels`              | Labels of the host, as key=value, at most five, beside the labels of the join token                                                                                                                                                                                                                                                                                                                                                                                  |         |
| `--nats`                | Install only NATS, for a controller on another host                                                                                                                                                                                                                                                                                                                                                                                                                  |         |
| `--nats-auth`           | The files that the controller takes from the host of NATS, with --controller: a JSON object of each file name and its content. The names are controller.creds and the other files of nats-auth that the controller uses, and nats.crt, the certificate of NATS. Give - to read it from standard input (a secret: secret://&lt;vault&gt;/&lt;key&gt;, or - to read it from standard input)                                                                            |         |
| `--nats-url`            | Where each host reaches NATS, with --nats or --controller: the address of the host of NATS, such as tls://192.0.2.10:4222                                                                                                                                                                                                                                                                                                                                            |         |
| `--privileged`          | The behaviors that the root broker runs work for, as osapi agent privileged enable does. Empty keeps the enabled list                                                                                                                                                                                                                                                                                                                                                |         |
| `--restart`             | Restart each component, also when nothing changed                                                                                                                                                                                                                                                                                                                                                                                                                    |         |
| `--tls-credentials`     | The servers, api and nats, whose certificate and key the unit of each component loads as the credentials name.crt and name.key, with LoadCredential= in a drop-in that the host has. The install names them in the TLS of the config of NATS and of the controller, also of one that the host has, in place of a self-signed certificate. With nats on the host of the controller, the controller connects to NATS at the host of --url, which the certificate names |         |
| `--tracing`             | The OTLP endpoint, host:port, that NATS, the controller and the agent send their traces to, such as collector.example.com:4317. The install writes it in a new config of NATS and of the controller, and sets it in the config of the agent, also one that the host has                                                                                                                                                                                              |         |
| `--tracing-ca-file`     | A PEM certificate on this host to trust for the collector, besides the roots of the system: telemetry.tracing.tls.ca_file                                                                                                                                                                                                                                                                                                                                            |         |
| `--tracing-server-name` | The name to check the certificate of the collector against, when it is not the host of --tracing: telemetry.tracing.tls.server_name                                                                                                                                                                                                                                                                                                                                  |         |
| `--tracing-tls`         | Send the traces with TLS, as telemetry.tracing.tls.enabled of the config of each component                                                                                                                                                                                                                                                                                                                                                                           |         |
| `--url`                 | Where a person reaches the controller, such as https://ops.example.com: its API and its UI. Required without --agent and --nats                                                                                                                                                                                                                                                                                                                                      |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](output.md) tells how the result is printed, and what `--json` gives.
