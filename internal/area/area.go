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

// Package area is the label and the order of each area of osapi, which
// types.Area names: the sections of the UI's Behaviors page and of its list
// of steps on the Plans page, the folders of the SDK's pages and of the
// reference pages of the behaviors, the chains and the endpoints, and the
// sections of the docs site's SDK and Behaviors menus. Each behavior and each
// endpoint group declares one. The spec carries the area of each operation
// and the list of areas, so a change here changes each of them together.
package area

import (
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Area is one area: its name, and the label that a reader sees.
type Area struct {
	Name  types.Area `json:"name"`
	Label string     `json:"label"`
}

// All are the areas, in the order that the UI, the SDK's pages and the docs
// site show them.
var All = []Area{
	{types.AreaServices, "Services"},
	{types.AreaSoftware, "Software"},
	{types.AreaConfig, "Config"},
	{types.AreaNode, "Node"},
	{types.AreaLogs, "Logs"},
	{types.AreaNetworking, "Networking"},
	{types.AreaSecurity, "Security"},
	{types.AreaContainers, "Containers"},
	{types.AreaObjectStore, "Object Store"},
	{types.AreaSecrets, "Secrets"},
	{types.AreaCommand, "Command"},
	{types.AreaHardware, "Hardware"},
	{types.AreaAudit, "Audit"},
	{types.AreaFleet, "Fleet"},
}

// List is the names of All, for a message, such as "services, software".
func List() string {
	names := make([]string, 0, len(All))
	for _, a := range All {
		names = append(names, string(a.Name))
	}

	return strings.Join(names, ", ")
}
