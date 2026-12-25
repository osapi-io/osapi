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
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
)

type ComponentPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	nc   *jobmocks.MockNATSClient
}

func TestComponentPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ComponentPublicTestSuite))
}

func (s *ComponentPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.nc = jobmocks.NewMockNATSClient(s.ctrl)
}

// entry is a registry entry whose value is v.
func (s *ComponentPublicTestSuite) entry(
	v string,
) jetstream.KeyValueEntry {
	e := jobmocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return([]byte(v)).AnyTimes()

	return e
}

func (s *ComponentPublicTestSuite) TestListComponents() {
	tests := []struct {
		name         string
		registry     string
		setup        func()
		validateFunc func([]job.ComponentRegistration, error)
	}{
		{
			name:     "each controller and NATS server, without one that is gone or does not decode",
			registry: "registry",
			setup: func() {
				s.nc.EXPECT().KVKeys(gomock.Any(), "registry", "controller.>", "nats.>").
					Return([]string{"controller.hub", "nats.hub", "nats.gone", "nats.bad"}, nil)
				s.nc.EXPECT().KVGet(gomock.Any(), "registry", "controller.hub").
					Return(s.entry(`{"type":"controller","hostname":"hub"}`), nil)
				s.nc.EXPECT().KVGet(gomock.Any(), "registry", "nats.hub").
					Return(s.entry(`{"type":"nats","hostname":"hub"}`), nil)
				s.nc.EXPECT().KVGet(gomock.Any(), "registry", "nats.gone").
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().KVGet(gomock.Any(), "registry", "nats.bad").
					Return(s.entry(`{`), nil)
			},
			validateFunc: func(got []job.ComponentRegistration, err error) {
				s.Require().NoError(err)
				s.Equal([]job.ComponentRegistration{
					{Type: "controller", Hostname: "hub"},
					{Type: "nats", Hostname: "hub"},
				}, got)
			},
		},
		{
			name:     "a registry with no component is none",
			registry: "registry",
			setup: func() {
				s.nc.EXPECT().KVKeys(gomock.Any(), "registry", "controller.>", "nats.>").
					Return(nil, jetstream.ErrNoKeysFound)
			},
			validateFunc: func(got []job.ComponentRegistration, err error) {
				s.Require().NoError(err)
				s.Empty(got)
			},
		},
		{
			name:     "keys that cannot be listed are the error",
			registry: "registry",
			setup: func() {
				s.nc.EXPECT().KVKeys(gomock.Any(), "registry", "controller.>", "nats.>").
					Return(nil, errors.New("kv down"))
			},
			validateFunc: func(_ []job.ComponentRegistration, err error) {
				s.ErrorContains(err, "list the components of the registry: kv down")
			},
		},
		{
			name:     "an entry that cannot be read is the error",
			registry: "registry",
			setup: func() {
				s.nc.EXPECT().KVKeys(gomock.Any(), "registry", "controller.>", "nats.>").
					Return([]string{"controller.hub"}, nil)
				s.nc.EXPECT().KVGet(gomock.Any(), "registry", "controller.hub").
					Return(nil, errors.New("kv down"))
			},
			validateFunc: func(_ []job.ComponentRegistration, err error) {
				s.ErrorContains(err, "read component controller.hub: kv down")
			},
		},
		{
			name:  "with no registry it is an error",
			setup: func() {},
			validateFunc: func(_ []job.ComponentRegistration, err error) {
				s.ErrorContains(err, "agent registry not configured")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			c, err := client.New(slog.Default(), s.nc, &client.Options{
				Timeout: time.Second, JobsBucket: "jobs", RegistryBucket: tc.registry,
			})
			s.Require().NoError(err)
			tc.setup()

			tc.validateFunc(c.ListComponents(context.Background()))
		})
	}
}

func (s *ComponentPublicTestSuite) TestComponentTimeline() {
	at := time.Date(2026, time.January, 15, 9, 59, 30, 0, time.UTC)
	event := func(host string, sec int) string {
		return `{"timestamp":"` + at.Add(time.Duration(sec)*time.Second).Format(time.RFC3339) +
			`","component":"controller","hostname":"` + host + `","event":"started"}`
	}
	tests := []struct {
		name         string
		state        string
		component    string
		host         string
		setup        func()
		validateFunc func([]job.ComponentEvent, error)
	}{
		{
			name:  "with no filter, each event of each component, newest first, without one that is gone or does not decode",
			state: "state",
			setup: func() {
				s.nc.EXPECT().KVKeys(gomock.Any(), "state", "component.*.*.>").
					Return([]string{"component.a", "component.b", "component.gone", "component.bad"}, nil)
				s.nc.EXPECT().KVGet(gomock.Any(), "state", "component.a").
					Return(s.entry(event("hub", 1)), nil)
				s.nc.EXPECT().KVGet(gomock.Any(), "state", "component.b").
					Return(s.entry(event("web-01", 2)), nil)
				s.nc.EXPECT().KVGet(gomock.Any(), "state", "component.gone").
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().
					KVGet(gomock.Any(), "state", "component.bad").
					Return(s.entry(`{`), nil)
			},
			validateFunc: func(got []job.ComponentEvent, err error) {
				s.Require().NoError(err)
				s.Equal([]job.ComponentEvent{
					{
						Timestamp: at.Add(2 * time.Second),
						Component: "controller",
						Hostname:  "web-01",
						Event:     "started",
					},
					{
						Timestamp: at.Add(time.Second),
						Component: "controller",
						Hostname:  "hub",
						Event:     "started",
					},
				}, got)
			},
		},
		{
			name:      "with a type and a host, the keys of that component only",
			state:     "state",
			component: "nats",
			host:      "web-01.example.ts.net",
			setup: func() {
				s.nc.EXPECT().
					KVKeys(gomock.Any(), "state", "component.nats.web_01_example_ts_net.>").
					Return(nil, jetstream.ErrNoKeysFound)
			},
			validateFunc: func(got []job.ComponentEvent, err error) {
				s.Require().NoError(err)
				s.Empty(got)
				s.NotNil(got)
			},
		},
		{
			name:  "with a host, not the events of a host with the same sanitized name",
			state: "state",
			host:  "web-01",
			setup: func() {
				s.nc.EXPECT().KVKeys(gomock.Any(), "state", "component.*.web_01.>").
					Return([]string{"component.a", "component.b"}, nil)
				s.nc.EXPECT().KVGet(gomock.Any(), "state", "component.a").
					Return(s.entry(event("web-01", 1)), nil)
				s.nc.EXPECT().KVGet(gomock.Any(), "state", "component.b").
					Return(s.entry(event("web.01", 2)), nil)
			},
			validateFunc: func(got []job.ComponentEvent, err error) {
				s.Require().NoError(err)
				s.Require().Len(got, 1)
				s.Equal("web-01", got[0].Hostname)
			},
		},
		{
			name:  "keys that cannot be listed are the error",
			state: "state",
			setup: func() {
				s.nc.EXPECT().KVKeys(gomock.Any(), "state", "component.*.*.>").
					Return(nil, errors.New("kv down"))
			},
			validateFunc: func(_ []job.ComponentEvent, err error) {
				s.ErrorContains(err, "list the timeline of the components: kv down")
			},
		},
		{
			name:  "an event that cannot be read is the error",
			state: "state",
			setup: func() {
				s.nc.EXPECT().KVKeys(gomock.Any(), "state", "component.*.*.>").
					Return([]string{"component.a"}, nil)
				s.nc.EXPECT().KVGet(gomock.Any(), "state", "component.a").
					Return(nil, errors.New("kv down"))
			},
			validateFunc: func(_ []job.ComponentEvent, err error) {
				s.ErrorContains(err, "component.a: kv down")
			},
		},
		{
			name:  "with no state bucket it is an error",
			setup: func() {},
			validateFunc: func(_ []job.ComponentEvent, err error) {
				s.ErrorContains(err, "agent state bucket not configured")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			c, err := client.New(slog.Default(), s.nc, &client.Options{
				Timeout: time.Second, JobsBucket: "jobs", StateBucket: tc.state,
			})
			s.Require().NoError(err)
			tc.setup()

			tc.validateFunc(c.ComponentTimeline(context.Background(), tc.component, tc.host))
		})
	}
}
