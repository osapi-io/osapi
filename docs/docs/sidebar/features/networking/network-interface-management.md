# Network interface management

osapi manages the network interface configuration and the static routes of
managed hosts. On the Debian family, it configures interfaces and routes with
Netplan drop-in files. On the other families, it configures them with one
profile of NetworkManager for each interface. Thus the configuration stays after
a reboot, and it works with the network management of the host.

## How it works

Interfaces are the
[interface behavior](../../reference/behaviors/networking/interface/interface.md).
`list` and `get` read each interface through gohai on every platform:
`/sys/class/net` and `ip`. An interface has its state, MAC address, MTU and
addresses. `dhcp4` is true when a route of the interface has proto `dhcp`.
`primary` is true when the interface has the default route. `list` leaves out
the loopback.

Routes are the
[route behavior](../../reference/behaviors/networking/interface/route/route.md),
under an interface: `osapi client node interface route`. `list` reads the routes
of the main table that go out of the interface, through gohai on every platform:
`ip route`. A route has its destination, gateway, interface, family, metric,
`proto` (where it came from, such as `dhcp`, `kernel` or `static`) and scope.

`create`, `update` and `delete` write through the internal
[netconfig behavior](../../reference/behaviors/internal/netconfig/netconfig.md).
On the Debian family, each behavior writes a Netplan file of the interface's
own:

- **Interfaces**: `osapi-{name}.yaml` has the addresses, DHCP, default gateways,
  MTU, MAC and Wake-on-LAN of the named interface. `dhcp4` and `dhcp6` are
  `false` unless you give them, so the interface has only the addresses that you
  give. A gateway is a default route: Netplan deprecates `gateway4` and
  `gateway6`. A static address and a MAC address are for one host. Thus osapi
  refuses `--addresses` and `--mac-address` when the target is `_all`, or a
  label, of more than one host, and the error has the number of hosts. It counts
  a drained and a cordoned host too. `_any` is one host, and DHCP is valid for
  many.
- **Dummy interfaces**: `create` and `update` take `--type`, `ethernet` (the
  default) or `dummy`. An `ethernet` is an interface that the host has, and its
  config goes in the Netplan section that `netplan status` gives for it. A
  `dummy` goes under `dummy-devices`, and `netplan apply` makes the link. Thus
  the host does not have to have a dummy before the call. `delete` of a dummy
  removes its file, runs `netplan apply`, and then removes the link with
  `ip link delete`, because `netplan apply` does not remove it. Netplan 0.107
  added `dummy-devices`. On an older Netplan, such as the 0.106 of Debian 12,
  the call fails with an error that tells this.
- **Routes**: `osapi-{name}-routes.yaml` has the static routes of the named
  interface. Each call is one route, as `ip route add` and `ip route del` are:
  `--destination` in CIDR notation, `--via` an address of the same family, and
  an optional `--metric` from 0 to 4294967295. `create` of a route that osapi
  has, the same, changes nothing; `update` changes the gateway or the metric of
  one; `delete` drops one, and the last one removes the file. osapi refuses a
  default route: set the gateway of the interface with the interface behavior.
  It also refuses a gateway that is in no network of the interface, because the
  host adds no route through it. The error names the gateway, the interface and
  its networks. Give the interface an address in that network first. An IPv6
  link-local gateway is valid on each interface.

Each file name contains the interface name. Thus osapi refuses an interface name
that starts with `dns-` or ends with `-routes`. Such a name would make the file
of one behavior the same as the file of a different behavior. For example, the
interface file of `eth0-routes` would be the routes file of `eth0`.

osapi writes the config only under a Netplan definition that is the interface's
own. If a match defines the interface, such as the `all` definition of
cloud-init for `en*`, osapi refuses the write: Netplan applies that definition,
so the config would change each interface that the match takes, now and later.
Give the interface a definition of its own first. An interface that the host
does not have is not found: `netplan status` lists only the interfaces that
Netplan manages, so osapi reads the interfaces through gohai.

### NetworkManager

On Fedora, the RHEL family and SUSE, the three behaviors write one profile of
osapi for each interface. NetworkManager does not merge profiles, and only one
profile is active on an interface. The profile of `eth0` is `osapi-eth0`, in the
keyfile `/etc/NetworkManager/system-connections/osapi-eth0.nmconnection`, with
mode 0600. Its `autoconnect-priority` is 999, so NetworkManager selects it at
boot before each other profile of the interface. Its UUID comes from its name,
so the same parts give the same keyfile.

At the first write to an interface, osapi reads the profile that is active on
the interface with `nmcli --get-values`. This profile is the base: its type, its
IP config of each family, its MTU and its MAC address. The keyfile keeps the
base and the part of each behavior in its `[user]` group. osapi makes the
profile from the base, and then from each part over it. A part sets only its own
fields. When a part goes, its fields come from the base again. Thus a DNS write
to an interface that DHCP configures keeps DHCP. NetworkManager takes no DNS of
a family that the profile does not configure. Thus osapi refuses a DNS server of
such a family, and puts the search domains on IPv6 when IPv4 has no config.

The profile of osapi also keeps the settings of the kind of a bridge, a bond or
a VLAN: the STP and the timers of a bridge, the options of a bond, and the
parent and the ID of a VLAN. It names the parent of a VLAN by its interface,
also when the base names it by the UUID of its profile, so a profile of osapi on
the parent keeps the VLAN.

A port names its bridge or its bond by the interface, or by the UUID of a
profile. A port that names the UUID of the base leaves the bridge when the
profile of osapi replaces the base. osapi changes only its own profiles, so it
refuses such a bridge or bond. The error names the port and the fix, such as
`nmcli connection modify eth1-port connection.master br0`.

osapi refuses a base that it cannot copy: a type other than ethernet, dummy,
bridge, bond or VLAN, a port of a bond or a bridge, or 802.1X. It also refuses a
DNS or route write to an interface with no active profile. Give the interface a
config of osapi first, with `interface create`: a config part needs no base. A
dummy has no base, and NetworkManager makes its link.

After the write, the root broker runs `nmcli connection load` on the keyfile and
`nmcli connection up id osapi-eth0`. If NetworkManager refuses the keyfile,
osapi puts back the old content of the file, or removes a new file. When the
last part of an interface goes, osapi removes the keyfile and loads its path.
NetworkManager then drops the profile, removes a dummy that the profile made,
and connects the interface with its next profile.

### A change is pending until the controller confirms it

A network change can cut the host off from osapi, for example a route that takes
the path to the NATS server. Thus each interface, route and DNS write is a
pending change:

1. On the Debian family, the agent asks the unit `osapi-netplan-check@<job>` to
   check the new config. The unit runs as root: it runs
   `netplan generate --root-dir` on a copy of `/etc/netplan` that it makes under
   `/run`. If netplan refuses it, nothing changes, and the job returns the
   error. NetworkManager has no such check: step 3 loads the keyfile.
2. The agent keeps a snapshot of each file that the change touches in
   `/var/lib/osapi/agent/pending/<job>/`, and starts the unit
   `osapi-rescue@<job>`, an instance of the template that `osapi install`
   writes. The unit waits for the time of the rescue. On NetworkManager, the
   unit first makes a checkpoint of the device of the interface over D-Bus. The
   timeout of the checkpoint is the time of the rescue and 30 s more. A unit
   that starts again uses the same checkpoint.
3. The agent writes the file and runs `netplan apply`, or
   `nmcli connection load` and `nmcli connection up`. The first result of the
   job is `pending`, with the time of the rescue. If a command fails, the agent
   rolls the change back at once, and the job returns the error.
4. The controller confirms the change when it gets the pending result. The agent
   stops the unit, the record of the file becomes managed, and the job gets its
   final result, `ok`. The agent keeps the snapshot until the records are
   settled and the result is written, so a confirm that fails or comes again
   finishes. The chain of the job keeps the calls of the change and ends with
   `pending confirm (changed)`. On NetworkManager, the confirm also destroys the
   checkpoint, through the step `checkpoint-destroy` of the root broker. If the
   destroy fails, the next confirm tries again.
5. If no confirm comes before the rescue time, the unit runs
   `osapi agent rescue --wait --job <job>`. It puts each file back and runs
   `netplan apply --state` with the config that the change tried. Thus netplan
   also deletes an interface that the change added. On NetworkManager, the unit
   rolls the checkpoint back, puts each keyfile back, and loads it. If no
   checkpoint rolls back, such as after a reboot, the unit also activates the
   profile. When the agent reaches the controller again, the job fails with
   `rolled back`, and the record keeps the version that osapi managed before.
   The chain of the job ends with `pending rollback (failed)`. Nothing applies
   the change again.

The rescue comes 90 s after the change, or after `agent.pending.rescue_after`.
`--rescue-after` on a write sets the time for that change, from 15s to 10m.
`osapi client node pending list` shows each change that waits, and
`osapi client node pending get --job <job>` shows what its rescue does.
`osapi client agent list` and the Agents page show the number of changes that
wait on each host, or `unknown` when the agent cannot read them. The badge on
the page opens each change, with the time until its rescue. A file status of a
pending change is `pending`, not `drifted`. A reboot during the wait rolls each
pending change back: `osapi install` adds `osapi-rescue-boot.service`, which
runs `osapi agent rescue --all` at boot.

While a file has a pending change, a second change to it from another job does
not run. The same change again changes nothing and waits for the first change:
its result is `pending` with `changed: false`. When the controller confirms the
first change, the repeat is `completed`. When the rescue rolls the first change
back, the repeat fails with `rolled_back`. A different change fails with the job
that holds the file and the time of its rescue. Send it again after the confirm
or the rescue.

The agent starts and stops the rescue and check units through the root broker,
as declared calls of netconfig: see
[Least privilege](../../operate/secure/least-privilege.md).

### DNS delete

The DNS behavior also supports delete. On the Debian family, it removes the
interface's own `/etc/netplan/osapi-dns-<interface>.yaml` and runs
`netplan apply`. On NetworkManager, it removes the DNS part from the profile of
osapi of the interface. It returns `changed: true` if osapi had the DNS config.

## Safety features

- **Validation by the network program.** On the Debian family, all writes run
  `netplan generate` on a copy of the config before they change the host. On
  NetworkManager, `nmcli connection load` reads the keyfile, and osapi puts the
  old keyfile back if NetworkManager refuses it. In each case the config on the
  host does not change, and the job returns an error.
- **A pending change and its rescue.** A change that cuts the host off from
  osapi rolls back on the host by itself, and its job fails.
- **Protection of the default route.** The route behavior does not write a
  default route (`0.0.0.0/0` or `::/0`). Thus a wrong route does not cut the
  host off.
- **The osapi prefix.** osapi manages only files with the `osapi-` prefix. It
  does not touch system files from installers or other tools.
- **SHA idempotency.** `update` calculates the SHA of the new content and
  compares it with the SHA of the file on disk. Only when they are the same does
  it skip the write and return `changed: false`. A configuration that somebody
  changed by hand is different from the content that osapi writes. Thus osapi
  puts it back, and does not report it as unchanged.
- **Atomic writes.** The agent writes the configuration to a temporary file next
  to the target, and renames it over the target. Thus `netplan generate` never
  reads a file that is only partly written.

## Permissions and platforms

The generated page of each behavior gives the permission, the platforms and the
route of each method: [dns](../../reference/behaviors/networking/dns/dns.md),
[interface](../../reference/behaviors/networking/interface/interface.md),
[route](../../reference/behaviors/networking/interface/route/route.md). The
pages come from the definitions, so they stay true when a method changes, and
this page does not copy them.
[Authentication](../../operate/secure/authentication.md) tells which permissions
each role has.

## CLI usage

```bash
# List all interfaces
osapi client node interface list --target web-01

# Get a specific interface
osapi client node interface get \
  --target web-01 --name eth0

# Create a static interface config
osapi client node interface create \
  --target web-01 --name eth1 \
  --addresses 192.0.2.100/24 \
  --gateway4 192.0.2.1

# Create an interface with DHCP
osapi client node interface create \
  --target web-01 --name eth1 --dhcp4

# Update an interface (replace config)
osapi client node interface update \
  --target web-01 --name eth1 \
  --addresses 192.0.2.200/24 \
  --gateway4 192.0.2.1 \
  --mtu 9000

# Delete an interface config
osapi client node interface delete \
  --target web-01 --name eth1

# Create a dummy interface with a static address, and delete it
osapi client node interface create \
  --target web-01 --name osapi0 --type dummy \
  --addresses 198.51.100.5/24
osapi client node interface delete \
  --target web-01 --name osapi0

# List the routes of an interface
osapi client node interface route list --target web-01 --name eth0

# Add static routes, one a call
osapi client node interface route create --target web-01 --name eth1 \
  --destination 203.0.113.0/24 --via 192.0.2.1
osapi client node interface route create --target web-01 --name eth1 \
  --destination 198.51.100.0/24 --via 192.0.2.1 --metric 100

# Change the metric of a route
osapi client node interface route update --target web-01 --name eth1 \
  --destination 203.0.113.0/24 --via 192.0.2.1 --metric 50

# Drop a route
osapi client node interface route delete --target web-01 --name eth1 \
  --destination 203.0.113.0/24

# Delete DNS config for an interface
osapi client node dns delete \
  --target web-01 --interface-name eth0

# Broadcast interface create to all hosts
osapi client node interface create \
  --target _all --name eth1 --dhcp4
```

All commands accept `--json` to give the raw JSON output.

## Broadcast support

All interface and route operations accept broadcast targets. Use `--target _all`
to manage the network configuration on all registered agents. Use a label
selector, for example `--target group:web`, to target a part of the fleet.

Responses always include per-host results:

```
  Job ID: 550e8400-e29b-41d4-a716-446655440000

  HOSTNAME  NAME    CHANGED
  web-01    eth0    true
  web-02    eth0    true
```

Skipped and failed hosts appear with their error in the output.

## Container behavior

Interface and route writes return `status: skipped` inside containers. List and
get read the container's own interfaces and routes. Netplan and NetworkManager
require direct host access, and a standard container does not have them.

## Related

- [CLI Reference](../../usage/cli/client/node/interface/interface.mdx):
  interface commands
- [CLI Reference](../../usage/cli/client/node/interface/route/route.mdx): route
  commands
- [SDK Reference](../../sdk/networking/interface.md): Interface service
- [SDK Reference](../../sdk/networking/interface_route.md): InterfaceRoute
  service
- [Network Management](network-management.md): DNS and ping
- [Platform Detection](../../sdk/library/platform-detection.md): OS family
  detection
- [Configuration](../../operate/plan.md#the-config-file): full configuration
  reference
