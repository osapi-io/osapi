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
	"errors"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/cli/commands/snapshot"
	"github.com/osapi-io/osapi/internal/cli/commands/snapshot/mocks"
	"github.com/osapi-io/osapi/internal/config"
)

const (
	audStream = "osapi-AUDIT"
	recStream = "KV_osapi-reconcile"
	rec       = "$KV.osapi-reconcile."
)

// header is the first line of a snapshot of the two stores of cfg.
const header = `{"release":"v0.4.0","stores":["osapi-AUDIT","KV_osapi-reconcile"]}` + "\n"

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl    *gomock.Controller
	js      *mocks.MockJetStream
	w       *auditmocks.MockWriter
	fs      avfs.VFS
	spans   *tracetest.SpanRecorder
	entries []audit.Entry
	dialErr error
	dialed  bool
}

func (s *MethodsPublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.js = mocks.NewMockJetStream(s.ctrl)
	s.w = auditmocks.NewMockWriter(s.ctrl)
	s.fs = memfs.New()
	s.entries = nil
	s.dialErr = nil
	s.dialed = false
	s.spans = tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
	s.T().Cleanup(func() { otel.SetTracerProvider(previous) })
}

// keep keeps the audit entry e in s.entries.
func (s *MethodsPublicTestSuite) keep(
	_ context.Context,
	e audit.Entry,
) error {
	s.entries = append(s.entries, e)

	return nil
}

// deps are the deps of a run against s.js, with s.w as its audit log.
func (s *MethodsPublicTestSuite) deps() snapshot.Deps {
	cfg := config.Config{}
	cfg.Controller.NATS.Namespace = "osapi"
	cfg.NATS.Audit.Stream = "AUDIT"
	cfg.NATS.Audit.Subject = "audit"
	cfg.NATS.Reconcile.Bucket = "reconcile"
	return snapshot.Deps{
		Config: cfg,
		FS:     s.fs,
		Dial: func(context.Context, config.NATSConnection) (snapshot.JetStream, func(), error) {
			s.dialed = true
			if s.dialErr != nil {
				return nil, nil, s.dialErr
			}

			return s.js, func() {}, nil
		},
		Version: func() string { return "v0.5.0" },
		Tracer: func(context.Context, string) (func(context.Context) error, error) {
			return func(context.Context) error { return nil }, nil
		},
		Audit: s.w.Write,
	}
}

// msg is a message of a stream at seq.
func (s *MethodsPublicTestSuite) msg(
	seq uint64,
	subject string,
	h nats.Header,
	data string,
) jetstream.Msg {
	m := auditmocks.NewMockMsg(s.ctrl)
	m.EXPECT().Metadata().
		Return(&jetstream.MsgMetadata{Sequence: jetstream.SequencePair{Stream: seq}}, nil).
		AnyTimes()
	m.EXPECT().Subject().Return(subject).AnyTimes()
	m.EXPECT().Headers().Return(h).AnyTimes()
	m.EXPECT().Data().Return([]byte(data)).AnyTimes()

	return m
}

// names are the names of the spans that ended.
func (s *MethodsPublicTestSuite) names() []string {
	ended := s.spans.Ended()
	out := make([]string, 0, len(ended))
	for _, sp := range ended {
		out = append(out, sp.Name())
	}

	return out
}

func (s *MethodsPublicTestSuite) TestSave() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(snapshot.Output, error)
	}{
		{
			name: "when each store is read, the file has each message but the stale keys of the reconcile bucket",
			setup: func() {
				gomock.InOrder(
					s.js.EXPECT().StreamRead(gomock.Any(), audStream, uint64(0), gomock.Any()).
						Return([]jetstream.Msg{
							s.msg(1, "osapi.audit.a", nats.Header{
								"Nats-Msg-Id":   {"a"},
								"Nats-Sequence": {"1"},
								"Traceparent":   {"00-x"},
							}, `{"action":"a"}`),
						}, nil),
					s.js.EXPECT().StreamRead(gomock.Any(), audStream, uint64(2), gomock.Any()).
						Return(nil, nil),
					s.js.EXPECT().StreamRead(gomock.Any(), recStream, uint64(0), gomock.Any()).
						Return([]jetstream.Msg{
							s.msg(1, rec+"lease.web", nil, "l"),
							s.msg(2, rec+"status.web", nats.Header{
								"Nats-Expected-Last-Subject-Sequence": {"0"},
							}, "s"),
							s.msg(3, rec+"control.web.run", nil, "r"),
							s.msg(4, rec+"control.web.pause", nil, "p"),
							s.msg(5, rec+"job-store-full", nil, "f"),
							s.msg(6, rec+"refused.m1", nil, "x"),
							s.msg(9, rec+"deadletters.5", nil, "d"),
						}, nil),
					s.js.EXPECT().StreamRead(gomock.Any(), recStream, uint64(10), gomock.Any()).
						Return(nil, nil),
				)
			},
			validateFunc: func(got snapshot.Output, err error) {
				s.Require().NoError(err)
				s.Equal(snapshot.Output{
					File:    "osapi.snapshot",
					Release: "v0.5.0",
					Stores: []snapshot.Store{
						{Name: audStream, Messages: 1},
						{Name: recStream, Messages: 2},
					},
				}, got)
				b, err := avfs.ReadFile(s.fs, "osapi.snapshot")
				s.Require().NoError(err)
				s.Equal(
					`{"release":"v0.5.0","stores":["osapi-AUDIT","KV_osapi-reconcile"]}`+"\n"+
						`{"store":"osapi-AUDIT","subject":"osapi.audit.a","header":{"Nats-Msg-Id":["a"],"Traceparent":["00-x"]},"data":"eyJhY3Rpb24iOiJhIn0="}`+"\n"+
						`{"store":"KV_osapi-reconcile","subject":"$KV.osapi-reconcile.status.web","data":"cw=="}`+"\n"+
						`{"store":"KV_osapi-reconcile","subject":"$KV.osapi-reconcile.control.web.pause","data":"cA=="}`+"\n",
					string(b),
				)
				info, err := s.fs.Stat("osapi.snapshot")
				s.Require().NoError(err)
				s.Equal("-rw-------", info.Mode().Perm().String())
				s.Require().Len(s.entries, 1)
				s.Equal(200, s.entries[0].ResponseCode)
				s.Equal("osapi.snapshot", s.entries[0].Target)
				s.Equal("release=v0.5.0 stores=2 messages=3", s.entries[0].RequestSummary)
				s.Equal(
					[]string{
						"snapshot.save.store",
						"snapshot.save.store",
						"file.write",
						"snapshot.save",
					},
					s.names(),
				)
			},
		},
		{
			name: "when a read fails, the file at the path stays, and the entry is a failure",
			setup: func() {
				s.Require().NoError(avfs.WriteFile(s.fs, "osapi.snapshot", []byte("old"), 0o600))
				s.js.EXPECT().StreamRead(gomock.Any(), audStream, uint64(0), gomock.Any()).
					Return(nil, errors.New("no route"))
			},
			validateFunc: func(_ snapshot.Output, err error) {
				s.EqualError(err, "read osapi-AUDIT: no route")
				b, rerr := avfs.ReadFile(s.fs, "osapi.snapshot")
				s.Require().NoError(rerr)
				s.Equal("old", string(b))
				entries, derr := s.fs.ReadDir(".")
				s.Require().NoError(derr)
				var left []string
				for _, e := range entries {
					if strings.Contains(e.Name(), "snapshot") {
						left = append(left, e.Name())
					}
				}
				s.Len(left, 1)
				s.Require().Len(s.entries, 1)
				s.Equal(500, s.entries[0].ResponseCode)
				s.Equal("release=v0.5.0 stores=1 messages=0 error=read osapi-AUDIT: no route",
					s.entries[0].RequestSummary)
			},
		},
		{
			name: "when a message has no metadata, it is the error",
			setup: func() {
				m := auditmocks.NewMockMsg(s.ctrl)
				m.EXPECT().Metadata().Return(nil, errors.New("not a JetStream message"))
				s.js.EXPECT().StreamRead(gomock.Any(), audStream, uint64(0), gomock.Any()).
					Return([]jetstream.Msg{m}, nil)
			},
			validateFunc: func(_ snapshot.Output, err error) {
				s.EqualError(err, "read osapi-AUDIT: not a JetStream message")
			},
		},
		{
			name: "when a write of the file fails, it is the error",
			setup: func() {
				vfs := failfs.New(memfs.New())
				_ = vfs.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
						if fn == avfs.FnFileWrite {
							return errors.New("disk full")
						}

						return nil
					},
				)
				s.fs = vfs
				// A message larger than the buffer of the file writes through it.
				s.js.EXPECT().StreamRead(gomock.Any(), audStream, uint64(0), gomock.Any()).
					Return([]jetstream.Msg{
						s.msg(1, "osapi.audit.a", nil, strings.Repeat("a", 5000)),
					}, nil)
			},
			validateFunc: func(_ snapshot.Output, err error) {
				s.ErrorContains(err, "write osapi-AUDIT: ")
				s.ErrorContains(err, "disk full")
			},
		},
		{
			name:  "when NATS cannot be reached, it is the error, and the entry is a failure",
			setup: func() { s.dialErr = errors.New("connect to NATS: no servers") },
			validateFunc: func(_ snapshot.Output, err error) {
				s.EqualError(err, "connect to NATS: no servers")
				s.Require().Len(s.entries, 1)
				s.Equal(500, s.entries[0].ResponseCode)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.w.EXPECT().
				Write(gomock.Any(), audittest.Action("snapshot.save")).
				DoAndReturn(s.keep).
				AnyTimes()
			tc.setup()
			got, err := snapshot.Save(context.Background(), s.deps(),
				snapshot.SaveInput{File: "osapi.snapshot"})
			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestRestore() {
	tests := []struct {
		name         string
		file         string
		dev          bool
		setup        func()
		validateFunc func(snapshot.Output, error)
	}{
		{
			name: "when each store is there, each message is written again, in order",
			file: header +
				`{"store":"osapi-AUDIT","subject":"osapi.audit.a","header":{"Nats-Msg-Id":["a"]},"data":"YQ=="}` + "\n" +
				`{"store":"KV_osapi-reconcile","subject":"$KV.osapi-reconcile.status.web","data":"cw=="}` + "\n",
			setup: func() {
				s.js.EXPECT().
					StreamInfo(gomock.Any(), audStream).
					Return(&jetstream.StreamInfo{}, nil)
				s.js.EXPECT().
					StreamInfo(gomock.Any(), recStream).
					Return(&jetstream.StreamInfo{}, nil)
				gomock.InOrder(
					s.js.EXPECT().PublishMsg(gomock.Any(), &nats.Msg{
						Subject: "osapi.audit.a",
						Header:  nats.Header{"Nats-Msg-Id": {"a"}},
						Data:    []byte("a"),
					}),
					s.js.EXPECT().PublishMsg(gomock.Any(), &nats.Msg{
						Subject: rec + "status.web",
						Data:    []byte("s"),
					}),
				)
			},
			validateFunc: func(got snapshot.Output, err error) {
				s.Require().NoError(err)
				s.Equal(snapshot.Output{
					File:    "osapi.snapshot",
					Release: "v0.4.0",
					Stores: []snapshot.Store{
						{Name: audStream, Messages: 1},
						{Name: recStream, Messages: 1},
					},
				}, got)
				s.Require().Len(s.entries, 1)
				s.Equal(200, s.entries[0].ResponseCode)
				s.Equal("release=v0.4.0 stores=2 messages=2", s.entries[0].RequestSummary)
				s.Equal(
					[]string{
						"snapshot.restore.store",
						"snapshot.restore.store",
						"snapshot.restore",
					},
					s.names(),
				)
			},
		},
		{
			name: "when the snapshot is of a newer release, it is refused before NATS",
			file: `{"release":"v0.6.0","stores":[]}` + "\n",
			validateFunc: func(_ snapshot.Output, err error) {
				s.EqualError(
					err,
					"the snapshot is of osapi v0.6.0, which is newer than this osapi v0.5.0: "+
						"restore it with osapi v0.6.0 or newer",
				)
				s.Require().Len(s.entries, 1)
				s.Equal(500, s.entries[0].ResponseCode)
			},
		},
		{
			name: "when this build is not a release, it restores a snapshot of a release",
			file: `{"release":"v0.6.0","stores":[]}` + "\n",
			dev:  true,
			setup: func() {
				s.js.EXPECT().StreamInfo(gomock.Any(), gomock.Any()).Times(0)
			},
			validateFunc: func(got snapshot.Output, err error) {
				s.Require().NoError(err)
				s.Equal("v0.6.0", got.Release)
				s.True(s.dialed)
			},
		},
		{
			name: "when the snapshot has a store that the config does not name, it is refused",
			file: `{"release":"v0.5.0","stores":["KV_other"]}` + "\n",
			validateFunc: func(_ snapshot.Output, err error) {
				s.EqualError(
					err,
					"the snapshot has the store KV_other, which is not a store of the config",
				)
			},
		},
		{
			name: "when a store is not there, nothing is written",
			file: header,
			setup: func() {
				s.js.EXPECT().
					StreamInfo(gomock.Any(), audStream).
					Return(&jetstream.StreamInfo{}, nil)
				s.js.EXPECT().
					StreamInfo(gomock.Any(), recStream).
					Return(nil, jetstream.ErrStreamNotFound)
			},
			validateFunc: func(_ snapshot.Output, err error) {
				s.ErrorIs(err, jetstream.ErrStreamNotFound)
				s.ErrorContains(err, "open KV_osapi-reconcile: ")
			},
		},
		{
			name: "when a subject of a later store is not of its store, it is refused before NATS",
			file: header +
				`{"store":"osapi-AUDIT","subject":"osapi.audit.a","data":"YQ=="}` + "\n" +
				`{"store":"KV_osapi-reconcile","subject":"osapi.jobs.run","data":"YQ=="}` + "\n",
			validateFunc: func(_ snapshot.Output, err error) {
				s.EqualError(
					err,
					`the snapshot has the subject "osapi.jobs.run" in KV_osapi-reconcile, which is not of the store`,
				)
				s.False(s.dialed)
				s.Require().Len(s.entries, 1)
				s.Equal(500, s.entries[0].ResponseCode)
			},
		},
		{
			name: "when a write fails, it is the error",
			file: header +
				`{"store":"KV_osapi-reconcile","subject":"$KV.osapi-reconcile.status.web","data":"cw=="}` + "\n",
			setup: func() {
				s.js.EXPECT().
					StreamInfo(gomock.Any(), gomock.Any()).
					Return(&jetstream.StreamInfo{}, nil).
					Times(2)
				s.js.EXPECT().PublishMsg(gomock.Any(), gomock.Any()).Return(errors.New("no space"))
			},
			validateFunc: func(got snapshot.Output, err error) {
				s.EqualError(
					err,
					"write $KV.osapi-reconcile.status.web to KV_osapi-reconcile: no space",
				)
				s.Equal([]snapshot.Store{{Name: audStream}, {Name: recStream}}, got.Stores)
			},
		},
		{
			name: "when a message is out of the order of the stores, it is the error",
			file: header +
				`{"store":"KV_osapi-reconcile","subject":"$KV.osapi-reconcile.status.web","data":"cw=="}` + "\n" +
				`{"store":"osapi-AUDIT","subject":"osapi.audit.a","data":"YQ=="}` + "\n",
			validateFunc: func(_ snapshot.Output, err error) {
				s.EqualError(
					err,
					"the snapshot has a message of osapi-AUDIT out of the order of its stores",
				)
				s.False(s.dialed)
			},
		},
		{
			name: "when the last line is cut, it is refused before NATS",
			file: header +
				`{"store":"osapi-AUDIT","subject":"osapi.audit.a","data":"YQ=="}` + "\n" +
				`{"store":"KV_osapi-reconcile","subj`,
			validateFunc: func(_ snapshot.Output, err error) {
				s.ErrorContains(err, "read the snapshot: ")
				s.False(s.dialed)
			},
		},
		{
			name: "when the file is not a snapshot, it is the error",
			file: "not a snapshot",
			validateFunc: func(_ snapshot.Output, err error) {
				s.ErrorContains(err, "read osapi.snapshot: it is not a snapshot: ")
			},
		},
		{
			name: "when the file is not there, it is the error",
			validateFunc: func(_ snapshot.Output, err error) {
				s.ErrorContains(err, "read osapi.snapshot: ")
			},
		},
		{
			name:  "when NATS cannot be reached, it is the error",
			file:  header,
			setup: func() { s.dialErr = errors.New("connect to NATS: no servers") },
			validateFunc: func(_ snapshot.Output, err error) {
				s.EqualError(err, "connect to NATS: no servers")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.w.EXPECT().
				Write(gomock.Any(), audittest.Action("snapshot.restore")).
				DoAndReturn(s.keep).
				AnyTimes()
			if tc.file != "" {
				s.Require().NoError(avfs.WriteFile(s.fs, "osapi.snapshot", []byte(tc.file), 0o600))
			}
			if tc.setup != nil {
				tc.setup()
			}
			d := s.deps()
			if tc.dev {
				d.Version = func() string { return "" }
			}
			got, err := snapshot.Restore(context.Background(), d,
				snapshot.RestoreInput{File: "osapi.snapshot"})
			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestTracer() {
	noTracer := func(context.Context, string) (func(context.Context) error, error) {
		return nil, errors.New("bad endpoint")
	}
	tests := []struct {
		name         string
		action       string
		run          func(snapshot.Deps) error
		validateFunc func(error)
	}{
		{
			name:   "when the tracer of save does not start, it is the error, with no entry",
			action: "snapshot.save",
			run: func(d snapshot.Deps) error {
				_, err := snapshot.Save(context.Background(), d, snapshot.SaveInput{File: "f"})
				return err
			},
			validateFunc: func(err error) {
				s.EqualError(err, "bad endpoint")
				s.Empty(s.entries)
			},
		},
		{
			name:   "when the tracer of restore does not start, it is the error, with no entry",
			action: "snapshot.restore",
			run: func(d snapshot.Deps) error {
				_, err := snapshot.Restore(
					context.Background(),
					d,
					snapshot.RestoreInput{File: "f"},
				)
				return err
			},
			validateFunc: func(err error) {
				s.EqualError(err, "bad endpoint")
				s.Empty(s.entries)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.w.EXPECT().Write(gomock.Any(), audittest.Action(tc.action)).Times(0)
			d := s.deps()
			d.Tracer = noTracer
			tc.validateFunc(tc.run(d))
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
