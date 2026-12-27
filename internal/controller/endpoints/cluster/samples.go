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

import "github.com/osapi-io/osapi/internal/clusterspec"

// The samples of the examples, which the docs page of each command shows.
var (
	sampleSpec = clusterspec.Spec{
		URL:     "https://ops.example.com",
		Version: "v0.3.0",
		Hosts: []clusterspec.Host{
			{
				Address:   "192.0.2.10",
				MachineID: "eccbc87e4b5ce2fe28308fd9f2a7baf3",
				Roles: []clusterspec.HostRole{
					clusterspec.RoleNATS, clusterspec.RoleController, clusterspec.RoleAgent,
				},
			},
			{
				Address:   "192.0.2.11",
				MachineID: "d530664edc1c431eb5ef1e9dfd6617a5",
				Roles:     []clusterspec.HostRole{clusterspec.RoleAgent},
				Labels:    map[string]string{"group": "web"},
			},
			{
				Address:   "192.0.2.12",
				MachineID: "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46",
				Roles:     []clusterspec.HostRole{clusterspec.RoleAgent},
				Remove:    true,
			},
		},
	}
	sampleDetail = Detail{Revision: 3, Spec: sampleSpec}
	sampleUpdate = UpdateResult{Revision: 4}
)
