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

package types

import "slices"

// Area is an area of osapi, which groups its behaviors and its endpoint
// groups: a section of the Behaviors page of the UI, a folder of the pages of
// the SDK and of the reference pages, and a section of the menus of the docs
// site. Each behavior and each endpoint group declares one, an extension too.
type Area string

// The areas, in the order that the UI and the docs show them.
const (
	// AreaServices is the services of a host.
	AreaServices Area = "services"
	// AreaSoftware is the packages of a host and their updates.
	AreaSoftware Area = "software"
	// AreaConfig is the configuration of a host, such as its timezone.
	AreaConfig Area = "config"
	// AreaNode is the state of a host, such as its load and its uptime.
	AreaNode Area = "node"
	// AreaLogs is the logs of a host.
	AreaLogs Area = "logs"
	// AreaNetworking is the network of a host.
	AreaNetworking Area = "networking"
	// AreaSecurity is the users, the groups and the keys of a host.
	AreaSecurity Area = "security"
	// AreaContainers is the containers of a host.
	AreaContainers Area = "containers"
	// AreaObjectStore is the objects that osapi stores.
	AreaObjectStore Area = "objectstore"
	// AreaSecrets is the secrets that osapi keeps.
	AreaSecrets Area = "secrets"
	// AreaCommand is a command that a caller runs on a host.
	AreaCommand Area = "command"
	// AreaHardware is the hardware of a host.
	AreaHardware Area = "hardware"
	// AreaAudit is the audit log of osapi.
	AreaAudit Area = "audit"
	// AreaFleet is the hosts of osapi, their agents and the cluster.
	AreaFleet Area = "fleet"
)

// Values are each area, in the order that the UI and the docs show them.
func (Area) Values() []Area {
	return []Area{
		AreaServices, AreaSoftware, AreaConfig, AreaNode, AreaLogs, AreaNetworking,
		AreaSecurity, AreaContainers, AreaObjectStore, AreaSecrets, AreaCommand,
		AreaHardware, AreaAudit, AreaFleet,
	}
}

// Valid reports whether a is one of the areas.
func (a Area) Valid() bool {
	return slices.Contains(a.Values(), a)
}
