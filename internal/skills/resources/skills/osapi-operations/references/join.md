# Joining a host

A host joins with a join string, which a join token makes on the controller's
host. The token admits the host at once, and gives it the token's labels. A
label of the token wins over a label of `agent.labels` with the same key. The
controller counts only the labels of the token, and the labels of
`osapi client agent config update` over them. These select the hosts of a label
target, the agents that open the secrets of a job, and the hosts of the scope of
a token or a vault. Each other label of the agent is in `reported_labels` of
`osapi client agent get --json`, and the controller does not count it. The
string has the servers of `controller.join.urls`, or else `nats.server.url`,
with a comma between the hosts. For `tls://`, it carries the trust of the
controller: the CA of `controller.nats.tls.ca_file` and its `server_name`, or
the fingerprint of a certificate that no CA issued, which the agent pins.

```sh
osapi controller join token create --expires 24h --uses 50 --labels group=web --json
osapi controller join token list --json
osapi controller join token revoke --id <id>
```

On the host, as root, one command makes the agent's user, writes the config with
the join string, installs the agent and its root broker as services that start
at boot under systemd, and starts them. `--privileged` names the behaviors that
may run work as root through the broker. `--tracing host:port` sends the traces
of the agent to that OTLP endpoint, and `--tracing-tls`, `--tracing-server-name`
and `--tracing-ca-file` are the TLS of that connection. The install sets them in
the config of the agent, also in a config that the host has. `--join -` reads
the join string from standard input, so `ps` does not show it. The agent itself
never runs as root:

```sh
sudo osapi install --agent --join - --labels group=web --privileged sysctl,service --json < join.txt
sudo osapi install --agent --dry-run --json   # each step that it would change
sudo osapi uninstall --json                   # stop and remove the services
sudo osapi uninstall --purge --json           # also the config and the keys
```

A machine with no SSH, such as a cloud machine at its first boot, gets osapi and
joins with `install.sh` of the release. First read "Join a machine with no SSH"
on the docs' page
[Operate → Join hosts](https://osapi-io.github.io/osapi/sidebar/operate/join#join-a-machine-with-no-ssh).
It has the cloud-init file, who can read the join string there, and the upgrade
of such a machine.

```sh
sudo sh install.sh                                      # the latest release, with no service
sudo sh install.sh --version v0.4.0 --join join.txt     # that release, and the agent
```

Change the behaviors that the broker serves later, on the host, as root:

```sh
sudo osapi agent privileged list --json
sudo osapi agent privileged enable --name docker --json
sudo osapi agent privileged disable --name docker --json
```

`command` is the one opt-in of each command that a caller names: command exec
and command shell, which run as root, and docker exec. Enable it only on a host
where a root command is acceptable:

```sh
sudo osapi agent privileged enable --name command --json
```

On a host where SELinux is enabled, the install of the agent loads the SELinux
module of osapi, which lets systemd start the units of the broker. The module
also has the domain of the agent and a domain for the unit of each declared call
and each privileged step, such as `osapi_call_ntp_systemctl_t` and
`osapi_step_sysctl_write_t`. A call or a step that the policy refuses fails, and
`ausearch -m AVC | grep -E 'osapi_(call|step)_'` shows the refusal. Read the
module, and whether the host has it loaded:

```sh
osapi agent policy get
sudo osapi agent policy status --json
```

When the host is not in `osapi client agent list` after a minute, read the log
of the service (`journalctl --namespace osapi -u osapi-agent`). After the join,
the host keeps its keys and its NATS user in `agent.pki.key_dir`, and each start
reads them: the join string is used one time.

A host with no join string asks to be admitted, and waits as `pending`:

```sh
osapi pki key get --name agent --json                    # on the host
osapi client admission list --state pending --json
osapi client admission admit --machine-id <id> --fingerprint <fp>
```

`state_counts` of the list has the count of each state, such as
`.state_counts.pending`. The `--state` filter does not change it.

A host whose hostname a different admitted host has, online or offline, is
refused, and its join token keeps its use. The error names the host that has the
name. Give the new host a different hostname, or delete the admission of the old
host.

Remove a host with `osapi client admission revoke --machine-id <id>` (it is not
trusted) or `delete` (it goes on purpose, such as before a rebuild). The docs'
page Operate → Join hosts has the rest.
