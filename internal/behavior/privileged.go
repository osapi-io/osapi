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

package behavior

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/secret"
)

// MaxStepInput is the most bytes of JSON that a privileged step reads on
// standard input.
const MaxStepInput = 64 << 10

// PrivilegedStep is a privileged step: a typed function that runs as root
// and checks its own input there. A method calls host.Escalate with its
// name. When the agent is not root, the root broker gets the request,
// checks it, and runs osapi agent privileged run <behavior> <step> in a
// transient unit, which decodes the input, makes the checks of the step
// again and calls the function. Declare it with Privileged.
type PrivilegedStep struct {
	// Name is the name of the step, which a request to the broker names.
	Name string
	// Runtime is the longest that the step runs, set with MaxRuntime. Zero
	// is agent.broker.runtime. The transient unit of the step stops after
	// it.
	Runtime time.Duration
	// Description says what the step does, for behavior get.
	Description string
	// Args are the checks of each field of the input, by its JSON name.
	Args []*PrivilegedArg
	// Refused are path.Match patterns that no argument may match.
	Refused []string
	// WritePaths are the paths that the step may write, as path.Match
	// patterns. The step writes nothing else.
	WritePaths []string
	// NoWrites marks a write step that writes no file, set with
	// WritesNothing, such as a signal of a process.
	NoWrites bool
	// writesOf gives the paths that the step writes that only the build
	// knows, set with WritesOf.
	writesOf func() []string
	// RunsPrograms are the programs that the step runs, as root.
	RunsPrograms []string
	// BusNames are the services of the system bus of D-Bus that the code of
	// the step calls, set with Bus. The domain and the profile of its unit
	// let it call only these and the services of the programs that it runs.
	BusNames []string
	// Caps are the capabilities that the step needs as root, such as
	// CAP_KILL.
	Caps []string
	// Relaxed are the settings of the sandbox that the unit of this step
	// turns off, set with Relaxes, in addition to those of its behavior.
	Relaxed []Relax
	// RootEq marks a step that no check makes safe. The docs page of the
	// behavior says so.
	RootEq bool
	// ReadOnly marks a read step, set with Read: it writes nothing, its
	// output holds no secret, and a read method may run it.
	ReadOnly bool
	// In and Out are the types of the input and the output.
	In, Out reflect.Type
	// Behavior is the name of the behavior that declares the step.
	Behavior string

	run func(ctx context.Context, h any, in any) (any, error)
}

// PrivilegedArg is the check of one field of the input of a step.
type PrivilegedArg struct {
	// Name is the JSON name of the field.
	Name string
	// Pattern is the regular expression that the whole value matches.
	Pattern string
	// Secret marks a field whose value the record of the step never holds,
	// such as a password hash. The record has its length.
	Secret bool
	// Data marks a field that is data, such as the content of a file, not
	// an argument: it has no pattern, only the length Max.
	Data bool
	Max  int
}

// Privileged declares a privileged step of the behavior. fn runs as root,
// with the host of the step, on the input after its checks pass.
func Privileged[H any, In any, Out any](
	name string,
	fn func(ctx context.Context, h H, in In) (Out, error),
) *PrivilegedStep {
	return &PrivilegedStep{
		Name: name,
		In:   reflect.TypeFor[In](),
		Out:  reflect.TypeFor[Out](),
		run: func(ctx context.Context, h any, in any) (any, error) {
			hh, ok := h.(H)
			if !ok {
				return nil, fmt.Errorf("the step %s takes a %s, not a %T", name,
					reflect.TypeFor[H](), h)
			}

			return fn(ctx, hh, in.(In))
		},
	}
}

// apply adds the step to the behavior.
func (s *PrivilegedStep) apply(
	b *Behavior,
) {
	s.Behavior = b.Name
	b.Steps = append(b.Steps, s)
}

// Describe says what the step does.
func (s *PrivilegedStep) Describe(
	text string,
) *PrivilegedStep {
	s.Description = text

	return s
}

// Arg declares the check of the input field name, by its JSON name: its
// value, as text, matches the whole of pattern. Each field of the input has
// one. A value never starts with - and never holds .., whatever the
// pattern.
func (s *PrivilegedStep) Arg(
	name string,
	pattern string,
) *PrivilegedStep {
	s.Args = append(s.Args, &PrivilegedArg{Name: name, Pattern: pattern})

	return s
}

// Data declares the input field name, by its JSON name, as data, such as
// the content of a file: it is never an argument of a program, so only its
// length is checked, at most max bytes. The record of the step has its
// length and its SHA-256, not its value.
func (s *PrivilegedStep) Data(
	name string,
	maxBytes int,
) *PrivilegedStep {
	s.Args = append(s.Args, &PrivilegedArg{Name: name, Data: true, Max: maxBytes})

	return s
}

// Secret marks the field of the last Arg as a secret. The record of the
// step has its name and its length, never its value.
func (s *PrivilegedStep) Secret() *PrivilegedStep {
	if len(s.Args) > 0 {
		s.Args[len(s.Args)-1].Secret = true
	}

	return s
}

// Refuses declares path.Match patterns that no argument may match, such as
// kernel parameters that run a program as root.
func (s *PrivilegedStep) Refuses(
	patterns ...string,
) *PrivilegedStep {
	s.Refused = append(s.Refused, patterns...)

	return s
}

// Writes declares the paths that the step writes, as path.Match patterns.
// The filesystem of the step refuses each other path.
func (s *PrivilegedStep) Writes(
	paths ...string,
) *PrivilegedStep {
	s.WritePaths = append(s.WritePaths, paths...)

	return s
}

// WritesOf declares the paths that the step writes that only the build
// knows when it runs, such as a path of an extension that registers after
// the step: AllWrites calls fn each time.
func (s *PrivilegedStep) WritesOf(
	fn func() []string,
) *PrivilegedStep {
	s.writesOf = fn

	return s
}

// AllWrites are the paths that the step writes: WritePaths, and the paths
// of WritesOf now.
func (s *PrivilegedStep) AllWrites() []string {
	if s.writesOf == nil {
		return s.WritePaths
	}

	return slices.Concat(s.WritePaths, s.writesOf())
}

// WritesNothing declares that the step writes no file, such as a signal of
// a process. Each step that is not a read step declares what it writes:
// Writes, WritesNothing, or Relaxes(ProtectSystem), which lets it write each
// file.
func (s *PrivilegedStep) WritesNothing() *PrivilegedStep {
	s.NoWrites = true

	return s
}

// Runs declares the programs that the step runs as root.
func (s *PrivilegedStep) Runs(
	programs ...string,
) *PrivilegedStep {
	s.RunsPrograms = append(s.RunsPrograms, programs...)

	return s
}

// Bus declares the services of the system bus of D-Bus that the code of the
// step calls, such as org.freedesktop.NetworkManager. A program that the
// step runs brings the services that it calls.
func (s *PrivilegedStep) Bus(
	names ...string,
) *PrivilegedStep {
	s.BusNames = append(s.BusNames, names...)

	return s
}

// Needs declares the capabilities that the step needs as root, such as
// CAP_KILL. The drop-in of the behavior adds them to the bounding set.
func (s *PrivilegedStep) Needs(
	caps ...string,
) *PrivilegedStep {
	s.Caps = append(s.Caps, caps...)

	return s
}

// Relaxes turns off settings of the sandbox of the transient unit of this
// step only, such as PrivateDevices for sysctl --system. The other steps of
// the behavior keep them.
func (s *PrivilegedStep) Relaxes(
	settings ...Relax,
) *PrivilegedStep {
	s.Relaxed = append(s.Relaxed, settings...)

	return s
}

// RootEquivalent marks a step that no check makes safe, such as sysctl.
func (s *PrivilegedStep) RootEquivalent() *PrivilegedStep {
	s.RootEq = true

	return s
}

// MaxRuntime sets the longest that the step runs. The transient unit of
// the step stops after it.
func (s *PrivilegedStep) MaxRuntime(
	d time.Duration,
) *PrivilegedStep {
	s.Runtime = d

	return s
}

// RootOnlyReads are the files that only root can read: the shadow files
// and their backups, the rules of sudo, the private host keys of SSH, the
// private keys of TLS, and each path under /root. The agent reads
// one only in a read step. The fake host of the tests fails a read of one
// as the agent, and the policy of the agent never lets it read one. A name
// is a path.Match pattern; a directory names each path under it.
var RootOnlyReads = []string{
	"/etc/shadow",
	"/etc/shadow-",
	"/etc/gshadow",
	"/etc/gshadow-",
	"/etc/sudoers",
	"/etc/sudoers.d",
	"/etc/ssh/ssh_host_*_key",
	"/etc/ssl/private",
	"/root",
}

// RootOnly reports whether only root can read p, a clean absolute path: it
// matches a name of RootOnlyReads, or is under one.
func RootOnly(
	p string,
) bool {
	for _, r := range RootOnlyReads {
		// An entry that does not parse keeps each path from the agent.
		if ok, err := path.Match(r, p); err != nil || ok || strings.HasPrefix(p, r+"/") {
			return true
		}
	}

	return false
}

// Read marks a read step: a read that needs a file only root can read,
// such as the authorized_keys of other users. It writes nothing, and its
// output has only fixed fields that hold no secret, which validate checks.
// A read method may run it.
func (s *PrivilegedStep) Read() *PrivilegedStep {
	s.ReadOnly = true

	return s
}

// PrivilegedStep is the step of b named name, or nil.
func (b *Behavior) PrivilegedStep(
	name string,
) *PrivilegedStep {
	for _, s := range b.Steps {
		if s.Name == name {
			return s
		}
	}

	return nil
}

// StepsOn are the steps of b on a host of platform: each step, when a
// provider of b serves the platform. An empty platform is each step.
func (b *Behavior) StepsOn(
	platform PlatformName,
) []*PrivilegedStep {
	if platform != "" && len(b.Platforms) > 0 && b.resolve(platform) == nil {
		return nil
	}

	return b.Steps
}

// Decode reads the input of s from r, as osapi agent privileged does: at
// most MaxStepInput bytes, one JSON value, and no field that the input does
// not have.
func (s *PrivilegedStep) Decode(
	r io.Reader,
) (any, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxStepInput+1))
	if err != nil {
		return nil, fmt.Errorf("read the input: %w", err)
	}
	if len(data) > MaxStepInput {
		return nil, fmt.Errorf("the input is longer than %d bytes", MaxStepInput)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	v := reflect.New(s.In)
	if err := dec.Decode(v.Interface()); err != nil {
		return nil, fmt.Errorf("decode the input: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("the input has more than one JSON value")
	}

	return v.Elem().Interface(), nil
}

// Check makes the checks of s on in: each field has an Arg, its value
// matches the pattern, does not start with -, does not hold .., and matches
// no pattern of Refuses.
func (s *PrivilegedStep) Check(
	in any,
) error {
	v := reflect.ValueOf(in)
	if v.Type() != s.In {
		return fmt.Errorf("the input is a %s, not a %T", s.In, in)
	}
	for _, f := range stepFields(v) {
		arg := s.arg(f.name)
		if arg == nil {
			return fmt.Errorf("the field %s has no Arg", f.name)
		}
		for _, value := range f.values {
			if err := arg.check(value); err != nil {
				return err
			}
			for _, r := range s.Refused {
				// A pattern that does not parse refuses each value.
				if ok, err := path.Match(r, value); (err != nil || ok) && !arg.Data {
					return errors.Join(err, fmt.Errorf("%s: the step refuses %s", f.name, value))
				}
			}
		}
	}

	return nil
}

// arg is the Arg of the field name, or nil.
func (s *PrivilegedStep) arg(
	name string,
) *PrivilegedArg {
	for _, a := range s.Args {
		if a.Name == name {
			return a
		}
	}

	return nil
}

// check reports a value that a does not permit.
func (a *PrivilegedArg) check(
	value string,
) error {
	if a.Data {
		if len(value) > a.Max {
			return fmt.Errorf("%s: longer than %d bytes", a.Name, a.Max)
		}

		return nil
	}
	re, err := regexp.Compile("^(?:" + a.Pattern + ")$")
	if err != nil {
		return fmt.Errorf("%s: %w", a.Name, err)
	}
	switch {
	case strings.HasPrefix(value, "-"):
		return fmt.Errorf("%s: a value never starts with -", a.Name)
	case strings.Contains(value, ".."):
		return fmt.Errorf("%s: a value never holds %q", a.Name, "..")
	case !re.MatchString(value):
		return fmt.Errorf("%s: the value does not match %s", a.Name, a.Pattern)
	}

	return nil
}

// Run makes the checks of s on in, and runs the step on h.
func (s *PrivilegedStep) Run(
	ctx context.Context,
	h any,
	in any,
) (any, error) {
	if err := s.Check(in); err != nil {
		return nil, err
	}

	return s.run(ctx, h, in)
}

// Record is the input as the record of the step holds it: each field by its
// JSON name, with the length of a secret in place of its value, and the
// Digest of a data field: one digest of a whole list, of its JSON, as the
// audit entry of the request keeps it.
func (s *PrivilegedStep) Record(
	in any,
) map[string]string {
	out := map[string]string{}
	for _, f := range stepFields(reflect.ValueOf(in)) {
		a := s.arg(f.name)
		switch {
		case a != nil && a.Data && !a.Secret && f.list:
			out[f.name] = Digest(f.values)

			continue
		case a != nil && a.Data && !a.Secret:
			out[f.name] = Digest(f.values[0])

			continue
		}
		values := make([]string, len(f.values))
		for i, value := range f.values {
			if a != nil && a.Secret {
				value = fmt.Sprintf("(secret, %d bytes)", len(value))
			}
			values[i] = value
		}
		if f.list {
			out[f.name] = "[" + strings.Join(values, ", ") + "]"

			continue
		}
		out[f.name] = values[0]
	}

	return out
}

// FileMode is the mode of a file in the input of a privileged step, as
// chmod takes it: the permission bits and the special bits, such as 0o644.
// Its record is octal with four digits, such as 0644.
type FileMode uint32

// String is the mode in octal with four digits, such as 0644.
func (m FileMode) String() string {
	return fmt.Sprintf("%04o", uint32(m))
}

// stepName is the form of the name of a step: a word of a command line.
var stepName = pattern.New(`^[a-z][a-z0-9-]*$`)

// problems are the problems of the declaration of s.
func (s *PrivilegedStep) problems() []string {
	var out []string
	if !stepName.MatchString(s.Name) {
		out = append(out, "the name is not lowercase letters, digits and -, starting "+
			"with a letter")
	}
	if s.In.Kind() != reflect.Struct {
		return append(out, fmt.Sprintf("the input is a %s, not a struct", s.In))
	}
	fields := map[string]bool{}
	for _, f := range stepFields(reflect.New(s.In).Elem()) {
		fields[f.name] = true
	}
	for i := range s.In.NumField() {
		f := s.In.Field(i)
		switch {
		case slices.Contains([]reflect.Kind{
			reflect.String, reflect.Bool, reflect.Int,
			reflect.Int64, reflect.Uint32,
		}, f.Type.Kind()):
		case f.Type == reflect.TypeFor[[]byte](), f.Type == reflect.TypeFor[[]string]():
		default:
			out = append(out, fmt.Sprintf("the field %s is a %s; a field of a step is a "+
				"string, a list of strings, a bool or an integer", f.Name, f.Type))
		}
	}
	for name := range fields {
		if s.arg(name) == nil {
			out = append(out, fmt.Sprintf("the field %s has no Arg, so root does not "+
				"check it", name))
		}
	}
	for _, a := range s.Args {
		if !fields[a.Name] {
			out = append(out, fmt.Sprintf("the Arg %s names no field of the input", a.Name))
		}
		if _, err := regexp.Compile(a.Pattern); err != nil && !a.Data {
			out = append(out, fmt.Sprintf("the Arg %s: %v", a.Name, err))
		}
	}
	for _, r := range s.Refused {
		if _, err := path.Match(r, ""); err != nil {
			out = append(out, fmt.Sprintf("the pattern %q of Refuses: %v", r, err))
		}
	}
	if s.ReadOnly {
		if len(s.AllWrites()) > 0 {
			out = append(out, "a read step writes nothing, so it has no Writes")
		}
		out = append(out, secretOutput(s.Out, "the output")...)
	}
	slices.Sort(out)

	return out
}

// stepField is one field of an input: its JSON name and its value as text,
// or each value of a list of strings.
type stepField struct {
	name   string
	values []string
	list   bool
}

// stepFields are the exported fields of the struct v, in order, by JSON
// name, with each value as text.
func stepFields(
	v reflect.Value,
) []stepField {
	var out []stepField
	for i := range v.NumField() {
		f := v.Type().Field(i)
		if !f.IsExported() {
			continue
		}
		name := jsontag.Name(f)
		if name == "" {
			continue
		}
		switch x := v.Field(i).Interface().(type) {
		case FileMode:
			out = append(out, stepField{name: name, values: []string{x.String()}})
		case []byte:
			out = append(out, stepField{name: name, values: []string{string(x)}})
		case []string:
			out = append(out, stepField{name: name, values: x, list: true})
		default:
			out = append(out, stepField{name: name, values: []string{fmt.Sprint(x)}})
		}
	}

	return out
}

// secretWords are the parts of a field name that say that the field holds a
// secret. The output of a read step has no such field.
var secretWords = []string{"password", "hash", "secret", "token", "private", "credential"}

// secretOutput are the fields of t, and of each struct, slice or map in it,
// that can hold a secret: a secret.Value, or a name with a word of
// secretWords.
func secretOutput(
	t reflect.Type,
	where string,
) []string {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t == reflect.TypeFor[secret.Value]() {
		return []string{where + " is a secret.Value, which a read step never returns"}
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		name := strings.ToLower(f.Name)
		for _, w := range secretWords {
			if strings.Contains(name, w) {
				out = append(out, fmt.Sprintf("%s has the field %s, whose name says that it "+
					"holds a secret, which a read step never returns", where, f.Name))

				break
			}
		}
		out = append(out, secretOutput(f.Type, where+"."+f.Name)...)
	}

	return out
}
