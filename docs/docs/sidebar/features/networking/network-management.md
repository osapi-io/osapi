# Network management

osapi can query and update the network configuration of managed hosts. Network
operations use the [job system](../platform/job-system.md). Thus the API server
needs no privileges, and the agents make the changes.

## What it manages

| Resource  | Operations           | Description                                   |
| --------- | -------------------- | --------------------------------------------- |
| DNS       | Read, Update, Delete | Nameservers and search domains per interface  |
| Ping      | Action               | ICMP connectivity check to a target host      |
| Interface | Full CRUD            | Each interface, and osapi's Netplan config    |
| Route     | Full CRUD            | The static routes of an interface, one a call |

For interface and route management details, see
[Network Interface Management](network-interface-management.md).

## How it works

**DNS.** DNS is the
[dns behavior](../../reference/behaviors/networking/dns/dns.md). A query reads
the servers and the search domains of an interface through gohai on every
platform: `resolvectl` on Linux, `nmcli` on a host with NetworkManager and no
systemd-resolved, `resolv.conf` on a host that has no resolvers per interface,
such as a container. An update writes a Netplan file of the interface's own,
`/etc/netplan/osapi-dns-<interface>.yaml`, on the Debian family. It validates
the file with `netplan generate` on a copy of the config, and applies it as a
pending change that the controller confirms
([pending changes](network-interface-management.md#a-change-is-pending-until-the-controller-confirms-it)).
On the other families, an update writes the servers and the search domains in
the profile of osapi of the interface in NetworkManager, and loads and activates
it as a pending change too. Thus DNS changes stay after a reboot, and the
resolvers of each interface are separate. An update or a delete reports skipped
in a container.

The `--interface-name` parameter accepts
[fact references](../node/system-facts.md). Use `@fact.interface.primary` to
target the default route interface automatically. Use `--override-dhcp` to
disable the DNS servers from DHCP, so that the host uses only the configured
servers. Without it, the host uses the DHCP DNS servers and the configured
servers together (the default of Netplan and of NetworkManager).

:::note IPv6 Router Advertisement DNS

`--override-dhcp` disables DNS from DHCPv4 and DHCPv6. It does **not** disable
DNS from IPv6 Router Advertisements (RA/SLAAC). If you disable RA, the host
loses IPv6: its default route, its global addresses and its prefix information.
Thus DNS servers from IPv6 RA can still show in the `resolvectl` output, with
the configured servers.

:::

**Ping.** Ping is the `ping` action of the
[connectivity behavior](../../reference/behaviors/networking/connectivity/connectivity.md),
`osapi client node connectivity ping --address <ip>`. The agent sends three ICMP
echo requests, and reports what came back: the packets sent and received, the
loss, and the round-trip times. A host that does not answer is 100% loss, not an
error. Ping changes nothing on the host, so it reports `changed: false`.

The agent sends the requests itself, on an ICMP datagram socket, with no root
and no `ping` program. On Linux, the group of the agent must be in
`net.ipv4.ping_group_range`. `osapi install` widens the range to hold the group
when it does not.
[Least privilege](../../operate/secure/least-privilege.md#ping) tells more.

The agent sends each request when the reply to the last one comes back, or after
two seconds with no reply. A reply that does not come back in two seconds is
loss, in the `LOSS` column. It is not a failure of the ping. A host that does
not answer takes about six seconds. When the job ends, for example because it is
cancelled, the ping stops.

If each ping from a host times out, but other traffic from that host works,
something between the host and the target drops ICMP. An example is a VM behind
the NAT of a Mac with the stealth mode of the macOS firewall on: the Mac drops
the replies to the pings of the VM.

Refer to the CLI reference of
[connectivity](../../usage/cli/client/node/connectivity/connectivity.mdx) for
usage and examples, or the
[API Reference](/gen/api/connectivity-api-connectivity-operations) for the REST
endpoints.

## Configuration

Network management uses the general job system. It needs no configuration of its
own. Refer to [Configuration](../../operate/plan.md#the-config-file) for NATS,
agent, and authentication settings.

## Permissions and platforms

The generated page of each behavior gives the permission, the platforms and the
route of each method: [dns](../../reference/behaviors/networking/dns/dns.md),
[interface](../../reference/behaviors/networking/interface/interface.md),
[route](../../reference/behaviors/networking/interface/route/route.md) and
[connectivity](../../reference/behaviors/networking/connectivity/connectivity.md).
The pages come from the definitions, so they stay true when a method changes,
and this page does not copy them.
[Authentication](../../operate/secure/authentication.md) tells which permissions
each role has.

## Related

- CLI reference: [dns](../../usage/cli/client/node/dns/dns.mdx) and
  [connectivity](../../usage/cli/client/node/connectivity/connectivity.mdx)
  commands
- [System Facts](../node/system-facts.md): available `@fact.*` references
- API Reference: [DNS](/gen/api/dns-api-dns-operations),
  [interfaces](/gen/api/interface-api-interface-operations),
  [routes](/gen/api/route-api-route-operations) and
  [connectivity](/gen/api/connectivity-api-connectivity-operations)
- [Job System](../platform/job-system.md): how async job processing works
- [Architecture](../../architecture/architecture.md): system design overview
