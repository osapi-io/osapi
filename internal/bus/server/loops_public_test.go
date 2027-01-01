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

package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconciler"
)

type LoopsPublicTestSuite struct {
	suite.Suite
}

func TestLoopsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LoopsPublicTestSuite))
}

func (s *LoopsPublicTestSuite) TearDownSubTest() {
	server.ResetHostnameFn()
	server.ResetIdentityFn()
	server.ResetNewManagerFn()
}

func (s *LoopsPublicTestSuite) TestStartLoops() {
	named := func() (string, error) { return "nats-host", nil }
	machine := func(avfs.VFS, string) (*identity.Identity, error) {
		return &identity.Identity{MachineID: "d530664edc1c431eb5ef1e9dfd6617a5"}, nil
	}

	tests := []struct {
		name     string
		registry string
		// noState is a config with no state bucket, whose server follows no
		// key.
		noState  bool
		hostname func() (string, error)
		identity func(avfs.VFS, string) (*identity.Identity, error)
		// managerErr is the error of the manager of the loops.
		managerErr error
		resync     string
		wantErr    string
		// wantKey is the key of the registration, or "" for none.
		wantKey     string
		wantMachine string
		wantLoops   []string
	}{
		{
			name:        "when the server runs, its registration has its machine ID and its loops",
			registry:    "agent-registry",
			hostname:    named,
			identity:    machine,
			wantKey:     "nats.nats_host",
			wantMachine: "d530664edc1c431eb5ef1e9dfd6617a5",
			wantLoops:   []string{"controller-key-requests", "nats-follow", "nats-heartbeat"},
		},
		{
			name:     "when the hostname fails, the registration is of unknown",
			registry: "agent-registry",
			hostname: func() (string, error) { return "", errors.New("no hostname") },
			identity: machine,
			wantKey:  "nats.unknown",

			wantMachine: "d530664edc1c431eb5ef1e9dfd6617a5",
			wantLoops:   []string{"controller-key-requests", "nats-follow", "nats-heartbeat"},
		},
		{
			name:     "when the machine ID does not read, the registration has none",
			registry: "agent-registry",
			hostname: named,
			identity: func(avfs.VFS, string) (*identity.Identity, error) {
				return nil, errors.New("the host has none")
			},
			wantKey:   "nats.nats_host",
			wantLoops: []string{"controller-key-requests", "nats-follow", "nats-heartbeat"},
		},
		{
			name:        "when the config names no state bucket, only the heartbeat runs",
			registry:    "agent-registry",
			noState:     true,
			hostname:    named,
			identity:    machine,
			wantKey:     "nats.nats_host",
			wantMachine: "d530664edc1c431eb5ef1e9dfd6617a5",
			wantLoops:   []string{"nats-heartbeat"},
		},
		{name: "when the config names no registry bucket, it writes no registration"},
		{
			name:       "when the manager of the loops cannot be made, it is the error",
			managerErr: errors.New("no handler"),
			wantErr:    "make the loops of NATS: no handler",
		},
		{
			name:    "when the resync does not parse, it is the error",
			resync:  "soon",
			wantErr: `nats.server.reconcilers.resync: time: invalid duration "soon"`,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.hostname != nil {
				server.SetHostnameFn(tc.hostname)
			}
			if tc.identity != nil {
				server.SetIdentityFn(tc.identity)
			}
			if tc.managerErr != nil {
				server.SetNewManagerFn(func(
					reconciler.Config, map[*reconciler.Definition]reconciler.Step,
				) (*reconciler.Manager, error) {
					return nil, tc.managerErr
				})
			}
			cfg := serverNATS(s.T())
			cfg.Server.KeyDir = s.T().TempDir()
			cfg.Registry.Bucket = tc.registry
			if tc.resync != "" {
				cfg.Server.Reconcilers.Resync = tc.resync
			}
			if tc.noState {
				cfg.State.Bucket = ""
			}
			srv := startServer(s.T(), cfg)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			err := srv.StartLoops(
				ctx,
				"v1.2.3-test",
				config.ProcessConditions{},
				&cryptoreport.Report{Go: "go1.27.3"},
			)

			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantKey != "", server.ExportCerts(srv).Event != nil)
			if tc.wantKey == "" {
				return
			}
			keys := registryKeys(s.T(), cfg)
			s.Require().Eventually(func() bool {
				return slices.Contains(keys(), tc.wantKey)
			}, 5*time.Second, 50*time.Millisecond)
			var reg job.ComponentRegistration
			s.Require().NoError(
				json.Unmarshal([]byte(kvPutGet(s.T(), cfg, tc.wantKey, "")), &reg))
			s.Equal("v1.2.3-test", reg.Version)
			s.Equal(tc.wantMachine, reg.MachineID)
			s.Equal(job.SubComponentInfo{Status: "ok"}, reg.SubComponents["nats.heartbeat"])
			loops := make([]string, 0, len(reg.Loops))
			for _, l := range reg.Loops {
				loops = append(loops, l.Name)
			}
			s.Equal(tc.wantLoops, loops)
		})
	}
}
