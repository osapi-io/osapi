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

package controller_test

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/signer/signertest"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type BuildKeyPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	jobs *jobmocks.MockJobClient
	// spans are the spans that a row ended, and previous is the tracer
	// provider of the process before the row.
	spans    *tracetest.SpanRecorder
	previous trace.TracerProvider
}

func (s *BuildKeyPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.jobs = jobmocks.NewMockJobClient(s.ctrl)
	s.spans = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
}

func (s *BuildKeyPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
	controller.ResetHostnameFn()
	otel.SetTracerProvider(s.previous)
}

// secret is the private key of the build key in dir, as hex and as
// base64: the forms that a leak of it in an entry or a span has.
func (s *BuildKeyPublicTestSuite) secret(
	dir string,
) string {
	data, err := os.ReadFile(filepath.Join(dir, "build.skey"))
	s.Require().NoError(err)

	return hex.EncodeToString(data) + "\n" + base64.StdEncoding.EncodeToString(data)
}

// recorded is an audit writer that keeps each entry.
type recorded struct{ entries []audit.Entry }

// actions are the actions of the entries, in their order.
func (r *recorded) actions() []string {
	out := make([]string, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, e.Action)
	}

	return out
}

func (r *recorded) Write(
	_ context.Context,
	e audit.Entry,
) error {
	r.entries = append(r.entries, e)

	return nil
}

func (s *BuildKeyPublicTestSuite) TestStartBuildKey() {
	other := types.BuildKey{Number: 4, Controller: "ops-02", PublicKey: []byte{1, 2}}
	tests := []struct {
		name         string
		setup        func(dir string) []types.BuildKey
		err          error
		validateFunc func(dir string, key *buildkey.Key, list []types.BuildKey, log *recorded, err error)
	}{
		{
			name: "when the controller has no build key, the signer makes it, each request is " +
				"audited, and the key is entered",
			setup: func(string) []types.BuildKey { return []types.BuildKey{other} },
			validateFunc: func(dir string, key *buildkey.Key, list []types.BuildKey, log *recorded, err error) {
				s.Require().NoError(err)
				s.FileExists(filepath.Join(dir, "build.skey"))
				s.Equal([]string{"signer.resume_next", "signer.drop", "key.create"}, log.actions())
				s.Equal("build", log.entries[2].Target)
				s.Require().Len(list, 2)
				s.Equal(5, list[1].Number)
				s.Equal("ops-01", list[1].Controller)
				s.Equal([]byte(key.PublicKey()), list[1].PublicKey)
				// A rotation of the key, through the signer, writes its entries
				// at once too.
				made := s.secret(dir)
				s.Require().NoError(key.Make(context.Background()))
				s.Equal([]string{
					"signer.resume_next", "signer.drop", "key.create",
					"signer.resume_next", "signer.drop", "key.create", "signer.promote",
				}, log.actions())
				s.Equal("build.next", log.entries[5].Target)
				s.NoFileExists(filepath.Join(dir, "audit.pending"))
				var loads int
				for _, sp := range s.spans.Ended() {
					if sp.Name() == "signer.load" {
						loads++
					}
				}
				s.Equal(2, loads)
				// No entry and no span has the private key of the make or of the
				// rotation.
				s.Empty(audittest.Leaks(made+"\n"+s.secret(dir), log.entries, s.spans.Ended()))
			},
		},
		{
			name: "when the fleet has the key of the controller, the list stays, and it audits " +
				"no key",
			setup: func(dir string) []types.BuildKey {
				key, err := buildkey.Load(context.Background(), osfs.New(), dir)
				s.Require().NoError(err)

				return []types.BuildKey{other, {Number: 5, PublicKey: key.PublicKey()}}
			},
			validateFunc: func(_ string, _ *buildkey.Key, list []types.BuildKey, log *recorded, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"signer.resume_next", "signer.drop", "signer.load"}, log.actions())
				s.Len(list, 2)
			},
		},
		{
			name: "when the key does not load, it does not start",
			setup: func(dir string) []types.BuildKey {
				s.Require().NoError(os.MkdirAll(dir, 0o700))
				s.Require().
					NoError(os.WriteFile(filepath.Join(dir, "build.skey"), []byte{1}, 0o600))

				return nil
			},
			validateFunc: func(_ string, key *buildkey.Key, _ []types.BuildKey, _ *recorded, err error) {
				s.ErrorContains(err, "load or make the build key: ")
				s.Nil(key)
			},
		},
		{
			name:  "when the key is not entered in the fleet, it does not start",
			setup: func(string) []types.BuildKey { return nil },
			err:   errors.New("nats: timeout"),
			validateFunc: func(_ string, key *buildkey.Key, _ []types.BuildKey, _ *recorded, err error) {
				s.EqualError(err, "enter the build key in the fleet: nats: timeout")
				s.Nil(key)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			dir := filepath.Join(s.T().TempDir(), "pki")
			start := tc.setup(dir)
			cfg := config.Config{}
			cfg.Signer = config.Signer{KeyDir: dir, Timeout: "5s"}
			cfg.Signer.Socket = signertest.Start(s.T(), dir)
			var list []types.BuildKey
			s.jobs.EXPECT().ChangeBuildKeys(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, change func([]types.BuildKey) ([]types.BuildKey, error)) error {
					var err error
					list, err = change(start)
					s.Require().NoError(err)

					return tc.err
				}).
				MaxTimes(1)
			log := &recorded{}

			key, err := controller.ExportStartBuildKey(
				context.Background(),
				cfg,
				s.jobs,
				"ops-01",
				log,
			)

			tc.validateFunc(dir, key, list, log, err)
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestBuildDeps() {
	tests := []struct {
		name         string
		hostname     func() (string, error)
		validateFunc func(host string)
	}{
		{
			name:     "when the host has a name, it is the hostname of the deps",
			hostname: func() (string, error) { return "ops-01", nil },
			validateFunc: func(host string) {
				s.Equal("ops-01", host)
			},
		},
		{
			name:     "when the host has no name, the hostname is unknown",
			hostname: func() (string, error) { return "", errors.New("no name") },
			validateFunc: func(host string) {
				s.Equal("unknown", host)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			controller.SetHostnameFn(tc.hostname)
			key, err := buildkey.Load(context.Background(), osfs.New(),
				filepath.Join(s.T().TempDir(), "pki"))
			s.Require().NoError(err)
			signer := pki.New(osfs.New(), s.T().TempDir(), "controller")

			d := controller.ExportBuildDeps(s.jobs, key, signer)

			s.Equal(key, d.Key)
			s.Equal(s.jobs, d.Jobs)
			s.Equal(signer, d.Controller)
			tc.validateFunc(d.Hostname)
		})
	}
}

func TestBuildKeyPublicTestSuite(t *testing.T) { suite.Run(t, new(BuildKeyPublicTestSuite)) }
