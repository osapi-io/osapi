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

// Package agentcmd is the agent group: osapi agent start, which runs the
// agent on a managed host. The package is not named agent, which is the
// agent itself.
package agentcmd

// RescueInput is the pending change to roll back, or all of them.
type RescueInput struct {
	Job   string `json:"job"   validate:"omitempty,uuid" doc:"The job whose pending change to roll back."`
	All   bool   `json:"all"   validate:"omitempty"      doc:"Roll back each pending change, as the boot does."`
	Wait  bool   `json:"wait"  validate:"omitempty"      doc:"Wait until the rescue time of the job, then roll it back, as the rescue unit does."`
	Check bool   `json:"check" validate:"omitempty"      doc:"Check the new config that the job asked for, as the check unit does, and fail when netplan refuses it."`
}

// RescueOutput is each job whose change the rescue rolled back.
type RescueOutput struct {
	_          struct{} `title:"Rolled back"`
	RolledBack []string `                    json:"rolled_back"`
}
