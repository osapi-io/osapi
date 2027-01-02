// Copyright (c) 2027 John Dewey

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

package agentcache

import (
	"context"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job"
)

// Deps is what the agent-cache reconciler uses.
type Deps struct {
	// Registry reads a registration and checks its record: the
	// controller's job client.
	Registry Registrations
	// Cache is the cache of the agent list of the controller.
	Cache Forgetter
	// Audit is the audit log of the controller, or nil when it keeps none.
	Audit audit.Writer
}

// Registrations read the registration at a key of the registry, as the job
// client checks its record.
type Registrations interface {
	AgentRegistration(
		ctx context.Context,
		key string,
	) (*job.AgentRegistration, bool, error)
}

// Forgetter drops the cached agent list.
type Forgetter interface {
	// ForgetAgent drops the list when it does not have the registration of
	// machineID with hostname, or none when registered is false, and
	// reports whether it dropped it.
	ForgetAgent(machineID string, hostname string, registered bool) bool
}
