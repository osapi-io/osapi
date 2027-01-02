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

package snapshot_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/snapshot"
	"github.com/osapi-io/osapi/internal/config"
)

// DialPublicTestSuite connects to NATS servers in the process: it saves the
// stores of one and restores them into a second.
type DialPublicTestSuite struct {
	suite.Suite
}

// server starts a NATS server with JetStream and the stores of cfg, and
// returns its URL and its JetStream.
func (s *DialPublicTestSuite) server() (string, jetstream.JetStream) {
	ns, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, JetStream: true, StoreDir: s.T().TempDir(),
	})
	s.Require().NoError(err)
	ns.Start()
	s.T().Cleanup(ns.Shutdown)
	s.Require().True(ns.ReadyForConnections(5 * time.Second))
	nc, err := nats.Connect(ns.ClientURL())
	s.Require().NoError(err)
	s.T().Cleanup(nc.Close)
	js, err := jetstream.New(nc)
	s.Require().NoError(err)
	ctx := context.Background()
	_, err = js.CreateStream(ctx, jetstream.StreamConfig{
		Name: "osapi-AUDIT", Subjects: []string{"osapi.audit.>"},
	})
	s.Require().NoError(err)
	for _, b := range []string{"osapi-jobs", "osapi-cluster", "osapi-reconcile"} {
		_, err = js.CreateKeyValue(ctx, jetstream.KeyValueConfig{
			Bucket: b, History: 10, LimitMarkerTTL: time.Hour,
		})
		s.Require().NoError(err)
	}
	_, err = js.CreateObjectStore(ctx, jetstream.ObjectStoreConfig{Bucket: "osapi-file-objects"})
	s.Require().NoError(err)

	return ns.ClientURL(), js
}

// put writes each key and value to the bucket of js.
func (s *DialPublicTestSuite) put(
	js jetstream.JetStream,
	bucket string,
	kv ...string,
) {
	ctx := context.Background()
	b, err := js.KeyValue(ctx, bucket)
	s.Require().NoError(err)
	for i := 0; i < len(kv); i += 2 {
		_, err = b.Put(ctx, kv[i], []byte(kv[i+1]))
		s.Require().NoError(err)
	}
}

// keys are the keys of the bucket of js.
func (s *DialPublicTestSuite) keys(
	js jetstream.JetStream,
	bucket string,
) []string {
	ctx := context.Background()
	b, err := js.KeyValue(ctx, bucket)
	s.Require().NoError(err)
	keys, err := b.Keys(ctx)
	s.Require().NoError(err)

	return keys
}

// roundTrip saves the stores of a first server and restores them into a
// second, with Dial, and checks the stores of the second.
func (s *DialPublicTestSuite) roundTrip() {
	ctx := context.Background()
	srcURL, src := s.server()
	dstURL, dst := s.server()

	cluster, err := src.KeyValue(ctx, "osapi-cluster")
	s.Require().NoError(err)
	_, err = cluster.Put(ctx, "spec", []byte("v1"))
	s.Require().NoError(err)
	rev, err := cluster.Put(ctx, "spec", []byte("v2"))
	s.Require().NoError(err)
	_, err = cluster.Update(ctx, "spec", []byte("v3"), rev)
	s.Require().NoError(err)
	_, err = cluster.Put(ctx, "gone", []byte("x"))
	s.Require().NoError(err)
	s.Require().NoError(cluster.Delete(ctx, "gone"))
	// A purge has Nats-Rollup, and a key with a TTL has Nats-TTL.
	s.Require().NoError(cluster.Purge(ctx, "old"))
	_, err = cluster.Create(ctx, "ttl", []byte("t"), jetstream.KeyTTL(time.Hour))
	s.Require().NoError(err)
	s.put(
		src,
		"osapi-reconcile",
		"lease.web",
		"controller-1",
		"control.web.pause",
		`{"paused":true}`,
	)
	s.put(src, "osapi-jobs", "jobs.j1", "{}", "pending.j1.web", "{}", "cut.j1.m1", "exec")
	objects, err := src.ObjectStore(ctx, "osapi-file-objects")
	s.Require().NoError(err)
	_, err = objects.PutBytes(ctx, "app.conf", []byte("port 80\n"))
	s.Require().NoError(err)
	_, err = src.Publish(ctx, "osapi.audit.local", []byte(`{"action":"a"}`))
	s.Require().NoError(err)

	cfg := config.Config{}
	cfg.Controller.NATS.Namespace = "osapi"
	cfg.Controller.NATS.Auth.Type = "none"
	cfg.NATS.Audit.Stream = "AUDIT"
	cfg.NATS.Audit.Subject = "audit"
	cfg.NATS.KV.Bucket = "jobs"
	cfg.NATS.Cluster.Bucket = "cluster"
	cfg.NATS.Reconcile.Bucket = "reconcile"
	cfg.NATS.Objects.Bucket = "file-objects"
	url := srcURL
	d := snapshot.Deps{
		Config: cfg,
		FS:     memfs.New(),
		Dial: func(
			ctx context.Context,
			conn config.NATSConnection,
		) (snapshot.JetStream, func(), error) {
			conn.URLs = []string{url}

			return snapshot.Dial(ctx, slog.New(slog.DiscardHandler), conn)
		},
		Version: func() string { return "v0.5.0" },
		Tracer: func(context.Context, string) (func(context.Context) error, error) {
			return func(context.Context) error { return nil }, nil
		},
	}

	saved, err := snapshot.Save(ctx, d, snapshot.SaveInput{File: "osapi.snapshot"})
	s.Require().NoError(err)
	// A key of the new store moves the sequences, so the update of spec
	// restores only with no header that expects its old sequence.
	s.put(dst, "osapi-cluster", "new", "y", "old", "y")
	url = dstURL
	restored, err := snapshot.Restore(ctx, d, snapshot.RestoreInput{File: "osapi.snapshot"})
	s.Require().NoError(err)
	s.Equal(saved.Stores, restored.Stores)

	cluster, err = dst.KeyValue(ctx, "osapi-cluster")
	s.Require().NoError(err)
	history, err := cluster.History(ctx, "spec")
	s.Require().NoError(err)
	s.Require().Len(history, 3)
	s.Equal("v3", string(history[2].Value()))
	_, err = cluster.Get(ctx, "gone")
	s.ErrorIs(err, jetstream.ErrKeyNotFound)
	// The rollup of the purge removes the old key of the new store.
	history, err = cluster.History(ctx, "old")
	s.Require().NoError(err)
	s.Require().Len(history, 1)
	s.Equal(jetstream.KeyValuePurge, history[0].Operation())
	stream, err := dst.Stream(ctx, "KV_osapi-cluster")
	s.Require().NoError(err)
	ttl, err := stream.GetLastMsgForSubject(ctx, "$KV.osapi-cluster.ttl")
	s.Require().NoError(err)
	s.NotEmpty(ttl.Header.Get(jetstream.MsgTTLHeader))
	s.Equal([]string{"control.web.pause"}, s.keys(dst, "osapi-reconcile"))
	s.Equal([]string{"jobs.j1"}, s.keys(dst, "osapi-jobs"))
	objects, err = dst.ObjectStore(ctx, "osapi-file-objects")
	s.Require().NoError(err)
	file, err := objects.GetBytes(ctx, "app.conf")
	s.Require().NoError(err)
	s.Equal("port 80\n", string(file))
	audit, err := dst.Stream(ctx, "osapi-AUDIT")
	s.Require().NoError(err)
	m, err := audit.GetMsg(ctx, 1)
	s.Require().NoError(err)
	s.JSONEq(`{"action":"a"}`, string(m.Data))
}

func (s *DialPublicTestSuite) TestDial() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the TLS of the connection does not load, it is the error",
			validateFunc: func() {
				_, _, err := snapshot.Dial(context.Background(), nil, config.NATSConnection{
					TLS: config.ClientTLS{Enabled: true, CAFile: "/no/such/ca.crt"},
				})
				s.ErrorContains(err, "nats tls: ")
			},
		},
		{
			name: "when no server answers, it is the error",
			validateFunc: func() {
				conn := config.NATSConnection{URLs: []string{"nats://127.0.0.1:1"}}
				conn.Auth.Type = "none"
				_, _, err := snapshot.Dial(
					context.Background(),
					slog.New(slog.DiscardHandler),
					conn,
				)
				s.Error(err)
			},
		},
		{
			name:         "when it connects, a save of one server restores into a second, with no stale key",
			validateFunc: s.roundTrip,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestDialPublicTestSuite(t *testing.T) {
	suite.Run(t, new(DialPublicTestSuite))
}
