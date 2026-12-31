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

package job

import "github.com/osapi-io/osapi/pkg/sdk/types"

// CordonFlag is the value of the drain flag of an agent that the Cluster
// reconciler cordoned for its upgrade. Its consumers run, and it takes only
// the jobs of the system: a job that no API token made, such as the install
// update. Each other value is the drain of a person.
const CordonFlag = "upgrade"

// EffectiveState is the scheduling state of an agent as the controller
// reports it, from the state the agent reported and whether its drain flag
// is set. A drain that the agent has not applied yet is Draining: the flag
// asks it to stop taking jobs, but it may still be running them, so it is
// not Cordoned until the agent says so. Otherwise it is the state the
// agent reported, and an agent that reported none is Ready.
func EffectiveState(
	reported types.AgentState,
	drainFlag bool,
) types.AgentState {
	if reported == "" {
		reported = types.AgentReady
	}
	if drainFlag && reported == types.AgentReady {
		return types.AgentDraining
	}

	return reported
}
