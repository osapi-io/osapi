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

package collectors

// Spec is a collector as gohai collector list --json and extension get
// --json print it: the parts that the terms of the spec, the security
// policy and the fact keys use.
type Spec struct {
	// Name is the name of the collector, such as dns.
	Name string `json:"name"`
	// Package is the import path of its package.
	Package string `json:"package"`
	// Constructor is how a caller builds it, such as dns.Key.NewWith(src).
	Constructor string `json:"constructor"`
	// Fields are the fields of its fact.
	Fields []Field `json:"fields"`
	// Reads is what it reads on an empty host of each platform.
	Reads []Reads `json:"reads"`
	// Network is what it reads on the network, not on the host, or "".
	Network string `json:"network,omitempty"`
	// Privilege is what it reads that only root can read.
	Privilege Privilege `json:"privilege"`
}

// Privilege is what a collector reads that only root can read, as gohai
// declares it with collector.NeedsPrivilege. A run that is not root, such
// as the agent's, goes without it.
type Privilege struct {
	// Needs names what it reads, such as /etc/shadow, in a sentence.
	Needs string `json:"needs,omitempty"`
}

// Field is one field of the fact of a collector.
type Field struct {
	// Name is its JSON name.
	Name string `json:"name"`
	// Type is its Go type, such as []string.
	Type string `json:"type"`
}

// Reads is what a collector reads on an empty host of one platform.
type Reads struct {
	// Platform is the platform, such as debian or rhel.
	Platform string `json:"platform"`
	// Files are the files that it opens or looks at.
	Files []string `json:"files"`
	// Commands are the commands that it runs.
	Commands []string `json:"commands"`
}

// Item is an item of gohai extension list --json: a gohai extension of the
// binary, its kind, and the module and the version of the module of its
// package.
type Item struct {
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Module        string `json:"module"`
	ModuleVersion string `json:"module_version"`
}
