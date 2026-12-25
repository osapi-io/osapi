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

package installcmd_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/behaviors/install/mocks"
	"github.com/osapi-io/osapi/internal/cli/commands/installcmd"
)

const bin = "/usr/local/bin/osapi"

var errBoom = errors.New("boom")

type MethodsPublicTestSuite struct {
	suite.Suite
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

// hostOf is the host of a row: what each func of the Deps answers. It is
// no double of an interface: Deps is a struct of funcs.
type hostOf struct {
	euid        int
	binaryErr   error
	providerErr error
	agentConf   bool
	joinErr     error
	// audit writes the entries of the audit log.
	audit func(ctx context.Context, e audit.Entry) error
}

// deps are the Deps of f with the provider p, and the join strings that
// Join gave.
func deps(
	f hostOf,
	p install.Provider,
) installcmd.Deps {
	return installcmd.Deps{
		EUID:   func() int { return f.euid },
		Binary: func() (string, error) { return bin, f.binaryErr },
		Provider: func() (install.Provider, error) {
			if f.providerErr != nil {
				return nil, f.providerErr
			}

			return p, nil
		},
		Exists: func(path string) bool { return f.agentConf && path == install.AgentConfig },
		Join: func(context.Context) (string, error) {
			return "nats://hub:4222?token=t", f.joinErr
		},
		UI:    func() string { return "https://hub:8080" },
		Audit: f.audit,
	}
}

// step is a step of a result.
func step(
	item string,
) install.Step {
	return install.Step{Behavior: "service", Method: "start", Item: item, Changed: true}
}

func (s *MethodsPublicTestSuite) TestInstall() {
	servers := install.UpdateInput{
		Components: []install.Part{install.NATS, install.Controller}, Binary: bin,
	}
	// remote is the input of a controller with NATS on another host, and copied
	// what its install gives.
	remote := installcmd.InstallInput{
		Controller: true, URL: "https://ops.example.com", NATSURL: "tls://192.0.2.10:4222",
		NATSAuth: `{"controller.creds":"creds-of-the-controller"}`,
	}
	copied := install.Result{Changed: true, Steps: []install.Step{
		step("controller"),
		{
			Behavior: "file", Method: "update", Changed: true, Fingerprint: "0123456789abcdef",
			Item: "/var/lib/osapi/controller/nats-auth/controller.creds",
		},
		{
			Behavior: "file", Method: "update", Changed: true, Fingerprint: "fedcba9876543210",
			Item: "/var/lib/osapi/controller/pki/nats-ca.pem",
		},
		{
			Behavior: "file", Method: "update", Fingerprint: "0000000000000000",
			Item: "/var/lib/osapi/controller/nats-auth/account.pub",
		},
	}}
	var entry audit.Entry
	tests := []struct {
		name  string
		host  hostOf
		in    installcmd.InstallInput
		setup func(p *mocks.MockProvider)
		// copies is whether the audit log gets the copy of the files of NATS.
		copies       bool
		validateFunc func(installcmd.InstallOutput, error)
	}{
		{
			name: "when the host is new, it installs the servers, then the agent with a join token",
			in:   installcmd.InstallInput{Privileged: []string{"sysctl"}},
			setup: func(p *mocks.MockProvider) {
				gomock.InOrder(
					p.EXPECT().Install(gomock.Any(), servers).Return(install.Result{
						Changed: true, Steps: []install.Step{step("nats")},
					}, nil),
					p.EXPECT().Install(gomock.Any(), gomock.Any()).
						DoAndReturn(func(_ context.Context, in install.UpdateInput) (install.Result, error) {
							s.Equal([]install.Part{install.Agent}, in.Components)
							s.Equal("nats://hub:4222?token=t", in.Join.Reveal())
							s.Equal([]string{"sysctl"}, in.Privileged)

							return install.Result{
								Changed: true, Steps: []install.Step{step("agent")},
								Restarted: []string{"osapi-agent"},
							}, nil
						}),
				)
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.True(out.Changed)
				s.Equal([]install.Step{step("nats"), step("agent")}, out.Steps)
				s.Equal([]string{"osapi-agent"}, out.Restarted)
				s.Equal("https://hub:8080", out.UI)
				s.Contains(out.Next, "controller token generate")
			},
		},
		{
			name: "when the host is new and has a tracing endpoint, NATS, the controller and the agent get it",
			in: installcmd.InstallInput{
				Tracing: "hub.example.com:4317", TracingTLS: true,
				TracingServerName: "hub.example.com", TracingCAFile: "/etc/ssl/ca.pem",
			},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Times(2).
					DoAndReturn(func(_ context.Context, in install.UpdateInput) (install.Result, error) {
						s.Equal("hub.example.com:4317", in.Tracing)
						s.True(in.TracingTLS)
						s.Equal("hub.example.com", in.TracingServerName)
						s.Equal("/etc/ssl/ca.pem", in.TracingCAFile)

						return install.Result{}, nil
					})
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the units load TLS files as credentials, NATS and the controller get them",
			host: hostOf{joinErr: errBoom},
			in: installcmd.InstallInput{
				NATS: true, NATSURL: "tls://192.0.2.10:4222", TLSCredentials: []string{"nats"},
			},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), install.UpdateInput{
					Components: []install.Part{install.NATS}, Binary: bin,
					NATSURL: "tls://192.0.2.10:4222", Credentials: []string{"nats"},
				}).Return(install.Result{}, nil)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when only NATS installs, it has the URL of NATS, and no agent joins",
			host: hostOf{joinErr: errBoom},
			in:   installcmd.InstallInput{NATS: true, NATSURL: "tls://192.0.2.10:4222"},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), install.UpdateInput{
					Components: []install.Part{install.NATS}, Binary: bin,
					NATSURL: "tls://192.0.2.10:4222",
				}).Return(install.Result{Changed: true, Steps: []install.Step{step("nats")}}, nil)
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]install.Step{step("nats")}, out.Steps)
				s.Empty(out.UI)
				s.Empty(out.Next)
			},
		},
		{
			name: "when NATS is on another host, the controller gets its files, the audit log the " +
				"fingerprints of the new ones, and the agent joins",
			in:     remote,
			copies: true,
			setup: func(p *mocks.MockProvider) {
				gomock.InOrder(
					p.EXPECT().Install(gomock.Any(), install.UpdateInput{
						Components: []install.Part{install.Controller}, Binary: bin,
						URL: remote.URL, NATSURL: remote.NATSURL, NATSAuth: remote.NATSAuth,
					}).Return(copied, nil),
					p.EXPECT().Install(gomock.Any(), install.UpdateInput{
						Components: []install.Part{install.Agent}, Binary: bin,
						Join: "nats://hub:4222?token=t",
					}).Return(install.Result{}, nil),
				)
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.Equal("https://hub:8080", out.UI)
				got := fmt.Sprintf("%+v", entry)
				s.Contains(got, "tls://192.0.2.10:4222")
				s.Contains(got, "controller.creds=0123456789abcdef nats-ca.pem=fedcba9876543210")
				s.NotContains(got, "account.pub")
				s.NotContains(got, "creds-of-the-controller")
			},
		},
		{
			name:   "when the install of the controller fails after the copy, the audit log has the copy",
			in:     remote,
			copies: true,
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(copied, errBoom)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when no file of NATS changed, the audit log has no entry",
			in:   remote,
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Times(2).
					Return(install.Result{Steps: copied.Steps[3:]}, nil)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when it is a dry run of the controller, it reads the copies of the files of NATS",
			in: installcmd.InstallInput{
				Controller: true, DryRun: true, URL: remote.URL, NATSURL: remote.NATSURL,
				NATSAuth: remote.NATSAuth,
			},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Plan(gomock.Any(), install.GetInput{
					Components: []install.Part{install.Controller, install.Agent},
					URL:        remote.URL, NATSAuth: remote.NATSAuth,
				}).Return(copied, nil)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the host has the config of the agent, it makes no join token",
			host: hostOf{agentConf: true, joinErr: errBoom},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), servers).Return(install.Result{}, nil)
				p.EXPECT().Install(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, in install.UpdateInput) (install.Result, error) {
						s.True(in.Join.IsZero())

						return install.Result{}, nil
					})
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.False(out.Changed)
				s.Equal([]string{}, out.Restarted)
			},
		},
		{
			name: "when only the agent installs, it has the join string, the labels and the tracing of the input",
			in: installcmd.InstallInput{
				Agent: true, Join: "nats://other:4222", Labels: map[string]string{"group": "web"},
				Tracing: "collector.example.com:4317", TracingTLS: true,
				TracingServerName: "collector.example.com", TracingCAFile: "/etc/ssl/ca.pem",
				Restart: true,
			},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, in install.UpdateInput) (install.Result, error) {
						s.Equal([]install.Part{install.Agent}, in.Components)
						s.Equal("nats://other:4222", in.Join.Reveal())
						s.Equal(map[string]string{"group": "web"}, in.Labels)
						s.Equal("collector.example.com:4317", in.Tracing)
						s.True(in.TracingTLS)
						s.Equal("collector.example.com", in.TracingServerName)
						s.Equal("/etc/ssl/ca.pem", in.TracingCAFile)
						s.True(in.Restart)

						return install.Result{Changed: true}, nil
					})
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.True(out.Changed)
				s.Empty(out.UI)
			},
		},
		{
			name: "when it is a dry run, it reads each step and changes nothing",
			in:   installcmd.InstallInput{DryRun: true},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Plan(gomock.Any(), install.GetInput{
					Components: []install.Part{
						install.NATS, install.Controller, install.Agent,
					},
				}).Return(install.Result{Changed: true, Steps: []install.Step{step("nats")}}, nil)
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
				s.True(out.Changed)
				s.Len(out.Steps, 1)
			},
		},
		{
			name: "when it is a dry run of the agent, it reads only the agent, with its list and restart",
			in: installcmd.InstallInput{
				Agent: true, DryRun: true, Privileged: []string{"sysctl"}, Restart: true,
			},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Plan(gomock.Any(), install.GetInput{
					Components: []install.Part{install.Agent},
					Privileged: []string{"sysctl"}, Restart: true,
				}).Return(install.Result{}, nil)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the servers fail, it is the error, and the agent does not install",
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), servers).Return(install.Result{
					Steps: []install.Step{step("nats")},
				}, errBoom)
			},
			validateFunc: func(out installcmd.InstallOutput, err error) {
				s.ErrorIs(err, errBoom)
				s.Len(out.Steps, 1)
			},
		},
		{
			name: "when the join token cannot be made, it is the error",
			host: hostOf{joinErr: errBoom},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), servers).Return(install.Result{}, nil)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "make the join token of the agent")
			},
		},
		{
			name: "when the agent fails, it is the error",
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Install(gomock.Any(), servers).Return(install.Result{}, nil)
				p.EXPECT().Install(gomock.Any(), gomock.Any()).Return(install.Result{}, errBoom)
			},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the user is not root, it is refused",
			host: hostOf{euid: 1000},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, installcmd.ErrNotRoot)
			},
		},
		{
			name: "when the platform has no install, it is refused",
			host: hostOf{providerErr: behavior.ErrUnsupported},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
		{
			name: "when the binary cannot be found, it is an error",
			host: hostOf{binaryErr: errBoom},
			validateFunc: func(_ installcmd.InstallOutput, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "find this binary")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			p := mocks.NewMockProvider(ctrl)
			if tc.setup != nil {
				tc.setup(p)
			}
			// A write that no row expects fails it.
			w := auditmocks.NewMockWriter(ctrl)
			if tc.copies {
				w.EXPECT().Write(gomock.Any(), audittest.Action("natsauth.copy")).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						entry = e

						return nil
					})
			}
			tc.host.audit = w.Write
			out, err := installcmd.Install(context.Background(), deps(tc.host, p), tc.in)
			tc.validateFunc(out, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestUninstall() {
	tests := []struct {
		name         string
		host         hostOf
		in           installcmd.UninstallInput
		setup        func(p *mocks.MockProvider)
		validateFunc func(installcmd.UninstallOutput, error)
	}{
		{
			name: "when it purges, it removes each component with its state",
			in:   installcmd.UninstallInput{Purge: true},
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Uninstall(gomock.Any(), install.DeleteInput{
					Components: []install.Part{
						install.NATS, install.Controller, install.Agent,
					},
					Purge: true,
				}).Return(install.Result{Changed: true, Steps: []install.Step{step("agent")}}, nil)
			},
			validateFunc: func(out installcmd.UninstallOutput, err error) {
				s.Require().NoError(err)
				s.True(out.Changed)
				s.Len(out.Steps, 1)
			},
		},
		{
			name: "when the uninstall fails, it is the error",
			setup: func(p *mocks.MockProvider) {
				p.EXPECT().Uninstall(gomock.Any(), gomock.Any()).Return(install.Result{}, errBoom)
			},
			validateFunc: func(_ installcmd.UninstallOutput, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the user is not root, it is refused",
			host: hostOf{euid: 1000},
			validateFunc: func(_ installcmd.UninstallOutput, err error) {
				s.ErrorIs(err, installcmd.ErrNotRoot)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			p := mocks.NewMockProvider(gomock.NewController(s.T()))
			if tc.setup != nil {
				tc.setup(p)
			}
			out, err := installcmd.Uninstall(context.Background(), deps(tc.host, p), tc.in)
			tc.validateFunc(out, err)
		})
	}
}
