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

// Facts are the facts of one agent, as it collects them with gohai and
// writes them to the facts bucket. A template reads each with .Fact, and an
// @fact. reference reads one of one value.
type Facts struct {
	// Architecture is the CPU architecture, such as x86_64.
	Architecture string `json:"architecture,omitempty"`
	// KernelVersion is the version of the kernel, such as 6.8.0-51-generic.
	KernelVersion string `json:"kernel_version,omitempty"`
	// CPUCount is the number of logical CPUs.
	CPUCount int `json:"cpu_count,omitempty"`
	// FQDN is the fully qualified domain name of the host.
	FQDN string `json:"fqdn,omitempty"`
	// ServiceMgr is the service manager, such as systemd.
	ServiceMgr string `json:"service_mgr,omitempty"`
	// PackageMgr is the package manager, such as apt.
	PackageMgr string `json:"package_mgr,omitempty"`
	// CgroupVersion is the cgroup version of the host: v1, v2 or hybrid.
	// A host with no cgroups, such as macOS, has none.
	CgroupVersion string `json:"cgroup_version,omitempty"`
	// SystemdVersion is the version of systemd of the host, such as 255.
	SystemdVersion int `json:"systemd_version,omitempty"`
	// Containerized is true when the agent runs in a container.
	Containerized bool `json:"containerized"`
	// Interfaces are the network interfaces of the host.
	Interfaces []NetworkInterface `json:"interfaces,omitempty"`
	// PrimaryInterface is the interface of the default route, such as eth0.
	PrimaryInterface string `json:"primary_interface,omitempty"`
	// Routes are the routes of the routing table of the host.
	Routes []Route `json:"routes,omitempty"`
	// Facts are the fact of each gohai extension of the binary, by the name
	// of the extension, as JSON decodes it.
	Facts map[string]any `json:"facts,omitempty"`
}

// NetworkInterface is a network interface of a host, with its addresses.
type NetworkInterface struct {
	// Name is the name of the interface, such as eth0.
	Name string `json:"name"`
	// IPv4 is its IPv4 address.
	IPv4 string `json:"ipv4,omitempty"`
	// IPv6 is its IPv6 address.
	IPv6 string `json:"ipv6,omitempty"`
	// MAC is its hardware address.
	MAC string `json:"mac,omitempty"`
	// Family is the family of its addresses: inet, inet6 or dual.
	Family string `json:"family,omitempty"`
}

// Route is a route of the routing table of a host.
type Route struct {
	// Destination is the network that the route reaches, such as 0.0.0.0.
	Destination string `json:"destination"`
	// Gateway is the next hop, such as 192.0.2.1.
	Gateway string `json:"gateway"`
	// Interface is the interface that the route goes out of, such as eth0.
	Interface string `json:"interface"`
	// Mask is the netmask of the destination.
	Mask string `json:"mask,omitempty"`
	// Metric is the cost of the route: the host takes the lowest.
	Metric int `json:"metric,omitempty"`
}
