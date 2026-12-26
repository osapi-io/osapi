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
	"reflect"

	factskeys "github.com/osapi-io/osapi/internal/facts"
)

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
	for _, k := range builtIn {
		keys = append(keys, entry(k.Key, k.Description, k.Type, true))
	}
	for _, k := range exts {
		keys = append(keys, entry(k.Key, k.Description, k.Type, false))
	}

	return FactKeysResponse{Items: keys, TotalItems: len(keys)}, nil
}

// entry is the fact key key, with the fields of a list or an object fact
// of type t and the name of each in a template.
func entry(
	key string,
	description string,
	t reflect.Type,
	builtIn bool,
) FactKeyEntry {
	e := FactKeyEntry{
		Key:         key,
		Description: description,
		Type:        t.String(),
		Builtin:     builtIn,
		Reference:   factskeys.ReferenceProblem(key, false) == "",
	}
	for _, f := range factskeys.Fields(t) {
		if e.Fields == nil {
			e.Fields = map[string]string{}
		}
		e.Fields[f.Name] = "." + f.Template
	}

	return e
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
	Key         string            `json:"key"                   doc:"The fact key, such as 'interface.primary'."                                                                                                     label:"Key"`
	Description string            `json:"description,omitempty" doc:"Human-readable description of the fact."`
	Type        string            `json:"type"                  doc:"The Go type of the value, such as string or []string."`
	Builtin     bool              `json:"builtin,omitempty"     doc:"Whether this is a built-in fact key."                                                                                                                       render:"-"`
	Reference   bool              `json:"reference"             doc:"Whether an @fact. reference can take the key: true for a key of one value, a string, a number or a bool. A template reads each key with .Fact."`
	Fields      map[string]string `json:"fields,omitempty"      doc:"The fields of a list or an object fact: the JSON name of each, with the name that a template reads, such as ipv4 and .IPv4."`
}

// sampleFacts is the sample answer of the list example, which the docs page
// of the command shows as the CLI prints it.
var sampleFacts = FactKeysResponse{
	TotalItems: 4,
	Items: []FactKeyEntry{
		{
			Key:         "hostname",
			Description: "Agent hostname",
			Type:        "string",
			Builtin:     true,
			Reference:   true,
		},
		{
			Key:         "interface.primary",
			Description: "Primary network interface name",
			Type:        "string",
			Builtin:     true,
			Reference:   true,
		},
		{
			Key:         "interfaces",
			Description: "Network interfaces, each with its Name, IPv4, IPv6, MAC and Family",
			Type:        "[]facts.NetworkInterface",
			Builtin:     true,
			Fields: map[string]string{
				"name":   ".Name",
				"ipv4":   ".IPv4",
				"ipv6":   ".IPv6",
				"mac":    ".MAC",
				"family": ".Family",
			},
		},
		{
			Key:         "acme.raid.disks",
			Description: "The field disks of the fact of the gohai extension acme.raid.",
			Type:        "[]string",
		},
	},
}
