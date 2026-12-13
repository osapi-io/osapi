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

import "time"

// The names of the samples: a reconciler, and the controller that leads.
const (
	sampleReconciler = "hostname"
	sampleController = "controller-01"
)

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints them. Their times are relative to the time that
// the docs generator fixes, 2026-01-15 10:00 UTC.
var (
	sampleTime = time.Date(2026, time.January, 15, 9, 59, 30, 0, time.UTC)

	sampleList = ListResponse{
		TotalItems: 1,
		Items: []Reconciler{{
			Name:    sampleReconciler,
			Kind:    "AgentHostname",
			Mode:    "leader",
			Leader:  sampleController,
			Queue:   0,
			Keys:    3,
			LastRun: &sampleTime,
		}},
	}

	sampleDetail = Detail{
		Name:    sampleReconciler,
		Kind:    "AgentHostname",
		Mode:    "leader",
		Leader:  sampleController,
		Queue:   0,
		Keys:    2,
		LastRun: &sampleTime,
		Results: []KeyResult{
			{Key: "agents.web-01", Controller: sampleController, Outcome: "done", Time: sampleTime},
			{
				Key:        "agents.web-02",
				Controller: sampleController,
				Outcome:    "ended",
				Error:      "the reconcile cannot succeed: follow the hostname of 8f14e45f: the hostname is held",
				Time:       sampleTime,
			},
		},
	}

	// sampleEach is a reconciler in mode each, in two controllers, where
	// one cannot send.
	sampleEach = Detail{
		Name:      "revocation",
		Kind:      "NATSRevocation",
		Mode:      "each",
		Leader:    "each",
		Keys:      1,
		LastRun:   &sampleTime,
		LastError: "controller-02: read the account: file does not exist",
		Controllers: []Controller{
			{Host: sampleController, Keys: 1, LastRun: &sampleTime},
			{
				Host:      "controller-02",
				Keys:      1,
				LastRun:   &sampleTime,
				LastError: "read the account: file does not exist",
			},
		},
		Results: []KeyResult{
			{Key: "tick", Controller: sampleController, Outcome: "done", Time: sampleTime},
			{
				Key:        "tick",
				Controller: "controller-02",
				Outcome:    "error",
				Error:      "read the account: file does not exist",
				Retries:    3,
				Time:       sampleTime,
			},
		},
	}
)
