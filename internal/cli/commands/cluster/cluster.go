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
		Long("Run this on your computer. It installs or updates osapi on each host of the\n"+
			"cluster file over SSH, writes the Cluster spec to the controller, and waits\n"+
			"until the Cluster reconciler gives each host its config. With no --file, the\n"+
			"file is osapi-cluster.yaml in the directory of the osapi config file, which\n"+
			"does not need to exist yet. A second run of the same file and build changes\n"+
			"nothing.\n\n"+
			"The steps:\n\n"+
			"- check: It checks the file with the rules of osapi cluster validate. A file\n"+
			"with no url gets https://<address>:8080 of the host of the controller. The run\n"+
			"stops when it cannot write osapi.yaml beside the file, or when that is the\n"+
			"config of an agent of this computer.\n"+
			"- connect: It connects to each host over SSH as the user of the file, with\n"+
			"its key, then the keys of the SSH agent at SSH_AUTH_SOCK, through ssh.jump when\n"+
			"the file has it. A key with a passphrase needs the SSH agent. The user needs\n"+
			"sudo with no password.\n"+
			"- install: It copies this build to each host whose binary has a different\n"+
			"SHA-256. A host of another OS or CPU gets its path in binaries, or the binary\n"+
			"of the release of this build. It runs osapi install --url on the host of NATS\n"+
			"and the controller, and makes an admin token. It keeps the admin token of\n"+
			"osapi.yaml when it lives for 30 days more and the controller accepts it. It\n"+
			"runs osapi install --agent\n"+
			"on each other host, with a join token of one use on the standard input. A host\n"+
			"that has an agent gets the install again with no join token. Each install gets\n"+
			"the privileged behaviors of its host, and the tracing and the tls of the file.\n"+
			"NATS and the controller can be on two hosts, but neither role moves to another\n"+
			"host.\n"+
			"- spec: It uploads the binary of each platform, and writes the Cluster spec.\n"+
			"It sets the labels of the file in the config of each agent: a label that a\n"+
			"person set with osapi client agent config update stays. Two hosts whose agents\n"+
			"have one hostname stop the run. Then it writes osapi.yaml beside the file,\n"+
			"with mode 0600: the URL, the fingerprint of the certificate and the admin\n"+
			"token. Give it to osapi with -f.\n"+
			"- wait: It waits until the Cluster reconciler is done with the revision of the\n"+
			"spec on each host that stays.\n"+
			"- ready: With --wait, it waits until the agent of each host is Ready.\n\n"+
			"Safety:\n\n"+
			"- Verification: The key of each host must be in ~/.ssh/known_hosts. A binary\n"+
			"of a release must have the SHA-256 of checksums.txt and the attestation of the\n"+
			"release workflow of osapi, else the run stops before the copy. The run does not\n"+
			"verify this binary or a path of binaries. For an https url, it trusts only the\n"+
			"certificate whose fingerprint the host of the controller reports.\n"+
			"- Signatures: The controller of the config of the CLI signs each binary before\n"+
			"the copy, as /usr/local/bin/osapi.sig. When it does not answer, the run refuses\n"+
			"a build for a host that has osapi. A build with extensions needs an approval of\n"+
			"each module: osapi client extension approval approve --id <id>.\n"+
			"--allow-unsigned installs a development build with no signature.\n"+
			"- The first install: The first run has no controller, so the first install\n"+
			"trusts the binary. The run signs it after the controller starts. Before it\n"+
			"writes the spec, it copies the signature to each host that does not have it.\n"+
			"It also copies it to each host of the plan of a rollout.\n"+
			"- Root: Each run enables install, which is root equivalent, on each host. The\n"+
			"Cluster reconciler upgrades and fixes each host through it.\n\n"+
			"A host with remove: true leaves the cluster: the run does not connect to it,\n"+
			"and the reconciler removes osapi from it. A line that goes with no remove\n"+
			"changes nothing on its host, and the output names each such host. A rollout\n"+
			"block changes the hosts with only the role agent in batches, and the\n"+
			"reconciler updates each one in its batch. Approve a gate with osapi client\n"+
			"cluster rollout approve.\n\n"+
			"While it runs, it shows each phase. On a terminal the view updates in place,\n"+
			"with the count of the hosts in each state, the batch and the gate of a rollout,\n"+
			"and each host that failed, is held or is late. Off a terminal, or with\n"+
			"NO_COLOR, it prints one line for each event. With --json it prints one JSON\n"+
			"object for each event, then the result. osapi cluster status --watch shows the\n"+
			"view again. The output counts the hosts in each state, and lists each host\n"+
			"that needs attention, with the reason. Each host is in hosts of --json.\n\n"+
			"The run exits 1 when a host is late after 5 minutes with no progress, when the\n"+
			"reconciler is paused or ended the work on each late host, when the rollout\n"+
			"stopped, or when an agent is not Ready after --wait-timeout. Fix the cause that\n"+
			"the error names. The run keeps its audit entry, cluster.apply, in\n"+
			"osapi-cluster.audit beside the cluster file, and gives it to the\n"+
			"controller at the end, with the entry install.migrate of each migration\n"+
			"that the install of a host with no controller ran. The install of the host\n"+
			"of the controller writes the entry of each of its migrations.\n\n"+
			"With --dry-run it changes no host. It writes a copy of this build, which only\n"+
			"root can write, to /run/osapi-plan on each host, after the check of a build\n"+
			"that apply does, and runs its install --dry-run. Then it removes the copy.\n"+
			"Each host has the steps that the install would change, and the state of\n"+
			"each migration of this build, with what each pending one changes.").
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
		Example("--file osapi-cluster.yaml --dry-run --json", "What the upgrade to this build "+
			"changes on each host, from the plan of a copy of this build").
		Fails("a --wait-timeout that is not a duration", ApplyInput{WaitTimeout: "soon", Interval: "2s"}).
		Fails("a --wait-timeout of no time", ApplyInput{WaitTimeout: "0s", Interval: "2s"}).
		Fails("an --interval that is not a duration", ApplyInput{WaitTimeout: "5m", Interval: "often"}).
		Fails("an --interval of no time", ApplyInput{WaitTimeout: "5m", Interval: "0s"}).
		Audits(string(types.LocalActionClusterApply), string(types.LocalActionInstallMigrate)).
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
		Fails("an --interval that is not a duration", StatusInput{Interval: "often"}).
		Fails("an --interval of no time", StatusInput{Interval: "0s"}).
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
			"the entry stays in osapi-cluster.audit beside the cluster file.\n"+
			"When the reset of a host fails, it gives a second cluster.reset, with\n"+
			"the code 500 and the error, in the same way.\n"+
			"It needs --yes: no command puts back the audit log, the keys, the\n"+
			"admissions and the Cluster spec that it removes.").
		Example("--file osapi-cluster.yaml --yes").
		Prints(sampleReset).
		Fails("no cluster file", ResetInput{Yes: true}).
		Fails("no --yes", ResetInput{File: defaultFile}).
		Audits(string(types.LocalActionClusterReset)).
		NoCheck("it connects over SSH to the hosts of a cluster file, which the integration "+
			"suite does not have").
		Handle(Reset),
	command.SubDoc("migration",
		"Deprecated: osapi client cluster migration reads the migrations. v0.6.0 removes these"),
	command.Method[MigrationStatusInput, MigrationStatusOutput]("status").
		Sub("migration").
		Short("Deprecated: run osapi client cluster migration list, which this runs").
		Deprecated("removed in v0.6.0; use osapi client cluster migration list").
		Long("Deprecated, and v0.6.0 removes it: run osapi client cluster migration list.\n"+
			"It warns, then reads GET /api/cluster/migration, as the new command does, and\n"+
			"prints the answer in the shape that this command had. With agent:read, it also\n"+
			"lists each agent that the Cluster spec does not name, with its hostname as the\n"+
			"address. A host of the spec with no agent has a note, except for a token with a\n"+
			"scope, which sees only the agents of its scope. It needs no cluster file and no\n"+
			"SSH, and ignores --file. It needs the controller of the CLI config and a token\n"+
			"with cluster:read. The migrations are those of the build of the controller, not\n"+
			"of this CLI: osapi cluster apply --dry-run plans a newer build over SSH.").
		Example("").
		Prints(sampleMigrationStatus).
		Example("--json").
		NoCheck("it is the deprecated form of osapi client cluster migration list, which the "+
			"integration suite checks").
		Handle(MigrationStatus),
	command.Method[MigrationGetInput, MigrationGetOutput]("get").
		Sub("migration").
		Short("Deprecated: run osapi client cluster migration get, which this runs").
		Deprecated("removed in v0.6.0; use osapi client cluster migration get").
		Long("Deprecated, and v0.6.0 removes it: run osapi client cluster migration get.\n"+
			"It warns, then reads GET /api/cluster/migration/{name}, as the new command does,\n"+
			"and prints the answer in the shape that this command had. It lists only the\n"+
			"hosts where the migration did not run. It needs no cluster file and no SSH, and\n"+
			"ignores --file and --allow-unsigned. It needs the controller of the CLI config\n"+
			"and a token with install:read and cluster:read. A migration that only this CLI\n"+
			"has, and not the build of the controller, is a 404: osapi cluster apply\n"+
			"--dry-run plans a newer build over SSH.").
		Example("--name move-audit-log").
		Prints(sampleMigrationGet).
		Example("--name move-audit-log --json").
		Fails("no name", MigrationGetInput{}).
		NoCheck("it is the deprecated form of osapi client cluster migration get, which the "+
			"Go tests of the endpoint check").
		Handle(MigrationGet),
))
