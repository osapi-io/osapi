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

// Package agent is the endpoint group for the agents of the fleet: the
// agents that report, and the actions on one agent. Admitting an agent is
// the admission group. Its spec part comes from this definition; until the group
// moves, the controller serves the hand-written spec in
// internal/controller/api/agent, and TestEndpointParity holds the two
// together.
package agent

import (
	"context"

	factskeys "github.com/osapi-io/osapi/internal/facts"
)

// typeString is the type of a built-in fact key that is text.
const typeString = "string"

// builtIns are the description and the type of each built-in fact key.
var builtIns = map[string]FactKeyEntry{
	factskeys.KeyInterfacePrimary: {
		Description: "Primary network interface name",
		Type:        typeString,
	},
	factskeys.KeyHostname: {Description: "Agent hostname", Type: typeString},
	factskeys.KeyArch:     {Description: "CPU architecture", Type: typeString},
	factskeys.KeyKernel:   {Description: "Kernel version", Type: typeString},
	factskeys.KeyFQDN:     {Description: "Fully qualified domain name", Type: typeString},
	factskeys.KeyContainerized: {
		Description: "Whether the agent is running inside a container",
		Type:        "bool",
	},
}

// extensionKeysFn is facts.ExtensionKeys, which a test replaces.
var extensionKeysFn = factskeys.ExtensionKeys

// Facts is each fact key that an input can refer to as @fact.<key>, with its
// description and its type: the built-in keys, then the keys of each gohai
// extension of the binary.
func Facts(
	_ context.Context,
	_ Deps,
	_ FactsInput,
) (FactKeysResponse, error) {
	exts, err := extensionKeysFn()
	if err != nil {
		return FactKeysResponse{}, err
	}
	builtIn := factskeys.BuiltInKeys()
	keys := make([]FactKeyEntry, 0, len(builtIn)+len(exts))
	for _, key := range builtIn {
		e := builtIns[key]
		e.Key, e.Builtin = key, true
		keys = append(keys, e)
	}
	for _, k := range exts {
		keys = append(keys, FactKeyEntry{Key: k.Key, Description: k.Description, Type: k.Type})
	}

	return FactKeysResponse{Items: keys, TotalItems: len(keys)}, nil
}

// FactsInput is the input of facts, which has none.
type FactsInput struct{}

// FactKeysResponse is each fact key.
type FactKeysResponse struct {
	_          struct{}       `title:"Fact keys"`
	Items      []FactKeyEntry `                  json:"items"       doc:"Available fact keys for @fact. references."`
	TotalItems int            `                  json:"total_items" doc:"Total number of fact keys."`
}

// FactKeyEntry is one fact key.
type FactKeyEntry struct {
	Key         string `json:"key"                   doc:"The fact key, such as 'interface.primary'."            label:"Reference" prefix:"@fact."`
	Description string `json:"description,omitempty" doc:"Human-readable description of the fact."`
	Type        string `json:"type"                  doc:"The Go type of the value, such as string or []string."`
	Builtin     bool   `json:"builtin,omitempty"     doc:"Whether this is a built-in fact key."                                                    render:"-"`
}

// sampleFacts is the sample answer of the list example, which the docs page
// of the command shows as the CLI prints it.
var sampleFacts = FactKeysResponse{
	TotalItems: 3,
	Items: []FactKeyEntry{
		{Key: "hostname", Description: "Agent hostname", Type: "string", Builtin: true},
		{
			Key:         "interface.primary",
			Description: "Primary network interface name",
			Type:        "string",
			Builtin:     true,
		},
		{
			Key:         "acme.raid.disks",
			Description: "The field disks of the fact of the gohai extension acme.raid.",
			Type:        "[]string",
		},
	},
}
