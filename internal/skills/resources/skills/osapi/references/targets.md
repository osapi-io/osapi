# Targets

Every `client node` command requires `--target` (`-T`). It has no default:

| Value           | Means                                        |
| --------------- | -------------------------------------------- |
| `web-01`        | that host                                    |
| `_any`          | one host: the first free host that can do it |
| `_all`          | every host                                   |
| `group:web.dev` | every host whose label matches               |

A job to `_any` runs on one host. A drained or a cordoned host does not take it,
and a host whose platform or build does not have the operation gives it to
another host. When no ready host runs the method on its platform, the controller
refuses the request with a 400 on `--target`. The error names the method and why
each host cannot run it, such as `1 agent is cordoned`. When the hosts that can
run it are busy or go away, the row is `timeout`, and
`osapi client job deadletter list` has the job.

A command against more than one host returns one result per host. Hosts that do
not answer in time come back as `timeout`, and the command still succeeds. Check
each row's `status`, not the exit code alone.

`web-01` can also be the machine ID of the host, from
`osapi client agent list --json`. A name is for one host: `node hostname update`
refuses a name that a different admitted host has, online or offline, and a
target that is more than one host. The error names the host that has the name.
When a person renamed a host to such a name by hand, rename it again with its
machine ID as the target.

`osapi client agent list --target <target> --json` lists the hosts that a job to
the target reaches, by the same rule: `group:web` lists the hosts of `group=web`
and of `group=web.dev`. A host that a person drained is in the list: it gets the
job after its undrain. A host that the Cluster reconciler cordoned for its
upgrade skips the job: the job ends with the status `skipped` and the error
`the host is cordoned for its upgrade`. Send the job again when its agent is
`Ready`. It gives a job of `_any` back to a different host. Run the list before
a change to more than one host.

A behavior of an extension, such as `acme.backup`, runs only on the hosts that
have the extension at the module version of the controller. A target with a host
that does not have it is a 400 on `--target` that names each such host and the
version that it has. `osapi client extension list --json` gives the hosts of
each version, and `osapi client agent get --hostname <host> --json` says how the
extensions of one host differ.

Start with one host. Run the change against `_all` only after it has done what
you expected on one.
