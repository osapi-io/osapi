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
package health_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/buildkey"
	buildkeymocks "github.com/osapi-io/osapi/internal/buildkey/mocks"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	"github.com/osapi-io/osapi/internal/controller/endpoints/health"
	"github.com/osapi-io/osapi/internal/controller/endpoints/health/gen"
	"github.com/osapi-io/osapi/internal/controller/endpoints/health/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-health-group"}

var degraded = health.StatusResponse{
	Status:  "degraded",
	Checks:  []health.Check{{Name: "nats", Status: "error", Error: "nats down"}},
	Version: "0.1.0",
	Uptime:  "1m0s",
}

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl     *gomock.Controller
	reporter *mocks.MockReporter
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.reporter = mocks.NewMockReporter(s.ctrl)
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func (s *MethodsPublicTestSuite) TestLiveness() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "it is ok",
			validateFunc: func() {
				got, err := health.Liveness(
					context.Background(),
					health.Deps{},
					health.LivenessInput{},
				)
				s.Require().NoError(err)
				s.Equal(health.Response{Status: "ok"}, got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodsPublicTestSuite) TestReady() {
	tests := []struct {
		name         string
		err          error
		validateFunc func(health.ReadyResponse, error)
	}{
		{
			name: "when the dependencies answer, it is ready",
			validateFunc: func(got health.ReadyResponse, err error) {
				s.Require().NoError(err)
				s.Equal(health.ReadyResponse{Status: "ready"}, got)
			},
		},
		{
			name: "when a dependency fails, it answers 503 without the cause, which a probe with no token reads",
			err:  errors.New("nats: no servers available for connection to nats://192.0.2.9:4222"),
			validateFunc: func(got health.ReadyResponse, err error) {
				var answer *endpoint.AnswerError
				s.Require().ErrorAs(err, &answer)
				s.Equal(http.StatusServiceUnavailable, answer.Code)
				s.Equal(health.ReadyResponse{
					Status: "not_ready",
					Error:  "a dependency of the controller failed its check: the controller log has the cause",
				}, got)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.reporter.EXPECT().Ready(gomock.Any()).Return(tc.err)
			tc.validateFunc(health.Ready(context.Background(),
				health.Deps{Health: s.reporter}, health.ReadyInput{}))
		})
	}
}

// backup is an extension of a controller, and verified is backup with the
// status of its hash.
var (
	backup = types.Extension{
		Name: "acme.backup", Kind: types.ExtensionEndpoint,
		Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0", Sum: "h1:a=",
	}
	verified = types.Extension{
		Name: "acme.backup", Kind: types.ExtensionEndpoint,
		Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0", Sum: "h1:a=",
		SumStatus: types.SumVerified,
	}
)

func (s *MethodsPublicTestSuite) TestStatus() {
	// registry has a component of each type, with two agents.
	registry := health.StatusResponse{
		Agents: &health.AgentStats{Total: 2, Ready: 2},
		Registry: []health.ComponentEntry{
			{
				Type:       "controller",
				Hostname:   "hub",
				Components: []health.ComponentEntry{{Type: "api", Status: "ok"}},
			},
			{Type: "nats", Hostname: "hub"},
			{Type: "agent", Hostname: "web-01"},
			{Type: "agent", Hostname: "web-02"},
		},
	}
	// hosts checks the hosts of the registry that Status answers.
	hosts := func(want ...string) func(health.StatusResponse) {
		return func(got health.StatusResponse) {
			s.NotNil(got.Registry)
			names := make([]string, 0, len(got.Registry))
			for _, e := range got.Registry {
				names = append(names, e.Hostname)
			}
			s.Equal(append([]string{}, want...), names)
		}
	}

	// expiring is a list of certificates that expire soon or that expired.
	expiring := func(context.Context) ([]health.Cert, error) {
		return []health.Cert{
			{Hostname: "web-01", Name: "api", DaysLeft: 5},
			{Hostname: "web-02", Name: "agent", DaysLeft: 1},
			{Hostname: "hub", Name: "nats", Expired: true},
		}, nil
	}
	pkiRead := map[types.Permission]bool{types.PermPkiRead: true}
	// agentsBehind has fewer agents Ready than admitted.
	agentsBehind := health.AgentStats{Total: 2, Ready: 2, Admitted: 3}
	// yes and no are the fips_approved of a process.
	yes, no := true, false

	tests := []struct {
		name      string
		resp      health.StatusResponse
		component types.ComponentType
		scope     []string
		perms     map[types.Permission]bool
		certs     func(context.Context) ([]health.Cert, error)
		// extensions, when set, checks the hash of each extension.
		extensions func() health.Extensions
		// denials, when set, reads the deny list.
		denials func() health.Denials
		// builds, when set, reads the signatures of the fleet.
		builds func() buildkey.Signatures
		// records, when set, counts the records that the controller ignored.
		records      []job.IgnoredRecord
		validateFunc func(got health.StatusResponse)
	}{
		{
			name: "when the controller ignored records of an admitted machine, a line names the host, the kind and the reason",
			resp: health.StatusResponse{Status: "ok"},
			records: []job.IgnoredRecord{
				{
					MachineID: "m1",
					Hostname:  "web-01",
					Kind:      "registration",
					Reason:    "bad signature",
					Count:     2,
				},
				{
					MachineID: "m1",
					Hostname:  "web-01",
					Kind:      "timeline",
					Reason:    "no signature",
					Count:     1,
				},
			},
			validateFunc: func(got health.StatusResponse) {
				s.Equal([]health.Attention{
					{
						Tone:     "warn",
						Kind:     "agent",
						Hostname: "web-01",
						Name:     "registration",
						Text:     "web-01: the controller ignored 2 registration records: bad signature",
					},
					{
						Tone: "warn", Kind: "agent", Hostname: "web-01", Name: "timeline",
						Text: "web-01: the controller ignored 1 timeline record: no signature",
					},
				}, got.Attention)
			},
		},
		{
			name:  "when the token does not see a host, it gets no line of its records",
			resp:  health.StatusResponse{Status: "ok"},
			scope: []string{"web-02"},
			records: []job.IgnoredRecord{
				{MachineID: "m1", Hostname: "web-01", Kind: "facts", Reason: "replay", Count: 1},
				{MachineID: "m2", Hostname: "web-02", Kind: "facts", Reason: "replay", Count: 1},
			},
			validateFunc: func(got health.StatusResponse) {
				s.Len(got.Attention, 1)
				s.Equal("web-02", got.Attention[0].Hostname)
			},
		},
		{
			name:      "when the request is of a different component, it gets no line of the records",
			resp:      health.StatusResponse{Status: "ok"},
			component: "nats",
			records: []job.IgnoredRecord{
				{MachineID: "m1", Hostname: "web-01", Kind: "seen", Reason: "replay", Count: 1},
			},
			validateFunc: func(got health.StatusResponse) {
				s.Empty(got.Attention)
			},
		},
		{
			name: "when a key of the fleet signed the binary of a controller, its row says who built it",
			resp: health.StatusResponse{Registry: []health.ComponentEntry{
				{Type: "controller", Hostname: "hub", BinarySHA256: "9b74c989"},
				{Type: "agent", Hostname: "web-01"},
			}},
			builds: func() buildkey.Signatures {
				m := buildkeymocks.NewMockSignatures(s.ctrl)
				m.EXPECT().BuildSignature(gomock.Any(), "9b74c989").
					Return(types.BuildSignature{Key: 2}, nil)
				m.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{{Number: 2}}, nil)

				return m
			},
			validateFunc: func(got health.StatusResponse) {
				s.Equal("built by this fleet, key 2", got.Registry[0].Build)
				s.Empty(got.Registry[1].Build)
			},
		},
		{
			name: "when the controller gives no signatures, the rows have no words of the build",
			resp: health.StatusResponse{Registry: []health.ComponentEntry{
				{Type: "controller", Hostname: "hub", BinarySHA256: "9b74c989"},
			}},
			validateFunc: func(got health.StatusResponse) {
				s.Empty(got.Registry[0].Build)
			},
		},
		{
			name: "when a controller has extensions, its row has them with the status of each hash",
			resp: health.StatusResponse{Registry: []health.ComponentEntry{
				{Type: "controller", Hostname: "hub", Extensions: []types.Extension{backup}},
				{Type: "agent", Hostname: "web-01"},
			}},
			extensions: func() health.Extensions {
				m := mocks.NewMockExtensions(s.ctrl)
				m.EXPECT().Verify(gomock.Any(), []types.Extension{backup}).
					Return([]types.Extension{verified})

				return m
			},
			validateFunc: func(got health.StatusResponse) {
				s.Equal([]types.Extension{verified}, got.Registry[0].Extensions)
				s.Empty(got.Registry[1].Extensions)
			},
		},
		{
			name: "when a person disabled an extension of a controller, its row has who, when and why",
			resp: health.StatusResponse{Registry: []health.ComponentEntry{
				{Type: "controller", Hostname: "hub", Extensions: []types.Extension{backup}},
			}},
			denials: func() health.Denials {
				m := mocks.NewMockDenials(s.ctrl)
				m.EXPECT().ExtensionDenials(gomock.Any()).Return([]types.ExtensionDenial{{
					Name: "acme.backup", Reason: "a bug", By: "alice",
				}}, nil)

				return m
			},
			validateFunc: func(got health.StatusResponse) {
				s.Equal(&types.ExtensionDenial{Name: "acme.backup", Reason: "a bug", By: "alice"},
					got.Registry[0].Extensions[0].Disabled)
			},
		},
		{
			name: "when the deny list cannot be read, the status has no mark",
			resp: health.StatusResponse{Registry: []health.ComponentEntry{
				{Type: "controller", Hostname: "hub", Extensions: []types.Extension{backup}},
			}},
			denials: func() health.Denials {
				m := mocks.NewMockDenials(s.ctrl)
				m.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, errors.New("nats: timeout"))

				return m
			},
			validateFunc: func(got health.StatusResponse) {
				s.Nil(got.Registry[0].Extensions[0].Disabled)
			},
		},
		{
			name: "when the controller gives no check of the hash, the extensions have no status",
			resp: health.StatusResponse{Registry: []health.ComponentEntry{
				{Type: "controller", Hostname: "hub", Extensions: []types.Extension{backup}},
			}},
			validateFunc: func(got health.StatusResponse) {
				s.Equal([]types.Extension{backup}, got.Registry[0].Extensions)
			},
		},
		{
			name: "when each component is healthy, it answers the status",
			resp: health.StatusResponse{Status: "ok", Version: "0.1.0", Uptime: "1m0s"},
			validateFunc: func(got health.StatusResponse) {
				s.Equal(health.StatusResponse{Status: "ok", Version: "0.1.0", Uptime: "1m0s"}, got)
			},
		},
		{
			name: "when a component is not healthy, it answers the degraded status, not an error",
			resp: degraded,
			validateFunc: func(got health.StatusResponse) {
				want := degraded
				want.Attention = []health.Attention{
					{Tone: "err", Kind: "check", Name: "nats", Text: "nats: nats down"},
				}
				s.Equal(want, got)
			},
		},
		{
			name: "each part that is not ok needs attention, the worst first, and each component has its health",
			resp: health.StatusResponse{
				Checks: []health.Check{
					{Name: "nats", Status: "ok"},
					{Name: "reconcilers", Status: "paused", Error: "1 paused: cluster"},
				},
				Registry: []health.ComponentEntry{
					{
						Type: "controller", Hostname: "hub", Status: "Ready",
						Components: []health.ComponentEntry{
							{Type: "api", Status: "ok"},
							{Type: "metrics", Status: "error", Error: "bind: address in use"},
						},
					},
					{Type: "nats", Hostname: "hub", Status: "Ready"},
					{Type: "agent", Hostname: "web-01", Status: "Draining"},
					{
						Type: "agent", Hostname: "web-02", Status: "Ready",
						Conditions: []types.ConditionType{"DiskPressure"},
					},
					{
						Type: "controller", Hostname: "hub-02", Status: "Ready",
						Conditions: []types.ConditionType{"VaultUnreachable", "AuditSinkBehind"},
						Reasons:    []string{"prod does not answer in 3s", ""},
					},
				},
			},
			validateFunc: func(got health.StatusResponse) {
				s.Equal([]health.Attention{
					{
						Tone: "err", Kind: "controller", Hostname: "hub", Name: "metrics",
						Text: "metrics on hub is error: bind: address in use",
					},
					{
						Tone: "warn", Kind: "check", Name: "reconcilers",
						Text: "reconcilers: 1 paused: cluster",
					},
					{Tone: "warn", Kind: "agent", Hostname: "web-01", Text: "web-01 is Draining"},
					{
						Tone:     "warn",
						Kind:     "agent",
						Hostname: "web-02",
						Text:     "web-02 has DiskPressure",
					},
					{
						Tone:     "warn",
						Kind:     "controller",
						Hostname: "hub-02",
						Text:     "hub-02 has VaultUnreachable (prod does not answer in 3s), AuditSinkBehind",
					},
				}, got.Attention)
				s.Equal("err", got.Registry[0].Health)
				s.Equal("1/2", got.Registry[0].Parts)
				s.Equal("ok", got.Registry[1].Health)
				s.Empty(got.Registry[1].Parts)
				s.Equal("warn", got.Registry[2].Health)
				s.Equal("warn", got.Registry[3].Health)
			},
		},
		{
			name: "a status word with no tone needs attention, as warn",
			resp: health.StatusResponse{
				Registry: []health.ComponentEntry{
					{Type: "agent", Hostname: "web-01", Status: "Rebooting"},
				},
			},
			validateFunc: func(got health.StatusResponse) {
				s.Equal([]health.Attention{
					{Tone: "warn", Kind: "agent", Hostname: "web-01", Text: "web-01 is Rebooting"},
				}, got.Attention)
				s.Equal("warn", got.Registry[0].Health)
			},
		},
		{
			name:  "each certificate that expires soon or that expired needs attention, after a check that went wrong",
			resp:  degraded,
			perms: pkiRead,
			certs: expiring,
			validateFunc: func(got health.StatusResponse) {
				s.Equal([]health.Attention{
					{Tone: "err", Kind: "check", Name: "nats", Text: "nats: nats down"},
					{
						Tone: "err", Kind: "cert", Hostname: "web-01", Name: "api",
						Text: "Certificate api on web-01 expires in 5 days",
					},
					{
						Tone: "err", Kind: "cert", Hostname: "web-02", Name: "agent",
						Text: "Certificate agent on web-02 expires in 1 day",
					},
					{
						Tone: "err", Kind: "cert", Hostname: "hub", Name: "nats",
						Text: "Certificate nats on hub expired",
					},
				}, got.Attention)
			},
		},
		{
			name:  "when the certificates cannot be read, that needs attention",
			resp:  health.StatusResponse{Status: "ok"},
			perms: pkiRead,
			certs: func(context.Context) ([]health.Cert, error) {
				return nil, errors.New("list the agents: kv down")
			},
			validateFunc: func(got health.StatusResponse) {
				s.Equal([]health.Attention{
					{Tone: "warn", Kind: "cert", Text: "certificates: list the agents: kv down"},
				}, got.Attention)
			},
		},
		{
			name:  "when the token may not read the certificates, they need no attention",
			resp:  health.StatusResponse{Status: "ok"},
			certs: expiring,
			validateFunc: func(got health.StatusResponse) {
				s.Empty(got.Attention)
			},
		},
		{
			name: "when fewer agents are Ready than admitted, the tone of the agents is warn",
			resp: health.StatusResponse{Agents: &agentsBehind},
			validateFunc: func(got health.StatusResponse) {
				s.Require().NotNil(got.Agents)
				s.Equal("warn", got.Agents.Tone)
				// The cached status does not change.
				s.Empty(agentsBehind.Tone)
			},
		},
		{
			name: "when each agent is Ready and admitted, the tone of the agents is ok",
			resp: health.StatusResponse{
				Agents: &health.AgentStats{Total: 2, Ready: 2, Admitted: 2},
			},
			validateFunc: func(got health.StatusResponse) {
				s.Require().NotNil(got.Agents)
				s.Equal("ok", got.Agents.Tone)
			},
		},
		{
			name: "when an agent needs attention, the tone of the agents is its tone",
			resp: health.StatusResponse{
				Agents: &health.AgentStats{Total: 1, Ready: 1, Admitted: 2},
				Registry: []health.ComponentEntry{{
					Type: "agent", Hostname: "web-01", Status: "Ready",
					Components: []health.ComponentEntry{{Type: "metrics", Status: "error"}},
				}},
			},
			validateFunc: func(got health.StatusResponse) {
				s.Require().NotNil(got.Agents)
				s.Equal("err", got.Agents.Tone)
			},
		},
		{
			name: "the processes approved in FIPS mode are counted, of those that report a mode, and not a host that asks to join",
			resp: health.StatusResponse{
				Registry: []health.ComponentEntry{
					{
						Type: "controller", Hostname: "hub",
						FIPSMode: types.FIPSOn, FIPSApproved: &yes,
					},
					{
						Type: "nats", Hostname: "hub",
						FIPSMode: types.FIPSOff, FIPSApproved: &no,
					},
					{
						Type: "agent", Hostname: "web-01",
						FIPSMode: types.FIPSOnly, FIPSApproved: &yes,
					},
					{Type: "agent", Hostname: "web-02"},
					{
						Type: "agent", Hostname: "web-03", Status: "Pending",
						FIPSMode: types.FIPSOn, FIPSApproved: &yes,
					},
				},
			},
			validateFunc: func(got health.StatusResponse) {
				s.Equal(&health.FIPSStats{Approved: 2, Total: 3, Tone: "warn"}, got.FIPS)
			},
		},
		{
			name: "a process in FIPS mode with a part that is not approved is not counted",
			resp: health.StatusResponse{
				Registry: []health.ComponentEntry{
					{
						Type: "agent", Hostname: "web-01", Status: "Ready",
						FIPSMode: types.FIPSOn, FIPSApproved: &no,
					},
				},
			},
			validateFunc: func(got health.StatusResponse) {
				s.Equal(&health.FIPSStats{Approved: 0, Total: 1, Tone: "warn"}, got.FIPS)
			},
		},
		{
			name: "when each process is approved in FIPS mode, the tone of FIPS is ok",
			resp: health.StatusResponse{
				Registry: []health.ComponentEntry{
					{
						Type: "controller", Hostname: "hub",
						FIPSMode: types.FIPSOn, FIPSApproved: &yes,
					},
				},
			},
			validateFunc: func(got health.StatusResponse) {
				s.Equal(&health.FIPSStats{Approved: 1, Total: 1, Tone: "ok"}, got.FIPS)
			},
		},
		{
			name:  "when a certificate expires soon, the tone of the certificates is err",
			resp:  health.StatusResponse{Status: "ok"},
			perms: pkiRead,
			certs: expiring,
			validateFunc: func(got health.StatusResponse) {
				s.Equal(&health.CertStats{Tone: "err"}, got.Certificates)
			},
		},
		{
			name:  "when the certificates cannot be read, the tone of the certificates is warn",
			resp:  health.StatusResponse{Status: "ok"},
			perms: pkiRead,
			certs: func(context.Context) ([]health.Cert, error) {
				return nil, errors.New("list the agents: kv down")
			},
			validateFunc: func(got health.StatusResponse) {
				s.Equal(&health.CertStats{Tone: "warn"}, got.Certificates)
			},
		},
		{
			name:  "when no certificate expires soon, the tone of the certificates is ok",
			resp:  health.StatusResponse{Status: "ok"},
			perms: pkiRead,
			certs: func(context.Context) ([]health.Cert, error) { return nil, nil },
			validateFunc: func(got health.StatusResponse) {
				s.Equal(&health.CertStats{Tone: "ok"}, got.Certificates)
			},
		},
		{
			name:  "when the token may not read the certificates, they have no tone",
			resp:  health.StatusResponse{Status: "ok"},
			certs: expiring,
			validateFunc: func(got health.StatusResponse) {
				s.Nil(got.Certificates)
			},
		},
		{
			name:         "when components have the type, the registry has only those",
			resp:         registry,
			component:    "agent",
			validateFunc: hosts("web-01", "web-02"),
		},
		{
			name:         "when none has the type, the registry is empty, not null",
			resp:         registry,
			component:    "nothing",
			validateFunc: hosts(),
		},
		{
			name:  "when the token has a scope, it gets only the components of its hosts",
			resp:  registry,
			scope: []string{"web-01"},
			validateFunc: func(got health.StatusResponse) {
				hosts("web-01")(got)
				// The count of the agents is of each host.
				s.Nil(got.Agents)
				// The cached status, which is the same slice, does not change.
				s.Len(registry.Registry, 4)
				s.Equal("web-02", registry.Registry[3].Hostname)
			},
		},
		{
			name:         "when the token has a scope, the type of the component also counts",
			resp:         registry,
			component:    "nats",
			scope:        []string{"web-01"},
			validateFunc: hosts(),
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.reporter.EXPECT().Status(gomock.Any()).Return(tc.resp)

			ctx := authtoken.WithTargets(
				authtoken.WithPermissions(context.Background(), tc.perms),
				tc.scope,
			)
			d := health.Deps{Health: s.reporter, Certs: tc.certs}
			if tc.extensions != nil {
				d.Extensions = tc.extensions()
			}
			if tc.denials != nil {
				d.Denials = tc.denials()
			}
			if tc.builds != nil {
				d.Builds = tc.builds()
			}
			if tc.records != nil {
				records := mocks.NewMockRecords(s.ctrl)
				records.EXPECT().IgnoredRecords().Return(tc.records).AnyTimes()
				d.Records = records
			}
			got, err := health.Status(ctx, d, health.StatusInput{Component: tc.component})

			s.Require().NoError(err)
			tc.validateFunc(got)
		})
	}
}

func (s *MethodsPublicTestSuite) TestTimeline() {
	base := time.Date(2026, time.January, 15, 9, 59, 30, 0, time.UTC)
	at := func(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }
	events := []job.ComponentEvent{
		{
			Timestamp: at(4),
			Component: "controller",
			Hostname:  "hub",
			Event:     "lease_taken",
			Message:   "hostname",
		},
		{Timestamp: at(3), Component: "nats", Hostname: "web-01", Event: "started"},
		{Timestamp: at(3), Component: "controller", Hostname: "hub", Event: "started"},
		{Timestamp: at(1), Component: "controller", Hostname: "hub", Event: "stopped"},
	}
	cursor := func(sec int) string { return strconv.FormatInt(at(sec).UnixNano(), 10) }
	tests := []struct {
		name    string
		none    bool
		in      health.TimelineInput
		scope   []string
		err     error
		want    health.TimelineResponse
		wantErr bool
	}{
		{
			name: "when it has no limit, the page is each event, newest first, and no next",
			want: health.TimelineResponse{Items: []health.ComponentEvent{
				{
					Time:      at(4),
					Component: "controller",
					Host:      "hub",
					Event:     "lease_taken",
					Message:   "hostname",
				},
				{Time: at(3), Component: "nats", Host: "web-01", Event: "started"},
				{Time: at(3), Component: "controller", Host: "hub", Event: "started"},
				{Time: at(1), Component: "controller", Host: "hub", Event: "stopped"},
			}},
		},
		{
			name: "when the limit ends the page between two events with one time, the page holds both",
			in:   health.TimelineInput{Component: types.ComponentController, Host: "hub", Limit: 2},
			want: health.TimelineResponse{Items: []health.ComponentEvent{
				{
					Time:      at(4),
					Component: "controller",
					Host:      "hub",
					Event:     "lease_taken",
					Message:   "hostname",
				},
				{Time: at(3), Component: "nats", Host: "web-01", Event: "started"},
				{Time: at(3), Component: "controller", Host: "hub", Event: "started"},
			}, Next: cursor(3)},
		},
		{
			name: "when it has an after, the page is the events older than it",
			in:   health.TimelineInput{After: cursor(3)},
			want: health.TimelineResponse{Items: []health.ComponentEvent{
				{Time: at(1), Component: "controller", Host: "hub", Event: "stopped"},
			}},
		},
		{
			name:  "when the token has a scope, it gets only the events of its hosts",
			scope: []string{"web-01"},
			want: health.TimelineResponse{Items: []health.ComponentEvent{
				{Time: at(3), Component: "nats", Host: "web-01", Event: "started"},
			}},
		},
		{
			name:    "when the timeline does not read, it is an error",
			err:     errors.New("kv down"),
			wantErr: true,
		},
		{name: "when the controller has no reader, it is an error", none: true, wantErr: true},
		{
			name:    "when the after is past the largest time, it is an error",
			in:      health.TimelineInput{After: "9999999999999999999"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			timeline := mocks.NewMockTimelineReader(s.ctrl)
			d := health.Deps{Health: s.reporter, Timeline: timeline}
			if tc.none {
				d.Timeline = nil
			} else {
				timeline.EXPECT().
					ComponentTimeline(gomock.Any(), string(tc.in.Component), tc.in.Host).
					Return(events, tc.err)
			}

			got, err := health.Timeline(
				authtoken.WithTargets(context.Background(), tc.scope),
				d,
				tc.in,
			)

			if tc.wantErr {
				s.Error(err)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func token(
	perms ...string,
) string {
	t, _ := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleRead}, "test", perms, nil)

	return t
}

// TestRoutes runs requests through the generated routes, with the auth and
// the status mapping of the endpoint runtime.
func (s *MethodsPublicTestSuite) TestRoutes() {
	tests := []struct {
		name     string
		path     string
		token    string
		setup    func()
		wantCode int
		wantBody string
	}{
		{
			name:     "when the limit of the timeline is 0, it is a 400",
			path:     "/api/health/timeline?limit=0",
			token:    token("health:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when the liveness probe has no token, it is a 200",
			path:     "/api/health",
			setup:    func() {},
			wantCode: http.StatusOK,
			wantBody: `{"status":"ok"}`,
		},
		{
			name:     "when the readiness probe has no token and it is ready, it is a 200",
			path:     "/api/health/ready",
			setup:    func() { s.reporter.EXPECT().Ready(gomock.Any()).Return(nil) },
			wantCode: http.StatusOK,
			wantBody: `{"status":"ready"}`,
		},
		{
			name: "when it is not ready, the probe is a 503 without the cause",
			path: "/api/health/ready",
			setup: func() {
				s.reporter.EXPECT().Ready(gomock.Any()).Return(errors.New("nats down"))
			},
			wantCode: http.StatusServiceUnavailable,
			wantBody: `{"status":"not_ready","error":"a dependency of the controller failed its check: the controller log has the cause"}`,
		},
		{
			name:     "when status has no token, it is a 401",
			path:     "/api/health/status",
			setup:    func() {},
			wantCode: http.StatusUnauthorized,
		},
		{
			name:     "when the token lacks health:read, status is a 403",
			path:     "/api/health/status",
			token:    token("agent:read"),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:  "when the token has health:read and each component is healthy, it is a 200",
			path:  "/api/health/status",
			token: token("health:read"),
			setup: func() {
				s.reporter.EXPECT().Status(gomock.Any()).Return(health.StatusResponse{
					Status: "ok", Version: "0.1.0", Uptime: "1m0s",
				})
			},
			wantCode: http.StatusOK,
			wantBody: `{"status":"ok","version":"0.1.0","uptime":"1m0s","checks":null,"consumers":0}`,
		},
		{
			name:  "when a component is not healthy, status is a 200 with the degraded status",
			path:  "/api/health/status",
			token: token("health:read"),
			setup: func() {
				s.reporter.EXPECT().Status(gomock.Any()).Return(degraded)
			},
			wantCode: http.StatusOK,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			srv := server.New(
				slog.Default(),
				authtoken.Keys{signingKey},
				nil,
				health.Deps{Health: s.reporter},
			)
			e := echo.New()
			srv.Mount(e, gen.Routes(srv))
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			s.Equal(tc.wantCode, rec.Code, rec.Body.String())
			if tc.wantBody != "" {
				s.JSONEq(tc.wantBody, rec.Body.String())
			}
		})
	}
}

// TestSpecConditionType: the spec's ConditionType has each condition, so a
// client checks a value when it compiles.
func (s *MethodsPublicTestSuite) TestSpecConditionType() {
	doc, err := endpoint.OpenAPI(endpoint.Lookup(health.Group.Name()))
	s.Require().NoError(err)

	conditions := make([]any, 0, len(types.ConditionType("").Values()))
	for _, v := range types.ConditionType("").Values() {
		conditions = append(conditions, string(v))
	}
	s.Equal(conditions, doc.Components.Schemas["ConditionType"].Value.Enum)
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
