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

package controllerkey_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/controllerkey"
	"github.com/osapi-io/osapi/internal/controllerkey/mocks"
	"github.com/osapi-io/osapi/internal/pki"
)

const (
	currentFile = "/keys/controller.pub"
	nextFile    = "/keys/controller.next.pub"
)

type FollowPublicTestSuite struct {
	suite.Suite

	ctrl   *gomock.Controller
	fs     avfs.VFS
	record *mocks.MockReader
	// spans are the spans that a row ended, and previous is the tracer
	// provider before the row.
	spans    *tracetest.SpanRecorder
	previous trace.TracerProvider
	// current is the current key of a row of TestTake.
	current pki.PublicKey
}

func TestFollowPublicTestSuite(t *testing.T) {
	suite.Run(t, new(FollowPublicTestSuite))
}

func (s *FollowPublicTestSuite) SetupSubTest() {
	s.spans = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
	s.ctrl = gomock.NewController(s.T())
	s.fs = memfs.New()
	s.Require().NoError(s.fs.MkdirAll("/keys", 0o700))
	s.record = mocks.NewMockReader(s.ctrl)
}

func (s *FollowPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// spanOf is the span of the change that the row made, as its name and its
// path. The audit spans of the row are not changes.
func (s *FollowPublicTestSuite) spanOf() (string, string) {
	var changes []sdktrace.ReadOnlySpan
	for _, span := range s.spans.Ended() {
		if strings.HasPrefix(span.Name(), "controller_key.") {
			changes = append(changes, span)
		}
	}
	s.Require().Len(changes, 1)
	path := ""
	for _, kv := range changes[0].Attributes() {
		if kv.Key == "osapi.path" {
			path = kv.Value.AsString()
		}
	}

	return changes[0].Name(), path
}

// key is a controller key pair.
func (s *FollowPublicTestSuite) key() (pki.PublicKey, pki.PrivateKey) {
	pub, priv, err := pki.GenerateKey()
	s.Require().NoError(err)

	return pub, priv
}

// endorse writes the endorsement of next, as a rotation record that the
// current key signs and that names next leaves it.
func (s *FollowPublicTestSuite) endorse(
	next pki.PublicKey,
) {
	s.Require().NoError(avfs.WriteFile(s.fs, nextFile+".endorsed",
		[]byte(pki.FingerprintOf(next)), 0o644))
}

// pemOf is the PEM file of key.
func pemOf(
	key pki.PublicKey,
) []byte {
	return pki.PublicKeyPEM(key)
}

// failing is fsys with each call of fn failing.
func failing(
	fsys avfs.VFS,
	fn avfs.FnVFS,
) avfs.VFS {
	vfs := failfs.New(fsys)
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, _ *failfs.FailParam) error {
		if got == fn {
			return errors.New("injected")
		}

		return nil
	})

	return vfs
}

// follower is a follower of keys, with the suite's files.
func (s *FollowPublicTestSuite) follower(
	keys *pki.Manager,
) controllerkey.Follower {
	return controllerkey.Follower{
		Log:         slog.New(slog.DiscardHandler),
		FS:          s.fs,
		Keys:        keys,
		Record:      s.record,
		CurrentFile: currentFile,
		NextFile:    nextFile,
		Mode:        0o644,
		Pending:     audit.Pending{Log: slog.New(slog.DiscardHandler)},
	}
}

func (s *FollowPublicTestSuite) TestLoad() {
	current, _ := s.key()
	next, _ := s.key()

	tests := []struct {
		name string
		// setup writes the files and gives the keys that the process has.
		setup        func(f *controllerkey.Follower, keys *pki.Manager)
		wantErr      string
		validateFunc func(keys *pki.Manager)
	}{
		{
			name: "when the files are there, the current and the next key",
			setup: func(*controllerkey.Follower, *pki.Manager) {
				s.Require().NoError(avfs.WriteFile(s.fs, currentFile, pemOf(current), 0o644))
				s.Require().NoError(avfs.WriteFile(s.fs, nextFile, pemOf(next), 0o644))
			},
			validateFunc: func(keys *pki.Manager) {
				s.Equal(current, keys.ControllerPublicKey())
				s.Equal(next, keys.NextControllerPublicKey())
			},
		},
		{
			name: "when the process has another current key, the key of the file replaces it",
			setup: func(_ *controllerkey.Follower, keys *pki.Manager) {
				keys.SetControllerPublicKey(next)
				s.Require().NoError(avfs.WriteFile(s.fs, currentFile, pemOf(current), 0o644))
			},
			validateFunc: func(keys *pki.Manager) {
				s.Equal(current, keys.ControllerPublicKey())
				s.Nil(keys.NextControllerPublicKey())
				name, path := s.spanOf()
				s.Equal("controller_key.trust", name)
				s.Equal(currentFile+".trusted", path)
			},
		},
		{
			name: "when the trust of the key does not write, the process does not take it",
			setup: func(f *controllerkey.Follower, _ *pki.Manager) {
				s.Require().NoError(avfs.WriteFile(s.fs, currentFile, pemOf(current), 0o644))
				f.FS = failing(s.fs, avfs.FnRename)
			},
			wantErr: "keep the trust of the controller key: ",
			validateFunc: func(keys *pki.Manager) {
				s.Nil(keys.ControllerPublicKey())
			},
		},
		{
			name:  "when there is no file, no key",
			setup: func(*controllerkey.Follower, *pki.Manager) {},
			validateFunc: func(keys *pki.Manager) {
				s.Nil(keys.ControllerPublicKey())
				s.Nil(keys.NextControllerPublicKey())
			},
		},
		{
			name: "when the current key does not parse, the error names the file",
			setup: func(*controllerkey.Follower, *pki.Manager) {
				s.Require().NoError(avfs.WriteFile(s.fs, currentFile, []byte("x"), 0o644))
			},
			wantErr: "parse " + currentFile,
		},
		{
			name: "when the next key does not read, the error names the file",
			setup: func(*controllerkey.Follower, *pki.Manager) {
				s.Require().NoError(avfs.WriteFile(s.fs, currentFile, pemOf(current), 0o644))
				s.Require().NoError(s.fs.Mkdir(nextFile, 0o700))
			},
			wantErr: "read " + nextFile,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			keys := pki.New(s.fs, "/keys", "nats")
			f := s.follower(keys)
			tc.setup(&f, keys)

			err := f.Load(context.Background())

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
			} else {
				s.Require().NoError(err)
			}
			if tc.validateFunc != nil {
				tc.validateFunc(keys)
			}
		})
	}
}

// TestTrust is the audit entry of each key that a process takes from
// CurrentFile: one for each key, also across a start and a rotation.
func (s *FollowPublicTestSuite) TestTrust() {
	first, _ := s.key()
	second, secondPriv := s.key()

	tests := []struct {
		name string
		// steps are what the process does after its first pass, which takes
		// the first key: "pass", "start" of a new process, "copy" of the
		// second key to the file, or "switch" to the second key.
		steps []string
		// want are the keys of the entries controller_key.trust, in order.
		want []pki.PublicKey
		// current is the key that the process has at the end.
		current pki.PublicKey
		// wantErr is the error of the last step, after a "break" of the
		// file of the trust.
		wantErr string
	}{
		{
			name:    "when the file of the trust does not read, the start is an error",
			steps:   []string{"break", "copy", "pass"},
			wantErr: "keep the trust of the controller key: read the trust of the controller key",
		},
		{
			name:    "when the file of the trust does not read, the switch is an error",
			steps:   []string{"break", "switch"},
			wantErr: "keep the controller's new key: read the trust of the controller key",
		},
		{
			name:  "when the file stays the same, each pass and each start write no entry",
			steps: []string{"pass", "start", "pass"},
			want:  []pki.PublicKey{first}, current: first,
		},
		{
			name:  "when the file gets another key, the next pass takes it, with its entry",
			steps: []string{"copy", "pass", "pass"},
			want:  []pki.PublicKey{first, second}, current: second,
		},
		{
			name:  "when the file gets another key while the process is down, the start takes it",
			steps: []string{"copy", "start"},
			want:  []pki.PublicKey{first, second}, current: second,
		},
		{
			name:  "when a rotation switched the key, the next start writes no entry of it",
			steps: []string{"switch", "pass", "start"},
			want:  []pki.PublicKey{first}, current: second,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			// The audit log sends the entry of a file that is on the disk,
			// so the files of this test are.
			dir := s.T().TempDir()
			f := s.follower(pki.New(osfs.NewWithNoIdm(), dir, "nats"))
			f.FS = osfs.NewWithNoIdm()
			f.CurrentFile = filepath.Join(dir, "controller.pub")
			f.NextFile = filepath.Join(dir, "controller.next.pub")
			f.Pending.Dir = dir
			f.Pending.User = "nats"
			var got []string
			writer := auditmocks.NewMockWriter(s.ctrl)
			writer.EXPECT().Write(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, e audit.Entry) error {
					if e.Action == "controller_key.trust" {
						s.Equal(audit.ActorSystem, e.Actor)
						s.Equal("nats", e.User)
						s.Equal("controller-key", e.Target)
						got = append(got, e.RequestSummary)
					}
					return nil
				}).AnyTimes()
			f.Audit = writer
			s.Require().NoError(os.WriteFile(f.CurrentFile, pemOf(first), 0o644))
			s.Require().NoError(f.Load(context.Background()))

			var err error
			for _, step := range tc.steps {
				switch step {
				case "break":
					trusted := f.CurrentFile + ".trusted"
					s.Require().NoError(os.Remove(trusted))
					s.Require().NoError(os.Mkdir(trusted, 0o755))
					continue
				case "copy":
					s.Require().NoError(os.WriteFile(f.CurrentFile, pemOf(second), 0o644))
					continue
				case "switch":
					f.Keys.SetNextControllerPublicKey(second)
					s.Require().NoError(os.WriteFile(f.NextFile+".endorsed",
						[]byte(pki.FingerprintOf(second)), 0o644))
					rec := pki.ControllerKeyRecord{Serial: 2, Current: second}
					rec.Sign(secondPriv)
					s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
					err = f.Follow(context.Background())
				case "start":
					f.Keys = pki.New(osfs.NewWithNoIdm(), dir, "nats")
					err = f.Load(context.Background())
				default:
					err = f.Load(context.Background())
				}
				if tc.wantErr != "" && err != nil {
					s.ErrorContains(err, tc.wantErr)

					return
				}
				s.Require().NoError(err)
			}
			s.Empty(tc.wantErr, "a step must fail")

			var want []string
			for _, key := range tc.want {
				want = append(want, "file="+f.CurrentFile+" key="+pki.FingerprintOf(key))
			}
			s.Equal(want, got)
			s.Equal(tc.current, f.Keys.ControllerPublicKey())
		})
	}
}

func (s *FollowPublicTestSuite) TestFollow() {
	// entries are the audit entries that the writer of a row got, and
	// onDisk is the next key file of the row that writes to the disk.
	var entries []audit.Entry
	var onDisk string

	tests := []struct {
		name string
		// setup gives the follower its keys, its files and its record, with
		// current the key that the process has and priv its private key.
		setup func(f *controllerkey.Follower, keys *pki.Manager, current pki.PublicKey, priv pki.PrivateKey)
		// wantErr is the error of the pass, which the status of the loop has.
		wantErr      string
		validateFunc func(keys *pki.Manager, current pki.PublicKey)
	}{
		{
			name: "when the process has no key, it reads no record",
			setup: func(_ *controllerkey.Follower, keys *pki.Manager, _ pki.PublicKey, _ pki.PrivateKey) {
				keys.SetControllerPublicKey(nil)
			},
			validateFunc: func(keys *pki.Manager, _ pki.PublicKey) {
				s.Nil(keys.ControllerPublicKey())
			},
		},
		{
			name: "when the record does not read, nothing changes",
			setup: func(*controllerkey.Follower, *pki.Manager, pki.PublicKey, pki.PrivateKey) {
				s.record.EXPECT().ControllerKey(gomock.Any()).
					Return(pki.ControllerKeyRecord{}, false, errors.New("no bucket"))
			},
			wantErr: "read the controller key record: no bucket",
			validateFunc: func(keys *pki.Manager, current pki.PublicKey) {
				s.Equal(current, keys.ControllerPublicKey())
			},
		},
		{
			name: "when there is no record, nothing changes",
			setup: func(*controllerkey.Follower, *pki.Manager, pki.PublicKey, pki.PrivateKey) {
				s.record.EXPECT().ControllerKey(gomock.Any()).
					Return(pki.ControllerKeyRecord{}, false, nil)
			},
			validateFunc: func(keys *pki.Manager, current pki.PublicKey) {
				s.Equal(current, keys.ControllerPublicKey())
				s.Nil(keys.NextControllerPublicKey())
			},
		},
		{
			name: "when a rotation starts, it keeps the next key, with an audit entry and no key in it",
			setup: func(f *controllerkey.Follower, _ *pki.Manager, current pki.PublicKey, priv pki.PrivateKey) {
				// The audit log sends the entry of a file that is on the
				// disk, so the files of this row are.
				dir := s.T().TempDir()
				f.FS = osfs.NewWithNoIdm()
				f.NextFile = filepath.Join(dir, "controller.next.pub")
				onDisk = f.NextFile
				f.Pending.Dir = dir
				f.Pending.User = "nats"
				writer := auditmocks.NewMockWriter(s.ctrl)
				writer.EXPECT().Write(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						entries = append(entries, e)
						return nil
					})
				f.Audit = writer
				next, _ := s.key()
				rec := pki.ControllerKeyRecord{Serial: 1, Current: current, Next: next}
				rec.Sign(priv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			validateFunc: func(keys *pki.Manager, _ pki.PublicKey) {
				next := keys.NextControllerPublicKey()
				s.Require().NotNil(next)
				data, err := os.ReadFile(onDisk)
				s.Require().NoError(err)
				s.Equal(pemOf(next), data)
				info, err := os.Stat(onDisk)
				s.Require().NoError(err)
				s.Equal(os.FileMode(0o644), info.Mode().Perm())
				name, path := s.spanOf()
				s.Equal("controller_key.next.keep", name)
				s.Equal(onDisk, path)
				s.Require().Len(entries, 1)
				e := entries[0]
				s.Equal(audit.ActorSystem, e.Actor)
				s.Equal("nats", e.User)
				s.Equal("controller_key.next.keep", e.Action)
				s.Equal("controller-key", e.Target)
				s.Equal("file="+onDisk, e.RequestSummary)
				s.NotContains(e.RequestSummary, strings.TrimSpace(string(pemOf(next))))
			},
		},
		{
			name: "when it has the next key already, endorsed, nothing changes",
			setup: func(_ *controllerkey.Follower, keys *pki.Manager, current pki.PublicKey, priv pki.PrivateKey) {
				next, _ := s.key()
				keys.SetNextControllerPublicKey(next)
				s.endorse(next)
				rec := pki.ControllerKeyRecord{Serial: 1, Current: current, Next: next}
				rec.Sign(priv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			validateFunc: func(keys *pki.Manager, _ pki.PublicKey) {
				s.NotNil(keys.NextControllerPublicKey())
				s.NoFileExists(nextFile)
				s.Empty(s.spans.Ended())
			},
		},
		{
			name: "when the next key does not write, it is not kept",
			setup: func(f *controllerkey.Follower, _ *pki.Manager, current pki.PublicKey, priv pki.PrivateKey) {
				f.FS = failing(s.fs, avfs.FnRename)
				next, _ := s.key()
				rec := pki.ControllerKeyRecord{Serial: 1, Current: current, Next: next}
				rec.Sign(priv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			wantErr: "keep the next controller key: ",
			validateFunc: func(keys *pki.Manager, _ pki.PublicKey) {
				s.Nil(keys.NextControllerPublicKey())
			},
		},
		{
			name: "when a record with no rotation replaced the next key, it drops it",
			setup: func(_ *controllerkey.Follower, keys *pki.Manager, current pki.PublicKey, priv pki.PrivateKey) {
				next, _ := s.key()
				keys.SetNextControllerPublicKey(next)
				s.Require().NoError(avfs.WriteFile(s.fs, nextFile, pemOf(next), 0o644))
				rec := pki.ControllerKeyRecord{Serial: 2, Current: current}
				rec.Sign(priv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			validateFunc: func(keys *pki.Manager, _ pki.PublicKey) {
				s.Nil(keys.NextControllerPublicKey())
				_, err := s.fs.Stat(nextFile)
				s.ErrorIs(err, os.ErrNotExist)
				name, path := s.spanOf()
				s.Equal("controller_key.next.drop", name)
				s.Equal(currentFile, path)
			},
		},
		{
			name: "when the next key to drop has no file, it drops the key",
			setup: func(_ *controllerkey.Follower, keys *pki.Manager, current pki.PublicKey, priv pki.PrivateKey) {
				next, _ := s.key()
				keys.SetNextControllerPublicKey(next)
				rec := pki.ControllerKeyRecord{Serial: 2, Current: current}
				rec.Sign(priv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			validateFunc: func(keys *pki.Manager, _ pki.PublicKey) {
				s.Nil(keys.NextControllerPublicKey())
			},
		},
		{
			name: "when the next key does not remove, it keeps it",
			setup: func(f *controllerkey.Follower, keys *pki.Manager, current pki.PublicKey, priv pki.PrivateKey) {
				next, _ := s.key()
				keys.SetNextControllerPublicKey(next)
				f.FS = failing(s.fs, avfs.FnRemove)
				rec := pki.ControllerKeyRecord{Serial: 2, Current: current}
				rec.Sign(priv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			wantErr: "remove the next controller key: ",
			validateFunc: func(keys *pki.Manager, _ pki.PublicKey) {
				s.NotNil(keys.NextControllerPublicKey())
			},
		},
		{
			name: "when a record with no rotation comes and it has no next key, nothing changes",
			setup: func(_ *controllerkey.Follower, _ *pki.Manager, current pki.PublicKey, priv pki.PrivateKey) {
				rec := pki.ControllerKeyRecord{Serial: 2, Current: current}
				rec.Sign(priv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			validateFunc: func(keys *pki.Manager, current pki.PublicKey) {
				s.Equal(current, keys.ControllerPublicKey())
				s.Nil(keys.NextControllerPublicKey())
			},
		},
		{
			name: "when the next key signs the switch, it becomes the current key",
			setup: func(_ *controllerkey.Follower, keys *pki.Manager, _ pki.PublicKey, _ pki.PrivateKey) {
				next, nextPriv := s.key()
				keys.SetNextControllerPublicKey(next)
				s.Require().NoError(avfs.WriteFile(s.fs, nextFile, pemOf(next), 0o644))
				s.endorse(next)
				rec := pki.ControllerKeyRecord{Serial: 3, Current: next}
				rec.Sign(nextPriv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			validateFunc: func(keys *pki.Manager, current pki.PublicKey) {
				now := keys.ControllerPublicKey()
				s.NotEqual(current, now)
				s.Equal(current, keys.PreviousControllerPublicKey())
				s.Nil(keys.NextControllerPublicKey())
				data, err := avfs.ReadFile(s.fs, currentFile)
				s.Require().NoError(err)
				s.Equal(pemOf(now), data)
				s.NoFileExists(nextFile)
				name, path := s.spanOf()
				s.Equal("controller_key.switch", name)
				s.Equal(currentFile, path)
			},
		},
		{
			name: "when the switch does not write the key, the current key stays",
			setup: func(f *controllerkey.Follower, keys *pki.Manager, _ pki.PublicKey, _ pki.PrivateKey) {
				next, nextPriv := s.key()
				keys.SetNextControllerPublicKey(next)
				s.endorse(next)
				f.FS = failing(s.fs, avfs.FnRename)
				rec := pki.ControllerKeyRecord{Serial: 3, Current: next}
				rec.Sign(nextPriv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			wantErr: "keep the controller's new key: ",
			validateFunc: func(keys *pki.Manager, current pki.PublicKey) {
				s.Equal(current, keys.ControllerPublicKey())
				s.NotNil(keys.NextControllerPublicKey())
			},
		},
		{
			name: "when the switch does not write its trust, the current key stays",
			setup: func(f *controllerkey.Follower, keys *pki.Manager, current pki.PublicKey, _ pki.PrivateKey) {
				next, nextPriv := s.key()
				keys.SetNextControllerPublicKey(next)
				s.endorse(next)
				s.Require().NoError(avfs.WriteFile(s.fs, currentFile+".trusted",
					[]byte(pki.FingerprintOf(current)), 0o644))
				f.FS = failing(s.fs, avfs.FnRename)
				rec := pki.ControllerKeyRecord{Serial: 3, Current: next}
				rec.Sign(nextPriv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			wantErr: "keep the controller's new key: ",
			validateFunc: func(keys *pki.Manager, current pki.PublicKey) {
				s.Equal(current, keys.ControllerPublicKey())
				s.NoFileExists(currentFile)
			},
		},
		{
			name: "when the switch does not remove the next file, the switch still holds",
			setup: func(f *controllerkey.Follower, keys *pki.Manager, _ pki.PublicKey, _ pki.PrivateKey) {
				next, nextPriv := s.key()
				keys.SetNextControllerPublicKey(next)
				s.endorse(next)
				f.FS = failing(s.fs, avfs.FnRemove)
				rec := pki.ControllerKeyRecord{Serial: 3, Current: next}
				rec.Sign(nextPriv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			wantErr: "remove the next controller key: ",
			validateFunc: func(keys *pki.Manager, current pki.PublicKey) {
				s.NotEqual(current, keys.ControllerPublicKey())
				s.Nil(keys.NextControllerPublicKey())
			},
		},
		{
			name: "when a record of the current key is signed by a different key, nothing changes",
			setup: func(_ *controllerkey.Follower, _ *pki.Manager, current pki.PublicKey, _ pki.PrivateKey) {
				next, otherPriv := s.key()
				rec := pki.ControllerKeyRecord{Serial: 9, Current: current, Next: next}
				rec.Sign(otherPriv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			validateFunc: func(keys *pki.Manager, current pki.PublicKey) {
				s.Equal(current, keys.ControllerPublicKey())
				s.Nil(keys.NextControllerPublicKey())
			},
		},
		{
			name: "when a key that the process does not have signs, nothing changes",
			setup: func(*controllerkey.Follower, *pki.Manager, pki.PublicKey, pki.PrivateKey) {
				other, otherPriv := s.key()
				rec := pki.ControllerKeyRecord{Serial: 9, Current: other}
				rec.Sign(otherPriv)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
			},
			wantErr: controllerkey.ErrKeyUnknown.Error(),
			validateFunc: func(keys *pki.Manager, current pki.PublicKey) {
				s.Equal(current, keys.ControllerPublicKey())
				s.NoFileExists(currentFile)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			entries = nil
			keys := pki.New(s.fs, "/keys", "nats")
			current, priv := s.key()
			keys.SetControllerPublicKey(current)
			f := s.follower(keys)
			tc.setup(&f, keys, current, priv)

			err := f.Follow(context.Background())

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
			} else {
				s.NoError(err)
			}
			tc.validateFunc(keys, current)
		})
	}
}

// takePass is one pass of Follow after a take: its time after the take, and
// the record that it reads: of the current key with no rotation (""), a
// rotation to the taken key ("taken") or to another key ("other"), or the
// switch to the taken key ("switch") or to the other key ("otherswitch").
type takePass struct {
	after  time.Duration
	record string
	// wantErr is the error of the pass, or nothing.
	wantErr string
}

func (s *FollowPublicTestSuite) TestTake() {
	tests := []struct {
		name string
		// key is the key that the controller sends, or nil for a new one.
		key pki.PublicKey
		// fail is the file system of the row with a call that fails, or nil.
		fail func(avfs.VFS) avfs.VFS
		// stale is whether an earlier controller left a next key.
		stale bool
		// restart follows with a new follower, which loads the files that
		// the take left, as a start of NATS after the take does.
		restart bool
		// endorse writes an endorsement of the other key after the take, as
		// a rotation record that named it left, when it is "other".
		endorse string
		// passes are the passes of Follow after the take.
		passes       []takePass
		validateFunc func(err error, f controllerkey.Follower, key pki.PublicKey, entries []audit.Entry)
	}{
		{
			name: "when the controller sends its key, it is the next key, with an audit entry of its fingerprint",
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, entries []audit.Entry) {
				s.Require().NoError(err)
				s.Equal(key, f.Keys.NextControllerPublicKey())
				data, err := os.ReadFile(f.NextFile)
				s.Require().NoError(err)
				s.Equal(pemOf(key), data)
				name, path := s.spanOf()
				s.Equal("controller_key.take", name)
				s.Equal(f.NextFile, path)
				s.Require().Len(entries, 1)
				e := entries[0]
				s.Equal(audit.ActorSystem, e.Actor)
				s.Equal("nats", e.User)
				s.Equal("controller_key.take", e.Action)
				s.Equal("controller-key", e.Target)
				s.Equal("file="+f.NextFile+" key="+pki.FingerprintOf(key)+" machine=m-2",
					e.RequestSummary)
				s.NotContains(e.RequestSummary, strings.TrimSpace(string(pemOf(key))))
			},
		},
		{
			name: "when the controller sends its key, the current key stays",
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, _ []audit.Entry) {
				s.Require().NoError(err)
				s.Equal(s.current, f.Keys.ControllerPublicKey())
				data, err := os.ReadFile(f.CurrentFile)
				s.Require().NoError(err)
				s.Equal(pemOf(s.current), data)
				s.NotEqual(key, f.Keys.ControllerPublicKey())
			},
		},
		{
			name:  "when an earlier controller left a next key, the key replaces it",
			stale: true,
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, _ []audit.Entry) {
				s.Require().NoError(err)
				s.Equal(key, f.Keys.NextControllerPublicKey())
				data, err := os.ReadFile(f.NextFile)
				s.Require().NoError(err)
				s.Equal(pemOf(key), data)
			},
		},
		{
			name:   "when no record names a rotation yet, the taken key stays across passes",
			passes: []takePass{{after: 10 * time.Second}, {after: 20 * time.Second}},
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, _ []audit.Entry) {
				s.Require().NoError(err)
				s.Equal(key, f.Keys.NextControllerPublicKey())
				data, err := os.ReadFile(f.NextFile)
				s.Require().NoError(err)
				s.Equal(pemOf(key), data)
			},
		},
		{
			name: "when the record of the rotation to the taken key comes, the rotation follows",
			passes: []takePass{
				{after: 10 * time.Second},
				{after: 20 * time.Second, record: "taken"},
				{after: 30 * time.Second, record: "switch"},
			},
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, entries []audit.Entry) {
				s.Require().NoError(err)
				s.Equal(key, f.Keys.ControllerPublicKey())
				data, err := os.ReadFile(f.CurrentFile)
				s.Require().NoError(err)
				s.Equal(pemOf(key), data)
				s.NoFileExists(f.NextFile + ".taken")
				s.NoFileExists(f.NextFile + ".endorsed")
				actions := make([]string, 0, len(entries))
				for _, e := range entries {
					actions = append(actions, e.Action)
				}
				s.Equal([]string{
					"controller_key.take", "controller_key.next.endorse", "controller_key.switch",
				}, actions)
				for _, e := range entries {
					s.NotContains(e.RequestSummary, strings.TrimSpace(string(pemOf(key))))
				}
			},
		},
		{
			name: "when a rotation record names a new key, the keep path endorses it and the switch follows",
			passes: []takePass{
				{after: 10 * time.Second, record: "other"},
				{after: 20 * time.Second, record: "otherswitch"},
			},
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, _ []audit.Entry) {
				s.Require().NoError(err)
				now := f.Keys.ControllerPublicKey()
				s.NotEqual(s.current, now)
				s.NotEqual(key, now)
				s.Nil(f.Keys.NextControllerPublicKey())
				s.NoFileExists(f.NextFile)
				s.NoFileExists(f.NextFile + ".endorsed")
			},
		},
		{
			name: "when a rotation that names the taken key ends with no switch, the drop removes its endorsement",
			passes: []takePass{
				{after: 10 * time.Second, record: "taken"},
				{after: 20 * time.Second},
			},
			validateFunc: func(err error, f controllerkey.Follower, _ pki.PublicKey, _ []audit.Entry) {
				s.Require().NoError(err)
				s.Nil(f.Keys.NextControllerPublicKey())
				s.NoFileExists(f.NextFile)
				s.NoFileExists(f.NextFile + ".endorsed")
				s.Equal(s.current, f.Keys.ControllerPublicKey())
			},
		},
		{
			name:    "when the endorsement names another key, the switch of the taken key does not happen",
			endorse: "other",
			passes: []takePass{{
				after: 10 * time.Second, record: "switch",
				wantErr: controllerkey.ErrKeyUnknown.Error(),
			}},
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, _ []audit.Entry) {
				s.Require().NoError(err)
				s.Equal(s.current, f.Keys.ControllerPublicKey())
				s.Equal(key, f.Keys.NextControllerPublicKey())
			},
		},
		{
			name:   "when the grace ends with no record of a rotation, the taken key goes",
			passes: []takePass{{after: time.Hour + time.Second}},
			validateFunc: func(err error, f controllerkey.Follower, _ pki.PublicKey, _ []audit.Entry) {
				s.Require().NoError(err)
				s.Nil(f.Keys.NextControllerPublicKey())
				s.NoFileExists(f.NextFile)
				s.NoFileExists(f.NextFile + ".taken")
			},
		},
		{
			name:   "when a record names a different next key, it replaces the taken key",
			passes: []takePass{{after: 10 * time.Second, record: "other"}},
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, _ []audit.Entry) {
				s.Require().NoError(err)
				next := f.Keys.NextControllerPublicKey()
				s.NotNil(next)
				s.NotEqual(key, next)
				data, err := os.ReadFile(f.NextFile)
				s.Require().NoError(err)
				s.Equal(pemOf(next), data)
				s.NoFileExists(f.NextFile + ".taken")
			},
		},
		{
			name: "when a taken key signs a switch to itself, the current key stays",
			passes: []takePass{{
				after: 10 * time.Second, record: "switch",
				wantErr: controllerkey.ErrKeyUnknown.Error(),
			}},
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, _ []audit.Entry) {
				s.Require().NoError(err)
				s.Equal(s.current, f.Keys.ControllerPublicKey())
				s.Equal(key, f.Keys.NextControllerPublicKey())
				data, err := os.ReadFile(f.CurrentFile)
				s.Require().NoError(err)
				s.Equal(pemOf(s.current), data)
			},
		},
		{
			name: "when the endorsement of the taken key does not write, it does not switch",
			fail: func(v avfs.VFS) avfs.VFS { return failingTo(v, ".endorsed") },
			passes: []takePass{
				{
					after:   10 * time.Second,
					record:  "taken",
					wantErr: "keep the endorsement of the next controller key: ",
				},
				{
					after: 20 * time.Second, record: "switch",
					wantErr: controllerkey.ErrKeyUnknown.Error(),
				},
			},
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, _ []audit.Entry) {
				s.Require().NoError(err)
				s.Equal(s.current, f.Keys.ControllerPublicKey())
				s.Equal(key, f.Keys.NextControllerPublicKey())
			},
		},
		{
			name:    "when NATS starts again within the grace, the taken key stays",
			restart: true,
			passes:  []takePass{{after: 30 * time.Minute}},
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, _ []audit.Entry) {
				s.Require().NoError(err)
				s.Equal(key, f.Keys.NextControllerPublicKey())
				s.FileExists(f.NextFile)
			},
		},
		{
			name:    "when NATS starts again, the grace counts from the take",
			restart: true,
			passes:  []takePass{{after: time.Hour + time.Second}},
			validateFunc: func(err error, f controllerkey.Follower, _ pki.PublicKey, _ []audit.Entry) {
				s.Require().NoError(err)
				s.Nil(f.Keys.NextControllerPublicKey())
				s.NoFileExists(f.NextFile)
				s.NoFileExists(f.NextFile + ".taken")
			},
		},
		{
			name:  "when the time of the take does not write, the next file keeps the stale key",
			stale: true,
			fail:  func(v avfs.VFS) avfs.VFS { return failingTo(v, ".taken") },
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, _ []audit.Entry) {
				s.Error(err)
				s.NotEqual(key, f.Keys.NextControllerPublicKey())
				data, err := os.ReadFile(f.NextFile)
				s.Require().NoError(err)
				s.NotEqual(pemOf(key), data)
				s.NoFileExists(f.NextFile + ".taken")
			},
		},
		{
			name:  "when the key does not write after its time, the time goes",
			stale: true,
			fail:  func(v avfs.VFS) avfs.VFS { return failingTo(v, "controller.next.pub") },
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, _ []audit.Entry) {
				s.Error(err)
				data, err := os.ReadFile(f.NextFile)
				s.Require().NoError(err)
				s.NotEqual(pemOf(key), data)
				s.NoFileExists(f.NextFile + ".taken")
			},
		},
		{
			name: "when the key is not an Ed25519 key, it keeps nothing",
			key:  pki.PublicKey("short"),
			validateFunc: func(err error, f controllerkey.Follower, _ pki.PublicKey, entries []audit.Entry) {
				s.ErrorIs(err, controllerkey.ErrKey)
				s.Nil(f.Keys.NextControllerPublicKey())
				s.NoFileExists(f.NextFile)
				s.Empty(entries)
			},
		},
		{
			name:  "when the file does not write, the key is not taken and the stale next stays",
			stale: true,
			fail:  func(v avfs.VFS) avfs.VFS { return failing(v, avfs.FnRename) },
			validateFunc: func(err error, f controllerkey.Follower, key pki.PublicKey, entries []audit.Entry) {
				s.Error(err)
				s.NotEqual(key, f.Keys.NextControllerPublicKey())
				data, err := os.ReadFile(f.NextFile)
				s.Require().NoError(err)
				s.NotEqual(pemOf(key), data)
				s.Equal(s.current, f.Keys.ControllerPublicKey())
				s.Empty(entries)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			// The audit log sends the entry of a file that is on the disk,
			// so the files of this test are.
			dir := s.T().TempDir()
			f := s.follower(pki.New(osfs.NewWithNoIdm(), dir, "nats"))
			f.FS = osfs.NewWithNoIdm()
			f.CurrentFile = filepath.Join(dir, "controller.pub")
			f.NextFile = filepath.Join(dir, "controller.next.pub")
			f.TakeGrace = time.Hour
			start := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
			now := start
			f.Now = func() time.Time { return now }
			var currentPriv pki.PrivateKey
			s.current, currentPriv = s.key()
			s.Require().NoError(os.WriteFile(f.CurrentFile, pemOf(s.current), 0o644))
			f.Keys.SetControllerPublicKey(s.current)
			if tc.stale {
				old, _ := s.key()
				s.Require().NoError(os.WriteFile(f.NextFile, pemOf(old), 0o644))
				f.Keys.SetNextControllerPublicKey(old)
			}
			if tc.fail != nil {
				f.FS = tc.fail(f.FS)
			}
			f.Pending.Dir = dir
			f.Pending.User = "nats"
			var entries []audit.Entry
			writer := auditmocks.NewMockWriter(s.ctrl)
			writer.EXPECT().Write(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, e audit.Entry) error {
					entries = append(entries, e)
					return nil
				}).AnyTimes()
			f.Audit = writer
			key, keyPriv := tc.key, pki.PrivateKey(nil)
			if key == nil {
				key, keyPriv = s.key()
			}
			err := f.Take(context.Background(), key, "m-2")
			if tc.restart {
				f.Keys = pki.New(osfs.NewWithNoIdm(), dir, "nats")
				s.Require().NoError(f.Load(context.Background()))
			}
			other, otherPriv := s.key()
			if tc.endorse == "other" {
				s.Require().NoError(os.WriteFile(f.NextFile+".endorsed",
					[]byte(pki.FingerprintOf(other)), 0o644))
			}
			for i, p := range tc.passes {
				now = start.Add(p.after)
				rec := pki.ControllerKeyRecord{Serial: uint64(i + 1), Current: s.current}
				signer := currentPriv
				switch p.record {
				case "taken":
					rec.Next = key
				case "other":
					rec.Next = other
				case "switch":
					rec.Current, signer = key, keyPriv
				case "otherswitch":
					rec.Current, signer = other, otherPriv
				}
				rec.Sign(signer)
				s.record.EXPECT().ControllerKey(gomock.Any()).Return(rec, true, nil)
				passErr := f.Follow(context.Background())
				if p.wantErr != "" {
					s.Require().ErrorContains(passErr, p.wantErr)
				} else {
					s.Require().NoError(passErr)
				}
			}
			tc.validateFunc(err, f, key, entries)
		})
	}
}

func (s *FollowPublicTestSuite) TestWrite() {
	key, _ := s.key()

	tests := []struct {
		name    string
		fs      func() avfs.VFS
		wantErr string
	}{
		{
			name: "when it writes, the file has the PEM of the key",
			fs:   func() avfs.VFS { return s.fs },
		},
		{
			name:    "when it does not write, the error names the file",
			fs:      func() avfs.VFS { return failing(s.fs, avfs.FnRename) },
			wantErr: "write " + currentFile,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := controllerkey.Write(context.Background(), tc.fs(), currentFile, key, 0o644)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			data, err := avfs.ReadFile(s.fs, currentFile)
			s.Require().NoError(err)
			s.Equal(pemOf(key), data)
		})
	}
}
