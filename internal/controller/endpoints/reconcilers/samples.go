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

package reconcilers

import (
	"time"

	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The names of the samples: a reconciler, and the controller that leads.
const (
	sampleReconciler = "hostname"
	sampleController = "controller-01"
	sampleKey        = "agents.web-01"
)

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints them. Their times are relative to the time that
// the docs generator fixes, 2026-01-15 10:00 UTC.
var (
	sampleTime = time.Date(2026, time.January, 15, 9, 59, 30, 0, time.UTC)

	sampleList = ListResponse{
		TotalItems:   1,
		StatusCounts: map[types.ReconcilerState]int{types.ReconcilerHealthy: 1},
		Items: []Reconciler{
			{
				Name:        sampleReconciler,
				Description: "Renames the record of each admitted machine to the hostname that its signed registration reports.",
				Kind:        "AgentHostname",
				Process:     string(reconciler.ProcessController),
				Mode:        string(reconciler.ModeLeader),
				Status:      types.ReconcilerHealthy,
				Leader:      sampleController,
				RunsOn:      "the controller that holds the lease: " + sampleController,
				Queue:       0,
				Keys:        3,
				Ready:       3,
				LastRun:     &sampleTime,
			},
		},
	}

	sampleDetail = Detail{
		Name:        sampleReconciler,
		Description: "Renames the record of each admitted machine to the hostname that its signed registration reports.",
		Kind:        "AgentHostname",
		Process:     string(reconciler.ProcessController),
		Mode:        string(reconciler.ModeLeader),
		Status:      types.ReconcilerHealthy,
		Leader:      sampleController,
		RunsOn:      "the controller that holds the lease: " + sampleController,
		Queue:       0,
		Keys:        2,
		Ready:       1,
		LastRun:     &sampleTime,
		Results: []KeyResult{
			{
				Key:     sampleKey,
				Host:    sampleController,
				Outcome: string(reconciler.OutcomeDone),
				Time:    sampleTime,
			},
			{
				Key:     "agents.web-02",
				Host:    sampleController,
				Outcome: string(reconciler.OutcomeEnded),
				Error:   "the reconcile cannot succeed: follow the hostname of 8f14e45f: the hostname is held",
				Time:    sampleTime,
			},
		},
	}

	// sampleEach is a reconciler in mode each, in two controllers, where
	// one cannot send.
	sampleEach = Detail{
		Name:        "revocation",
		Description: "Sends the revoked NATS users of the agents to the NATS server each minute, so a server that started again has them.",
		Kind:        "NATSRevocation",
		Process:     string(reconciler.ProcessController),
		Mode:        string(reconciler.ModeEach),
		Status:      types.ReconcilerFailing,
		Leader:      string(reconciler.ModeEach),
		RunsOn:      "each controller: " + sampleController + ", controller-02",
		Keys:        1,
		LastRun:     &sampleTime,
		LastError:   "controller-02: read the account: file does not exist",
		Hosts: []Host{
			{Host: sampleController, Keys: 1, Ready: 1, LastRun: &sampleTime},
			{
				Host:      "controller-02",
				Keys:      1,
				LastRun:   &sampleTime,
				LastError: "read the account: file does not exist",
			},
		},
		Results: []KeyResult{
			{
				Key:     reconciler.Tick,
				Host:    sampleController,
				Outcome: string(reconciler.OutcomeDone),
				Time:    sampleTime,
			},
			{
				Key:     reconciler.Tick,
				Host:    "controller-02",
				Outcome: string(reconciler.OutcomeError),
				Error:   "read the account: file does not exist",
				Retries: 3,
				Time:    sampleTime,
			},
		},
	}

	// sampleCluster is the Cluster reconciler with a host that leaves and a
	// host that left.
	sampleCluster = Detail{
		Name:        "cluster",
		Description: "Makes each host of the Cluster spec run the components, the version and the enabled list that the spec gives it, and removes osapi from a host with remove.",
		Kind:        "Cluster",
		Process:     string(reconciler.ProcessController),
		Mode:        string(reconciler.ModeLeader),
		Status:      types.ReconcilerHealthy,
		Leader:      sampleController,
		RunsOn:      "the controller that holds the lease: " + sampleController,
		Keys:        2,
		LastRun:     &sampleTime,
		Results: []KeyResult{
			{
				Key:      "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46",
				Host:     sampleController,
				Outcome:  string(reconciler.OutcomeRequeue),
				Note:     "pending removal",
				Revision: 3,
				Time:     sampleTime,
			},
			{
				Key:      "d530664edc1c431eb5ef1e9dfd6617a5",
				Host:     sampleController,
				Outcome:  string(reconciler.OutcomeDone),
				Note:     "removed",
				Revision: 3,
				Time:     sampleTime,
			},
		},
	}

	// sampleTimeline is the timeline of a reconciler, with a key that failed
	// and was done at its next reconcile.
	sampleTimeline = TimelineResponse{Items: []KeyResult{
		{
			Key:     sampleKey,
			Host:    sampleController,
			Outcome: string(reconciler.OutcomeDone),
			Time:    sampleTime,
		},
		{
			Key:     sampleKey,
			Host:    sampleController,
			Outcome: string(reconciler.OutcomeError),
			Error:   "send the job: nats: timeout",
			Retries: 1,
			Time:    sampleTime.Add(-time.Minute),
		},
	}}

	// sampleLoop is a loop of the NATS server, which its registration reports.
	sampleLoop = Detail{
		Name:        "nats-heartbeat",
		Description: "Writes the registration of the NATS server to the registry.",
		Kind:        "NATSRegistration",
		Process:     string(reconciler.ProcessNATS),
		Mode:        string(reconciler.ModeEach),
		Status:      types.ReconcilerHealthy,
		Leader:      string(reconciler.ModeEach),
		RunsOn:      "each NATS server: " + sampleController,
		NoPause:     true,
		LastRun:     &sampleTime,
		Hosts:       []Host{{Host: sampleController, LastRun: &sampleTime}},
		Results: []KeyResult{
			{
				Key:     reconciler.Tick,
				Host:    sampleController,
				Outcome: string(reconciler.OutcomeDone),
				Time:    sampleTime,
			},
		},
	}
)
