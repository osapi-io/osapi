//go:build integration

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

import (
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/command"
	"github.com/osapi-io/osapi/internal/initsys"
)

// TestPrivileged runs agent privileged disable and enable as root on the
// host of the suite's own server: the broker refuses a write of a behavior
// that is not enabled, and does it again once it is enabled, enabling a
// behavior with a group adds the group to the agent's unit, and an enable
// gives the broker the runtime of the config of the agent. It changes what
// each other test can do, so it runs only with OSAPI_INTEGRATION_PRIVILEGED=1,
// in a run of its own (osapi-io/osapi#1949).
func (s *BehaviorSmokeSuite) TestPrivileged() {
	if os.Getenv("OSAPI_INTEGRATION_PRIVILEGED") != "1" {
		s.T().Skip("changes the enabled list of the broker: set OSAPI_INTEGRATION_PRIVILEGED=1")
	}
	if !serviceAgent() {
		s.T().Skip("needs root and the suite's own server under its real units")
	}

	s.Run(
		"the broker refuses a behavior that is not enabled, and runs it again once it is",
		func() {
			b := behavior.Lookup("sysctl")
			s.Require().NotNil(b)
			m := b.Method("create")
			s.Require().NotNil(m)
			ex := m.Examples[0]
			cl := commandLine(b, m, ex.Input)
			s.reset(b, ex.Input)
			defer s.reset(b, ex.Input)

			s.privileged("disable", "sysctl")
			defer s.privileged("enable", "sysctl")
			stdout, _, code := runCLIStdin(cl.Stdin, cl.Args...)
			if code == 0 {
				var body struct {
					Results []map[string]any `json:"results"`
				}
				s.Require().NoError(parseJSON(stdout, &body))
				for _, r := range body.Results {
					s.NotEqual("ok", r["status"])
				}
			}

			s.privileged("enable", "sysctl")
			for _, r := range s.results(cl) {
				s.Equal("ok", r["status"])
			}
		},
	)

	s.Run("the journal record of the broker names the job, the person and the trace", func() {
		b := behavior.Lookup("sysctl")
		s.Require().NotNil(b)
		m := b.Method("create")
		s.Require().NotNil(m)
		ex := m.Examples[0]
		cl := commandLine(b, m, ex.Input)
		s.reset(b, ex.Input)
		defer s.reset(b, ex.Input)
		stdout, stderr, code := runCLIStdin(cl.Stdin, cl.Args...)
		s.Require().NoError(exitError(code, stderr))
		var body struct {
			JobID string `json:"job_id"`
		}
		s.Require().NoError(parseJSON(stdout, &body))
		s.Require().NotEmpty(body.JobID)
		records := brokerRecords(s, body.JobID)
		s.Require().NotEmpty(records)
		for _, r := range records {
			s.Equal(body.JobID, r["OSAPI_JOB_ID"])
			s.NotEmpty(r["OSAPI_REQUESTED_BY"])
			s.NotEmpty(r["OSAPI_PEER_UID"])
			s.NotEmpty(r["OSAPI_DURATION_MS"])
		}
	})
	s.Run("a host whose enabled list does not name command refuses command exec", func() {
		b := behavior.Lookup("command")
		s.Require().NotNil(b)
		cl := commandLine(b, b.Method("exec"), command.ExecInput{Command: "true"})

		s.privileged("disable", "command")
		defer s.privileged("enable", "command")
		// results fails each row that is not ok, so this row reads the
		// output itself: its rows must be failed.
		stdout, stderr, code := runCLIStdin(cl.Stdin, cl.Args...)
		s.Require().NoError(exitError(code, stderr))
		var body struct {
			Results []map[string]any `json:"results"`
		}
		s.Require().NoError(parseJSON(stdout, &body))
		s.Require().NotEmpty(body.Results)
		for _, r := range body.Results {
			s.Equal("failed", r["status"])
			s.Contains(r["error"], "osapi agent privileged enable --name command")
		}
	})
	s.Run("the journal record of command exec has the digest of the arguments", func() {
		b := behavior.Lookup("command")
		s.Require().NotNil(b)
		const marker = "osapi-1910-marker"
		cl := commandLine(b, b.Method("exec"),
			command.ExecInput{Command: "echo", Args: []string{marker}})
		stdout, stderr, code := runCLIStdin(cl.Stdin, cl.Args...)
		s.Require().NoError(exitError(code, stderr))
		var body struct {
			JobID string `json:"job_id"`
		}
		s.Require().NoError(parseJSON(stdout, &body))
		records := brokerRecords(s, body.JobID)
		s.Require().NotEmpty(records)
		for _, r := range records {
			for _, v := range r {
				s.NotContains(v, marker)
			}
		}
	})
	s.Run("enabling a behavior with a group adds the group to the agent's unit", func() {
		// The unit keeps a group while one enabled behavior grants it, also
		// through a behavior that it requires, as many require service. The
		// disable names each behavior of the registry that grants it.
		const group = "systemd-journal"
		var names []string
		for _, b := range behavior.All() {
			if slices.Contains(behavior.GroupsOf([]string{b.Name}), group) {
				names = append(names, b.Name)
			}
		}
		s.Require().NotEmpty(names)
		joined := strings.Join(names, ",")

		s.privileged("disable", joined)
		defer s.privileged("enable", joined)
		s.NotContains(agentGroups(s), group)

		s.privileged("enable", joined)
		s.Contains(agentGroups(s), group)
	})
	s.Run("an enable gives the broker the runtime of the config of the agent", func() {
		stdout, stderr, code := runService(
			"-f", serviceConfig, "config", "get", "--key", "agent.broker.runtime", "--json",
		)
		s.Require().NoError(exitError(code, stderr))
		var out struct {
			Setting struct {
				Value string `json:"value"`
			} `json:"setting"`
		}
		s.Require().NoError(parseJSON(stdout, &out))
		s.Require().NotEmpty(out.Setting.Value)

		s.privileged("enable", "sysctl")
		unit, err := exec.Command("systemctl", "cat", initsys.BrokerServiceName).Output()
		s.Require().NoError(err)
		s.Contains(string(unit), "agent privileged serve --runtime "+out.Setting.Value+"\n")
	})
}

// privileged runs agent privileged verb --name names as root. A change of
// the agent's groups restarts the agent, so it then waits for a new
// process of the agent's unit, and for the agent to answer again.
func (s *BehaviorSmokeSuite) privileged(
	verb string,
	names string,
) {
	before := agentPID(s)
	stdout, stderr, code := runService("agent", "privileged", verb, "--name", names, "--json")
	s.Require().NoError(exitError(code, stderr))
	var out struct {
		Next string `json:"next"`
	}
	s.Require().NoError(parseJSON(stdout, &out))
	if out.Next != "" {
		deadline := time.Now().Add(60 * time.Second)
		for agentPID(s) == before && time.Now().Before(deadline) {
			time.Sleep(500 * time.Millisecond)
		}
		s.Require().NotEqual(before, agentPID(s))
	}
	s.Require().NoError(waitForAgent(60 * time.Second))
}

// brokerRecords are the journal records of the root broker for the job
// jobID, as fields. The journal can write a record a moment after the job
// answers, so it reads again for some seconds.
func brokerRecords(
	s *BehaviorSmokeSuite,
	jobID string,
) []map[string]string {
	var records []map[string]string
	deadline := time.Now().Add(15 * time.Second)
	for len(records) == 0 && time.Now().Before(deadline) {
		out, err := exec.Command("journalctl", "-o", "json", "--no-pager",
			"SYSLOG_IDENTIFIER=osapi-privileged", "OSAPI_JOB_ID="+jobID).Output()
		s.Require().NoError(err)
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if line == "" {
				continue
			}
			r := map[string]string{}
			s.Require().NoError(json.Unmarshal([]byte(line), &r))
			records = append(records, r)
		}
		if len(records) == 0 {
			time.Sleep(time.Second)
		}
	}

	return records
}

// agentPID is the main process of the agent's unit.
func agentPID(
	s *BehaviorSmokeSuite,
) string {
	out, err := exec.Command(
		"systemctl", "show", "osapi-agent", "--property", "MainPID", "--value",
	).Output()
	s.Require().NoError(err)

	return strings.TrimSpace(string(out))
}

// agentGroups are the supplementary groups of the agent's unit.
func agentGroups(
	s *BehaviorSmokeSuite,
) []string {
	out, err := exec.Command(
		"systemctl", "show", "osapi-agent", "--property", "SupplementaryGroups", "--value",
	).Output()
	s.Require().NoError(err)

	return strings.Fields(string(out))
}
