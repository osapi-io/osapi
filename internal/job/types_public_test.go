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

package job_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/provider/node/host"
	"github.com/osapi-io/osapi/internal/provider/node/load"
	"github.com/osapi-io/osapi/internal/provider/node/memory"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type TypesPublicTestSuite struct {
	suite.Suite
}

func (suite *TypesPublicTestSuite) SetupTest() {}

func (suite *TypesPublicTestSuite) TearDownTest() {}

func (suite *TypesPublicTestSuite) TestAgentInfoFactsFieldsJSONRoundTrip() {
	tests := []struct {
		name         string
		info         job.AgentInfo
		validateFunc func(job.AgentInfo)
	}{
		{
			name: "when facts fields are populated",
			info: job.AgentInfo{
				Hostname:     "web-01",
				Labels:       map[string]string{"group": "web"},
				RegisteredAt: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
				StartedAt:    time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
				OSInfo: &host.Result{
					Distribution: "Ubuntu",
					Version:      "22.04",
				},
				Uptime:        time.Duration(3600) * time.Second,
				LoadAverages:  &load.Result{Load1: 0.5, Load5: 0.3, Load15: 0.1},
				MemoryStats:   &memory.Result{Total: 1024, Free: 512},
				AgentVersion:  "1.0.0",
				Architecture:  "x86_64",
				KernelVersion: "6.1.0-25-generic",
				CPUCount:      8,
				FQDN:          "web-01.example.com",
				ServiceMgr:    "systemd",
				PackageMgr:    "apt",
				Interfaces: []types.NetworkInterface{
					{
						Name:   "eth0",
						IPv4:   "192.0.2.1",
						IPv6:   "fe80::1",
						MAC:    "aa:bb:cc:dd:ee:ff",
						Family: "dual",
					},
				},
				Facts: map[string]any{
					"custom": "value",
				},
			},
			validateFunc: func(result job.AgentInfo) {
				suite.Equal("web-01", result.Hostname)
				suite.Equal("1.0.0", result.AgentVersion)
				suite.Equal("x86_64", result.Architecture)
				suite.Equal("6.1.0-25-generic", result.KernelVersion)
				suite.Equal(8, result.CPUCount)
				suite.Equal("web-01.example.com", result.FQDN)
				suite.Equal("systemd", result.ServiceMgr)
				suite.Equal("apt", result.PackageMgr)
				suite.Len(result.Interfaces, 1)
				suite.Equal("eth0", result.Interfaces[0].Name)
				suite.Equal("192.0.2.1", result.Interfaces[0].IPv4)
				suite.Equal("fe80::1", result.Interfaces[0].IPv6)
				suite.Equal("aa:bb:cc:dd:ee:ff", result.Interfaces[0].MAC)
				suite.Equal("dual", result.Interfaces[0].Family)
				suite.Equal("value", result.Facts["custom"])
			},
		},
		{
			name: "when facts fields are empty",
			info: job.AgentInfo{
				Hostname:     "db-01",
				AgentVersion: "1.0.0",
			},
			validateFunc: func(result job.AgentInfo) {
				suite.Equal("db-01", result.Hostname)
				suite.Equal("1.0.0", result.AgentVersion)
				suite.Empty(result.Architecture)
				suite.Empty(result.KernelVersion)
				suite.Zero(result.CPUCount)
				suite.Empty(result.FQDN)
				suite.Empty(result.ServiceMgr)
				suite.Empty(result.PackageMgr)
				suite.Nil(result.Interfaces)
				suite.Nil(result.Facts)
			},
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			data, err := json.Marshal(tt.info)
			suite.NoError(err)

			var result job.AgentInfo
			err = json.Unmarshal(data, &result)
			suite.NoError(err)

			tt.validateFunc(result)
		})
	}
}

func (suite *TypesPublicTestSuite) TestUserActor() {
	tests := []struct {
		name  string
		ctx   context.Context
		wants job.Actor
	}{
		{
			name:  "when the request has a token is a user named by its subject",
			ctx:   authtoken.WithSubject(context.Background(), "ops@example.com"),
			wants: job.Actor{Kind: job.ActorUser, Name: "ops@example.com"},
		},
		{
			name:  "when the request has no token is a user with no name",
			ctx:   context.Background(),
			wants: job.Actor{Kind: job.ActorUser},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.Equal(tc.wants, job.UserActor(tc.ctx))
		})
	}
}

func (suite *TypesPublicTestSuite) TestActorOf() {
	reconcilerActor := job.Actor{Kind: job.ActorReconciler, Name: "reconciler:cluster"}
	tests := []struct {
		name         string
		ctx          context.Context
		validateFunc func(got job.Actor)
	}{
		{
			name: "when the context has an actor, the job has it",
			ctx: job.WithActor(
				authtoken.WithSubject(context.Background(), "ops@example.com"),
				reconcilerActor,
			),
			validateFunc: func(got job.Actor) {
				suite.Equal(reconcilerActor, got)
			},
		},
		{
			name: "when the request has a token, the job has its user",
			ctx:  authtoken.WithSubject(context.Background(), "ops@example.com"),
			validateFunc: func(got job.Actor) {
				suite.Equal(job.Actor{Kind: job.ActorUser, Name: "ops@example.com"}, got)
			},
		},
		{
			name: "when the context has no actor and no token, the job is of the controller",
			ctx:  context.Background(),
			validateFunc: func(got job.Actor) {
				suite.Equal(job.Actor{Kind: job.ActorSystem, Name: "controller"}, got)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			tc.validateFunc(job.ActorOf(tc.ctx))
		})
	}
}

func TestTypesPublicTestSuite(t *testing.T) {
	suite.Run(t, new(TypesPublicTestSuite))
}
