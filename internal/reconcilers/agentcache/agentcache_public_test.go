// Copyright (c) 2027 John Dewey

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

package agentcache_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/agentcache"
	"github.com/osapi-io/osapi/internal/validation"
)

// The buckets of the NATS server of the test.
const (
	registryBucket  = "registry"
	reconcileBucket = "reconcile"
)

// wait is how long the test waits for the reconciler of the controller: less
// than the 5 seconds that the cache keeps the list.
const wait = 2 * time.Second

// AgentcachePublicTestSuite runs the agent-cache reconciler of a controller
// on a registry that the agents write.
type AgentcachePublicTestSuite struct {
	suite.Suite

	nc *natsclient.Client
	// key is the key pair of the agents, which the controller admitted for
	// each machine.
	key *pki.Manager
	// jobs is the job client of the controller, which reads and checks
	// each registration.
	jobs *client.Client
}

func TestAgentcachePublicTestSuite(t *testing.T) {
	suite.Run(t, new(AgentcachePublicTestSuite))
}

func (s *AgentcachePublicTestSuite) SetupTest() {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	port := l.Addr().(*net.TCPAddr).Port
	s.Require().NoError(l.Close())
	ns, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: port, JetStream: true, StoreDir: s.T().TempDir(),
	})
	s.Require().NoError(err)
	ns.Start()
	s.T().Cleanup(ns.Shutdown)
	s.Require().True(ns.ReadyForConnections(wait))

	s.nc = natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
		URLs: []string{ns.ClientURL()},
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth}, Name: "test",
	})
	s.Require().NoError(s.nc.Connect(context.Background()))
	s.T().Cleanup(s.nc.Close)
	for _, b := range []string{registryBucket, reconcileBucket} {
		s.Require().NoError(s.nc.KVCreateOrUpdate(context.Background(),
			jetstream.KeyValueConfig{Bucket: b, Storage: jetstream.MemoryStorage}))
	}

	s.key = pki.New(memfs.New(), "/keys", "agent")
	s.Require().NoError(s.key.LoadOrGenerate(context.Background()))
	store := jobmocks.NewMockAgentKeyStore(gomock.NewController(s.T()))
	store.EXPECT().LookupAgentKey(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id string) (*client.AgentKey, error) {
			return &client.AgentKey{MachineID: id, PublicKey: s.key.PublicKey()}, nil
		}).AnyTimes()
	store.EXPECT().RefuseHeldHostname(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil).AnyTimes()
	s.jobs = s.jobClient()
	s.jobs.SetAgentKeyStore(store)

	// The agent list of the controller is the registry, as its job client
	// reads it.
	validation.RegisterTargetValidator(func(ctx context.Context) ([]validation.AgentTarget, error) {
		agents, err := s.jobs.ListAgents(ctx)
		if err != nil {
			return nil, err
		}
		list := make([]validation.AgentTarget, 0, len(agents))
		for _, a := range agents {
			list = append(list, validation.AgentTarget{
				MachineID: a.MachineID, Hostname: a.Hostname, Verified: true,
			})
		}

		return list, nil
	})
	s.Require().NoError(reconciler.Provide(reconciler.Lookup(agentcache.Reconciler.Name()),
		func() agentcache.Deps {
			return agentcache.Deps{Registry: s.jobs, Cache: validation.AgentCache{}}
		}))
	m, err := reconciler.New(reconciler.Config{
		KV:          s.nc,
		Bucket:      reconcileBucket,
		Buckets:     map[reconciler.Bucket]string{reconciler.BucketRegistry: registryBucket},
		Host:        "controller-a",
		Definitions: []*reconciler.Definition{reconciler.Lookup(agentcache.Reconciler.Name())},
	})
	s.Require().NoError(err)
	ctx, cancel := context.WithCancel(context.Background())
	s.T().Cleanup(cancel)
	m.Start(ctx)
}

// jobClient is a job client on the registry of the test.
func (s *AgentcachePublicTestSuite) jobClient() *client.Client {
	c, err := client.New(slog.New(slog.DiscardHandler), s.nc, &client.Options{
		JobsBucket: "jobs", RegistryBucket: registryBucket,
	})
	s.Require().NoError(err)

	return c
}

// register writes the registration of machineID with hostname, as its agent
// does: a record of the machine, signed with its key.
func (s *AgentcachePublicTestSuite) register(
	machineID string,
	hostname string,
) {
	data, err := json.Marshal(job.AgentRegistration{MachineID: machineID, Hostname: hostname})
	s.Require().NoError(err)
	agent := s.jobClient()
	agent.SetPKISigner(s.key)
	agent.SetMachineID(machineID)
	s.Require().NoError(
		agent.PutRecord(context.Background(), registryBucket, "agents."+machineID, data))
}

func (s *AgentcachePublicTestSuite) TestNameMoves() {
	tests := []struct {
		name string
		// change is what the agents write after the list has web-01 on m-a.
		change func()
		// validateFunc gets the machine that web-01 resolves to now.
		validateFunc func(web01 func() string)
	}{
		{
			name: "when the name moves to a different machine, a job to it goes to the new machine",
			change: func() {
				s.register("m-a", "web-02")
				s.register("m-b", "web-01")
			},
			validateFunc: func(web01 func() string) {
				s.Eventually(func() bool { return web01() == "m-b" }, wait, 10*time.Millisecond)
			},
		},
		{
			name: "when the machine of the name goes, a job to the name goes to no machine",
			change: func() {
				s.Require().
					NoError(s.nc.KVDelete(context.Background(), registryBucket, "agents.m-a"))
			},
			validateFunc: func(web01 func() string) {
				s.Eventually(func() bool { return web01() == "web-01" }, wait, 10*time.Millisecond)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.register("m-a", "web-01")
			// The list of the controller has web-01 on m-a.
			s.Eventually(func() bool {
				return validation.ResolveTarget(context.Background(), "web-01") == "m-a"
			}, wait, 10*time.Millisecond)

			tc.change()

			tc.validateFunc(func() string {
				return validation.ResolveTarget(context.Background(), "web-01")
			})
			keys, err := s.nc.KVKeys(context.Background(), registryBucket)
			s.Require().NoError(err)
			for _, key := range keys {
				if strings.HasPrefix(key, "agents.") {
					s.Require().NoError(s.nc.KVDelete(context.Background(), registryBucket, key))
				}
			}
		})
	}
}

func (s *AgentcachePublicTestSuite) TestReconciler() {
	tests := []struct {
		name         string
		validateFunc func(*reconciler.Definition)
	}{
		{
			name: "it runs in each controller, because each controller keeps its own list",
			validateFunc: func(d *reconciler.Definition) {
				s.Equal(reconciler.ModeEach, d.Mode)
				s.Equal([]string{"agent.list.forget"}, d.Audits)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(reconciler.Lookup(agentcache.Reconciler.Name()))
		})
	}
}
