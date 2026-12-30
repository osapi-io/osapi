// Copyright (c) 2026 John Dewey

// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:

// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.

// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

// Package cluster is osapi cluster apply, validate, status and reset, which
// install osapi on the hosts of a cluster file over SSH, check the file, show
// the state of the hosts, and remove osapi.
package cluster

import (
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Group is the cluster group's definition: osapi cluster apply, validate,
// status and reset.
var Group = command.Register(command.Define(
	"cluster", "Install osapi on the hosts of a cluster file over SSH, and show their state",
	command.Uses[Deps](),
	command.Method[ApplyInput, ApplyOutput]("apply").
		Short("Install or update osapi on each host of a cluster file").
		Long("Run this on your computer. It reads the cluster file and checks it. With\n"+
			"no --file, the file is osapi-cluster.yaml in the directory of the osapi\n"+
			"config file, and that config file does not need to exist yet. A cluster\n"+
			"file with no url gets https://<address>:8080, with the address of the\n"+
			"host of the controller. It connects to each host over SSH as the user\n"+
			"of the file, with its key\n"+
			"and then the keys of the SSH agent at SSH_AUTH_SOCK. With no key in\n"+
			"the file, it uses only the SSH agent. A key with a passphrase needs\n"+
			"the SSH agent. With ssh.jump, it goes through that jump host to each\n"+
			"host, as ProxyJump of OpenSSH does. The key of each host, and of the\n"+
			"jump host, must be in ~/.ssh/known_hosts, and the user needs sudo with\n"+
			"no password. It copies osapi of this build to a host whose binary does\n"+
			"not have its SHA-256: this binary, or for a host of another OS or CPU\n"+
			"the path of binaries in the file, or else the binary of the release of\n"+
			"this build. A binary with extensions, which osapi xbuild built, has no\n"+
			"release: the run refuses a platform with no path in binaries, and\n"+
			"downloads nothing. It verifies the checksums.txt of the release, and each\n"+
			"binary that it downloads, with attestations.jsonl of the release: the\n"+
			"release workflow of osapi signed them for the tag of this build. When\n"+
			"one does not pass, the run stops before it copies the binary, and the\n"+
			"error has the file and the reason. A download needs GitHub, and\n"+
			"tuf-repo-cdn.sigstore.dev for the public keys of Sigstore. The run does\n"+
			"not verify this binary or a path of binaries. When the controller of\n"+
			"the config of the CLI answers, the run asks it to sign each binary\n"+
			"before the copy, and copies the signature beside it as\n"+
			"/usr/local/bin/osapi.sig, also on a host that has the binary, which\n"+
			"osapi install on a host that has osapi checks. When that controller\n"+
			"does not answer, the run refuses a build for a host that has osapi,\n"+
			"before the copy. The first run has no controller: the first install\n"+
			"trusts the binary, and the run signs it after the controller starts.\n"+
			"--allow-unsigned installs a development build: the run signs nothing,\n"+
			"each install gets --allow-unsigned, and the spec lets the agents take\n"+
			"the binary with no signature. The output has the source\n"+
			"of the binary of each platform, whether the run verified it, and the\n"+
			"build key that signed it. A host\n"+
			"whose binary has the SHA-256 of checksums.txt needs no download of it,\n"+
			"and a run downloads the binary of each platform once. Then it runs osapi\n"+
			"install --url on the host of NATS and the controller, and makes an admin\n"+
			"token. A second run keeps the token of osapi.yaml in the directory of\n"+
			"the cluster file, when it is an admin token for the URL that lives for\n"+
			"30 days more, and the controller accepts it. A new\n"+
			"build restarts NATS, which signs the permissions of its roles again, so\n"+
			"a new subject or bucket is not refused. The two roles can also be on two\n"+
			"hosts. It then runs osapi install --nats on the one, copies the\n"+
			"credentials and the certificate that NATS made to the other on the\n"+
			"standard input of the session, runs osapi install --controller there,\n"+
			"and copies the public key of the controller to the host of NATS. Each\n"+
			"host must reach port 4222 of the host of NATS, at its address in the\n"+
			"file. Neither role moves to a different host later: the run refuses it\n"+
			"before it changes a host, and so it refuses a new address of a NATS that\n"+
			"has a host of its own. It also refuses a host with a key file of an\n"+
			"osapi from before the hybrid keys, such as controller.key, because this\n"+
			"build does not read it. Such a cluster needs a new install: run osapi\n"+
			"cluster reset with the file, then osapi cluster apply. On each other host it\n"+
			"runs osapi install --agent with a join token of one use, with the\n"+
			"labels of the host, which goes on the standard input of the session,\n"+
			"never in a file or an argument. Each\n"+
			"install gets the privileged behaviors of its host, and\n"+
			"the tracing of the file, with its TLS. With tls in the file, it first\n"+
			"writes osapi-cluster.conf, a drop-in of the unit of NATS and of the\n"+
			"controller, which loads the cert_file and the key_file of tls.nats and\n"+
			"tls.api on that host as credentials, and the install gets\n"+
			"--tls-credentials, which names them in the TLS of each config. The\n"+
			"controller loads those of NATS when NATS is on its host, and connects to\n"+
			"NATS at the host of the url, which the certificate names. A unit that\n"+
			"runs starts again after the install when a file of tls differs from the\n"+
			"copy that the unit loaded, such as a renewed certificate. tls.api\n"+
			"needs an https url. On a host that has the config of\n"+
			"an agent, it runs the install again with no join token. Thus a second\n"+
			"run gives each host the build of this run and the labels of the file,\n"+
			"and the install restarts each component whose binary or config\n"+
			"changed. Such a host is updated in the output, or unchanged when the\n"+
			"run changed nothing on it: its build, its configs, its units, its\n"+
			"drop-ins and its labels had the values of the run. A spec that is the\n"+
			"one of the controller gets no new revision, and the output has the\n"+
			"revision of the controller. After the spec, it reads the config that\n"+
			"the controller keeps for the agent of each such host, and sets the\n"+
			"labels of the file there when they differ: the agent applies them at\n"+
			"once, with no restart. A label that a person set with osapi client\n"+
			"agent config update stays, and a label that only the earlier spec had\n"+
			"goes away. The config file of an agent gets no labels. Each\n"+
			"host names its agent with hostname: two hosts with one name stop the\n"+
			"run, and so does an agent that has neither the name nor an address of\n"+
			"its host. For an\n"+
			"https URL, it trusts only the certificate whose fingerprint the host\n"+
			"of the controller reports, so a self-signed one works. Then it\n"+
			"enables install on each host, with osapi agent privileged enable, at\n"+
			"each run. The Cluster reconciler upgrades and fixes a host through its\n"+
			"agent with install update. The broker runs that work only when the\n"+
			"enabled list names install. install is root equivalent. It writes the\n"+
			"units, the configs and the binaries of the services that root starts.\n"+
			"It also loads the SELinux module and the AppArmor profile. Thus each\n"+
			"host of a cluster has one root-equivalent behavior enabled, also when\n"+
			"the cluster file gives it no privileged list. The privileged list of a\n"+
			"host names what its agent can do as root beyond that. Then it reads\n"+
			"the machine ID of the agent with osapi pki key get. It removes from\n"+
			"the object store each binary of the name osapi-<version>-<os>-<arch>\n"+
			"that the Cluster spec on the controller does not name and that the run\n"+
			"does not upload, because no host moves to it. A file with another name\n"+
			"stays. The output names each binary that it removed. It uploads\n"+
			"the binary of each platform to the object store as\n"+
			"osapi-<version>-<os>-<arch>, and asks the controller to sign it with\n"+
			"the build key of the fleet: a release with its version, after its\n"+
			"attestation passed, and a build of osapi xbuild with the module of each\n"+
			"extension and the powers that each declares. The admin token has\n"+
			"build:sign. The controller signs a build only when an admin approved each\n"+
			"module at its version with its go.sum hash. A module with no decision\n"+
			"stops the run with the ID of its request: approve it with osapi client\n"+
			"extension approval approve --id <id>, then run apply again. Then it writes the Cluster spec to the\n"+
			"controller with the admin token. The spec has the tracing and the\n"+
			"config of the file in the config of each component, each value as the\n"+
			"type of its key, and the config of each host in its line. A key of the\n"+
			"config of a host replaces the same key of the file for that host. The\n"+
			"install does not set the keys of config: the Cluster reconciler writes\n"+
			"them at the first reconcile of each host.\n"+
			"At the end it writes osapi.yaml in the directory of the cluster file,\n"+
			"with mode 0600. The file has the URL, the fingerprint of the\n"+
			"certificate and the admin token, and keeps each other key and comment\n"+
			"that it had. Give it to osapi with -f. A run that cannot write the file\n"+
			"stops before it connects to a host. So does a run whose file would be\n"+
			"the config of an agent of this computer. When the run itself installs\n"+
			"that agent, the config of the agent stays, and only the output has the\n"+
			"token. It prints the URL, the admin token, the revision of the spec and\n"+
			"the path of that file.\n"+
			"A host with remove: true leaves the cluster. The run opens no\n"+
			"connection to it: the Cluster reconciler removes osapi from it, with\n"+
			"its configs and its state, and deletes its admission record. A host\n"+
			"that is off waits until it answers. The machine ID of the host comes\n"+
			"from machine_id of its line, from the Cluster spec, or from the agent\n"+
			"with its name or address. With none, the run stops. Delete the line\n"+
			"when osapi client reconciler get --name cluster shows the note removed.\n"+
			"To add the host again, delete remove and machine_id from its line. A\n"+
			"line that goes with no remove changes nothing on the host: the run\n"+
			"names each such host that the controller still admits, with the line\n"+
			"that removes it.\n"+
			"A rollout block stages the change in batches. The plan has each host\n"+
			"with only the role agent and no remove, in the order of the file, and\n"+
			"the spec keeps it: each item of batches makes a batch of its size, a\n"+
			"count of hosts or a percent of the plan, rounded up, and the last item\n"+
			"repeats until each host has a batch. A host of the plan that has an\n"+
			"agent gets no build and no install over SSH: it is planned in the\n"+
			"output, and the Cluster reconciler updates it in its batch. A new host\n"+
			"gets the install over SSH, and the hosts of NATS and the controller are\n"+
			"updated first, as with no rollout. A batch starts when each host of the\n"+
			"batch before it is done, failed or held, and each of its gates is open:\n"+
			"an approval gate waits for osapi client cluster rollout approve. More\n"+
			"failed hosts than max_failures stop the rollout. A host whose agent is\n"+
			"not in the registry a minute after its batch starts is held, not\n"+
			"failed. osapi client cluster rollout resume retries the failed and the\n"+
			"held hosts.\n"+
			"The run then waits until the Cluster reconciler is done with the new\n"+
			"revision of the spec on each host that stays. It ends with exit code 1\n"+
			"when no other host is done in 5 minutes, when the reconciler ended the\n"+
			"work on each host that is left, or when the reconciler is paused. It\n"+
			"still prints its output, with the reason of each late host in error,\n"+
			"and it wrote osapi.yaml before the wait. Fix the cause that the error\n"+
			"names. The reconciler tries a host with an error again by itself, and\n"+
			"osapi client reconciler run --name cluster tries each host now. osapi\n"+
			"client reconciler get --name cluster shows the result of each host.\n"+
			"For a host with no admitted agent, start its agent or run apply again.\n"+
			"With --wait, it then reads the list of the agents until the agent of\n"+
			"each host that stays is Ready. The reconciler is done with a host whose\n"+
			"agent its update restarts only when the new process of the agent runs,\n"+
			"so the old process does not end the wait. After --wait-timeout, 5m by\n"+
			"default, it ends with exit code 1, and each host whose agent is not\n"+
			"Ready has the reason in error: the state of its agent, or that the list\n"+
			"has no agent with its machine ID.\n"+
			"While it runs, it shows each phase: check, connect, install, spec,\n"+
			"wait and, with --wait, ready. On a terminal the view updates in place,\n"+
			"with the count of the hosts in each state, the batch and the gate of a\n"+
			"rollout, and each host that failed, is held or is late. Off a\n"+
			"terminal, or with NO_COLOR, it prints one line for each event. With\n"+
			"--json it prints one JSON object for each event, then the result. The\n"+
			"output counts the hosts in each state, and lists only the hosts that\n"+
			"need attention. Each host is in hosts of --json.\n"+
			"The run keeps its audit entry, cluster.apply with the user of this\n"+
			"computer, its name, the version, the hosts and the result, in\n"+
			"osapi-cluster.audit beside the osapi config file. It gives the entry to\n"+
			"the controller at the end, or the next run that reaches the controller\n"+
			"gives it.").
		Example("--file osapi-cluster.yaml", "With no --file, it reads osapi-cluster.yaml in the "+
			"directory of the osapi config file").
		Prints(sampleApply).
		Example("--file osapi-cluster.yaml", "A second run of the same file and build changes "+
			"no host, and writes no new revision").
		Prints(sampleSame).
		Example("--file osapi-cluster.yaml", "A host with remove: true is leaving. A host whose "+
			"line is gone keeps osapi, and the run names it").
		Prints(sampleDrop).
		Example("--file osapi-cluster.yaml", "A late host has the reason in error, and the exit "+
			"code is 1").
		Prints(sampleLate).
		Example("--file osapi-cluster.yaml --wait --wait-timeout 10m", "It returns when each "+
			"agent is Ready, or exits 1 with each agent that is not").
		Prints(sampleNotReady).
		Example("--file osapi-cluster.yaml", "A run of a new build removes each binary that the "+
			"Cluster spec does not name").
		Prints(sampleUpgrade).
		Example("--file osapi-cluster.yaml --allow-unsigned", "A development build, which no "+
			"key of the fleet signs").
		Fails("a --wait-timeout that is not a duration", ApplyInput{WaitTimeout: "soon"}).
		Fails("a --wait-timeout of no time", ApplyInput{WaitTimeout: "0s"}).
		Audits(string(types.LocalActionClusterApply)).
		NoCheck("it connects over SSH to the hosts of a cluster file, which the integration "+
			"suite does not have").
		Handle(Apply),
	command.Method[ValidateInput, ValidateOutput]("validate").
		Short("Check a cluster file before osapi cluster apply runs it").
		Long("Run this on your computer. It reads the cluster file and checks it with\n"+
			"each rule that apply checks before it connects to a host, and changes\n"+
			"nothing. For each host that stays and each of its components, it builds the\n"+
			"config that the Cluster reconciler gives the host: the defaults, then the\n"+
			"config of the file with the keys of tracing and of tls.api, then the config\n"+
			"of the host. Then it checks each key, and runs the rules of osapi config\n"+
			"validate on the config. The rule file is of the file on the host, so the\n"+
			"install on the host checks it. The command exits 1 when the file is not\n"+
			"valid, and lists each problem with its host, its component, its rule, its\n"+
			"key and its message, then the fix of each rule. Each problem in `--json`\n"+
			"has `host`, `component`, `rule`, `key` (when the problem is about one\n"+
			"key), `message` and `fix`. With no --file, the file is osapi-cluster.yaml\n"+
			"in the directory of the osapi config file.\n\nThe rules:\n\n"+clusterspec.Checks.Help()).
		Example("--file osapi-cluster.yaml").
		Prints(sampleValid).
		Example("--file osapi-cluster.yaml --json", "A file whose config of a host breaks two rules "+
			"exits 1.").
		Prints(sampleInvalid).
		Handle(Validate),
	command.Method[StatusInput, StatusOutput]("status").
		Short("Show the state of each host of the Cluster spec, and its rollout").
		Long("Run this on your computer. It reads the Cluster spec from the controller of\n"+
			"the config of the CLI, as osapi client does. It prints the count of the\n"+
			"hosts of the spec in each state at its revision: done, waiting, running,\n"+
			"late, failed or held. It lists only the hosts that need attention, with\n"+
			"the reason. Each host is in hosts of --json. For a spec with a plan, it\n"+
			"also prints the rollout: its state, the gate that waits for an admin, the\n"+
			"failures, and the command that the rollout waits for.\n\n"+
			"With --watch, it shows the live view of osapi cluster apply until each\n"+
			"host is done, or the rollout is done or stopped. Use it to see a rollout\n"+
			"again after apply ended, such as at a gate that waits for an approval:\n"+
			"the view continues when an admin approves the gate. On a terminal the\n"+
			"view updates in place. Off a terminal, or with NO_COLOR, it prints one\n"+
			"line for each event. With --json it prints one JSON object for each\n"+
			"event, then the result. It exits 1 when the rollout stopped, or when the\n"+
			"Cluster reconciler cannot get a late host done: each late host is ended\n"+
			"at the revision, or the reconciler is paused.\n\n"+
			"It changes nothing. Each read has the audit entry of its request on the\n"+
			"controller.").
		Example("", "The state of each host once").
		Prints(sampleStatus).
		Example("--watch", "The live view, which a gate that waits for an admin does not end").
		Prints(sampleStatusRollout).
		Handle(Status),
	command.Method[ResetInput, ResetOutput]("reset").
		Short("Remove osapi from each host of a cluster file").
		Long("Run this on your computer, with the cluster file of osapi cluster\n"+
			"apply. It connects to each host over SSH, as apply does, and runs\n"+
			"osapi uninstall --purge: the agents first, then the host of the\n"+
			"controller, and that of NATS last. Each host is then new to osapi: its\n"+
			"units, its configs and /var/lib/osapi are gone, but not its users and\n"+
			"its groups. It also removes the drop-ins that apply wrote.\n"+
			"It needs no controller. A host with no osapi is skipped. A host with\n"+
			"remove: true that does not answer is unreachable, with the error, and\n"+
			"the run continues. To join an\n"+
			"agent of the host to a different controller again, delete its\n"+
			"admission there.\n"+
			"Before it removes a host, it gives the audit entry cluster.reset to the\n"+
			"controller of osapi.yaml beside the cluster file, when it answers. Else\n"+
			"the entry stays in osapi-cluster.audit beside the osapi config file.\n"+
			"When the reset of a host fails, it gives a second cluster.reset, with\n"+
			"the code 500 and the error, in the same way.").
		Example("--file osapi-cluster.yaml").
		Prints(sampleReset).
		Fails("no cluster file", ResetInput{}).
		Audits(string(types.LocalActionClusterReset)).
		NoCheck("it connects over SSH to the hosts of a cluster file, which the integration "+
			"suite does not have").
		Handle(Reset),
))
