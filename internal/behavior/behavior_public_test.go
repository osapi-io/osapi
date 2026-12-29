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

package behavior_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// testProvider is the provider of the behaviors that these tests define. It
// is a type of the test, not a double of an interface: a behavior's
// provider is any type that its methods take.
type testProvider struct{ prefix string }

// secretIn has a field that carries a secret.
type secretIn struct {
	Name       string       `json:"name"       doc:"test"`
	Passphrase secret.Value `json:"passphrase" doc:"test"`
}

func readSecret(
	_ context.Context,
	_ testProvider,
	_ secretIn,
) (entry, error) {
	return entry{}, nil
}

// leakyIn records a secret on the span, which validate refuses.
type leakyIn struct {
	Token secret.Value `json:"token" telemetry:"attr" validate:"omitempty" doc:"test"`
}

func readLeaky(
	_ context.Context,
	_ testProvider,
	_ leakyIn,
) (entry, error) {
	return entry{}, nil
}

// digestIn has a field that a record keeps only as its digest.
type digestIn struct {
	Args []string `json:"args,omitempty" validate:"omitempty" doc:"test" audit:"digest"`
}

func readDigest(
	_ context.Context,
	_ testProvider,
	_ digestIn,
) (entry, error) {
	return entry{}, nil
}

// readBare takes a bare string, which has no fields to make flags of.
func readBare(
	_ context.Context,
	_ testProvider,
	_ string,
) (entry, error) {
	return entry{}, nil
}

// onDebian gives a fixture behavior a provider on the Debian family only.
var onDebian = behavior.Platform("debian", func(host.Host) (testProvider, error) {
	return testProvider{}, nil
})

// onLinux gives a fixture behavior the provider every rule needs.
var onLinux = behavior.Platform(behavior.PlatformLinux, func(host.Host) (testProvider, error) {
	return testProvider{}, nil
})

type getIn struct {
	Key string `json:"key" validate:"required" doc:"The key"`
}

type entry struct {
	Key   string `json:"key"   doc:"The key"`
	Value string `json:"value" doc:"The value"`
}

type result struct {
	Key     string `json:"key"     doc:"test"`
	Changed bool   `json:"changed" doc:"test"`
}

func get(
	_ context.Context,
	p testProvider,
	in getIn,
) (entry, error) {
	switch in.Key {
	case "boom":
		return entry{}, errors.New("boom")
	case "missing":
		return entry{}, fmt.Errorf("key %q: %w", in.Key, behavior.ErrNotFound)
	}

	return entry{Key: in.Key, Value: p.prefix + in.Key}, nil
}

func set(
	_ context.Context,
	_ testProvider,
	in getIn,
) (result, error) {
	if in.Key == "missing" {
		return result{}, fmt.Errorf("key %q: %w", in.Key, behavior.ErrNotFound)
	}

	return result{Key: in.Key, Changed: true}, nil
}

// top is a behavior at the top level; grouped is one under a group.
func top() *behavior.Behavior {
	return behavior.Define("sysctl", "Kernel parameters",
		behavior.Node,
		behavior.Read("list", get),
		behavior.Read("get", get).Key("key"),
		behavior.Write("create", set),
		behavior.Write("update", set).Key("key"),
		behavior.Write("delete", set).Key("key"),
		behavior.Write("apply", set),
		behavior.Action("restart", set).Key("key"),
		behavior.Action("reboot", set),
	)
}

// underLog is a behavior under the collection of a parent with no key: the
// sources under the log.
func underLog() *behavior.Behavior {
	return behavior.Define("source", "The sources of the log",
		behavior.Node,
		behavior.Under(behavior.Define("log", "The log",
			behavior.Node,
			behavior.Read("list", get),
		)),
		behavior.Read("get", get),
	)
}

// partIn is the input of a child: the parent's key, and the child's own.
type partIn struct {
	Key  string `json:"key"  validate:"required" doc:"The parent item"`
	Part string `json:"part" validate:"required" doc:"The part"`
}

func setPart(
	_ context.Context,
	_ testProvider,
	in partIn,
) (result, error) {
	return result{Key: in.Key, Changed: true}, nil
}

// child is a behavior whose items are under an item of top, keyed by key.
func child(
	parent *behavior.Behavior,
) *behavior.Behavior {
	return behavior.Define("part", "The parts of an item",
		behavior.Node,
		behavior.Of(parent),
		behavior.Read("list", get),
		behavior.Write("delete", setPart).Key("part"),
		behavior.Action("restart", setPart).Key("part"),
	)
}

type BehaviorPublicTestSuite struct {
	suite.Suite
}

func (s *BehaviorPublicTestSuite) TestDefine() {
	tests := []struct {
		name         string
		b            *behavior.Behavior
		validateFunc func(*behavior.Behavior)
	}{
		{
			name: "when placed on a node with methods",
			b:    top(),
			validateFunc: func(b *behavior.Behavior) {
				assert.Equal(s.T(), "sysctl", b.Name)
				assert.Equal(s.T(), "Kernel parameters", b.Doc)
				assert.Equal(s.T(), behavior.NodePlacement, b.Placement)
				assert.Nil(s.T(), b.Parent)
				assert.Len(s.T(), b.Methods, 8)
			},
		},
		{
			name: "when under the collection of a parent",
			b:    underLog(),
			validateFunc: func(b *behavior.Behavior) {
				assert.Equal(s.T(), "log", b.Parent.Name)
				assert.True(s.T(), b.UnderCollection)
			},
		},
		{
			name: "when given no options",
			b:    behavior.Define("bare", ""),
			validateFunc: func(b *behavior.Behavior) {
				assert.Empty(s.T(), b.Placement)
				assert.Empty(s.T(), b.Methods)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(tc.b)
		})
	}
}

func (s *BehaviorPublicTestSuite) TestTitle() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want string
	}{
		{
			name: "when the definition gives no title, it is the name with a capital",
			b:    behavior.Define("sysctl", "x"),
			want: "Sysctl",
		},
		{
			name: "when the behavior is of an extension, it is the name as the extension gives it",
			b:    behavior.Define("acme.grub", "x"),
			want: "acme.grub",
		},
		{
			name: "when the definition gives a title",
			b:    behavior.Define("updatepackages", "x", behavior.Title("Package updates")),
			want: "Package updates",
		},
		{
			name: "when the behavior has no name",
			b:    behavior.Define("", "x"),
			want: "",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.b.Title)
		})
	}
}

func (s *BehaviorPublicTestSuite) TestPermissionVerb() {
	b := top()
	tests := []struct {
		name   string
		method string
		want   types.Verb
	}{
		{
			name:   "when the method is an action, its permission is execute",
			method: "restart",
			want:   types.VerbExecute,
		},
		{
			name:   "when the method is a read, its permission is read",
			method: "get",
			want:   types.VerbRead,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := b.Method(tc.method)
			s.Require().NotNil(m)
			s.Equal(tc.want, m.PermissionVerb())
		})
	}
}

func (s *BehaviorPublicTestSuite) TestPermission() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		verb types.Verb
		want string
	}{
		{
			name: "when a read at the top level",
			b:    top(),
			verb: types.VerbRead,
			want: "sysctl:read",
		},
		{
			name: "when a write at the top level",
			b:    top(),
			verb: types.VerbWrite,
			want: "sysctl:write",
		},
		{
			name: "when under the collection of a parent the parent's permission is the child's",
			b:    underLog(),
			verb: types.VerbRead,
			want: "log:read",
		},
		{
			name: "when under an item of a parent the parent's permission is the child's",
			b:    child(top()),
			verb: types.VerbWrite,
			want: "sysctl:write",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			assert.Equal(s.T(), tc.want, string(tc.b.Permission(tc.verb)))
		})
	}
}

func (s *BehaviorPublicTestSuite) TestMethod() {
	tests := []struct {
		name   string
		method string
		found  bool
	}{
		{name: "when the method exists", method: "get", found: true},
		{name: "when the method does not exist", method: "nope", found: false},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := top().Method(tc.method)
			assert.Equal(s.T(), tc.found, m != nil)
		})
	}
}

func (s *BehaviorPublicTestSuite) TestOperation() {
	tests := []struct {
		name   string
		method string
		want   string
	}{
		{name: "an operation is the behavior and the method", method: "get", want: "sysctl.get"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := top()
			s.Equal(tc.want, b.Operation(b.Method(tc.method)))
		})
	}
}

func (s *BehaviorPublicTestSuite) TestSplitOperation() {
	tests := []struct {
		name         string
		op           string
		validateFunc func(name string, method string, ok bool)
	}{
		{
			name: "when the behavior is built in, it is cut at its dot",
			op:   "sysctl.get",
			validateFunc: func(name string, method string, ok bool) {
				s.True(ok)
				s.Equal("sysctl", name)
				s.Equal("get", method)
			},
		},
		{
			name: "when the behavior is an extension's vendor.name, it is cut at the last dot",
			op:   "acme.hello.get",
			validateFunc: func(name string, method string, ok bool) {
				s.True(ok)
				s.Equal("acme.hello", name)
				s.Equal("get", method)
			},
		},
		{
			name: "when the operation has no dot, it is not an operation",
			op:   "sysctl",
			validateFunc: func(name string, method string, ok bool) {
				s.False(ok)
				s.Empty(name)
				s.Empty(method)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(behavior.SplitOperation(tc.op))
		})
	}
}

func (s *BehaviorPublicTestSuite) TestPath() {
	tests := []struct {
		name   string
		b      *behavior.Behavior
		method string
		want   string
	}{
		{
			name:   "when addressing the collection",
			b:      top(),
			method: "list",
			want:   "/api/node/{hostname}/sysctl",
		},
		{
			name:   "when addressing one item by key",
			b:      top(),
			method: "get",
			want:   "/api/node/{hostname}/sysctl/{key}",
		},
		{
			name:   "when under the collection of a parent",
			b:      underLog(),
			method: "get",
			want:   "/api/node/{hostname}/log/source",
		},
		{
			name:   "when an action on one item",
			b:      top(),
			method: "restart",
			want:   "/api/node/{hostname}/sysctl/{key}/restart",
		},
		{
			name:   "when an action on the host",
			b:      top(),
			method: "reboot",
			want:   "/api/node/{hostname}/sysctl/reboot",
		},
		{
			name:   "when under a parent, the collection is under the parent's item",
			b:      child(top()),
			method: "list",
			want:   "/api/node/{hostname}/sysctl/{key}/part",
		},
		{
			name:   "when under a parent, an item has the two keys",
			b:      child(top()),
			method: "delete",
			want:   "/api/node/{hostname}/sysctl/{key}/part/{part}",
		},
		{
			name: "when under a parent that is under the collection of another, its parent comes first",
			b: child(
				behavior.Define(
					"iface",
					"x",
					behavior.Node,
					behavior.Under(top()),
					behavior.Read("get", get).Key("key"),
				),
			),
			method: "restart",
			want:   "/api/node/{hostname}/sysctl/iface/{key}/part/{part}/restart",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			assert.Equal(s.T(), tc.want, tc.b.Path(tc.b.Method(tc.method)))
		})
	}
}

func (s *BehaviorPublicTestSuite) TestServedAt() {
	tests := []struct {
		name        string
		b           *behavior.Behavior
		method      string
		wantPath    string
		wantCommand string
	}{
		{
			name:        "a keyed read of a behavior of the host",
			b:           top(),
			method:      "get",
			wantPath:    "/api/node/{hostname}/sysctl/{key}",
			wantCommand: "osapi client node sysctl get",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := tc.b.Method(tc.method)
			s.Equal(tc.wantPath, tc.b.Path(m))
			s.Equal(tc.wantCommand, tc.b.Command(m))
		})
	}
}

func (s *BehaviorPublicTestSuite) TestChildTypeName() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want string
	}{
		{name: "a child of a behavior of the host", b: child(top()), want: "SysctlPart"},
		{
			name: "a child of a behavior under a collection",
			b:    child(underLog()),
			want: "LogSourcePart",
		},
		{
			name: "an extension's vendor.name has no dot",
			b:    behavior.Define("acme.hello", "x"),
			want: "AcmeHello",
		},
		{name: "a behavior with no name has no type name", b: behavior.Define("", "x")},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.b.TypeName())
		})
	}
}

func (s *BehaviorPublicTestSuite) TestPathKeys() {
	tests := []struct {
		name string
		m    *behavior.Method
		want []string
	}{
		{
			name: "a list of a child has the key of its parent",
			m:    child(top()).Method("list"),
			want: []string{"key"},
		},
		{
			name: "a keyed method of a child has the key of its parent and its own",
			m:    child(top()).Method("delete"),
			want: []string{"key", "part"},
		},
		{
			name: "a keyed read of the host has its key",
			m:    top().Method("get"),
			want: []string{"key"},
		},
		{name: "a list of the host has no key", m: top().Method("list")},
		{name: "a read of a child under the collection has no key", m: underLog().Method("get")},
		{
			name: "a method of no behavior has its own key only",
			m:    behavior.Read("get", get).Key("key"),
			want: []string{"key"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.want == nil {
				s.Empty(tc.m.PathKeys())

				return
			}
			s.Equal(tc.want, tc.m.PathKeys())
		})
	}
}

func (s *BehaviorPublicTestSuite) TestInPath() {
	tests := []struct {
		name string
		m    *behavior.Method
		want bool
	}{
		{name: "a key of the method is in its path", m: child(top()).Method("delete"), want: true},
		{name: "a key that the method does not have is not", m: child(top()).Method("list")},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.m.InPath("part"))
		})
	}
}

func (s *BehaviorPublicTestSuite) TestParentKey() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want string
	}{
		{name: "a child has the key of its parent", b: child(top()), want: "key"},
		{name: "a behavior of the host has no parent key", b: top()},
		{name: "a parent with no keyed method gives no key", b: child(underLog())},
		{name: "a child under the collection has no parent key", b: underLog()},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.b.ParentKey())
		})
	}
}

func (s *BehaviorPublicTestSuite) TestExplain() {
	tests := []struct {
		name string
		long string
	}{
		{name: "the explanation is the long text of the method", long: "Reads the value."},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.long, behavior.Read("get", get).Explain(tc.long).Long)
		})
	}
}

func (s *BehaviorPublicTestSuite) TestCommand() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want string
	}{
		{name: "when at the top level", b: top(), want: "osapi client node sysctl get"},
		{
			name: "when under the collection of a parent",
			b:    underLog(),
			want: "osapi client node log source get",
		},
	}
	s.Equal("osapi client node sysctl part list", child(top()).Command(child(top()).Method("list")))

	for _, tc := range tests {
		s.Run(tc.name, func() {
			assert.Equal(s.T(), tc.want, tc.b.Command(tc.b.Method("get")))
		})
	}
}

func (s *BehaviorPublicTestSuite) TestHTTPMethod() {
	tests := []struct {
		name   string
		method string
		want   string
	}{
		{name: "when a read", method: "get", want: "GET"},
		{name: "when a create", method: "create", want: "POST"},
		{name: "when an update", method: "update", want: "PUT"},
		{name: "when a delete", method: "delete", want: "DELETE"},
		{name: "when any other write", method: "apply", want: "POST"},
		{name: "when an action", method: "restart", want: "POST"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			assert.Equal(s.T(), tc.want, top().Method(tc.method).HTTPMethod())
		})
	}
}

func (s *BehaviorPublicTestSuite) TestAction() {
	tests := []struct {
		name       string
		m          *behavior.Method
		wantAction bool
		wantVerb   types.Verb
		wantAlways bool
	}{
		{
			name:       "an action is a write: <group>:write and a modify job",
			m:          behavior.Action("restart", set),
			wantAction: true,
			wantVerb:   types.VerbWrite,
		},
		{
			name:     "a write is not an action",
			m:        behavior.Write("update", set),
			wantVerb: types.VerbWrite,
		},
		{
			name:       "an action that always changes says so",
			m:          behavior.Action("restart", set).Always(),
			wantAction: true,
			wantVerb:   types.VerbWrite,
			wantAlways: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.wantAction, tc.m.Action)
			s.Equal(tc.wantVerb, tc.m.Verb)
			s.Equal(tc.wantAlways, tc.m.AlwaysChanges)
		})
	}
}

func (s *BehaviorPublicTestSuite) TestNotAFact() {
	tests := []struct {
		name string
		m    *behavior.Method
		want string
	}{
		{
			name: "a read that is not a fact says why",
			m:    behavior.Read("list", set).NotAFact("not a fact"),
			want: "not a fact",
		},
		{name: "a read goes through gohai unless it says why", m: behavior.Read("list", set)},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.m.NonFact)
		})
	}
}

func (s *BehaviorPublicTestSuite) TestKey() {
	tests := []struct {
		name string
		key  string
	}{
		{name: "the key is the key field of the method", key: "key"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.key, behavior.Read("get", get).Key(tc.key).KeyField)
		})
	}
}

func (s *BehaviorPublicTestSuite) TestDescribe() {
	tests := []struct {
		name string
		doc  string
	}{
		{name: "the description is the doc of the method", doc: "Get one"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.doc, behavior.Read("get", get).Describe(tc.doc).Doc)
		})
	}
}

func (s *BehaviorPublicTestSuite) TestAdminOnly() {
	tests := []struct {
		name string
		m    *behavior.Method
		want bool
	}{
		{name: "a write is not admin only", m: behavior.Write("update", set)},
		{
			name: "a write marked admin only is",
			m:    behavior.Write("update", set).AdminOnly(),
			want: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.m.Admin)
		})
	}
}

func (s *BehaviorPublicTestSuite) TestAdminRole() {
	tests := []struct {
		name      string
		m         *behavior.Method
		want      types.Verb
		wantAdmin bool
	}{
		{name: "when a read", m: behavior.Read("get", get), want: types.VerbRead},
		{name: "when a write", m: behavior.Write("update", set), want: types.VerbWrite},
		{name: "when an action", m: behavior.Action("exec", set), want: types.VerbExecute},
		{
			name: "when an admin-only action", m: behavior.Action("exec", set).AdminOnly(),
			want: types.VerbExecute, wantAdmin: true,
		},
		{
			name: "when a shell action, only the admin role gets its verb",
			m:    behavior.Action("shell", set).Shell(), want: types.VerbShell, wantAdmin: true,
		},
		{
			name: "when an exec action, only the admin role gets its verb",
			m:    behavior.Action("exec", set).PermitAs(types.VerbExec),
			want: types.VerbExec, wantAdmin: true,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.m.PermissionVerb())
			s.Equal(tc.wantAdmin, tc.m.AdminRole())
		})
	}
}

func (s *BehaviorPublicTestSuite) TestProviderType() {
	tests := []struct {
		name string
		m    *behavior.Method
		want string
	}{
		{
			name: "the provider type is the first argument of the function",
			m:    behavior.Read("get", get),
			want: "testProvider",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.m.ProviderType().Name())
		})
	}
}

func (s *BehaviorPublicTestSuite) TestRead() {
	tests := []struct {
		name    string
		wantIn  string
		wantOut string
	}{
		{name: "a read takes the types of its function", wantIn: "getIn", wantOut: "entry"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := behavior.Read("get", get)
			s.Equal(types.VerbRead, m.Verb)
			s.Equal(tc.wantIn, m.In.Name())
			s.Equal(tc.wantOut, m.Out.Name())
		})
	}
}

func (s *BehaviorPublicTestSuite) TestWrite() {
	tests := []struct {
		name    string
		wantOut string
	}{
		{name: "a write takes the result type of its function", wantOut: "result"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := behavior.Write("create", set)
			s.Equal(types.VerbWrite, m.Verb)
			s.Equal(tc.wantOut, m.Out.Name())
		})
	}
}

func (s *BehaviorPublicTestSuite) TestInvoke() {
	m := behavior.Read("get", get)

	tests := []struct {
		name     string
		provider any
		input    []byte
		want     any
		wantErr  string
	}{
		{
			name:     "when the input decodes it calls the method",
			provider: testProvider{prefix: "v-"},
			input:    []byte(`{"key":"a"}`),
			want:     entry{Key: "a", Value: "v-a"},
		},
		{
			name:     "when the input is empty the zero input is used",
			provider: testProvider{prefix: "v-"},
			want:     entry{Value: "v-"},
		},
		{
			name:     "when the provider is the wrong type",
			provider: "not a provider",
			input:    []byte(`{"key":"a"}`),
			wantErr:  "provider is string",
		},
		{
			name:     "when the input does not decode",
			provider: testProvider{},
			input:    []byte(`{`),
			wantErr:  "decode input",
		},
		{
			name:     "when the method fails",
			provider: testProvider{},
			input:    []byte(`{"key":"boom"}`),
			wantErr:  "boom",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := m.Invoke(context.Background(), tc.provider, tc.input)
			if tc.wantErr != "" {
				s.Require().Error(err)
				assert.Contains(s.T(), err.Error(), tc.wantErr)

				return
			}
			s.Require().NoError(err)
			assert.Equal(s.T(), tc.want, got)
		})
	}
}

func TestBehaviorPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BehaviorPublicTestSuite))
}

// counting is a provider that records how many calls run at once, and the
// most that ever did. Each call takes long enough for the others to start.
type counting struct {
	active *atomic.Int32
	peak   *atomic.Int32
}

func (c counting) enter() {
	n := c.active.Add(1)
	for {
		p := c.peak.Load()
		if n <= p || c.peak.CompareAndSwap(p, n) {
			break
		}
	}
	time.Sleep(50 * time.Millisecond)
	c.active.Add(-1)
}

func countingRead(
	_ context.Context,
	c counting,
	in getIn,
) (entry, error) {
	c.enter()

	return entry{Key: in.Key}, nil
}

func countingWrite(
	_ context.Context,
	c counting,
	in getIn,
) (result, error) {
	c.enter()

	return result{Key: in.Key, Changed: true}, nil
}

// TestWrites: jobs that write one behavior run one at a time, as the agent
// runs several jobs at once; reads of it run together.
func (s *BehaviorPublicTestSuite) TestWrites() {
	b := behavior.Define("locktest", "A behavior whose calls count",
		behavior.Node,
		behavior.Read("get", countingRead).Key("key"),
		behavior.Write("update", countingWrite).Key("key"),
	)
	input, err := json.Marshal(getIn{Key: "k"})
	s.Require().NoError(err)

	for _, tc := range []struct {
		method string
		want   func(peak int32)
	}{
		{method: "update", want: func(peak int32) { s.Equal(int32(1), peak) }},
		{method: "get", want: func(peak int32) { s.Greater(peak, int32(1)) }},
	} {
		s.Run(tc.method, func() {
			c := counting{active: &atomic.Int32{}, peak: &atomic.Int32{}}
			var wg sync.WaitGroup
			for range 4 {
				wg.Go(func() {
					_, err := b.Method(tc.method).Invoke(context.Background(), c, input)
					s.NoError(err)
				})
			}
			wg.Wait()
			tc.want(c.peak.Load())
		})
	}
}
