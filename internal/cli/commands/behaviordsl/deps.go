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

package behaviordsl

import (
	"context"
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/verify"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/guide"
)

// Deps is what the methods use: the behaviors, their problems, the config
// keys their settings are, the spec of the DSL, what makes a served
// behavior's part of the OpenAPI spec, and what verify runs on this host.
type Deps struct {
	Behaviors func() []*behavior.Behavior
	Validate  func() []behavior.Problem
	Keys      func() []config.Key
	Spec      func() guide.Spec
	OpenAPI   func(b *behavior.Behavior) (any, error)
	// Platform is the platform of this host, which privileges get renders
	// for when no --platform names one.
	Platform func() behavior.PlatformName
	// Run runs a command of this binary, with the config file of the
	// command that runs: each command of verify, as verify.Binary does.
	Run func(ctx context.Context, stdin string, args ...string) (string, string, int)
	// MachineID is the machine ID of this host, which verify finds the
	// agent of this host by.
	MachineID func() (string, error)
	// Records reads the records of the agent's policy on this host since
	// since, as root, and says from where: verify.Records.
	Records func(ctx context.Context, since time.Time) ([]verify.Record, string)
	// Tracer starts the tracer of the service name, and returns what
	// stops it, as agent start does.
	Tracer func(ctx context.Context, name string) (func(context.Context) error, error)
}
