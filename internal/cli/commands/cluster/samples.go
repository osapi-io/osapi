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

package cluster

// The sample outputs of the examples, which the docs pages show.
var sampleApply = ApplyOutput{
	URL:      "https://ops.example.com",
	Token:    "eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl",
	Revision: 1,
	Config:   "osapi.yaml",
	Hosts: []HostResult{
		{
			Address: "192.0.2.10", State: HostInstalled,
			Roles: []Role{RoleNATS, RoleController, RoleAgent},
		},
		{Address: "192.0.2.11", State: HostInstalled, Roles: []Role{RoleAgent}},
	},
}

// sampleReset is the output of the example of reset.
var sampleReset = ResetOutput{
	Hosts: []HostResult{
		{Address: "192.0.2.11", State: HostRemoved, Roles: []Role{RoleAgent}},
		{
			Address: "192.0.2.10", State: HostRemoved,
			Roles: []Role{RoleNATS, RoleController, RoleAgent},
		},
	},
}
