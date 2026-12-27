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

// Package facts has the facts of an agent, and the keys of @fact.
// references and of .Fact of a template: the built-in keys, and the keys of
// the gohai extensions of the binary.
package facts

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/collector"

	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/pkg/sdk/types"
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
	// Field is the JSON name of the fact in types.Facts, such as
	// cpu_count, or "" for the hostname, which is the agent's own.
	Field string
	// Type is the Go type of the value, such as int.
	Type reflect.Type
	// Description tells what the key gives.
	Description string
}

// stringType is the type of a fact that is text.
var stringType = reflect.TypeFor[string]()

// builtIns are the built-in keys: the hostname, and a key for each fact of
// types.Facts but its facts, which the gohai extensions give.
var builtIns = []BuiltInKey{
	{KeyInterfacePrimary, "primary_interface", stringType, "Primary network interface name"},
	{KeyHostname, "", stringType, "Agent hostname"},
	{KeyArch, "architecture", stringType, "CPU architecture"},
	{KeyKernel, "kernel_version", stringType, "Kernel version"},
	{KeyFQDN, "fqdn", stringType, "Fully qualified domain name"},
	{
		KeyContainerized, "containerized", reflect.TypeFor[bool](),
		"Whether the agent is running inside a container",
	},
	{KeyCPUCount, "cpu_count", reflect.TypeFor[int](), "Number of logical CPUs"},
	{KeyServiceManager, "service_mgr", stringType, "Service manager, such as systemd"},
	{KeyPackageManager, "package_mgr", stringType, "Package manager, such as apt or dnf"},
	{
		KeyInterfaces, "interfaces", reflect.TypeFor[[]types.NetworkInterface](),
		"Network interfaces, each with its Name, IPv4, IPv6, MAC and Family",
	},
	{
		KeyRoutes, "routes", reflect.TypeFor[[]types.Route](),
		"Routing table, each route with its Destination, Gateway, Interface, Mask and Metric",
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
	Type reflect.Type
	// Description tells what the key gives.
	Description string
	// decode is the Decode of the extension: its whole fact from JSON, as a
	// *T in an any.
	decode func(data []byte) (any, error)
}

// extensionKeys are the keys of ExtensionKeys, which gohai gives once.
var extensionKeys = sync.OnceValues(func() ([]ExtensionKey, error) {
	return keysOf(gohai.Extensions())
})

// ExtensionKeys are the fact keys of each gohai extension of the binary,
// from the type of its fact, as gohai describes the extension: the whole
// fact, then each field of it, with its JSON name and its Go type. The
// error is of an extension whose name is a built-in key, which the agent
// refuses at its start.
func ExtensionKeys() ([]ExtensionKey, error) {
	return extensionKeys()
}

// keysOf are the fact keys of exts.
func keysOf(
	exts []collector.Extension,
) ([]ExtensionKey, error) {
	var keys []ExtensionKey
	for _, e := range exts {
		name, t := e.Name(), e.FactType()
		if _, isBuiltIn := builtIn(name); isBuiltIn {
			return nil, fmt.Errorf(
				"the gohai extension %s has the name of a built-in fact key: give it another name",
				name,
			)
		}
		keys = append(keys, ExtensionKey{
			Key:         name,
			Extension:   name,
			Type:        t,
			Description: "The fact of the gohai extension " + name + ".",
			decode:      e.Decode,
		})
		for _, f := range fieldsOf(t) {
			field := jsontag.Name(f)
			keys = append(keys, ExtensionKey{
				Key:         name + "." + field,
				Extension:   name,
				Field:       field,
				Type:        f.Type,
				Description: "The field " + field + " of the fact of the gohai extension " + name + ".",
				decode:      e.Decode,
			})
		}
	}

	return keys, nil
}

// fieldsOf are the fields of t that JSON has, when t is a struct: each
// exported field with a JSON name, as gohai describes the fields of a fact.
func fieldsOf(
	t reflect.Type,
) []reflect.StructField {
	if t.Kind() != reflect.Struct {
		return nil
	}
	var out []reflect.StructField
	for i := range t.NumField() {
		if f := t.Field(i); f.IsExported() && jsontag.Name(f) != "" {
			out = append(out, f)
		}
	}

	return out
}

// Field is a field of a fact that is an object, or of each item of a list
// fact: its name in JSON, which a listing of the facts shows, and its name
// in a template, such as ipv4 and IPv4.
type Field struct {
	// Name is the JSON name, such as ipv4.
	Name string
	// Template is the Go name that a template reads, such as IPv4.
	Template string
	// Type is the Go type of the value, such as string.
	Type reflect.Type
}

// Fields are the fields of a fact of type t, or of each of its items when
// t is a list or a map, with their names in a template. A fact of one value
// has none.
func Fields(
	t reflect.Type,
) []Field {
	for t.Kind() == reflect.Slice || t.Kind() == reflect.Map || t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	fields := fieldsOf(t)
	if len(fields) == 0 {
		return nil
	}
	out := make([]Field, 0, len(fields))
	for _, f := range fields {
		out = append(out, Field{Name: jsontag.Name(f), Template: f.Name, Type: f.Type})
	}

	return out
}

// IsKnownKey reports whether key is a built-in key or a key of a gohai
// extension of the binary.
func IsKnownKey(
	key string,
) bool {
	_, ok := Type(key)

	return ok
}

// Type is the Go type of the value of the fact key, such as int for
// cpu.count, and whether the binary has the key.
func Type(
	key string,
) (reflect.Type, bool) {
	if k, ok := builtIn(key); ok {
		return k.Type, true
	}
	k, ok := extensionKey(key)

	return k.Type, ok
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

// marshal is json.Marshal, which a test replaces.
var marshal = json.Marshal

// Typed is the value of the fact key on the host of reg, with the Go type
// of the key, as .Fact of a template reads it: an int for cpu.count, and
// []types.NetworkInterface for interfaces. hostname is the name of its agent.
// reg is nil before the agent collects its facts. The fact of a gohai
// extension decodes into the type of its fact with its Decode.
func Typed(
	key string,
	reg *types.Facts,
	hostname string,
) (any, error) {
	if reg == nil {
		reg = &types.Facts{}
	}
	if key == KeyHostname {
		if hostname == "" {
			return nil, noFact(key)
		}

		return hostname, nil
	}
	if k, ok := builtIn(key); ok {
		return field(key, reflect.ValueOf(*reg), k.Field)
	}
	k, ok := extensionKey(key)
	if !ok {
		return nil, fmt.Errorf("unknown fact key %q", key)
	}
	raw, ok := reg.Facts[k.Extension]
	if !ok {
		return nil, noFact(key)
	}
	b, err := marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("fact %q: %w", key, err)
	}
	fact, err := k.decode(b)
	if err != nil {
		return nil, fmt.Errorf("fact %q: %w", key, err)
	}
	v := reflect.ValueOf(fact).Elem()
	if k.Field == "" {
		return v.Interface(), nil
	}

	return field(key, v, k.Field)
}

// field is the field of v, a struct, with the JSON name name, as the fact
// key key. A field that JSON leaves out when it is empty is no fact then.
func field(
	key string,
	v reflect.Value,
	name string,
) (any, error) {
	for _, f := range fieldsOf(v.Type()) {
		if jsontag.Name(f) != name {
			continue
		}
		fv := v.FieldByIndex(f.Index)
		if fv.IsZero() && jsontag.HasOption(f, "omitempty") {
			return nil, noFact(key)
		}

		return fv.Interface(), nil
	}

	return nil, noFact(key)
}

// noFact is the error of a fact key that the host does not have.
func noFact(
	key string,
) error {
	return fmt.Errorf("the host has no fact %q", key)
}

// Resolve is the text of the fact key on the host of reg, as an @fact.
// reference in a string resolves it, such as eth0, 4 or true. A reference
// takes only a key of one value, which ReferenceProblem says.
func Resolve(
	key string,
	reg *types.Facts,
	hostname string,
) (string, error) {
	if p := ReferenceProblem(key, false); p != "" {
		return "", errors.New(p)
	}
	val, err := Typed(key, reg, hostname)
	if err != nil {
		return "", err
	}

	return fmt.Sprint(val), nil
}

// ReferenceProblem says why an @fact. reference cannot name key, or ""
// when it can: a reference takes a fact key of the binary whose value is
// one string, number or bool, since it is text in a string input. The fix
// of a list or an object is .Fact in a template when the reference is in
// a template, and a key of one value elsewhere.
func ReferenceProblem(
	key string,
	template bool,
) string {
	t, ok := Type(key)
	if !ok {
		return fmt.Sprintf("%s%s is not a fact key: osapi client agent facts list shows the keys",
			Prefix, key)
	}
	switch t.Kind() {
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32,
		reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return ""
	}

	fix := "use a key of one value, such as " + KeyInterfacePrimary
	if template {
		fix = fmt.Sprintf("read it with {{ .Fact %q }} in the template", key)
	}

	return fmt.Sprintf("%s%s is %s, not one value: %s", Prefix, key, t, fix)
}

// ReferenceAt is the key of the @fact. reference at start of s, and the
// end of the reference in s: a space, a quote, a comma, a semicolon or the
// end of s.
func ReferenceAt(
	s string,
	start int,
) (string, int) {
	end := len(s)
	if i := strings.IndexAny(s[start+len(Prefix):], " \"',;"); i >= 0 {
		end = start + len(Prefix) + i
	}

	return s[start+len(Prefix) : end], end
}

// ReferencesProblem says why an @fact. reference in s cannot resolve, as
// ReferenceProblem says, or "" when each can. template is whether s is a
// template.
func ReferencesProblem(
	s string,
	template bool,
) string {
	for {
		start := strings.Index(s, Prefix)
		if start < 0 {
			return ""
		}
		key, end := ReferenceAt(s, start)
		if p := ReferenceProblem(key, template); p != "" {
			return p
		}
		s = s[end:]
	}
}
