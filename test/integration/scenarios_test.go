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

package integration_test

// This file has no build tag: the scenarios are data, which the unit gate
// of scenario_test.go checks against the command tree.

import (
	"time"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/initsys"
)

// scenarios is each flow that the suite runs as a table of steps.
func scenarios() []scenario {
	out := joinScenarios()
	out = append(out, keyRotationScenarios()...)
	out = append(out, sealScenarios()...)

	out = append(out, agentServiceScenarios()...)
	out = append(out, upgradeScenarios()...)
	out = append(out, cryptoScenarios()...)
	out = append(out, natsConnScenarios()...)
	out = append(out, migrationScenarios()...)

	out = append(out, pkiScenarios()...)

	out = append(out, jobScenarios()...)

	out = append(out, natsCertScenarios()...)

	out = append(out, deadLetterScenarios()...)

	out = append(out, revocationScenarios()...)

	out = append(out, hostnameScenarios()...)

	out = append(out, oneHostScenarios()...)
	out = append(out, lookupScenarios()...)

	out = append(out, liveWriteScenarios()...)

	out = append(out, auditWriteScenarios()...)
	out = append(out, auditSinkScenarios()...)
	out = append(out, rolloutScenarios()...)
	out = append(out, stopScenarios()...)
	out = append(out, limitsScenarios()...)
	out = append(out, bigfileScenarios()...)

	return append(out, pendingScenarios()...)
}

// ready is a step that waits for a Ready agent in the fixture, and keeps
// its hostname and machine ID as host and mid.
func ready(
	name string,
) step {
	return step{
		name:   name,
		on:     onFixture,
		wait:   60 * time.Second,
		pause:  time.Second,
		cli:    []string{"client", "agent", "list", "--json"},
		checks: []check{{path: "items[state=Ready].hostname", op: "nonempty"}},
		capture: map[string]string{
			"host": "items[state=Ready].hostname",
			"mid":  "items[state=Ready].machine_id",
		},
	}
}

// admission is a step that waits until the fixture's admission of mid is
// in state.
func admission(
	state string,
) step {
	return step{
		name:   "the admission is " + state,
		on:     onFixture,
		wait:   30 * time.Second,
		pause:  time.Second,
		cli:    []string{"client", "admission", "get", "--machine-id", "{mid}", "--json"},
		checks: []check{{path: "state", op: "==", want: state}},
	}
}

// job is a step that runs a job on host, in the fixture, and waits up to wait
// for status. It is the status of host's row, because a host that does not
// answer is a timeout row and not an error, or "" when the controller must
// refuse the job.
func job(
	name string,
	status string,
	wait time.Duration,
) step {
	st := step{
		name: name, on: onFixture, fails: status == "", wait: wait, pause: time.Second,
		cli: []string{"client", "node", "hostname", "get", "--target", "{host}", "--json"},
	}
	if status != "" {
		st.checks = []check{{path: "results[0].status", op: "==", want: status}}
	}

	return st
}

// joinToken is a step that makes a join token in the fixture, and keeps its
// join string as name and its ID as name+"ID".
func joinToken(
	name string,
	flags ...string,
) step {
	return step{
		name: "make the " + name + " token", on: onFixture,
		cli:     append([]string{"controller", "join", "token", "create", "--json"}, flags...),
		checks:  []check{{path: "join", op: "nonempty"}},
		capture: map[string]string{name: "join", name + "ID": "id"},
	}
}

// refused is a step that starts an agent with the join string of name in
// its own key directory: the controller must refuse it, so it stops.
func refused(
	name string,
	join string,
) step {
	return step{
		name: "a " + name + " token admits no agent", start: name, keyDir: "{dir:" + name + "}",
		join: join, exits: true, wait: 60 * time.Second,
	}
}

func joinScenarios() []scenario {
	return []scenario{{
		name: "join with a token, then each refusal and each admission change", writeOp: "JOIN",
		fixture: true,
		steps: []step{
			joinToken("join", "--uses", "1", "--expires", "10m", "--labels", "group=fixture"),
			{
				name:   "start the agent with the token",
				start:  "agent",
				keyDir: "{dir:token}",
				join:   "{join}",
			},
			ready("the agent joins"),
			{
				name: "the agent has the token's labels",
				on:   onFixture,
				cli:  []string{"client", "agent", "list", "--json"},
				checks: []check{
					{path: "items[hostname={host}].labels.group", op: "==", want: "fixture"},
				},
			},
			admission("admitted"),
			job("a job reaches the joined agent", "ok", 0),
			{
				name: "the join is in the audit log", on: onFixture,
				cli:    []string{"client", "audit", "list", "--limit", "100", "--json"},
				checks: []check{{path: "", op: "contains", want: `"agent.join"`}},
			},
			{name: "stop the agent", stop: "agent"},
			joinToken("revoked", "--uses", "1"),
			{
				name: "revoke the token",
				on:   onFixture,
				cli:  []string{"controller", "join", "token", "revoke", "--id", "{revokedID}"},
			},
			joinToken("expired", "--uses", "1", "--expires", "1s"),
			joinToken("valid", "--uses", "1"),
			{
				name:  "let the expired token expire",
				on:    onFixture,
				cli:   []string{"controller", "join", "token", "list", "--json"},
				pause: 2 * time.Second,
			},
			refused("used", "{join}"),
			refused("revoked", "{revoked}"),
			refused("expired", "{expired}"),
			refused("fingerprint", "{wrongfp:valid}"),
			admission("admitted"),
			{name: "start the agent again", start: "agent", keyDir: "{dir:token}"},
			ready("the agent is back"),
			{
				name: "revoke the admission",
				on:   onFixture,
				cli:  []string{"client", "admission", "revoke", "--machine-id", "{mid}"},
			},
			admission("revoked"),
			job("a job does not reach the revoked agent", "", 60*time.Second),
			{name: "stop the revoked agent", stop: "agent"},
			{
				name: "delete the admission",
				on:   onFixture,
				cli:  []string{"client", "admission", "delete", "--machine-id", "{mid}"},
			},
			{
				name:  "the admission is gone",
				on:    onFixture,
				fails: true,
				wait:  30 * time.Second,
				pause: time.Second,
				cli:   []string{"client", "admission", "get", "--machine-id", "{mid}", "--json"},
			},
			{name: "start an agent with no token", start: "pending", keyDir: "{dir:pending}"},
			admission("pending"),
			job("a job does not reach a pending agent", "", 0),
			{
				name:    "read the pending agent's fingerprint",
				on:      onFixture,
				keyDir:  "{dir:pending}",
				wait:    30 * time.Second,
				pause:   time.Second,
				cli:     []string{"pki", "key", "get", "--name", "agent", "--json"},
				checks:  []check{{path: "fingerprint", op: "prefix", want: "SHA256:"}},
				capture: map[string]string{"fp": "fingerprint"},
			},
			{
				name: "admit the agent",
				on:   onFixture,
				cli: []string{
					"client",
					"admission",
					"admit",
					"--machine-id",
					"{mid}",
					"--fingerprint",
					"{fp}",
				},
			},
			admission("admitted"),
			ready("the admitted agent is Ready"),
			job("a job reaches the admitted agent", "ok", 0),
			{name: "stop the admitted agent", stop: "pending"},
			{
				name: "delete the admission again",
				on:   onFixture,
				cli:  []string{"client", "admission", "delete", "--machine-id", "{mid}"},
			},
			{name: "start an agent to reject", start: "rejected", keyDir: "{dir:rejected}"},
			admission("pending"),
			{
				name: "reject the agent",
				on:   onFixture,
				cli: []string{
					"client",
					"admission",
					"reject",
					"--machine-id",
					"{mid}",
					"--reason",
					"integration test",
				},
			},
			admission("rejected"),
			func() step {
				// The controller refuses the job, or sends it and gives a
				// timeout row while its cached list has the admitted agent.
				st := job("a job does not reach a rejected agent", "", 0)
				st.fails, st.anyExit = false, true
				st.checks = []check{{path: "results[0].status", op: "absent", want: "ok"}}

				return st
			}(),
			{name: "stop the rejected agent", stop: "rejected"},
			{
				name: "the admission changes are in the audit log", on: onFixture,
				cli:    []string{"client", "audit", "list", "--limit", "100", "--json"},
				checks: []check{{path: "", op: "contains", want: "admission"}},
			},
		},
	}}
}

// natsRevoked is the error of a NATS client whose user the server revoked.
const natsRevoked = "authentication revoked"

// cut is a step that waits until the fixture's agent name logs that the
// NATS server revoked its user: the server cut it at once, not when its JWT
// expires.
func cut(
	what string,
	name string,
) step {
	return step{
		name: "the NATS server cuts the " + what + " agent at once", logs: name,
		wait: 30 * time.Second, pause: time.Second,
		checks: []check{{path: "", op: "contains", want: natsRevoked}},
	}
}

// revocationScenarios: in operator mode, each agent has a NATS user of its
// own, and a revocation, a rejection or a delete of its machine cuts that
// user from the NATS server at once. The machine joins again with a new
// token, which gives it a new user.
func revocationScenarios() []scenario {
	return []scenario{
		{
			name:            "in operator mode, a removal cuts the agent's NATS user at once, and it joins again",
			writeOp:         "JOIN",
			fixture:         true,
			fixtureOperator: true,
			steps: []step{
				joinToken("first", "--uses", "1", "--expires", "10m"),
				{
					name:   "start the agent with the token",
					start:  "agent",
					keyDir: "{dir:first}",
					join:   "{first}",
				},
				ready("the agent joins with a NATS user of its own"),
				job("a job reaches the joined agent", "ok", 0),
				{
					// The stale-machine reconciler runs in the leader, and sees
					// each admitted machine. The fixture has no delete_after, so
					// it deletes none.
					name: "the stale-machine reconciler saw the admission",
					on:   onFixture,
					cli: []string{
						"client",
						"reconciler",
						"get",
						"--name",
						"stale-machine",
						"--json",
					},
					checks: []check{
						{path: "kind", op: "==", want: "StaleMachine"},
						{path: "mode", op: "==", want: "leader"},
						{path: "results[key=accepted.{mid}].outcome", op: "==", want: "done"},
					},
					wait: 30 * time.Second,
				},
				{
					// The conditions reconciler runs in the leader, and sees the
					// registration of each component. The fixture has no
					// notifications, so it sends none.
					name: "the conditions reconciler saw the agent",
					on:   onFixture,
					cli: []string{
						"client",
						"reconciler",
						"get",
						"--name",
						"conditions",
						"--json",
					},
					checks: []check{
						{path: "kind", op: "==", want: "ComponentConditions"},
						{path: "mode", op: "==", want: "leader"},
						{path: "results[key=agents.{mid}].outcome", op: "==", want: "done"},
					},
					wait: 30 * time.Second,
				},
				{
					name: "the agent's NATS user is not revoked", logs: "agent",
					checks: []check{{path: "", op: "absent", want: natsRevoked}},
				},
				{
					name: "revoke the admission", on: onFixture,
					cli: []string{"client", "admission", "revoke", "--machine-id", "{mid}"},
				},
				cut("revoked", "agent"),
				{
					// The revocation reconciler runs in each controller. The
					// tests of the controller show that it gets the revoker.
					name: "the revocation reconciler runs in each controller", on: onFixture,
					cli: []string{"client", "reconciler", "get", "--name", "revocation", "--json"},
					checks: []check{
						{path: "kind", op: "==", want: "NATSRevocation"},
						{path: "mode", op: "==", want: "each"},
						{path: "results[key=tick].outcome", op: "==", want: "done"},
					},
					wait: 90 * time.Second,
				},
				{name: "stop the revoked agent", stop: "agent"},
				{
					name: "delete the admission", on: onFixture,
					cli: []string{"client", "admission", "delete", "--machine-id", "{mid}"},
				},
				{
					name: "the result of the admission ended with it",
					on:   onFixture,
					cli: []string{
						"client",
						"reconciler",
						"get",
						"--name",
						"stale-machine",
						"--json",
					},
					checks: []check{
						{path: "results[*].key", op: "absent", want: "accepted.{mid}"},
					},
					wait: 30 * time.Second,
				},
				joinToken("again", "--uses", "1", "--expires", "10m"),
				{
					name:   "join again with a new token",
					start:  "again",
					keyDir: "{dir:again}",
					join:   "{again}",
				},
				ready("the machine joins again with a new NATS user"),
				// The registry has the old agent's registration until the new
				// agent's first heartbeat replaces it.
				job("a job reaches the agent that joined again", "ok", 60*time.Second),
				{
					name: "delete the admission of the joined agent", on: onFixture,
					cli: []string{"client", "admission", "delete", "--machine-id", "{mid}"},
				},
				cut("deleted", "again"),
				{name: "stop the deleted agent", stop: "again"},
				{name: "start an agent to reject", start: "rejected", keyDir: "{dir:rejected}"},
				admission("pending"),
				{
					name: "reject the agent", on: onFixture,
					cli: []string{
						"client",
						"admission",
						"reject",
						"--machine-id",
						"{mid}",
						"--reason",
						"integration test",
					},
				},
				admission("rejected"),
				{name: "stop the rejected agent", stop: "rejected"},
			},
		},
	}
}

// renameRefused is a step that renames target to name where on says: the rule
// of the name must refuse the request, with want in its error.
func renameRefused(
	what string,
	on on,
	target string,
	name string,
	want string,
) step {
	return step{
		name: what, on: on, fails: true,
		cli: []string{
			"client", "node", "hostname", "update", "--target", target, "--name", name, "--json",
		},
		checks: []check{
			{path: "!all", op: "contains", want: "Body.name: "},
			{path: "!all", op: "contains", want: want},
			{path: "!all", op: "contains", want: "(rule free_hostname)"},
		},
	}
}

// hostnameScenarios: a name is for one machine. The first has a second
// machine, admitted and offline, on a fixture, so it runs on CI's one runner.
// The second needs two agents, as the lab has. Neither renames a host: each
// rename is refused. Each name has the run's stamp, or is a machine ID, so two
// runs on one controller do not change what the other reads.
func hostnameScenarios() []scenario {
	const held, holder = "osapi-held-{stamp}", "osapi-holder-{stamp}"
	const heldBy = "is a name of machine " + holder
	hostnameOf := func(what string, on on, target string, name string, wait time.Duration) step {
		return step{
			name: what, on: on, wait: wait, pause: time.Second,
			cli:    []string{"client", "node", "hostname", "get", "--target", target, "--json"},
			checks: []check{{path: "results[0].name", op: "==", want: name}},
		}
	}

	return []scenario{
		{
			name: "a name of an offline machine is refused to each other machine", writeOp: "JOIN",
			fixture: true,
			steps: []step{
				joinToken("join", "--uses", "3", "--expires", "10m"),
				{
					name:    "join a machine that has the name, and does not run",
					machine: holder, hostname: held, join: "{join}",
				},
				{
					name:   "start the agent of the host",
					start:  "agent",
					keyDir: "{dir:host}",
					join:   "{join}",
				},
				ready("the host joins"),
				{
					name: "read the name of the host",
					on:   onFixture,
					cli: []string{
						"client",
						"node",
						"hostname",
						"get",
						"--target",
						"{host}",
						"--json",
					},
					checks:  []check{{path: "results[0].name", op: "nonempty"}},
					capture: map[string]string{"name": "results[0].name"},
				},
				renameRefused(
					"the host does not take the name",
					onFixture,
					"{host}",
					held,
					held+" "+heldBy,
				),
				renameRefused("nor by its machine ID", onFixture, "{mid}", held, held+" "+heldBy),
				renameRefused(
					"nor the machine ID as its name",
					onFixture,
					"{host}",
					holder,
					holder+" "+heldBy,
				),
				hostnameOf(
					"the host has its own name, and takes a job",
					onFixture,
					"{host}",
					"{name}",
					0,
				),
				{
					name: "the host takes its own name", on: onFixture,
					cli: []string{
						"client", "node", "hostname", "update",
						"--target", "{host}", "--name", "{name}", "--json",
					},
					checks: []check{{path: "results[0].changed", op: "absent", want: "true"}},
				},
				{
					name:    "a join with the name is refused",
					machine: "osapi-third-{stamp}", hostname: held, join: "{join}", fails: true,
					checks: []check{{path: "!all", op: "contains", want: held + " " + heldBy}},
				},
				{
					name:    "a join with the machine ID as its name is refused",
					machine: "osapi-third-{stamp}", hostname: holder, join: "{join}", fails: true,
					checks: []check{{path: "!all", op: "contains", want: holder + " " + heldBy}},
				},
				{
					name: "the refused joins took no use of the token", on: onFixture,
					cli:    []string{"controller", "join", "token", "list", "--json"},
					checks: []check{{path: "items[id={joinID}].uses_left", op: "==", want: "1"}},
				},
				// The agent reports the name, as after a person renamed the host.
				{name: "stop the agent", stop: "agent"},
				{
					name:  "start the agent with the name, as after a rename by hand",
					start: "renamed", keyDir: "{dir:host}", hostname: held,
				},
				{
					name: "the agent reports the name", on: onFixture,
					wait: 60 * time.Second, pause: time.Second,
					cli: []string{"client", "agent", "list", "--json"},
					checks: []check{
						{path: "items[machine_id={mid}].hostname", op: "==", want: held},
						{path: "items[machine_id={mid}].state", op: "==", want: "Ready"},
					},
				},
				{
					name: "a job for the name does not go to the host", on: onFixture, fails: true,
					wait: 30 * time.Second, pause: time.Second,
					cli: []string{"client", "node", "hostname", "get", "--target", held, "--json"},
					checks: []check{
						{path: "!all", op: "contains", want: "is held by machine " + holder},
						{path: "!all", op: "contains", want: "goes to machine {mid}"},
					},
				},
				{
					name: "a drain of the name does not drain the host", on: onFixture, fails: true,
					cli: []string{"client", "agent", "drain", "--hostname", held},
					checks: []check{
						{
							path: "!all",
							op:   "contains",
							want: "machine " + holder + " holds the name",
						},
						{path: "!all", op: "contains", want: "machine {mid} reports it too"},
					},
				},
				hostnameOf("a job for its machine ID reaches the host",
					onFixture, "{mid}", "{name}", 30*time.Second),
			},
		},
		{
			name: "two hosts do not get one name", writeOp: "HOSTNAME",
			steps: []step{
				{
					name:   "the controller has two agents",
					cli:    []string{"client", "agent", "list", "--json"},
					skipIf: &check{path: "items[1].machine_id", op: "empty"},
				},
				{
					name:    "read the target",
					cli:     []string{"client", "agent", "get", "--hostname", "{target}", "--json"},
					capture: map[string]string{"mid": "machine_id"},
				},
				{
					name: "read the name of the target",
					cli: []string{
						"client",
						"node",
						"hostname",
						"get",
						"--target",
						"{mid}",
						"--json",
					},
					checks:  []check{{path: "results[0].name", op: "nonempty"}},
					capture: map[string]string{"name": "results[0].name"},
				},
				{
					name:    "read a different machine",
					cli:     []string{"client", "agent", "list", "--json"},
					capture: map[string]string{"other": "items[machine_id!={mid}].machine_id"},
				},
				// The machine ID of the different machine, not its hostname: a
				// run on that machine can rename it at the same time.
				renameRefused("the target does not take a name of the different machine",
					onSuite, "{mid}", "{other}", "is a name of machine {other}"),
				renameRefused("_all does not take one name",
					onSuite, "_all", "{name}", "a hostname names one host"),
				hostnameOf("the target has its own name, and takes a job",
					onSuite, "{mid}", "{name}", 0),
			},
			cleanup: []step{{
				name: "give the target its own name",
				cli: []string{
					"client", "node", "hostname", "update",
					"--target", "{mid}", "--name", "{name}", "--json",
				},
			}},
		},
	}
}

// oneHostScenarios: a static address and a MAC address are for one host. It
// needs two agents, as the lab has. No host has a config of osapi-none, so an
// update that is not refused writes nothing.
func oneHostScenarios() []scenario {
	refused := func(what string, field string, flag string, value string) step {
		return step{
			name: what, fails: true,
			cli: []string{
				"client", "node", "interface", "update", "--target", "_all",
				"--name", "osapi-none", flag, value, "--json",
			},
			checks: []check{
				{path: "!all", op: "contains", want: "Body." + field + ": "},
				{path: "!all", op: "contains", want: "the field is for one host"},
				{path: "!all", op: "contains", want: "(rule one_host)"},
			},
		}
	}

	return []scenario{{
		name: "two hosts do not get one address", writeOp: "NETPLAN",
		steps: []step{
			{
				name:   "the controller has two agents",
				cli:    []string{"client", "agent", "list", "--json"},
				skipIf: &check{path: "items[1].machine_id", op: "empty"},
			},
			refused("_all does not take one static address",
				"addresses", "--addresses", "198.51.100.5/24"),
			refused("_all does not take one MAC address",
				"mac_address", "--mac-address", "52:54:00:aa:bb:cc"),
			{
				name: "_all does not take a request that does not wait", fails: true,
				cli: []string{
					"client", "node", "hostname", "get", "--target", "_all", "--no-wait", "--json",
				},
				checks: []check{
					{path: "!all", op: "contains", want: "no_wait: "},
					{path: "!all", op: "contains", want: "the field is for one host"},
				},
			},
		},
	}}
}

// agentKey is a step that reads the fingerprint of the agent's keys on its
// host, in keyDir, and keeps it as name.
func agentKey(
	name string,
	keyDir string,
	checks ...check,
) step {
	return step{
		name: "read the agent's fingerprint as " + name, on: onHost, keyDir: keyDir,
		cli:     []string{"pki", "key", "get", "--name", "agent", "--json"},
		checks:  append([]check{{path: "fingerprint", op: "prefix", want: "SHA256:"}}, checks...),
		capture: map[string]string{name: "fingerprint"},
	}
}

// admitted is a step whose checks read the fingerprint of each admitted
// machine.
func admitted(
	name string,
	checks ...check,
) step {
	return step{
		name:   name,
		cli:    []string{"client", "admission", "list", "--state", "admitted", "--json"},
		checks: checks,
	}
}

// controllerKey is a step that reads the controller's key and its rotation.
func controllerKey(
	name string,
	wait time.Duration,
	checks ...check,
) step {
	return step{
		name: name, wait: wait, pause: 2 * time.Second,
		cli: []string{"client", "pki", "key", "get", "--json"}, checks: checks,
	}
}

func keyRotationScenarios() []scenario {
	// notFoundJobs lists the jobs of each target of the controller that
	// ended not_found: a read of an item that the host does not have, as the
	// run's job is. The list is newest first. A run on a different target of
	// the same controller adds such jobs of its own, so the run finds its job
	// by the user that the job asked for, which has the run's stamp. The
	// limit is the API's maximum, so that the other runs' jobs do not push
	// the run's own job off the page.
	notFoundJobs := []string{
		"client", "job", "list", "--status", "not_found", "--limit", "100", "--json",
	}
	nosuch := "osapi-nosuch-{stamp}"
	ownJob := "items[operation.data.name=" + nosuch + "].id"

	return []scenario{
		{
			name:      "rotate the agent's keys with no new admission",
			writeOp:   "KEY_ROTATE",
			ownServer: true,
			steps: []step{
				agentKey("before", ""),
				admitted(
					"the agent is admitted with its keys",
					check{path: "items[*].fingerprint", op: "has", want: "{before}"},
				),
				{
					name: "rotate the agent's keys", on: onHost,
					cli: []string{"pki", "key", "rotate", "--name", "agent", "--json"},
					checks: []check{
						{path: "key.name", op: "==", want: "agent"},
						{path: "key.fingerprint", op: "!=", want: "{before}"},
					},
					capture: map[string]string{"after": "key.fingerprint"},
				},
				agentKey("now", "", check{path: "fingerprint", op: "==", want: "{after}"}),
				admitted("the admission holds the new keys, not the old",
					check{path: "items[*].fingerprint", op: "has", want: "{after}"},
					check{path: "items[*].fingerprint", op: "lacks", want: "{before}"}),
				{
					name:    "the running agent takes the new keys in 10 seconds",
					wait:    30 * time.Second,
					pause:   time.Second,
					cli:     []string{"client", "agent", "list", "--json"},
					checks:  []check{{path: "items[fingerprint={after}].hostname", op: "nonempty"}},
					capture: map[string]string{"host": "items[fingerprint={after}].hostname"},
				},
				{
					name: "the controller takes the agent's result",
					cli: []string{
						"client",
						"node",
						"hostname",
						"get",
						"--target",
						"{host}",
						"--json",
					},
					checks: []check{
						{path: "results[*].error", op: "empty"},
						{path: "results[*].status", op: "!=", want: "refused"},
						{path: "results[*].name", op: "nonempty"},
					},
				},
			},
		},
		{
			name:      "keys that are not admitted do not rotate",
			writeOp:   "KEY_ROTATE",
			ownServer: true,
			steps: []step{
				{
					name:   "make keys that are not admitted",
					on:     onHost,
					keyDir: "{dir:agent}",
					cli:    []string{"pki", "key", "create", "--name", "agent"},
				},
				agentKey("before", "{dir:agent}"),
				{
					name:   "the controller refuses the rotation",
					on:     onHost,
					keyDir: "{dir:agent}",
					fails:  true,
					cli:    []string{"pki", "key", "rotate", "--name", "agent"},
					checks: []check{
						{path: "!all", op: "contains", want: "the controller refused the rotation"},
					},
				},
				agentKey("after", "{dir:agent}",
					check{path: "fingerprint", op: "==", want: "{before}"},
					check{op: "nofile", want: "{dir:agent}/agent.next.skey"}),
			},
		},
		{
			name:    "rotate the controller's key with no new admission",
			writeOp: "CONTROLLER_KEY_ROTATE",
			steps: []step{
				{
					name:    "read the controller's key",
					cli:     []string{"client", "pki", "key", "get", "--json"},
					checks:  []check{{path: "current", op: "nonempty"}},
					capture: map[string]string{"before": "current"},
				},
				{
					name: "start a rotation",
					cli:  []string{"client", "pki", "key", "rotate", "--json"},
					checks: []check{
						{path: "next", op: "nonempty"},
						{path: "next", op: "!=", want: "{before}"},
						{path: "agents[*].hostname", op: "nonempty"},
					},
					capture: map[string]string{"next": "next"},
				},
				controllerKey(
					"the controller switches when each agent has the next key",
					90*time.Second,
					check{path: "current", op: "==", want: "{next}"},
					check{path: "next", op: "empty"},
				),
				{
					// The controller-key reconciler switched the key. It runs in
					// each controller, because the keys are on its host.
					name: "the controller-key reconciler runs in each controller",
					cli: []string{
						"client",
						"reconciler",
						"get",
						"--name",
						"controller-key",
						"--json",
					},
					checks: []check{
						{path: "kind", op: "==", want: "ControllerKey"},
						{path: "mode", op: "==", want: "each"},
						{path: "results[key=tick].outcome", op: "==", want: "done"},
					},
					wait: 30 * time.Second,
				},
				{
					// The loops of an agent come from its signed registration.
					name: "the agent-follow loop of the agent followed the rotation",
					cli: []string{
						"client",
						"reconciler",
						"get",
						"--name",
						"agent-follow",
						"--json",
					},
					checks: []check{
						{path: "process", op: "==", want: "agent"},
						{path: "results[*].outcome", op: "==", want: "done"},
					},
					wait: 60 * time.Second,
				},
				{
					// The loops of NATS come from its registration, and NATS
					// follows the key of the controller.
					name: "the nats-follow loop of NATS followed the rotation",
					cli: []string{
						"client",
						"reconciler",
						"get",
						"--name",
						"nats-follow",
						"--json",
					},
					checks: []check{
						{path: "process", op: "==", want: "nats"},
						{path: "results[key=tick].outcome", op: "==", want: "done"},
					},
					wait: 60 * time.Second,
				},
				{
					name: "a loop of NATS does not pause", fails: true,
					cli: []string{"client", "reconciler", "pause", "--name", "nats-follow"},
				},
				{
					name:  "the heartbeat of the controller does not pause",
					fails: true,
					cli: []string{
						"client",
						"reconciler",
						"pause",
						"--name",
						"controller-heartbeat",
					},
				},
				{
					name:   "each agent trusts the new key",
					wait:   30 * time.Second,
					pause:  time.Second,
					cli:    []string{"client", "agent", "list", "--json"},
					checks: []check{{path: "items[*].controller_key", op: "==", want: "{next}"}},
				},
				{
					name: "an agent verifies a job that the new key signed",
					cli: []string{
						"client",
						"node",
						"hostname",
						"get",
						"--target",
						"{target}",
						"--json",
					},
					checks: []check{
						{path: "results[*].error", op: "empty"},
						{path: "results[*].name", op: "nonempty"},
					},
				},
			},
		},
		{
			name: "a rotation in progress is not started again", writeOp: "CONTROLLER_KEY_ROTATE",
			steps: []step{
				{
					name:    "start a rotation",
					cli:     []string{"client", "pki", "key", "rotate", "--json"},
					checks:  []check{{path: "next", op: "nonempty"}},
					capture: map[string]string{"first": "next"},
				},
				{
					name: "rotate again during it",
					cli:  []string{"client", "pki", "key", "rotate", "--json"},
				},
				controllerKey("the controller switches to the first rotation's key", 90*time.Second,
					check{path: "current", op: "==", want: "{first}"}),
			},
		},
		{
			name:    "a job from before two rotations of the controller's key reads and lists",
			writeOp: "CONTROLLER_KEY_ROTATE",
			steps: []step{
				{
					name:  "a read of a user that the host does not have",
					fails: true,
					cli: []string{
						"client",
						"node",
						"user",
						"get",
						"--target",
						"{target}",
						"--name",
						nosuch,
						"--json",
					},
				},
				{
					name:    "the job list has the job, which ended not_found",
					wait:    15 * time.Second,
					pause:   time.Second,
					cli:     notFoundJobs,
					checks:  []check{{path: ownJob, op: "nonempty"}},
					capture: map[string]string{"job": ownJob},
				},
				{
					name:    "start the first rotation",
					cli:     []string{"client", "pki", "key", "rotate", "--json"},
					checks:  []check{{path: "next", op: "nonempty"}},
					capture: map[string]string{"first": "next"},
				},
				controllerKey("the controller switches to the first key", 90*time.Second,
					check{path: "current", op: "==", want: "{first}"}),
				{
					name:    "start the second rotation",
					cli:     []string{"client", "pki", "key", "rotate", "--json"},
					checks:  []check{{path: "next", op: "nonempty"}},
					capture: map[string]string{"second": "next"},
				},
				controllerKey("the controller switches to the second key", 90*time.Second,
					check{path: "current", op: "==", want: "{second}"}),
				{
					name: "the job that a retired key signed reads",
					cli:  []string{"client", "job", "get", "--id", "{job}", "--json"},
					checks: []check{
						{path: "status", op: "==", want: "not_found"},
						{path: "operation.type", op: "nonempty"},
					},
				},
				{
					name: "the list shows the job, and no job it cannot read",
					cli:  notFoundJobs,
					checks: []check{
						{path: "items[*].id", op: "has", want: "{job}"},
						{path: "items[*].error", op: "absent", want: "cannot be read"},
					},
				},
			},
			cleanup: []step{
				{
					name: "delete the job",
					cli:  []string{"client", "job", "delete", "--id", "{job}"},
				},
			},
		},
	}
}

// leftover is the start of the name of each container that a scenario
// makes, such as osapi-int-sealed-<stamp>. prepare removes each one that an
// earlier run left.
const leftover = "osapi-int-"

func sealScenarios() []scenario {
	name := leftover + "sealed-{stamp}"
	key := "int-sealed-{stamp}"
	value := "sealed-value-{stamp}"
	auditKey := "int-audit-{stamp}"
	auditValue := "audit-value-{stamp}"

	return []scenario{
		{
			name:    "a secret write is in the audit log, with its user and no value",
			writeOp: "SECRET_AUDIT",
			steps: []step{
				{
					name:  "write the secret",
					stdin: auditValue,
					cli: []string{
						"client",
						"secret",
						"create",
						"--vault",
						"default",
						"--key",
						auditKey,
						"--value",
						"-",
					},
				},
				{
					name: "the write is in the audit log, with no value",
					cli: []string{
						"client",
						"audit",
						"list",
						"--operation",
						"/api/secret/default",
						"--writes",
						"--limit",
						"100",
						"--json",
					},
					checks: []check{
						{path: "items[method=POST].path", op: "has", want: "/api/secret/default"},
						{path: "items[method=POST].user", op: "==", want: "{subject}"},
						{path: "", op: "absent", want: auditValue},
					},
					wait:  15 * time.Second,
					pause: time.Second,
				},
			},
			cleanup: []step{
				{
					name: "delete the secret",
					cli: []string{
						"client",
						"secret",
						"delete",
						"--vault",
						"default",
						"--key",
						auditKey,
					},
				},
			},
		},
		{
			name: "each admitted agent has an encryption key of a suite",
			steps: []step{admitted("read the admitted keys",
				check{path: "items[*].encryption_key", op: "encryptionkey"},
				check{path: "items[*].fingerprint", op: "prefix", want: "SHA256:"})},
		},
		{
			name:    "a job opens a sealed secret, and the stored job holds it sealed",
			writeOp: "SEALED_SECRET",
			steps: []step{
				{
					name:  "write the secret",
					stdin: value,
					cli: []string{
						"client",
						"secret",
						"create",
						"--vault",
						"default",
						"--key",
						key,
						"--value",
						"-",
					},
				},
				{
					name: "get shows the secret, not its value",
					cli: []string{
						"client",
						"secret",
						"get",
						"--vault",
						"default",
						"--key",
						key,
						"--json",
					},
					checks: []check{
						{path: "", op: "absent", want: value},
						{path: "version", op: "nonempty"},
					},
				},
				{
					name: "reveal shows the value",
					cli: []string{
						"client",
						"secret",
						"reveal",
						"--vault",
						"default",
						"--key",
						key,
						"--json",
					},
					checks: []check{{path: "value", op: "==", want: value}},
				},
				{
					name: "make a container",
					cli: []string{
						"client",
						"node",
						"docker",
						"create",
						"--target",
						"{target}",
						"--name",
						name,
						"--image",
						"alpine:3.20",
						"--command",
						"sleep",
						"--command",
						"300",
						"--auto-start",
						"--json",
					},
					skipIf:  &check{path: "results[0].status", op: "==", want: "skipped"},
					checks:  []check{{path: "results[0].status", op: "!=", want: "failed"}},
					capture: map[string]string{"host": "results[0].hostname"},
				},
				{
					name: "the command gets the secret's value",
					cli: []string{
						"client",
						"node",
						"docker",
						"exec",
						"--target",
						"{host}",
						"--name",
						name,
						"--env",
						"SEALED=secret://default/" + key,
						"--command",
						"printenv",
						"--command",
						"SEALED",
						"--json",
					},
					checks: []check{
						{path: "results[0].exit_code", op: "==", want: "0"},
						{path: "results[0].stdout", op: "==", want: value},
					},
					capture: map[string]string{"job": "job_id"},
				},
				{
					name: "the stored job holds the value sealed",
					cli:  []string{"client", "job", "get", "--id", "{job}", "--json"},
					checks: []check{
						{path: "operation.data.env.SEALED", op: "prefix", want: "sealed:"},
						{path: "operation.data.env.SEALED", op: "absent", want: value},
					},
				},
				{
					name: "the audit log holds no value",
					cli:  []string{"client", "audit", "list", "--limit", "100", "--json"},
					checks: []check{
						{path: "", op: "contains", want: key},
						{path: "", op: "absent", want: value},
					},
				},
			},
			cleanup: []step{
				{
					name: "stop the container",
					cli: []string{
						"client",
						"node",
						"docker",
						"stop",
						"--target",
						"{host}",
						"--name",
						name,
					},
				},
				{
					name: "delete the container",
					cli: []string{
						"client",
						"node",
						"docker",
						"delete",
						"--target",
						"{host}",
						"--name",
						name,
					},
				},
				{
					name: "delete the secret",
					cli: []string{
						"client",
						"secret",
						"delete",
						"--vault",
						"default",
						"--key",
						key,
					},
				},
			},
		},
	}
}

func agentServiceScenarios() []scenario {
	return []scenario{{
		name:    "install and uninstall the agent's service",
		fixture: true, fixtureAutoAdmit: true, ownServer: true, rootLinux: true,
		steps: []step{
			joinToken("join"),
			{
				name: "install the agent with the join string", on: onFixtureHost,
				cli:   []string{"install", "--agent", "--join", "-", "--json"},
				stdin: "{join}",
				checks: []check{
					{path: "changed", op: "==", want: "true"},
					{op: "file", want: install.AgentUnit},
					{op: "file", want: install.AgentConfig},
				},
			},
			{
				name:   "the service is enabled",
				exec:   []string{"systemctl", "is-enabled", "osapi-agent"},
				checks: []check{{path: "", op: "==", want: "enabled"}},
			},
			{
				name:   "the service's agent is Ready",
				on:     onFixture,
				wait:   60 * time.Second,
				pause:  time.Second,
				cli:    []string{"client", "agent", "list", "--json"},
				checks: []check{{path: "items[*].state", op: "==", want: "Ready"}},
			},
			{
				name: "uninstall the agent", on: onFixtureHost,
				cli: []string{"uninstall", "--purge", "--json"},
				checks: []check{
					{op: "nofile", want: install.AgentUnit},
					{op: "nofile", want: install.AgentConfig},
				},
			},
			{
				name:   "the service is not active",
				exec:   []string{"systemctl", "is-active", "osapi-agent"},
				checks: []check{{path: "", op: "!=", want: "active"}},
			},
		},
	}}
}

// serviceBinary is where the suite installs the binary of the units: each
// user of a component must read and run it, and the suite's temporary
// directory is root's alone.
const serviceBinary = "/usr/local/bin/osapi"

// latestRelease prints the newest release of osapi as JSON, downloads its
// binary of the CPU of the host to $1, and checks its SHA-256 against the
// checksums.txt of the release.
const latestRelease = `set -eu
url=$(curl -fsSLI -o /dev/null -w '%{url_effective}' https://github.com/osapi-io/osapi/releases/latest)
tag=${url##*/}
case $(uname -m) in
x86_64) cpu=amd64 ;;
aarch64 | arm64) cpu=arm64 ;;
*) cpu=$(uname -m) ;;
esac
mkdir -p "$1"
name=osapi_${tag#v}_linux_$cpu
base=https://github.com/osapi-io/osapi/releases/download/$tag
curl -fsSL -o "$1/osapi" "$base/$name"
sum=$(curl -fsSL "$base/checksums.txt" | awk -v n="$name" '$2 == n { print $1 }')
echo "$sum  $1/osapi" | sha256sum -c - > /dev/null
chmod 0755 "$1/osapi"
printf '{"tag":"%s","binary":"%s"}\n' "$tag" "$1/osapi"`

// serviceUnitNames are the units of each component that a full install
// makes.
const serviceUnitNames = "osapi-nats osapi-signer osapi-controller osapi-agent"

// runsBuild prints done when each unit of $2 runs the binary $1, and else
// the units that do not.
const runsBuild = `want=$(sha256sum "$1" | cut -d' ' -f1)
for u in $2; do
	pid=$(systemctl show -P MainPID "$u")
	got=$(sha256sum "/proc/$pid/exe" 2> /dev/null | cut -d' ' -f1)
	[ "$got" = "$want" ] || echo "$u is $(systemctl is-active "$u"), pid $pid"
done
echo done`

// replaceBinary puts the binary $1 in place of $2, with a new file: the
// units run the old one until they start again.
const replaceBinary = `install -m 0755 "$1" "$2" && echo ok`

// releaseStep downloads the newest release of osapi to dir.
func releaseStep(
	dir string,
) step {
	return step{
		name:    "download the newest release",
		exec:    []string{"sh", "-c", latestRelease, "sh", dir},
		checks:  []check{{path: "tag", op: "nonempty"}},
		capture: map[string]string{"release": "binary"},
	}
}

// upgradeScenarios upgrade a host from the newest release of osapi to this
// build with osapi install, as a person upgrades a host: replace the binary,
// and run it again. An upgrade converges as a fresh install does: each unit
// runs the new build, and is healthy (ADR 0068 of osapi-io/specs). The first
// installs each component on the host of the run services. The second
// upgrades the agent of the target of a deployment: a VM of just int of
// osapi-lab, or of the job vm of go-int.yml.
func upgradeScenarios() []scenario {
	// The controller serves TLS with its self-signed certificate, api.crt,
	// whose name is the host of the URL.
	const url = "https://localhost:8080"
	release := releaseStep("{dir:release}")
	active := step{
		name:   "each unit is active",
		exec:   []string{"sh", "-c", "systemctl is-active " + serviceUnitNames + " | sort -u"},
		wait:   60 * time.Second,
		pause:  time.Second,
		checks: []check{{path: "", op: "==", want: "active"}},
	}
	ready := step{
		name: "the controller is ready",
		exec: []string{
			"sh", "-c", `curl -sS --cacert "$1" "$2"`, "sh",
			install.ControllerKeyDir + "/api.crt", url + "/api/health/ready",
		},
		wait:   60 * time.Second,
		pause:  time.Second,
		checks: []check{{path: "status", op: "==", want: "ready"}},
	}

	return []scenario{{
		name: "upgrade from the newest release to this build", ownServer: true, rootLinux: true,
		steps: []step{
			release,
			{
				name:   "put the release in place of the binary of the units",
				exec:   []string{"sh", "-c", replaceBinary, "sh", "{release}", serviceBinary},
				checks: []check{{path: "", op: "==", want: "ok"}},
			},
			{
				name: "install the release", on: onFixtureHost,
				cli:    []string{"install", "--url", url, "--json"},
				checks: []check{{path: "changed", op: "==", want: "true"}},
			},
			active,
			ready,
			{
				name:   "put this build in place of the release",
				exec:   []string{"sh", "-c", replaceBinary, "sh", "{build}", serviceBinary},
				checks: []check{{path: "", op: "==", want: "ok"}},
			},
			{
				// A host with an install of a different binary takes a
				// development build only with --allow-unsigned.
				name: "upgrade to this build", on: onFixtureHost,
				cli: []string{
					"install", "--url", url, "--allow-unsigned", "--json",
				},
				checks: []check{{path: "changed", op: "==", want: "true"}},
			},
			{
				name:   "each unit runs this build",
				exec:   []string{"sh", "-c", runsBuild, "sh", "{build}", serviceUnitNames},
				wait:   60 * time.Second,
				pause:  time.Second,
				checks: []check{{path: "", op: "==", want: "done"}},
			},
			active,
			ready,
		},
		cleanup: []step{{
			name: "uninstall", on: onFixtureHost,
			cli: []string{"uninstall", "--purge", "--json"},
		}},
	}, targetUpgradeScenario(), targetInstallScenario()}
}

// upgradeDir is the directory of the upgrade on the target: the release,
// and the copies of the build and of the config of the agent that the
// target ran. The cleanup removes it.
const upgradeDir = "/var/tmp/osapi-integration-upgrade"

// agentOnly prints agent when the target runs only the agent of osapi, as a
// unit of systemd with the binary $1, and else other. An error of systemctl
// prints other: the host has no controller only when systemd says not-found.
const agentOnly = `pid=$(systemctl show -P MainPID osapi-agent 2> /dev/null) || pid=0
controller=$(systemctl show -P LoadState osapi-controller 2> /dev/null) || controller=
if [ "$(readlink "/proc/$pid/exe" 2> /dev/null)" = "$1" ] && [ "$controller" = not-found ]; then
	echo agent
else
	echo other
fi`

// keepBuild copies the binary $2 to $1/build, and the config of the agent
// $3 to $1/agent.yaml.
const keepBuild = `mkdir -p "$1" && cp "$2" "$1/build" && cp -p "$3" "$1/agent.yaml" && echo ok`

// restoreBuild puts the target back after a scenario of the target. It
// waits, at most 60 s, for an uninstall of the agent that a delete started:
// the unit osapi-uninstall removes the agent 5 s after the job. It then puts
// $1/build in place of $2 and installs the agent with it again, when a step
// copied it and the agent does not run it. A new copy of the same build in
// place of the one that the agent runs would leave the agent on a deleted
// file, which agentOnly does not take. It puts $1/agent.yaml back in place of
// the config of the agent $3, because the install sets its labels and its
// tracing, and removes $1.
const restoreBuild = `i=0
while [ "$i" -lt 60 ] && {
	[ "$(systemctl show -P SubState osapi-uninstall.timer 2> /dev/null)" = waiting ] ||
		systemctl is-active -q osapi-uninstall.service
}; do
	sleep 1
	i=$((i + 1))
done
pid=$(systemctl show -P MainPID osapi-agent 2> /dev/null) || pid=0
if [ -f "$1/build" ] && { ! cmp -s "$1/build" "$2" ||
	[ "$(readlink "/proc/$pid/exe" 2> /dev/null)" != "$2" ]; }; then
	install -m 0755 "$1/build" "$2" && "$2" install --agent --allow-unsigned --restart --json
fi
if [ -f "$1/agent.yaml" ] && ! cmp -s "$1/agent.yaml" "$3"; then
	cp -p "$1/agent.yaml" "$3" && systemctl restart osapi-agent
fi
rm -rf "$1"`

// uninstalled prints done when the unit file $1 is not on the host and the
// unit of the uninstall, osapi-uninstall, does not run, and else waits. The
// unit removes the agent first, and then the root broker and its socket.
const uninstalled = `if [ ! -e "$1" ] && ! systemctl is-active -q osapi-uninstall.service; then
	echo done
else
	echo waits
fi`

// The steps of the agent of the target that its scenarios share.
var (
	agentOnlyStep = step{
		name: "the target runs only the agent of osapi", on: onTarget,
		exec:   []string{"sh", "-c", agentOnly, "sh", serviceBinary},
		checks: []check{{path: "", op: "nonempty"}},
		skipIf: &check{path: "", op: "==", want: "other"},
	}
	keepBuildStep = step{
		name: "keep the build and the config of the target", on: onTarget,
		exec: []string{
			"sh", "-c", keepBuild, "sh", upgradeDir, serviceBinary, install.AgentConfig,
		},
		checks: []check{{path: "", op: "==", want: "ok"}},
	}
	agentActive = step{
		name: "the agent is active", on: onTarget,
		exec:   []string{"systemctl", "is-active", "osapi-agent"},
		wait:   60 * time.Second,
		pause:  time.Second,
		checks: []check{{path: "", op: "==", want: "active"}},
	}
	agentAnswers = step{
		name:   "the agent of the target answers",
		cli:    []string{"client", "node", "hostname", "get", "--target", "{target}", "--json"},
		wait:   2 * time.Minute,
		pause:  2 * time.Second,
		checks: []check{{path: "results[0].status", op: "==", want: "ok"}},
	}
	putBuildBack = step{
		name: "put the build back", on: onTarget,
		exec: []string{
			"sh", "-c", restoreBuild, "sh", upgradeDir, serviceBinary, install.AgentConfig,
		},
	}
)

// targetUpgradeScenario upgrades the agent of the target from the newest
// release to the build that the target runs, over
// OSAPI_INTEGRATION_HOST_SHELL. The cleanup puts that build back, also when
// a step fails. A target that also runs the controller skips: the scenario
// of the run services upgrades each component. The agent keeps its config
// and its keys, because the controller knows the target by them.
// shortcut: the release runs over the state of the build, which holds while
// the two have the same migrations (ADR 0068 of osapi-io/specs); when a
// migration of the agent lands, its upgrade test starts the target from the
// state of the release.
func targetUpgradeScenario() scenario {
	release := releaseStep(upgradeDir)
	release.on = onTarget

	return scenario{
		name:    "upgrade the agent of the target from the newest release to its build",
		writeOp: "INSTALL", target: true,
		steps: []step{
			agentOnlyStep,
			release,
			keepBuildStep,
			{
				name: "put the release in place of the binary of the agent", on: onTarget,
				exec:   []string{"sh", "-c", replaceBinary, "sh", "{release}", serviceBinary},
				checks: []check{{path: "", op: "==", want: "ok"}},
			},
			{
				name: "install the agent of the release", on: onTarget,
				cli:    []string{"install", "--agent", "--json"},
				checks: []check{{path: "changed", op: "==", want: "true"}},
			},
			agentActive,
			agentAnswers,
			{
				name: "put the build in place of the release", on: onTarget,
				exec: []string{
					"sh", "-c", replaceBinary, "sh", upgradeDir + "/build", serviceBinary,
				},
				checks: []check{{path: "", op: "==", want: "ok"}},
			},
			{
				// The build of the lab or of CI is a development build.
				name: "upgrade the agent to the build", on: onTarget,
				cli:    []string{"install", "--agent", "--allow-unsigned", "--json"},
				checks: []check{{path: "changed", op: "==", want: "true"}},
			},
			{
				name: "the agent runs the build", on: onTarget,
				exec: []string{
					"sh", "-c", runsBuild, "sh", upgradeDir + "/build", "osapi-agent",
				},
				wait:   60 * time.Second,
				pause:  time.Second,
				checks: []check{{path: "", op: "==", want: "done"}},
			},
			agentActive,
			agentAnswers,
		},
		cleanup: []step{putBuildBack},
	}
}

// targetInstallScenario runs install update and install delete of the agent
// of the target through the controller, as the upgrade of the target does
// over OSAPI_INTEGRATION_HOST_SHELL: the agent runs each job on itself. The
// update restarts the agent, and the delete removes it and its root broker
// in the unit osapi-uninstall. When that unit is done, the target installs
// the agent again with its build, and keeps its config and its keys, because
// the delete does not purge them. The cleanup puts the build and the config
// back, also when a step fails. A target that also runs the controller
// skips, as for the upgrade of the target.
func targetInstallScenario() scenario {
	mainPID := step{
		name: "read the process of the agent", on: onTarget,
		exec:    []string{"systemctl", "show", "-P", "MainPID", "osapi-agent"},
		checks:  []check{{path: "", op: "nonempty"}},
		capture: map[string]string{"pid": ""},
	}

	return scenario{
		name:    "install update and install delete of the agent of the target",
		writeOp: "INSTALL", target: true,
		steps: []step{
			agentOnlyStep,
			keepBuildStep,
			mainPID,
			{
				name: "update the agent, with a restart",
				cli: []string{
					"client", "node", "install", "update", "--target", "{target}",
					"--components", "agent", "--binary", serviceBinary, "--restart", "--json",
				},
				checks: []check{
					{path: "results[0].status", op: "==", want: "ok"},
					{path: "results[0].restarted[*]", op: "has", want: "osapi-agent"},
				},
			},
			{
				// The agent restarts five seconds after its result.
				name:  "the agent runs in a new process",
				on:    onTarget,
				exec:  []string{"systemctl", "show", "-P", "MainPID", "osapi-agent"},
				wait:  60 * time.Second,
				pause: time.Second,
				checks: []check{
					{path: "", op: "!=", want: "{pid}"},
					{path: "", op: "!=", want: "0"},
				},
			},
			agentActive,
			agentAnswers,
			{
				name: "delete the agent",
				cli: []string{
					"client", "node", "install", "delete", "--target", "{target}",
					"--components", "agent", "--json",
				},
				checks: []check{
					{path: "results[0].status", op: "==", want: "ok"},
					{path: "results[0].steps[0].item", op: "==", want: "agent"},
				},
			},
			{
				// A timer removes the agent five seconds after its result.
				name: "the uninstall of the agent is done", on: onTarget,
				exec:   []string{"sh", "-c", uninstalled, "sh", install.AgentUnit},
				wait:   60 * time.Second,
				pause:  time.Second,
				checks: []check{{path: "", op: "==", want: "done"}},
			},
			{
				name: "install the agent again", on: onTarget,
				cli:    []string{"install", "--agent", "--allow-unsigned", "--json"},
				checks: []check{{path: "changed", op: "==", want: "true"}},
			},
			agentActive,
			agentAnswers,
			{
				// Each write of the agent goes through the root broker.
				name: "the socket of the root broker is active", on: onTarget,
				exec:   []string{"systemctl", "is-active", initsys.BrokerSocketName},
				checks: []check{{path: "", op: "==", want: "active"}},
			},
		},
		cleanup: []step{putBuildBack},
	}
}

// pkiStep is a step that runs an osapi pki command against the fixture's
// config, so it reads the fixture's keys and certificates.
func pkiStep(
	name string,
	cli []string,
	checks ...check,
) step {
	return step{name: name, on: onFixture, cli: append([]string{"pki"}, cli...), checks: checks}
}

func pkiScenarios() []scenario {
	keyGet := pkiStep(
		"the controller's key, by name",
		[]string{"key", "get", "--name", "controller", "--json"},
		check{path: "fingerprint", op: "==", want: "{ctl}"},
		check{path: "algorithm", op: "==", want: "Ed25519 and ML-DSA-65"},
		check{path: "state", op: "==", want: "ok"},
		check{op: "file", want: "{ctlFile}"},
	)
	keyGet.capture = map[string]string{"ctlFile": "file"}
	certGet := pkiStep(
		"the API certificate, by name",
		[]string{"cert", "get", "--name", "api", "--json"},
		check{path: "fingerprint", op: "==", want: "{api}"},
		check{path: "expires", op: "nonempty"},
		check{path: "names[*]", op: "has", want: "localhost"},
		check{op: "file", want: "{apiFile}"},
	)
	certGet.capture = map[string]string{"apiFile": "file"}

	return []scenario{
		{
			name:             "the keys and certificates of a controller, from its host and from the API",
			writeOp:          "PKI",
			fixture:          true,
			fixtureAutoAdmit: true,
			steps: []step{
				{
					name: "pki list has the controller's key and its API certificate",
					on:   onFixture,
					cli:  []string{"pki", "list", "--json"},
					checks: []check{
						{path: "items[kind=key].name", op: "has", want: "controller"},
						{path: "items[kind=cert].name", op: "has", want: "api"},
						{path: "items[name=controller].fingerprint", op: "prefix", want: "SHA256:"},
					},
					capture: map[string]string{"ctl": "items[name=controller].fingerprint"},
				},
				{
					name: "pki key list agrees",
					on:   onFixture,
					cli:  []string{"pki", "key", "list", "--json"},
					checks: []check{
						{path: "items[name=controller].fingerprint", op: "==", want: "{ctl}"},
					},
				},
				keyGet,
				{
					name:  "an unknown key is refused",
					on:    onFixture,
					fails: true,
					cli:   []string{"pki", "key", "get", "--name", "nosuch"},
				},
				{
					name: "the controller's key is in the key directory of the signer",
					on:   onFixture,
					cli:  []string{"pki", "key", "get", "--name", "controller", "--json"},
					checks: []check{
						{path: "file", op: "contains", want: "/pki/signer/controller.skey"},
					},
				},
				{
					name:   "a create of the controller's key is refused: the signer makes it",
					on:     onFixture,
					fails:  true,
					cli:    []string{"pki", "key", "create", "--name", "controller"},
					checks: []check{{path: "!all", op: "contains", want: "the signer holds it"}},
				},
				{
					name:  "a rotate of the controller's key on the host is refused: the signer holds it",
					on:    onFixture,
					fails: true,
					cli:   []string{"pki", "key", "rotate", "--name", "controller"},
					checks: []check{
						{path: "!all", op: "contains", want: "osapi client pki key rotate"},
					},
				},
				{
					name: "pki cert list has the API certificate",
					on:   onFixture,
					cli:  []string{"pki", "cert", "list", "--json"},
					checks: []check{
						{path: "items[name=api].fingerprint", op: "prefix", want: "SHA256:"},
						{path: "items[name=api].state", op: "==", want: "ok"},
					},
					capture: map[string]string{"api": "items[name=api].fingerprint"},
				},
				certGet,
				{
					name:  "an unknown certificate is refused",
					on:    onFixture,
					fails: true,
					cli:   []string{"pki", "cert", "get", "--name", "nosuch"},
				},
				{
					name: "the API shows the same certificate",
					on:   onFixture,
					cli:  []string{"client", "pki", "cert", "list", "--json"},
					checks: []check{
						{path: "items[name=api].fingerprint", op: "has", want: "{api}"},
					},
				},
				{
					name: "the API shows the same controller key", on: onFixture,
					cli:    []string{"client", "pki", "key", "get", "--json"},
					checks: []check{{path: "current", op: "==", want: "{ctl}"}},
				},
				{name: "start an agent", start: "agent", keyDir: "{dir:agent}"},
				ready("the agent is Ready"),
				{
					name:   "the agent trusts the controller's key",
					on:     onFixture,
					wait:   30 * time.Second,
					pause:  time.Second,
					cli:    []string{"client", "agent", "list", "--json"},
					checks: []check{{path: "items[*].controller_key", op: "==", want: "{ctl}"}},
				},
				{
					name:   "make an agent's keys in a new directory",
					on:     onFixture,
					keyDir: "{dir:new}",
					cli:    []string{"pki", "key", "create", "--name", "agent"},
				},
				{
					name: "read the new keys", on: onFixture, keyDir: "{dir:new}",
					cli:     []string{"pki", "key", "get", "--name", "agent", "--json"},
					checks:  []check{{path: "fingerprint", op: "prefix", want: "SHA256:"}},
					capture: map[string]string{"made": "fingerprint"},
				},
				{
					name:   "a second create refuses the key that is there",
					on:     onFixture,
					keyDir: "{dir:new}",
					fails:  true,
					cli:    []string{"pki", "key", "create", "--name", "agent"},
					checks: []check{{path: "!all", op: "contains", want: "exists"}},
				},
				{
					name: "the refused create left the keys", on: onFixture, keyDir: "{dir:new}",
					cli:    []string{"pki", "key", "get", "--name", "agent", "--json"},
					checks: []check{{path: "fingerprint", op: "==", want: "{made}"}},
				},
			},
		},
	}
}

// agentState is a step that waits until the fixture's agent host is in
// state.
func agentState(
	state string,
) step {
	return step{
		name: "the agent is " + state, on: onFixture, wait: 30 * time.Second, pause: time.Second,
		cli:    []string{"client", "agent", "list", "--json"},
		checks: []check{{path: "items[hostname={host}].state", op: "==", want: state}},
	}
}

func jobScenarios() []scenario {
	return []scenario{
		{
			name: "a request that does not wait answers with its job, which reads the result",
			steps: []step{
				{
					name: "a read that does not wait answers with the job and no rows",
					cli: []string{
						"client",
						"node",
						"hostname",
						"get",
						"--target",
						"{target}",
						"--no-wait",
						"--json",
					},
					checks: []check{
						{path: "job_id", op: "nonempty"},
						{path: "results[0].hostname", op: "empty"},
					},
					capture: map[string]string{"job": "job_id"},
				},
				{
					name:   "the job reads the result of the host",
					wait:   30 * time.Second,
					pause:  time.Second,
					cli:    []string{"client", "job", "get", "--id", "{job}", "--json"},
					checks: []check{{path: "status", op: "==", want: "completed"}},
				},
			},
			cleanup: []step{
				{name: "delete the job", cli: []string{"client", "job", "delete", "--id", "{job}"}},
			},
		},
		{
			name: "the controller's config of an agent reaches the agent", writeOp: "AGENT_CONFIG",
			fixture: true, fixtureAutoAdmit: true,
			steps: []step{
				{name: "start an agent", start: "agent", keyDir: "{dir:agent}"},
				ready("the agent is Ready"),
				{
					name: "set the agent's config", on: onFixture,
					cli: []string{
						"client",
						"agent",
						"config",
						"update",
						"--hostname",
						"{host}",
						"--labels",
						"group=cfg",
						"--max-jobs",
						"2",
						"--log-level",
						"debug",
						"--facts-interval",
						"2m",
					},
				},
				{
					name: "the controller holds the config",
					on:   onFixture,
					cli: []string{
						"client",
						"agent",
						"config",
						"get",
						"--hostname",
						"{host}",
						"--json",
					},
					checks: []check{
						{path: "labels.group", op: "==", want: "cfg"},
						{path: "max_jobs", op: "==", want: "2"},
						{path: "log_level", op: "==", want: "debug"},
						{path: "facts_interval", op: "==", want: "2m"},
					},
				},
				{
					name:  "the agent applies it in 10 seconds",
					on:    onFixture,
					wait:  30 * time.Second,
					pause: time.Second,
					cli:   []string{"client", "agent", "list", "--json"},
					checks: []check{
						{path: "items[hostname={host}].labels.group", op: "==", want: "cfg"},
						{path: "items[hostname={host}].config_behind", op: "empty"},
					},
				},
				{
					name: "a job to the label reaches the agent",
					on:   onFixture,
					cli: []string{
						"client",
						"node",
						"hostname",
						"get",
						"--target",
						"group:cfg",
						"--json",
					},
					checks: []check{{path: "results[*].hostname", op: "has", want: "{host}"}},
				},
				{
					name: "a job to _all reaches the agent",
					on:   onFixture,
					cli: []string{
						"client",
						"node",
						"hostname",
						"get",
						"--target",
						"_all",
						"--json",
					},
					checks: []check{{path: "results[*].hostname", op: "has", want: "{host}"}},
				},
			},
		},
		{
			name:             "a job's life: a job that ended not_found, its retry and delete, and a drained agent",
			writeOp:          "JOB_LIFE",
			fixture:          true,
			fixtureAutoAdmit: true,
			steps: []step{
				{name: "start an agent", start: "agent", keyDir: "{dir:agent}"},
				ready("the agent is Ready"),
				{
					name:  "a read of a user that the host does not have",
					on:    onFixture,
					fails: true,
					cli: []string{
						"client",
						"node",
						"user",
						"get",
						"--target",
						"{host}",
						"--name",
						"osapi-nosuch",
						"--json",
					},
					checks: []check{{path: "!all", op: "contains", want: "not found"}},
				},
				{
					name:    "the job list has the job, which ended not_found",
					on:      onFixture,
					wait:    15 * time.Second,
					pause:   time.Second,
					cli:     []string{"client", "job", "list", "--status", "not_found", "--json"},
					checks:  []check{{path: "items[0].id", op: "nonempty"}},
					capture: map[string]string{"job": "items[0].id"},
				},
				{
					name: "the job is not_found", on: onFixture,
					cli:    []string{"client", "job", "get", "--id", "{job}", "--json"},
					checks: []check{{path: "status", op: "==", want: "not_found"}},
				},
				{
					name: "retry the job", on: onFixture,
					cli:     []string{"client", "job", "retry", "--id", "{job}", "--json"},
					checks:  []check{{path: "job_id", op: "!=", want: "{job}"}},
					capture: map[string]string{"retried": "job_id"},
				},
				{
					name:   "the retry is a job of its own",
					on:     onFixture,
					wait:   15 * time.Second,
					pause:  time.Second,
					cli:    []string{"client", "job", "get", "--id", "{retried}", "--json"},
					checks: []check{{path: "status", op: "==", want: "not_found"}},
				},
				{
					name: "delete the job",
					on:   onFixture,
					cli:  []string{"client", "job", "delete", "--id", "{job}"},
				},
				{
					name:  "the deleted job is gone",
					on:    onFixture,
					fails: true,
					cli:   []string{"client", "job", "get", "--id", "{job}", "--json"},
				},
				{
					name: "drain the agent",
					on:   onFixture,
					cli:  []string{"client", "agent", "drain", "--hostname", "{host}"},
				},
				agentState("Cordoned"),
				job("a job does not reach a drained agent", "timeout", 0),
				{
					name:  "a job to any agent is refused when no ready agent runs it",
					on:    onFixture,
					fails: true,
					cli: []string{
						"client",
						"node",
						"hostname",
						"get",
						"--target",
						"_any",
						"--json",
					},
					checks: []check{{
						path: "!stderr", op: "contains",
						want: "no ready agent runs hostname · get: 1 agent is cordoned",
					}},
				},
				{
					name: "undrain the agent",
					on:   onFixture,
					cli:  []string{"client", "agent", "undrain", "--hostname", "{host}"},
				},
				agentState("Ready"),
				job("a job reaches the undrained agent", "ok", 0),
			},
		},
	}
}

func natsCertScenarios() []scenario {
	return []scenario{
		{
			name:    "rotate the NATS server's certificate with no restart and no new join",
			writeOp: "NATS_CERT_ROTATE",
			steps: []step{
				{
					name: "the NATS server serves its self-signed certificate",
					cli:  []string{"client", "pki", "cert", "get", "--name", "nats", "--json"},
					// A cert_file of the operator, as the lab's NATS serves, is
					// refused: the suite's own server rotates its own.
					skipIf: &check{path: "source", op: "!=", want: "self-signed"},
				},
				{
					name:    "read the certificate",
					cli:     []string{"client", "pki", "nats", "get", "--json"},
					checks:  []check{{path: "current", op: "nonempty"}},
					capture: map[string]string{"before": "current"},
				},
				{
					name: "start a rotation",
					cli:  []string{"client", "pki", "nats", "rotate", "--json"},
					checks: []check{
						{path: "current", op: "==", want: "{before}"},
						{path: "requested_at", op: "nonempty"},
					},
				},
				{
					name: "NATS offers the next certificate, which the controller takes",
					wait: 30 * time.Second, pause: 2 * time.Second,
					cli: []string{"client", "pki", "nats", "get", "--json"},
					checks: []check{
						{path: "next", op: "nonempty"},
						{path: "next", op: "!=", want: "{before}"},
						{path: "agents[*].hostname", op: "nonempty"},
					},
					capture: map[string]string{"next": "next"},
				},
				{
					name: "the server switches when each agent trusts the next certificate",
					wait: 90 * time.Second, pause: 2 * time.Second,
					cli: []string{"client", "pki", "nats", "get", "--json"},
					checks: []check{
						{path: "current", op: "==", want: "{next}"},
						{path: "next", op: "empty"},
					},
				},
				{
					name:   "each agent is Ready on the new certificate",
					wait:   30 * time.Second,
					pause:  time.Second,
					cli:    []string{"client", "agent", "list", "--json"},
					checks: []check{{path: "items[*].state", op: "==", want: "Ready"}},
				},
				{
					name: "an agent runs a job after the switch",
					cli: []string{
						"client",
						"node",
						"hostname",
						"get",
						"--target",
						"{target}",
						"--json",
					},
					checks: []check{
						{path: "results[*].error", op: "empty"},
						{path: "results[*].name", op: "nonempty"},
					},
				},
				{
					name:      "a join string made after the switch pins the new certificate",
					ownServer: true,
					cli:       []string{"controller", "join", "token", "create", "--json"},
					checks:    []check{{path: "join", op: "contains", want: "fp={urlq:next}"}},
				},
			},
		},
	}
}

func deadLetterScenarios() []scenario {
	return []scenario{
		{
			name:             "a job whose record is gone ends at once, and is no dead letter",
			writeOp:          "JOB_RECORD_GONE",
			fixture:          true,
			fixtureAutoAdmit: true,
			// Each failed delivery goes again at once, and after two NATS
			// gives up: a message that the agent gave back would be a dead
			// letter in a few seconds.
			fixtureConsumer: map[string]any{
				"ack_wait":    "3s",
				"max_deliver": 2,
				"back_off":    []string{"1s"},
			},
			steps: []step{
				{name: "start an agent", start: "agent", keyDir: "{dir:agent}"},
				ready("the agent is Ready"),
				{name: "stop the agent", kill: "agent"},
				{
					name: "send a job that waits for the agent",
					on:   onFixture,
					cli: []string{
						"client", "node", "hostname", "get", "--target", "{host}",
						"--no-wait", "--json",
					},
					checks:  []check{{path: "job_id", op: "nonempty"}},
					capture: map[string]string{"job": "job_id"},
				},
				{
					name: "delete the job, so its message has no record",
					on:   onFixture,
					cli:  []string{"client", "job", "delete", "--id", "{job}"},
				},
				{
					name: "start the agent again, which gets the message", start: "again",
					keyDir: "{dir:agent}",
					// A message that the agent gave back would be a dead
					// letter in this time.
					pause: 10 * time.Second,
				},
				ready("the agent is Ready again"),
				{
					name:   "the message ended at once, so the dead letter list is empty",
					on:     onFixture,
					cli:    []string{"client", "job", "deadletter", "list", "--json"},
					checks: []check{{path: "total_items", op: "==", want: "0"}},
				},
			},
		},
		{
			name:             "a job that its agent never acks becomes a dead letter, which retry runs again",
			writeOp:          "DEAD_LETTER",
			fixture:          true,
			fixtureAutoAdmit: true,
			// A delivery that is not acked in 3s goes again, and after two
			// deliveries NATS gives up on it: the DLQ stream keeps its advisory.
			fixtureConsumer: map[string]any{
				"ack_wait":    "3s",
				"max_deliver": 2,
				"back_off":    []string{"1s"},
			},
			steps: []step{
				{name: "start an agent", start: "agent", keyDir: "{dir:agent}"},
				ready("the agent is Ready"),
				// The job is a ping of an address that does not answer: the
				// agent runs it for 6s, three requests of 2s, with no root.
				// The agent of a fixture runs as root, and the broker runs a
				// command only for the agent as osapi.
				{
					name:       "send a job that runs long",
					on:         onFixture,
					background: true,
					pause:      2 * time.Second,
					cli: []string{
						"client",
						"node",
						"connectivity",
						"ping",
						"--target",
						"{host}",
						"--address",
						"192.0.2.1",
					},
				},
				{name: "kill the agent while it runs the job", kill: "agent"},
				// The delivery goes again once back_off ends: the new agent runs
				// it, and is killed while it does, before the 6s of the ping end.
				{
					name: "start the agent again, to take the job again", start: "again",
					keyDir: "{dir:agent}", pause: 4 * time.Second,
				},
				{name: "kill the agent again", kill: "again"},
				// NATS gives up on a pull consumer's message when an agent asks
				// for it once more: the third agent's fetch makes the advisory.
				{name: "start the agent for the retry", start: "third", keyDir: "{dir:agent}"},
				{
					name:  "NATS gives up after two deliveries",
					on:    onFixture,
					wait:  60 * time.Second,
					pause: 2 * time.Second,
					cli:   []string{"client", "job", "deadletter", "list", "--json"},
					checks: []check{
						{path: "items[0].deliveries", op: "==", want: "2"},
						{path: "items[0].job_id", op: "nonempty"},
						{path: "items[0].consumer", op: "nonempty"},
					},
					capture: map[string]string{"dead": "items[0].job_id", "seq": "items[0].seq"},
				},
				// The dead-letters reconciler runs each 10 seconds, and keeps
				// a record of the job while the store has it.
				{
					name:  "the dead letter has its job, while the store has the job",
					on:    onFixture,
					pause: 12 * time.Second,
					cli: []string{
						"client", "job", "deadletter", "get", "--seq", "{seq}", "--json",
					},
					checks: []check{
						{path: "job_id", op: "==", want: "{dead}"},
						{path: "operation.words", op: "nonempty"},
						{path: "target", op: "nonempty"},
						{path: "job_status", op: "nonempty"},
					},
				},
				ready("the agent is Ready for the retry"),
				{
					name: "retry the dead job", on: onFixture,
					cli:     []string{"client", "job", "retry", "--id", "{dead}", "--json"},
					checks:  []check{{path: "job_id", op: "!=", want: "{dead}"}},
					capture: map[string]string{"retried": "job_id"},
				},
				{
					name: "the retry is a job of its own", on: onFixture,
					cli:    []string{"client", "job", "get", "--id", "{retried}", "--json"},
					checks: []check{{path: "id", op: "==", want: "{retried}"}},
				},
				{
					name: "delete the dead job",
					on:   onFixture,
					cli:  []string{"client", "job", "delete", "--id", "{dead}"},
				},
				{
					name:  "the dead job is gone",
					on:    onFixture,
					fails: true,
					cli:   []string{"client", "job", "get", "--id", "{dead}", "--json"},
				},
				{
					name: "the dead letter keeps its job from its record after the job is gone",
					on:   onFixture,
					cli: []string{
						"client", "job", "deadletter", "get", "--seq", "{seq}", "--json",
					},
					checks: []check{
						{path: "job_id", op: "==", want: "{dead}"},
						{path: "operation.words", op: "nonempty"},
						{path: "target", op: "nonempty"},
						// The store does not have the job any more.
						{path: "", op: "absent", want: "job_status"},
					},
				},
				{
					name:  "a dead letter that the stream does not have is not found",
					on:    onFixture,
					fails: true,
					cli: []string{
						"client", "job", "deadletter", "get", "--seq", "999999", "--json",
					},
					checks: []check{{path: "!stderr", op: "contains", want: "not found"}},
				},
			},
		},
	}
}
