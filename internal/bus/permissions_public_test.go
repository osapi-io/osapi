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

package bus_test

import (
	"strings"
	"testing"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
)

type PermissionsPublicTestSuite struct {
	suite.Suite
	cfg config.NATS
}

func (s *PermissionsPublicTestSuite) SetupTest() {
	s.cfg = config.NATS{
		Stream:     config.NATSStream{Name: "JOBS", Subjects: "jobs.>"},
		KV:         config.NATSKV{Bucket: "job-queue"},
		Registry:   config.NATSRegistry{Bucket: "agent-registry"},
		Facts:      config.NATSFacts{Bucket: "agent-facts"},
		State:      config.NATSState{Bucket: "agent-state"},
		FileState:  config.NATSFileState{Bucket: "file-state"},
		Enrollment: config.NATSEnrollment{Bucket: "enrollment"},
		Secrets:    config.NATSSecrets{Bucket: "secrets"},
		Reconcile:  config.NATSReconcile{Bucket: "reconcile"},
		Cluster:    config.NATSCluster{Bucket: "cluster"},
		Objects:    config.NATSObjects{Bucket: "file-objects"},
		Audit:      config.NATSAudit{Stream: "AUDIT", Subject: "audit"},
	}
}

// allows reports whether one of patterns matches subject, as NATS matches
// them: * is one token, > is one or more at the end.
func allows(
	patterns []string,
	subject string,
) bool {
	for _, p := range patterns {
		pt, st := strings.Split(p, "."), strings.Split(subject, ".")
		ok := true
		for i, tok := range pt {
			if tok == ">" {
				ok = len(st) > i
				break
			}
			if i >= len(st) || (tok != "*" && tok != st[i]) {
				ok = false
				break
			}
			if i == len(pt)-1 && len(st) != len(pt) {
				ok = false
			}
		}
		if ok {
			return true
		}
	}

	return false
}

// refused is each subject that no pattern of patterns allows.
func (s *PermissionsPublicTestSuite) TestControllerKeyPermissions() {
	tests := []struct {
		name      string
		namespace string
		user      string
		want      bus.Permissions
	}{
		{
			name:      "the credential sends the key, and reads its own reply only",
			namespace: "osapi",
			user:      "UABC",
			want: bus.Permissions{
				Publish:   []string{"osapi.controller.key"},
				Subscribe: []string{"_INBOX_ck_UABC.>"},
			},
		},
		{
			name: "when there is no namespace, the subject has no prefix",
			user: "UABC",
			want: bus.Permissions{
				Publish:   []string{"controller.key"},
				Subscribe: []string{"_INBOX_ck_UABC.>"},
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			p := bus.ControllerKeyPermissions(tc.namespace, tc.user)
			s.Equal(tc.want, p)
			s.Empty(granted(p.Subscribe, "_INBOX.abc", "_INBOX_ck_UOTHER.x"))
		})
	}
}

func refused(
	patterns []string,
	subjects ...string,
) []string {
	var out []string
	for _, subj := range subjects {
		if !allows(patterns, subj) {
			out = append(out, subj)
		}
	}

	return out
}

// granted is each subject that a pattern of patterns allows.
func granted(
	patterns []string,
	subjects ...string,
) []string {
	var out []string
	for _, subj := range subjects {
		if allows(patterns, subj) {
			out = append(out, subj)
		}
	}

	return out
}

// malformed is each subject that has an empty token, or a bucket or stream
// with no name.
func malformed(
	subjects []string,
) []string {
	var out []string
	for _, subj := range subjects {
		if strings.Contains(subj, "..") || strings.HasSuffix(subj, ".") ||
			strings.Contains(subj, "KV_.") || strings.Contains(subj, "OBJ_.") ||
			strings.Contains(subj, "osapi-.") {
			out = append(out, subj)
		}
	}

	return out
}

func (s *PermissionsPublicTestSuite) TestRolePermissions() {
	type test struct {
		name         string
		role         bus.Role
		namespace    string
		cfg          *config.NATS
		validateFunc func(p bus.Permissions, err error)
	}
	tests := make([]test, 0, 7+len(bus.Roles))
	tests = append(tests, []test{
		{
			name:      "an agent takes jobs, writes its buckets, reads its signed config and asks to enroll",
			role:      bus.RoleAgent,
			namespace: "osapi",
			validateFunc: func(p bus.Permissions, err error) {
				s.Require().NoError(err)
				own := p.ForMachine("m1").Publish
				s.Empty(refused(
					own,
					"$JS.API.INFO",
					"$JS.API.STREAM.INFO.osapi-JOBS",
					"$JS.API.CONSUMER.DURABLE.CREATE.osapi-JOBS.jobs-agent_query_m1",
					"$JS.API.CONSUMER.CREATE.osapi-JOBS.jobs-agent_query_m1",
					"$JS.API.CONSUMER.CREATE.osapi-JOBS.jobs-agent_query_any.osapi.jobs.query._any",
					"$JS.API.CONSUMER.INFO.osapi-JOBS.jobs-agent_modify_m1",
					"$JS.API.CONSUMER.DELETE.osapi-JOBS.jobs-agent_modify_any",
					"$JS.API.CONSUMER.MSG.NEXT.osapi-JOBS.jobs-agent_query_m1",
					"$JS.ACK.osapi-JOBS.jobs-agent_query_m1.1.2.3.4.5",
					"$JS.ACK.osapi-JOBS.jobs-agent_modify_any.1.2.3.4.5",
					"$KV.osapi-agent-registry.agents.m1",
					"$KV.osapi-agent-facts.facts.m1",
					"$KV.osapi-job-queue.status.j1.started.m1.1797798665123456789",
					"$KV.osapi-job-queue.responses.j1.m1.1797798665123456789",
					"$KV.osapi-job-queue.pending.j1.m1",
					"$KV.osapi-job-queue.cut.j1.m1",
					"$KV.osapi-agent-state.seen.m1",
					"$KV.osapi-agent-state.timeline.m1.started.1797798665123456789",
					"$KV.osapi-file-state.m1.9b74",
					"$JS.API.DIRECT.GET.KV_osapi-file-state.x",
					"$JS.API.CONSUMER.CREATE.KV_osapi-job-queue.x.y",
					"$JS.API.STREAM.INFO.OBJ_osapi-file-objects",
					"$JS.API.STREAM.INFO.KV_osapi-reconcile",
					"$JS.API.DIRECT.GET.KV_osapi-reconcile.$KV.osapi-reconcile.drain.m1",
					"$JS.API.DIRECT.GET.KV_osapi-reconcile.$KV.osapi-reconcile.agent-config.m1",
					"$JS.API.DIRECT.GET.KV_osapi-reconcile.$KV.osapi-reconcile.extension-approvals",
					"$JS.API.DIRECT.GET.KV_osapi-reconcile.$KV.osapi-reconcile.build-keys",
					"$JS.API.DIRECT.GET.KV_osapi-reconcile.$KV.osapi-reconcile.build-signature.9b74",
					"osapi.enroll.request",
					"osapi.join.renew",
					"osapi.join.rotate",
				))
				// The agent writes no key and uses no consumer of another
				// host, and cannot drain a host.
				s.Empty(granted(
					own,
					"$KV.osapi-agent-registry.agents.m2",
					"$KV.osapi-agent-facts.facts.m2",
					"$KV.osapi-job-queue.jobs.j1",
					"$KV.osapi-job-queue.status.j1.completed.m2.1797798665123456789",
					"$KV.osapi-job-queue.responses.j1.m2.1797798665123456789",
					"$KV.osapi-job-queue.pending.j1.m2",
					"$KV.osapi-job-queue.cut.j1.m2",
					"$KV.osapi-agent-state.seen.m2",
					"$KV.osapi-agent-state.timeline.m2.admitted.1797798665123456789",
					"$KV.osapi-agent-state.drain.m1",
					"$KV.osapi-agent-state.component.controller.hub.started.1797798665123456789",
					"$KV.osapi-file-state.m2.9b74",
					"$KV.osapi-reconcile.drain.m1",
					"$JS.API.DIRECT.GET.KV_osapi-reconcile.$KV.osapi-reconcile.drain.m2",
					"$JS.API.CONSUMER.DELETE.osapi-JOBS.jobs-agent_query_m2",
					"$JS.API.CONSUMER.CREATE.osapi-JOBS.jobs-agent_query_m2",
					"$JS.API.CONSUMER.MSG.NEXT.osapi-JOBS.jobs-agent_modify_m2",
					"$JS.ACK.osapi-JOBS.jobs-agent_query_m2.1.2.3.4.5",
					"$JS.API.CONSUMER.LIST.osapi-JOBS",
					"$JS.API.CONSUMER.NAMES.osapi-JOBS",
					"$JS.API.DIRECT.GET.osapi-JOBS.x",
				))
				// A user that the agents share writes the keys of each
				// machine, as the server cannot tell them apart.
				shared := p.ForAnyMachine().Publish
				s.Empty(refused(
					shared,
					"$KV.osapi-agent-registry.agents.m2",
					"$KV.osapi-job-queue.status.j1.completed.m2.1797798665123456789",
					"$JS.API.CONSUMER.MSG.NEXT.osapi-JOBS.jobs-agent_modify_m2",
					"$JS.API.DIRECT.GET.KV_osapi-reconcile.$KV.osapi-reconcile.drain.m2",
				))
				s.Empty(granted(shared, "$KV.osapi-reconcile.drain.m1"))
				for _, subj := range append(p.ForMachine("m1").Publish, shared...) {
					s.NotContains(subj, bus.MachineTemplate)
				}
				s.Empty(granted(
					p.Publish,
					"$JS.API.STREAM.UPDATE.KV_osapi-file-state",
					"$JS.API.STREAM.CREATE.OBJ_osapi-file-objects",
					"$JS.API.STREAM.DELETE.osapi-JOBS",
					"$KV.osapi-secrets.x",
					"$KV.osapi-enrollment.x",
					"$KV.osapi-reconcile.lease.hostname",
					"$KV.osapi-reconcile.agent-config.m1",
					"$KV.osapi-reconcile.extension-approvals",
					"$KV.osapi-reconcile.build-keys",
					"$KV.osapi-reconcile.build-signature.9b74",
					"$JS.API.DIRECT.GET.KV_osapi-reconcile.lease.hostname",
					"$JS.API.DIRECT.GET.KV_osapi-reconcile.$KV.osapi-reconcile.agent-config-version.m1",
					"$JS.API.CONSUMER.CREATE.KV_osapi-reconcile.x",
					"$KV.osapi-cluster.spec",
					"$JS.API.DIRECT.GET.KV_osapi-cluster.spec",
					"$O.osapi-file-objects.x",
					"osapi.jobs.modify.host.m2",
					"osapi.audit.x",
					"osapi.enroll.response.m1",
				))
				// Each agent reads only its own inbox.
				s.Contains(p.Subscribe, "_INBOX_agent_{{subject()}}.>")
				inbox := p.ForUser("UA1")
				s.Empty(
					refused(inbox.Subscribe, "_INBOX_agent_UA1.abc", "osapi.enroll.response.m1"),
				)
				s.Empty(
					granted(
						inbox.Subscribe,
						"_INBOX.abc",
						"_INBOX_agent_UB2.abc",
						"_INBOX_join_UA1.abc",
					),
				)
				s.Empty(granted(p.Subscribe, "osapi.enroll.request", "osapi.jobs.query._all"))
			},
		},
		{
			name:      "the controller sends jobs, audits and answers enrollment",
			role:      bus.RoleController,
			namespace: "osapi",
			validateFunc: func(p bus.Permissions, err error) {
				s.Require().NoError(err)
				s.Empty(refused(p.Publish,
					"osapi.jobs.modify.host.m1",
					"osapi.jobs.query._any",
					"osapi.audit.e1",
					"osapi.enroll.response.m1",
					"$KV.osapi-secrets.x",
					"$KV.osapi-enrollment.m1",
					"$KV.osapi-reconcile.lease.hostname",
					"$JS.API.DIRECT.GET.KV_osapi-reconcile.lease.hostname",
					"$JS.API.STREAM.UPDATE.KV_osapi-reconcile",
					"$KV.osapi-cluster.spec",
					"$JS.API.DIRECT.GET.KV_osapi-cluster.spec",
					"$JS.API.STREAM.UPDATE.KV_osapi-cluster",
					"$O.osapi-file-objects.M.x",
					"$JS.API.STREAM.PURGE.OBJ_osapi-file-objects",
					"$JS.API.STREAM.MSG.GET.osapi-AUDIT",
					// The dead letter list reads each advisory of the DLQ,
					// and the job message that it names.
					"$JS.API.STREAM.MSG.GET.osapi-JOBS-DLQ",
					"$JS.API.STREAM.MSG.GET.osapi-JOBS",
					"$JS.API.STREAM.UPDATE.OBJ_osapi-file-objects",
				))
				s.Empty(granted(p.Publish,
					"$JS.API.STREAM.DELETE.osapi-JOBS",
					"$JS.API.STREAM.UPDATE.osapi-JOBS",
					"osapi.enroll.request",
				))
				s.Empty(refused(p.Subscribe,
					"_INBOX.abc",
					"osapi.enroll.request",
					"osapi.join.request",
					"osapi.join.renew",
					"osapi.join.rotate",
				))
				s.Empty(granted(p.Subscribe, "osapi.jobs.query._all"))
			},
		},
		{
			name:      "the controller answers a request through the response permission only",
			role:      bus.RoleController,
			namespace: "osapi",
			validateFunc: func(p bus.Permissions, err error) {
				s.Require().NoError(err)
				s.True(p.Responses)
				s.Empty(granted(p.Publish, "_INBOX.abc"))
			},
		},
		{
			name:      "the join user sends the join request, and nothing else",
			role:      bus.RoleJoin,
			namespace: "osapi",
			validateFunc: func(p bus.Permissions, err error) {
				s.Require().NoError(err)
				s.Empty(refused(p.Publish, "osapi.join.request"))
				s.Empty(granted(p.Publish,
					"osapi.enroll.request",
					"$JS.API.INFO",
					"$KV.osapi-agent-registry.x",
					"$KV.osapi-reconcile.x",
				))
				// Each join user reads only its own inbox.
				s.Equal([]string{"_INBOX_join_{{subject()}}.>"}, p.Subscribe)
				own := p.ForUser("UJ1")
				s.Empty(refused(own.Subscribe, "_INBOX_join_UJ1.abc"))
				s.Empty(
					granted(
						own.Subscribe,
						"_INBOX.abc",
						"_INBOX_join_UJ2.abc",
						"osapi.join.request",
					),
				)
			},
		},
		{
			name:      "setup makes and updates each stream, reads the records of the state bucket, writes the offer of its certificate, its timeline and an audit entry, and nothing else",
			role:      bus.RoleSetup,
			namespace: "osapi",
			validateFunc: func(p bus.Permissions, err error) {
				s.Require().NoError(err)
				s.Empty(refused(p.Publish,
					"$JS.API.STREAM.CREATE.osapi-JOBS",
					"$JS.API.STREAM.UPDATE.osapi-JOBS-DLQ",
					"$JS.API.STREAM.UPDATE.osapi-AUDIT",
					"$JS.API.STREAM.CREATE.KV_osapi-secrets",
					"$JS.API.STREAM.UPDATE.OBJ_osapi-file-objects",
					"$KV.osapi-agent-registry.agents.server",
					"$JS.API.DIRECT.GET.KV_osapi-agent-state.$KV.osapi-agent-state.pki.controller",
					"$KV.osapi-agent-state.pki.cert.nats.offer",
					"$KV.osapi-agent-state.component.nats.hub.started.1797798665123456789",
					"osapi.audit.e1",
				))
				s.Empty(granted(p.Publish,
					"$KV.osapi-agent-state.pki.cert.nats",
					"$KV.osapi-agent-state.pki.controller",
					"$KV.osapi-agent-state.component.controller.hub.started.1797798665123456789",
					"$KV.osapi-agent-state.timeline.m1.started.1797798665123456789",
					"$JS.API.STREAM.DELETE.osapi-JOBS",
					"$KV.osapi-secrets.x",
					"osapi.jobs.modify._all",
					"osapi.controller.key",
				))
				s.Empty(refused(p.Subscribe, "_INBOX.abc", "osapi.controller.key"))
				s.True(p.Responses)
			},
		},
		{
			name: "when there is no namespace, the subjects have no prefix",
			role: bus.RoleAgent,
			validateFunc: func(p bus.Permissions, err error) {
				s.Require().NoError(err)
				s.Empty(refused(p.ForMachine("m1").Publish, "enroll.request",
					"$KV.agent-registry.agents.m1"))
			},
		},
		{
			name:      "when the role is not one of osapi, it is an error",
			role:      "admin",
			namespace: "osapi",
			validateFunc: func(_ bus.Permissions, err error) {
				s.ErrorIs(err, bus.ErrRole)
			},
		},
	}...)
	for _, role := range bus.Roles {
		tests = append(tests, test{
			name:      "when nothing is named, the " + string(role) + " has no empty token",
			role:      role,
			namespace: "osapi",
			cfg:       &config.NATS{},
			validateFunc: func(p bus.Permissions, err error) {
				s.Require().NoError(err)
				s.Empty(malformed(append(p.Publish, p.Subscribe...)))
			},
		})
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			cfg := s.cfg
			if tt.cfg != nil {
				cfg = *tt.cfg
			}
			tt.validateFunc(bus.RolePermissions(tt.role, tt.namespace, cfg))
		})
	}
}

func (s *PermissionsPublicTestSuite) TestCheckMachineID() {
	tests := []struct {
		name    string
		id      string
		wantErr bool
	}{
		{
			name: "the machine ID of /etc/machine-id is one token",
			id:   "eccbc87e4b5ce2fe28308fd9f2a7baf3",
		},
		{name: "an empty machine ID is refused", id: "", wantErr: true},
		{name: "a wildcard is refused", id: "*", wantErr: true},
		{name: "a tail wildcard is refused", id: ">", wantErr: true},
		{name: "more than one token is refused", id: "m1.x", wantErr: true},
		{name: "the dashes of a product UUID are one token", id: "4c4c4544-0042"},
		{name: "a space is refused", id: "m1 m2", wantErr: true},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := bus.CheckMachineID(tc.id)
			if tc.wantErr {
				s.ErrorIs(err, bus.ErrMachineID)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *PermissionsPublicTestSuite) TestForMachine() {
	// A list that is empty stays empty.
	p := bus.Permissions{Publish: []string{"$KV.b.agents." + bus.MachineTemplate}}.ForMachine("m1")
	s.Equal([]string{"$KV.b.agents.m1"}, p.Publish)
	s.Empty(p.Subscribe)
}

// Two public nkeys of users.
const (
	agentNKey = "UDXU4RCSJNZOIQHZNWXHXORDPRTGNJAHAHFRGZNEEJCPQTT2M7NLCNF4"
	otherNKey = "UCQC4ORR5JFIBTV44AGMNY5Q7UNSLDBQIQZ3SS3JAG4JMBZTEDZHRMYX"
)

func (s *PermissionsPublicTestSuite) TestApplyRoles() {
	tests := []struct {
		name         string
		auth         config.NATSServerAuth
		validateFunc func(opts *natsserver.Options, err error)
	}{
		{
			name: "a user with a role gets its permissions, one without keeps each subject",
			auth: config.NATSServerAuth{Type: "user_pass", Users: []config.NATSServerUser{
				{Username: "agent", Password: "a", Role: "agent"},
				{Username: "admin", Password: "b"},
			}},
			validateFunc: func(opts *natsserver.Options, err error) {
				s.Require().NoError(err)
				s.Require().NotNil(opts.Users[0].Permissions)
				s.True(allows(opts.Users[0].Permissions.Publish.Allow, "osapi.enroll.request"))
				s.False(allows(opts.Users[0].Permissions.Publish.Allow, "osapi.jobs.modify._all"))
				// The inbox of the user names it.
				s.True(allows(opts.Users[0].Permissions.Subscribe.Allow, "_INBOX_agent_agent.x"))
				s.False(allows(opts.Users[0].Permissions.Subscribe.Allow, "_INBOX.x"))
				// An agent answers no request.
				s.Nil(opts.Users[0].Permissions.Response)
				s.Nil(opts.Users[1].Permissions)
			},
		},
		{
			name: "the controller answers one message for each request",
			auth: config.NATSServerAuth{Type: "user_pass", Users: []config.NATSServerUser{
				{Username: "c", Password: "p", Role: "controller"},
			}},
			validateFunc: func(opts *natsserver.Options, err error) {
				s.Require().NoError(err)
				s.Require().NotNil(opts.Users[0].Permissions.Response)
				s.Equal(1, opts.Users[0].Permissions.Response.MaxMsgs)
			},
		},
		{
			name: "an nkey with a role gets its permissions, one without keeps each subject",
			auth: config.NATSServerAuth{
				Type:      "nkey",
				NKeys:     []string{agentNKey, otherNKey},
				NKeyRoles: map[string]string{agentNKey: "agent"},
			},
			validateFunc: func(opts *natsserver.Options, err error) {
				s.Require().NoError(err)
				s.Require().Len(opts.Nkeys, 2)
				s.Require().NotNil(opts.Nkeys[0].Permissions)
				s.True(allows(opts.Nkeys[0].Permissions.Publish.Allow, "osapi.enroll.request"))
				s.True(
					allows(
						opts.Nkeys[0].Permissions.Subscribe.Allow,
						"_INBOX_agent_"+agentNKey+".x",
					),
				)
				s.Nil(opts.Nkeys[1].Permissions)
			},
		},
		{
			name: "an nkey with a role that osapi does not have is an error",
			auth: config.NATSServerAuth{
				Type:      "nkey",
				NKeys:     []string{agentNKey},
				NKeyRoles: map[string]string{agentNKey: "admin"},
			},
			validateFunc: func(_ *natsserver.Options, err error) {
				s.ErrorContains(err, "nkey "+agentNKey+": no such role")
			},
		},
		{
			name: "an unknown role is an error",
			auth: config.NATSServerAuth{Type: "user_pass", Users: []config.NATSServerUser{
				{Username: "x", Password: "a", Role: "admin"},
			}},
			validateFunc: func(_ *natsserver.Options, err error) {
				s.ErrorContains(err, "user x: no such role")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			opts, err := bus.ServerOptions(
				"127.0.0.1",
				4222,
				"",
				tt.auth,
				config.ServerTLS{},
				"",
				"",
			)
			s.Require().NoError(err)
			tt.validateFunc(opts, bus.ApplyRoles(opts, tt.auth, "osapi", s.cfg))
		})
	}
}

func TestPermissionsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PermissionsPublicTestSuite))
}
