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

package keycache_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/keycache"
)

// The buckets of the NATS server of the test.
const (
	enrollmentBucket = "enrollment"
	reconcileBucket  = "reconcile"
)

// wait is how long the test waits for the reconciler of a controller.
const wait = 5 * time.Second

// KeycachePublicTestSuite runs two controllers on one enrollment bucket:
// A changes the record of a machine, and B runs the keycache reconciler.
type KeycachePublicTestSuite struct {
	suite.Suite

	nc *natsclient.Client
	// a and b are the admission watchers of the two controllers.
	a, b *admission.Watcher
}

func TestKeycachePublicTestSuite(t *testing.T) {
	suite.Run(t, new(KeycachePublicTestSuite))
}

func (s *KeycachePublicTestSuite) SetupTest() {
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
	for _, b := range []string{enrollmentBucket, reconcileBucket} {
		s.Require().NoError(s.nc.KVCreateOrUpdate(context.Background(),
			jetstream.KeyValueConfig{Bucket: b, Storage: jetstream.MemoryStorage}))
	}

	log := slog.New(slog.DiscardHandler)
	s.a = admission.NewWatcher(log, nil, s.nc, enrollmentBucket, nil, false, "")
	s.b = admission.NewWatcher(log, nil, s.nc, enrollmentBucket, nil, false, "")
	s.Require().NoError(reconciler.Provide(reconciler.Lookup(keycache.Reconciler.Name()),
		func() keycache.Deps { return keycache.Deps{Keys: s.b} }))
	m, err := reconciler.New(reconciler.Config{
		KV:          s.nc,
		Bucket:      reconcileBucket,
		Buckets:     map[reconciler.Bucket]string{reconciler.BucketEnrollment: enrollmentBucket},
		Host:        "controller-b",
		Definitions: []*reconciler.Definition{reconciler.Lookup(keycache.Reconciler.Name())},
	})
	s.Require().NoError(err)
	ctx, cancel := context.WithCancel(context.Background())
	s.T().Cleanup(cancel)
	m.Start(ctx)
}

// admit writes the record of an admitted machine, as an acceptance on a
// controller does, and waits until B has its key in its cache.
func (s *KeycachePublicTestSuite) admit(
	machineID string,
	hostname string,
) {
	data, err := json.Marshal(admission.AcceptedAgent{
		MachineID: machineID, Hostname: hostname, PublicKey: []byte("key of " + machineID),
	})
	s.Require().NoError(err)
	// An admission clears the revoked record of an earlier row.
	s.Require().NoError(s.nc.KVDelete(context.Background(), enrollmentBucket, "revoked."+machineID))
	_, err = s.nc.KVPut(context.Background(), enrollmentBucket,
		admission.AcceptedKVPrefix+machineID, data)
	s.Require().NoError(err)
	s.Eventually(func() bool {
		r, err := s.b.LookupAgentKey(context.Background(), machineID)

		return err == nil && r.Hostname == hostname
	}, wait, 10*time.Millisecond)
}

func (s *KeycachePublicTestSuite) TestChangeOnAnotherController() {
	const machineID = "9c1e5a7b3d2f4e6a8c0b1d3f5e7a9c2b"

	tests := []struct {
		name string
		// change is what controller A does to the machine.
		change       func() error
		validateFunc func(*admission.AcceptedAgent, error)
	}{
		{
			name: "when A revokes the machine, B drops its key and the machine does not verify",
			change: func() error {
				return s.a.RemoveAgentKey(context.Background(), machineID)
			},
			validateFunc: func(_ *admission.AcceptedAgent, err error) {
				s.ErrorIs(err, admission.ErrAgentKeyNotFound)
			},
		},
		{
			name: "when A renames the machine, B reads its record again",
			change: func() error {
				return s.a.RenameAgentKey(context.Background(), machineID, "web-02")
			},
			validateFunc: func(r *admission.AcceptedAgent, err error) {
				s.Require().NoError(err)
				s.Equal("web-02", r.Hostname)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.admit(machineID, "web-01")

			s.Require().NoError(tc.change())

			var (
				got *admission.AcceptedAgent
				err error
			)
			s.Eventually(func() bool {
				got, err = s.b.LookupAgentKey(context.Background(), machineID)

				return err != nil || got.Hostname != "web-01"
			}, wait, 10*time.Millisecond)
			tc.validateFunc(got, err)
		})
	}
}

func (s *KeycachePublicTestSuite) TestReconciler() {
	tests := []struct {
		name         string
		validateFunc func(*reconciler.Definition)
	}{
		{
			name: "it runs in each controller, because each controller keeps its own cache",
			validateFunc: func(d *reconciler.Definition) {
				s.Equal(reconciler.ModeEach, d.Mode)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(reconciler.Lookup(keycache.Reconciler.Name()))
		})
	}
}
