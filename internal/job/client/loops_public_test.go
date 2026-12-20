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

package client_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/job/mocks"
)

type LoopsPublicTestSuite struct {
	suite.Suite

	// provider is the tracer provider that a row replaces.
	provider trace.TracerProvider
}

func TestLoopsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LoopsPublicTestSuite))
}

func (s *LoopsPublicTestSuite) SetupSubTest() {
	s.provider = otel.GetTracerProvider()
}

func (s *LoopsPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.provider)
}

func (s *LoopsPublicTestSuite) TestListLoops() {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	_, other, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	failed := []job.Loop{{Name: "agent-facts", LastErr: "no bucket", Retries: 2}}
	follow := []job.Loop{{Name: "nats-follow"}}
	// agent is the registration of web-01, signed with key.
	agent := func(key ed25519.PrivateKey) []byte {
		reg := job.AgentRegistration{MachineID: "m-1", Hostname: "web-01", Loops: failed}
		reg.Signature = ed25519.Sign(key, job.RegistrationSigningBytes(&reg))
		data, err := json.Marshal(reg)
		s.Require().NoError(err)

		return data
	}
	nats, err := json.Marshal(
		job.ComponentRegistration{Type: "nats", Hostname: "hub", Loops: follow},
	)
	s.Require().NoError(err)

	tests := []struct {
		name     string
		registry string
		// entries are the values of the registry by key, with nil for one that
		// is gone.
		entries map[string][]byte
		// listErr and readErr are the errors of the list and of each read.
		listErr error
		readErr error
		want    []job.ProcessLoops
		wantErr string
	}{
		{
			name:     "when the agent signed its registration, its loops and those of NATS are in the list",
			registry: "registry",
			entries:  map[string][]byte{"agents.m-1": agent(priv), "nats.hub": nats},
			want: []job.ProcessLoops{
				{Process: "agent", Hostname: "web-01", Loops: failed},
				{Process: "nats", Hostname: "hub", Loops: follow},
			},
		},
		{
			name:     "when a key that is not the agent's signed the registration, its loops are not in the list",
			registry: "registry",
			entries:  map[string][]byte{"agents.m-1": agent(other)},
			want:     []job.ProcessLoops{},
		},
		{
			name:     "when an entry is gone or does not decode, it is left out",
			registry: "registry",
			entries: map[string][]byte{
				"agents.m-1": nil, "agents.m-2": []byte("{"), "nats.hub": []byte("{"),
			},
			want: []job.ProcessLoops{},
		},
		{
			name:     "when the registry has no process, the list is empty",
			registry: "registry",
			listErr:  jetstream.ErrNoKeysFound,
			want:     []job.ProcessLoops{},
		},
		{
			name:     "when the keys cannot be listed, it is the error",
			registry: "registry",
			listErr:  errors.New("kv down"),
			wantErr:  "list the processes of the registry: kv down",
		},
		{
			name:     "when an entry cannot be read, it is the error",
			registry: "registry",
			entries:  map[string][]byte{"nats.hub": nats},
			readErr:  errors.New("kv down"),
			wantErr:  "read the registration nats.hub: kv down",
		},
		{name: "with no registry, it is an error", wantErr: "agent registry not configured"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			ctrl := gomock.NewController(s.T())
			nc := mocks.NewMockNATSClient(ctrl)
			var keys []string
			for _, key := range []string{"agents.m-1", "agents.m-2", "nats.hub"} {
				value, ok := tc.entries[key]
				if !ok {
					continue
				}
				keys = append(keys, key)
				entry := mocks.NewMockKeyValueEntry(ctrl)
				entry.EXPECT().Value().Return(value).AnyTimes()
				readErr := tc.readErr
				if value == nil {
					readErr = jetstream.ErrKeyNotFound
				}
				nc.EXPECT().KVGet(gomock.Any(), "registry", key).Return(entry, readErr)
			}
			if tc.registry != "" {
				nc.EXPECT().KVKeys(gomock.Any(), "registry", "agents.>", "nats.>").
					Return(keys, tc.listErr)
			}
			store := mocks.NewMockAgentKeyStore(ctrl)
			store.EXPECT().LookupAgentKey(gomock.Any(), gomock.Any()).
				Return(&client.AgentKey{MachineID: "m-1", Hostname: "web-01", PublicKey: pub}, nil).
				AnyTimes()
			c, err := client.New(slog.New(slog.DiscardHandler), nc, &client.Options{
				JobsBucket: "jobs", StateBucket: "state", RegistryBucket: tc.registry,
			})
			s.Require().NoError(err)
			c.SetAgentKeyStore(store)
			ctx, request := otel.Tracer("test").Start(context.Background(), "request")
			defer request.End()

			got, err := c.ListLoops(ctx)

			s.Require().Len(recorder.Ended(), 1)
			s.Equal("loop.list", recorder.Ended()[0].Name())
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}
