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

// Package facts has the keys of @fact. references: the built-in keys, and
// the keys of the gohai extensions of the binary.
package facts

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/osapi-io/osapi/internal/behavior/collectors"
)

// Built-in fact key constants. A key names its fact in lowercase words with
// no underscore: a noun, such as arch, and a qualifier of the noun after a
// dot, such as interface.primary.
const (
	KeyInterfacePrimary = "interface.primary"
	KeyHostname         = "hostname"
	KeyArch             = "arch"
	KeyKernel           = "kernel"
	KeyFQDN             = "fqdn"
	KeyContainerized    = "containerized"
	KeyCPUCount         = "cpu.count"
	KeyServiceManager   = "service.manager"
	KeyPackageManager   = "package.manager"
	KeyInterfaces       = "interfaces"
	KeyRoutes           = "routes"
)

// Prefix is the reference prefix used in API request fields.
const Prefix = "@fact."

// BuiltInKey is a built-in fact key.
type BuiltInKey struct {
	// Key is the key, such as cpu.count.
	Key string
	// Field is the JSON name of the fact in the facts of an agent, such as
	// cpu_count, or "" for the hostname, which is the agent's own.
	Field string
	// Type is the Go type of the value, such as int.
	Type string
	// Description tells what the key gives.
	Description string
}

// typeString is the type of a built-in key that is text.
const typeString = "string"

// builtIns are the built-in keys: the hostname, and a key for each fact of
// job.FactsRegistration but its facts, which the gohai extensions give.
var builtIns = []BuiltInKey{
	{KeyInterfacePrimary, "primary_interface", typeString, "Primary network interface name"},
	{KeyHostname, "", typeString, "Agent hostname"},
	{KeyArch, "architecture", typeString, "CPU architecture"},
	{KeyKernel, "kernel_version", typeString, "Kernel version"},
	{KeyFQDN, "fqdn", typeString, "Fully qualified domain name"},
	{KeyContainerized, "containerized", "bool", "Whether the agent is running inside a container"},
	{KeyCPUCount, "cpu_count", "int", "Number of logical CPUs"},
	{KeyServiceManager, "service_mgr", typeString, "Service manager, such as systemd"},
	{KeyPackageManager, "package_mgr", typeString, "Package manager, such as apt or dnf"},
	{
		KeyInterfaces, "interfaces", "[]job.NetworkInterface",
		"Network interfaces, each with its name, ipv4, ipv6, mac and family, as compact JSON",
	},
	{
		KeyRoutes,
		"routes",
		"[]job.Route",
		"Routing table, each route with its destination, gateway, interface, mask and metric, as compact JSON",
	},
}

// BuiltInKeys are the built-in fact keys, each with the JSON name of its
// fact, its type and its description.
func BuiltInKeys() []BuiltInKey {
	return slices.Clone(builtIns)
}

// builtIn is the built-in key key, and whether it is one.
func builtIn(
	key string,
) (BuiltInKey, bool) {
	i := slices.IndexFunc(builtIns, func(k BuiltInKey) bool { return k.Key == key })
	if i < 0 {
		return BuiltInKey{}, false
	}

	return builtIns[i], true
}

// ExtensionKey is a fact key of a gohai extension of the binary: its whole
// fact, <vendor>.<name>, or a field of the fact, <vendor>.<name>.<field>.
type ExtensionKey struct {
	// Key is the key, such as acme.raid.disks.
	Key string
	// Extension is the name of the extension, such as acme.raid.
	Extension string
	// Field is the JSON name of the field, or "" for the whole fact.
	Field string
	// Type is the Go type of the value, such as []string.
	Type string
	// Description tells what the key gives.
	Description string
}

// extensionKeys are the keys of ExtensionKeys, which gohai describes once.
var extensionKeys = sync.OnceValues(func() ([]ExtensionKey, error) {
	return keysOf(collectors.Extensions())
})

// ExtensionKeys are the fact keys of each gohai extension of the binary,
// from gohai's spec of the extension: the whole fact, then each field of
// it, with its JSON name and its Go type. The error is of the spec, or of
// an extension whose name is a built-in key, which the agent refuses at
// its start.
func ExtensionKeys() ([]ExtensionKey, error) {
	return extensionKeys()
}

// keysOf are the fact keys of specs, the gohai extensions that err does not
// stop.
func keysOf(
	specs []collectors.Spec,
	err error,
) ([]ExtensionKey, error) {
	if err != nil {
		return nil, fmt.Errorf("describe the gohai extensions: %w", err)
	}
	var keys []ExtensionKey
	for _, c := range specs {
		if _, isBuiltIn := builtIn(c.Name); isBuiltIn {
			return nil, fmt.Errorf(
				"the gohai extension %s has the name of a built-in fact key: give it another name",
				c.Name,
			)
		}
		// gohai describes the fact type in the constructor of the extension.
		factType := strings.TrimSuffix(
			strings.TrimPrefix(c.Constructor, "collector.Of["),
			"].NewWith(src)",
		)
		keys = append(keys, ExtensionKey{
			Key:         c.Name,
			Extension:   c.Name,
			Type:        factType,
			Description: "The fact of the gohai extension " + c.Name + ", as compact JSON.",
		})
		for _, f := range c.Fields {
			keys = append(keys, ExtensionKey{
				Key:         c.Name + "." + f.Name,
				Extension:   c.Name,
				Field:       f.Name,
				Type:        f.Type,
				Description: "The field " + f.Name + " of the fact of the gohai extension " + c.Name + ".",
			})
		}
	}

	return keys, nil
}

// IsKnownKey reports whether key is a built-in key or a key of a gohai
// extension of the binary.
func IsKnownKey(
	key string,
) bool {
	_, ok := extensionKey(key)
	_, isBuiltIn := builtIn(key)

	return ok || isBuiltIn
}

// extensionKey is the ExtensionKey key, and whether the binary has it. When
// gohai cannot describe the extensions, no extension key is known.
func extensionKey(
	key string,
) (ExtensionKey, bool) {
	//nolint:errcheck // with no description of the extensions, keys is nil: no key is known
	keys, _ := ExtensionKeys()
	i := slices.IndexFunc(keys, func(k ExtensionKey) bool { return k.Key == key })
	if i < 0 {
		return ExtensionKey{}, false
	}

	return keys[i], true
}

// Value is the text of the extension key key in facts, the facts of the
// gohai extensions of a host by their names, as the facts of the agent have
// them: a string as it is, and another value as compact JSON, such as 2,
// true or {"disks":["sda"]}.
func Value(
	key string,
	facts map[string]any,
) (string, error) {
	k, ok := extensionKey(key)
	if !ok {
		return "", fmt.Errorf("unknown fact key %q", key)
	}
	val, ok := facts[k.Extension]
	if ok && k.Field != "" {
		fields, _ := val.(map[string]any)
		val, ok = fields[k.Field]
	}
	if !ok {
		return "", fmt.Errorf("the host has no fact %q", key)
	}

	return text(key, val)
}

// Resolve is the text of the fact key on a host, as an @fact. reference and
// .Fact of a template resolve it: reg is the facts of the host by the JSON
// names of job.FactsRegistration, and hostname is the name of its agent. A
// key of a gohai extension is under facts of reg.
func Resolve(
	key string,
	reg map[string]any,
	hostname string,
) (string, error) {
	k, ok := builtIn(key)
	if !ok {
		exts, _ := reg["facts"].(map[string]any)

		return Value(key, exts)
	}
	val, ok := reg[k.Field]
	if key == KeyHostname {
		val, ok = hostname, hostname != ""
	}
	if !ok {
		return "", fmt.Errorf("the host has no fact %q", key)
	}

	return text(key, val)
}

// text is val of the fact key as text: a string as it is, and another value
// as compact JSON.
func text(
	key string,
	val any,
) (string, error) {
	if s, isString := val.(string); isString {
		return s, nil
	}
	b, err := json.Marshal(val)
	if err != nil {
		return "", fmt.Errorf("fact %q: %w", key, err)
	}

	return string(b), nil
}
