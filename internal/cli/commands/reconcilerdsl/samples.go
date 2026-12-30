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

package reconcilerdsl

import "github.com/osapi-io/osapi/internal/reconciler"

// sampleKind is the kind of the hostname reconciler.
const sampleKind = "AgentHostname"

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints them.
var (
	sampleList = ListOutput{Items: []Summary{{
		Name:    "hostname",
		Kind:    sampleKind,
		Process: string(reconciler.ProcessController),
		Mode:    string(reconciler.ModeLeader),
		Sources: []string{"watch registry agents.>"},
	}}}

	sampleGet = GetOutput{
		Name:      "hostname",
		Does:      "Renames the record of each admitted machine to the hostname that its signed registration reports.",
		Kind:      sampleKind,
		Process:   string(reconciler.ProcessController),
		Mode:      string(reconciler.ModeLeader),
		Workers:   "controller.reconcilers.workers",
		Resync:    "controller.reconcilers.resync",
		Sources:   []string{"watch registry agents.>"},
		Allows:    []string{},
		Audits:    []string{"agent.rename"},
		Principal: "reconciler:hostname",
	}

	sampleCreate = CreateOutput{
		Name: "stale",
		Files: []File{
			{Path: "internal/reconcilers/stale/stale.go"},
			{Path: "internal/reconcilers/stale/types.go"},
			{Path: "internal/reconcilers/stale/reconcile.go"},
			{Path: "internal/reconcilers/stale/reconcile_public_test.go"},
			{Path: "internal/reconcilers/all/all.go"},
		},
		Next: []Step{
			{Command: "go test ./internal/reconcilers/stale/... ./internal/reconcilers/all/"},
			{Command: "go run . dsl reconciler validate"},
		},
	}

	// sampleSpec is the first part of the spec that spec get prints.
	sampleSpec = SpecOutput{Kinds: reconciler.Spec.Sections()[:1]}

	sampleValidate = ValidateOutput{Reconcilers: 1, Valid: true}
)
