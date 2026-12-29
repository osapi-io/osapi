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
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/cli/reference"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Placement says where a behavior's work happens.
type Placement string

// NodePlacement is the only placement: the work runs on a host, through the
// job system. What the controller answers itself is not a behavior.
const NodePlacement Placement = "node"

// Behavior is one area of a host that osapi manages, such as kernel
// parameters or DNS resolver settings.
type Behavior struct {
	// Name is the behavior's name: the path segment, the CLI command and the
	// permission prefix. A child has its parent's permission prefix.
	Name string
	// Doc says what the behavior manages, in one line.
	Doc string
	// Title is the behavior's name as a person reads it: the title of its
	// pages, its API tag and its blocks in the UI. Define sets it from Name,
	// as reference.DisplayName gives it, when the definition does not give
	// one with Title.
	Title string
	// Placement is where the work runs.
	Placement Placement
	// Area is the area of the behavior's operations, one of area.All. Area
	// sets it.
	Area types.Area
	// Parent is the behavior this one is nested under, set with Of or
	// Under: a user's SSH keys are under the user. Nil for a behavior of
	// the host.
	Parent *Behavior
	// UnderCollection is true for a child declared with Under: it is under
	// the parent's collection, with no key of the parent in its path, as
	// the log sources are under the log. A child declared with Of is under
	// an item of the parent.
	UnderCollection bool
	// API serves the behavior over REST: routes, the OpenAPI spec and its
	// API docs. Without it the behavior is reachable only through another
	// behavior or the job system.
	API bool
	// CLI gives the behavior client commands and CLI docs pages. The
	// commands call the API, so CLI needs API.
	CLI bool
	// Requires are the behaviors this one is built on. The agent builds each
	// one's provider first and hands it to this one's builder, and this
	// one's methods call theirs as Go calls on the same host.
	Requires []*Behavior
	// Uses are the write steps and the calls of the behaviors that this
	// one requires, which its provider runs through them, set with
	// UsesSteps and UsesCalls. Enabling this behavior grants them, and no
	// other write step or call of those behaviors.
	Uses []Use
	// Internal marks a behavior only other behaviors use: it has no route,
	// no command, no spec and no permissions.
	Internal bool
	// Local marks an internal behavior that a local command of the binary
	// runs in its own process, such as install. The internal rule accepts it
	// with no behavior that requires it.
	Local bool
	// Methods are the operations, in the order they were declared.
	Methods []*Method
	// Defaults is the behavior's settings struct as declared with Config,
	// its field values the defaults. Nil when the behavior has none.
	Defaults any

	// settings is the decoded settings struct, set by the config loader.
	settings any
	// Platforms are how the behavior's provider is built on each platform it
	// supports, in the order declared. On any other platform its methods are
	// skipped.
	Platforms []*PlatformProvider
	// RootCalls are the programs the behavior's providers run as root,
	// each with the exact shape of its arguments, declared with Root and
	// RootOnPlatform. The root broker runs only a call that matches one of
	// them.
	RootCalls []*RootCall
	// Steps are the privileged steps of the behavior, declared with
	// Privileged: work that runs as root through the root broker.
	Steps []*PrivilegedStep
	// Runs lists the programs its providers run as the agent, declared with
	// Runs.
	Runs []string
	// PlatformRuns lists the programs its providers run on some platforms
	// only, declared with RunsOnPlatform.
	PlatformRuns []PlatformPrograms
	// RunsIfPresent lists the programs its providers run only when the host
	// has them, declared with RunsIfPresent.
	RunsIfPresent []string
	// Writes lists the paths its providers write, remove or change the mode
	// of, as path.Match patterns, declared with Writes. "*" is any path.
	Writes []string
	// ReadFiles lists the paths that the code of its providers reads as
	// the agent, past what they write and what gohai reads, declared with
	// ReadsFiles. The policy of the agent lets it read them.
	ReadFiles []string
	// Rescuers are the rescues of its providers by platform, declared with
	// Rescues, for a write that is a pending change.
	Rescuers map[PlatformName]Rescue
	// KeepsState is set when its providers keep a record in the file-state
	// bucket, declared with KeepsState.
	KeepsState bool
	// Relaxed are the settings of the agent's sandbox that its drop-in turns
	// off, declared with Relaxes.
	Relaxed []Relax
	// GroupNames are the groups that the agent joins for it, declared with
	// Groups.
	GroupNames []string

	// ref marks a reference that Ref made to a behavior that no package
	// registered yet. Resolve puts the registered one in its place.
	ref bool
}

// Option configures a behavior in Define.
type Option interface {
	apply(b *Behavior)
}

type optionFunc func(b *Behavior)

func (f optionFunc) apply(
	b *Behavior,
) {
	f(b)
}

// Options is opts as one Option, such as the steps that a package declares
// for each behavior that uses it.
func Options(
	opts ...Option,
) Option {
	return optionFunc(func(b *Behavior) {
		for _, o := range opts {
			o.apply(b)
		}
	})
}

// Node places a behavior on the hosts, through the job system.
var Node Option = optionFunc(func(b *Behavior) { b.Placement = NodePlacement })

// API serves a behavior over REST: its routes, its part of the OpenAPI
// spec, and its API reference pages.
var API Option = optionFunc(func(b *Behavior) { b.API = true })

// CLI gives a behavior client commands, generated into cmd/next, and CLI
// docs pages. It needs API, because the commands call it.
var CLI Option = optionFunc(func(b *Behavior) { b.CLI = true })

// Area puts a served behavior in an area, one of area.All:
// Area(types.AreaHardware) puts disk under Hardware on the UI's Behaviors page,
// and its SDK page under Hardware. dsl behavior validate
// refuses a behavior with API and no area, or an area that is not one of
// area.All.
func Area(
	name types.Area,
) Option {
	return optionFunc(func(b *Behavior) { b.Area = name })
}

// Title gives a behavior the title that a person reads, such as "Package
// updates" for updates, when its capitalized name does not read well: an
// initialism such as DNS, two words such as Container image, or the parent
// of a child, such as User SSH key.
func Title(
	title string,
) Option {
	return optionFunc(func(b *Behavior) { b.Title = title })
}

// Of puts a behavior's items under an item of parent: Of(user.Behavior)
// puts sshkey at /api/node/{hostname}/user/{name}/sshkey and
// `osapi client node user sshkey`. Each input of the behavior has the
// parent's key, such as name, which goes in the path. Its permissions are
// the parent's, so the keys of a user need user:read and user:write.
func Of(
	parent *Behavior,
) Option {
	return optionFunc(func(b *Behavior) {
		b.Parent = parent
		b.UnderCollection = false
	})
}

// Under puts a behavior under the collection of parent, with no key of the
// parent: Under(log.Behavior) puts source at /api/node/{hostname}/log/source
// and `osapi client node log source`. Its permissions are the parent's, so
// the sources of the log need log:read. Use it for a child of a parent whose
// items have no key, or that is about the whole collection, as the updates
// of the packages are. Of puts a child under an item of the parent.
func Under(
	parent *Behavior,
) Option {
	return optionFunc(func(b *Behavior) {
		b.Parent = parent
		b.UnderCollection = true
	})
}

// ParentKey is the key of the parent's items, such as name for a user: the
// key that the parent's keyed methods have. Empty for a behavior with no
// parent, a child declared with Under, or a parent with no keyed method.
func (b *Behavior) ParentKey() string {
	if b.Parent == nil || b.UnderCollection {
		return ""
	}
	for _, m := range b.Parent.Methods {
		if m.KeyField != "" {
			return m.KeyField
		}
	}

	return ""
}

// base is the route of the behavior's collection: the name, after the
// parent's collection for a child declared with Under, or after the parent's
// item for a child declared with Of.
func (b *Behavior) base() string {
	switch {
	case b.Parent == nil:
		return b.Name
	case b.UnderCollection:
		return b.Parent.base() + "/" + b.Name
	default:
		return b.Parent.base() + "/{" + b.ParentKey() + "}/" + b.Name
	}
}

// words are the words of the behavior's command after osapi client node.
func (b *Behavior) words() string {
	if b.Parent != nil {
		return b.Parent.words() + " " + b.Name
	}

	return b.Name
}

// Define declares a behavior. Methods are options too, so a definition reads
// top to bottom as name, description, placement and methods.
func Define(
	name string,
	doc string,
	opts ...Option,
) *Behavior {
	b := &Behavior{Name: name, Doc: doc}
	for _, o := range opts {
		o.apply(b)
	}
	for _, m := range b.Methods {
		m.owner = b
	}
	if b.Title == "" {
		b.Title = reference.DisplayName(name)
	}

	return b
}

// Permission is the permission a method needs: the behavior's name and the
// verb, so sysctl get needs sysctl:read. A child has its parent's
// permission: the sources of the log need log:read.
func (b *Behavior) Permission(
	v types.Verb,
) types.Permission {
	if b.Parent != nil {
		return b.Parent.Permission(v)
	}

	return types.NewPermission(b.Name, v)
}

// Method returns the method with the given name, or nil.
func (b *Behavior) Method(
	name string,
) *Method {
	for _, m := range b.Methods {
		if m.Name == name {
			return m
		}
	}

	return nil
}

// Operation is the job operation name the agent dispatches on, such as
// sysctl.get.
func (b *Behavior) Operation(
	m *Method,
) string {
	return b.Name + "." + m.Name
}

// SplitOperation is the behavior and the method of op, as Operation joins
// them. A method name has no dot, so the method is after the last dot: the
// name of an extension's behavior, such as acme.hello, has one.
func SplitOperation(
	op string,
) (name string, method string, ok bool) {
	i := strings.LastIndex(op, ".")
	if i < 0 {
		return "", "", false
	}

	return op[:i], op[i+1:], true
}

// Method is one operation of a behavior.
type Method struct {
	// Name is the method's name: the CLI subcommand and the operation suffix.
	Name string
	// Doc says what the method does, in one line. It is the command's short
	// help, the operation's summary, and the docs page's first line.
	Doc string
	// Long is what a reader needs beyond Doc: what the method touches on the
	// host and how it behaves when run twice. It is the command's long help
	// and the body of its docs page. Optional.
	Long string
	// Verb is read or write. An action is a write.
	Verb types.Verb
	// Admin is true for a method declared with .AdminOnly: only the admin
	// role gets its permission, not write or read.
	Admin bool
	// NotAdmin is the reason of a write that reaches root and that the
	// built-in roles still get, declared with .NotAdminOnly.
	NotAdmin string
	// Action is true for a write declared with Action: it is named for what
	// it does, such as restart, and its route ends in its name.
	Action bool
	// AlwaysChanges is true for a method declared with .Always: it changes the
	// host each time it runs, as restart does, so no run is unchanged.
	AlwaysChanges bool
	// Disruptive is true for a method declared with .Disrupts: it takes the
	// host down, as a reboot does, so its examples never run on a live host.
	Disruptive bool
	// Disruption is why, as .Disrupts gives it.
	Disruption string
	// NoReadBack is why no read shows what the method's examples change,
	// as .ReadsNothing gives it, for a write whose result is its own output,
	// such as a command's run.
	NoReadBack string
	// PermitVerb is the permission verb of an action declared with
	// .PermitAs or .Shell, such as exec: its permission is <name>:exec in
	// place of <name>:execute, which only the admin role gets. Empty for
	// each other method.
	PermitVerb types.Verb
	// NonFact is why a read runs a command outside gohai, set with
	// .NotAFact: what it reads is not a fact of the host.
	NonFact string
	// KeyField is the input field that goes in the path, by its JSON name.
	// Empty means the method addresses the whole collection.
	KeyField string
	// MatchOn is the string field of an item, by its JSON name, that the
	// match of a list reads, as .Match sets it. Empty means name.
	MatchOn string
	// In and Out are the method's input and output types. An output that is a
	// slice becomes one result row per element, each with the host's name.
	In  reflect.Type
	Out reflect.Type
	// Examples are sample calls for the docs pages.
	Examples []Example
	// Refusals are calls the method fails, for the docs pages and the
	// provider's tests.
	Refusals []Refusal
	// Platforms limits the method to these of its behavior's platforms. Empty
	// means every platform the behavior declares. On any other platform the
	// method reports skipped, and its examples do not run there.
	Platforms []PlatformName
	// LimitReason is why the method does not run on each Linux family, as
	// Limited gives it. Empty for a method that runs on each.
	LimitReason string
	// RootCalls and RunsPrograms are the programs only this method runs,
	// as root and as the agent. A host needs them only where the method
	// runs.
	RootCalls    []*RootCall
	RunsPrograms []string

	provider reflect.Type
	owner    *Behavior
	// invoke decodes the input, calls the method, and returns the decoded
	// input beside the output so telemetry can read its tagged fields.
	invoke func(ctx context.Context, provider any, input []byte) (out any, in any, err error)
	// fn names the Go function of the method, such as
	// github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile.Update, so a
	// test can find a direct call of it that skips Call.
	fn string
	// before is the controller step that .Before sets, or the zero Value.
	before reflect.Value
}

func (m *Method) apply(
	b *Behavior,
) {
	b.Methods = append(b.Methods, m)
}

// Key names the input field, by its JSON name, that is addressed in the path.
func (m *Method) Key(
	field string,
) *Method {
	m.KeyField = field

	return m
}

// PathKeys are the input fields that go in the method's path, by their JSON
// names: the parent's key for a behavior with Of, then the method's own key.
func (m *Method) PathKeys() []string {
	var keys []string
	if m.owner != nil {
		if k := m.owner.ParentKey(); k != "" {
			keys = append(keys, k)
		}
	}
	if m.KeyField != "" {
		keys = append(keys, m.KeyField)
	}

	return keys
}

// InPath reports whether the input field name, by its JSON name, goes in
// the method's path.
func (m *Method) InPath(
	name string,
) bool {
	return slices.Contains(m.PathKeys(), name)
}

// On limits the method to platforms, as Platform names them. Elsewhere the
// method reports skipped. osapi runs each method on each Linux family, so a
// method limited to some families also gives the reason with Limited.
func (m *Method) On(
	platforms ...PlatformName,
) *Method {
	m.Platforms = append(m.Platforms, platforms...)

	return m
}

// Limited gives the reason that the method does not run on each Linux
// family, such as a design of another issue that it waits on. osapi runs
// each behavior on each Linux family that LinuxFamilies names. dsl behavior
// validate refuses a method that does not, with no reason, and the
// integration run on a Linux target fails on it.
func (m *Method) Limited(
	reason string,
) *Method {
	m.LimitReason = reason

	return m
}

// Root declares a call that only this method runs as root, in the shape
// of behavior.Root, such as timedatectl set-timezone for a timezone update.
// The call has its shape and nothing else, so it writes no file itself, as
// WritesNothing declares. The behavior's Root is for calls every method can
// run, and RootCall takes a call that needs more than its shape. A read
// never runs a program as root.
func (m *Method) Root(
	program string,
	args ...any,
) *Method {
	c := newRootCall("", program, args)
	c.Method = m.Name
	c.NoWrites = true
	m.RootCalls = append(m.RootCalls, c)

	return m
}

// RootCall declares c, a call made with behavior.Root, as one that only
// this method runs. It takes a call that needs more than its shape, such as
// RootEquivalent or Reads.
func (m *Method) RootCall(
	c *RootCall,
) *Method {
	c.Method = m.Name
	m.RootCalls = append(m.RootCalls, c)

	return m
}

// Runs declares programs only this method runs as the agent.
func (m *Method) Runs(
	programs ...string,
) *Method {
	m.RunsPrograms = append(m.RunsPrograms, programs...)

	return m
}

// RunsOn reports whether the method runs on a host whose platform is
// platform: every platform without On, else one On names, or any platform
// when On names PlatformLinux.
func (m *Method) RunsOn(
	platform PlatformName,
) bool {
	if len(m.Platforms) == 0 {
		return true
	}
	for _, p := range m.Platforms {
		if covers(p, platform) {
			return true
		}
	}

	return false
}

// covers reports whether a declaration for platform p holds on a host whose
// platform is platform: the same platform, or linux for each platform.
func covers(
	p PlatformName,
	platform PlatformName,
) bool {
	return p == platform || p == PlatformLinux
}

// Always marks a method that changes the host each time it runs: an action
// such as restart, or an update whose input the host cannot compare with
// what it has, such as the password of a user, which the controller hashes
// with a new salt on each call. It reports changed: true on each run, and
// the generated test does not run it a second time to see changed: false.
// dsl behavior validate refuses it on a create, a delete and a read.
func (m *Method) Always() *Method {
	m.AlwaysChanges = true

	return m
}

// Disrupts marks a method that takes the host down, such as a reboot, and
// says why. Its examples run on the fake host as each example does, but the
// integration test never runs them on a live host, because the host would
// go down under the test. dsl behavior validate refuses it without a reason.
func (m *Method) Disrupts(
	why string,
) *Method {
	m.Disruptive = true
	m.Disruption = why

	return m
}

// ReadsNothing says why no read of the behavior shows what the write's
// examples change, for a write whose result is its own output, such as the
// output of a command that it runs. The gate takes it in place of a Reads
// on each example.
func (m *Method) ReadsNothing(
	why string,
) *Method {
	m.NoReadBack = why

	return m
}

// NotAFact marks a read that runs a command outside gohai, and says why:
// what it reads is not a fact of the host, such as the updates that the
// package index has, which are what the repositories have. A read of a fact
// goes through gohai, with h.Sources(); a fact that gohai does not read is a
// change to gohai first.
func (m *Method) NotAFact(
	why string,
) *Method {
	m.NonFact = why

	return m
}

// Explain sets the method's longer description, for its command's help and
// its docs page.
func (m *Method) Explain(
	long string,
) *Method {
	m.Long = long

	return m
}

// PermitAs makes an action's permission <name>:<verb>, in place of
// <name>:execute, such as docker:exec for docker exec. Thus the action
// does not share a permission with the other actions of its behavior. The
// verb is one that only the admin role gets: types.VerbShell or types.VerbExec.
// dsl behavior validate refuses it on a method that is not an action, and a
// verb that is not one of these.
func (m *Method) PermitAs(
	verb types.Verb,
) *Method {
	m.PermitVerb = verb

	return m
}

// Shell makes an action's permission <name>:shell, in place of
// <name>:execute: the action runs a shell command line. It is
// PermitAs(types.VerbShell).
func (m *Method) Shell() *Method {
	return m.PermitAs(types.VerbShell)
}

// AdminOnly makes the method's permission one that only the admin role
// grants. Each method of the behavior with that verb must agree.
func (m *Method) AdminOnly() *Method {
	m.Admin = true

	return m
}

// NotAdminOnly gives the permission of a write that reaches root back to
// the built-in roles, for the reason that behavior get and the docs page
// print. Each method of the permission must carry the same mark.
func (m *Method) NotAdminOnly(
	reason string,
) *Method {
	m.NotAdmin = reason

	return m
}

// AdminRole reports whether only the admin role gets the method's
// permission: it is declared with .AdminOnly, or with .PermitAs or .Shell,
// whose verb only the admin role gets.
func (m *Method) AdminRole() bool {
	return m.Admin || m.PermitVerb.AdminOnly()
}

// Describe sets the method's one-line description.
func (m *Method) Describe(
	doc string,
) *Method {
	m.Doc = doc

	return m
}

// ProviderType is the type the method's function takes as its provider.
func (m *Method) ProviderType() reflect.Type {
	return m.provider
}

// Check decodes input as the method's input type and checks it against its
// validate tags, as the API does before it queues a job. The agent calls it
// before Invoke, so a job that did not come through the API, such as one
// published to NATS by hand, is held to the same rules.
func (m *Method) Check(
	ctx context.Context,
	input []byte,
) error {
	in := reflect.New(m.In)
	if len(input) > 0 {
		if err := json.Unmarshal(input, in.Interface()); err != nil {
			return fmt.Errorf("method %s: decode input: %w", m.Name, err)
		}
	}

	return check(ctx, m, in.Elem().Interface())
}

// check holds in, the method's input, to its validate tags.
func check(
	ctx context.Context,
	m *Method,
	in any,
) error {
	if reflect.ValueOf(in).Kind() != reflect.Struct {
		return nil
	}
	if msg, ok := validation.Struct(ctx, in); !ok {
		return fmt.Errorf("method %s: %s", m.Name, msg)
	}

	return nil
}

// Invoke decodes input as the method's input type and calls it with
// provider, inside the span and metrics every behavior gets (see
// telemetry.go). The agent calls this after Check. Invoke itself does not
// validate: behaviortest sends each .Fails input through it to the provider,
// to prove the provider refuses it too.
func (m *Method) Invoke(
	ctx context.Context,
	provider any,
	input []byte,
) (any, error) {
	return m.observe(ctx, provider, input)
}

// Read declares a method that reads the host.
func Read[P any, In any, Out any](
	name string,
	fn func(ctx context.Context, p P, in In) (Out, error),
) *Method {
	return newMethod(name, types.VerbRead, fn)
}

// Write declares a method that changes the host. Its output type reports
// whether anything changed, through a Changed bool field tagged
// json:"changed"; dsl behavior validate fails a write without one.
func Write[P any, In any, Out any](
	name string,
	fn func(ctx context.Context, p P, in In) (Out, error),
) *Method {
	return newMethod(name, types.VerbWrite, fn)
}

// Action declares a write named for what it does to the host, such as
// restart or reboot, which no create, update or delete says. Its permission
// is <group>:execute. It is a write in each other way: a modify job, and an
// output that reports Changed. Its route is POST on the method's path with its name after it,
// /service/{name}/restart, so two actions on one item have two routes. The
// name is one of the CLI's actions, osapi dsl command spec get lists them.
func Action[P any, In any, Out any](
	name string,
	fn func(ctx context.Context, p P, in In) (Out, error),
) *Method {
	m := newMethod(name, types.VerbWrite, fn)
	m.Action = true

	return m
}

func newMethod[P any, In any, Out any](
	name string,
	verb types.Verb,
	fn func(ctx context.Context, p P, in In) (Out, error),
) *Method {
	return &Method{
		Name:     name,
		Verb:     verb,
		In:       reflect.TypeFor[In](),
		Out:      reflect.TypeFor[Out](),
		provider: reflect.TypeFor[P](),
		fn:       runtime.FuncForPC(reflect.ValueOf(fn).Pointer()).Name(),
		invoke: func(ctx context.Context, provider any, input []byte) (any, any, error) {
			p, ok := provider.(P)
			if !ok {
				return nil, nil, fmt.Errorf(
					"method %s: provider is %T, want %s",
					name, provider, reflect.TypeFor[P](),
				)
			}

			var in In
			if len(input) > 0 {
				if err := json.Unmarshal(input, &in); err != nil {
					return nil, nil, fmt.Errorf("method %s: decode input: %w", name, err)
				}
			}

			out, err := fn(ctx, p, in)

			return out, in, err
		},
	}
}

// PermissionVerb is the verb of the method's permission: the verb of
// .PermitAs, else execute for an action, else its verb.
func (m *Method) PermissionVerb() types.Verb {
	if m.PermitVerb != "" {
		return m.PermitVerb
	}
	if m.Action {
		return types.VerbExecute
	}

	return m.Verb
}

// HTTPMethod is the method's HTTP verb: GET for a read, POST for an action,
// and for a write POST, PUT or DELETE by the method's name.
func (m *Method) HTTPMethod() string {
	if m.Verb == types.VerbRead {
		return "GET"
	}
	if m.Action {
		return "POST"
	}

	switch m.Name {
	case verbUpdate:
		return "PUT"
	case verbDelete:
		return "DELETE"
	default:
		return "POST"
	}
}

// Path is the method's route: /api/node/{hostname}, the group and name, the
// key when the method addresses one item, and an action's name.
func (b *Behavior) Path(
	m *Method,
) string {
	p := "/api/node/{hostname}/" + b.base()
	if m.KeyField != "" {
		p += "/{" + m.KeyField + "}"
	}
	if m.Action {
		p += "/" + m.Name
	}

	return p
}

// Command is the method's CLI command, such as
// osapi client node dns get.
func (b *Behavior) Command(
	m *Method,
) string {
	return "osapi client node " + b.words() + " " + m.Name
}
