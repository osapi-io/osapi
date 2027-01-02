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

package endpoint_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/apicontract"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// letter is a name of a test, a closed set for the enum rule.
type letter string

func (letter) Values() []letter { return []letter{"a", "b"} }

func (v letter) Valid() bool { return v == "a" || v == "b" }

type EndpointPublicTestSuite struct {
	suite.Suite
}

var errMissing = errors.New("missing")

type noInput struct{}

type hostKey struct {
	Hostname string `json:"hostname" in:"path" param:"Hostname" validate:"required,min=1"`
	Key      string `json:"key"      in:"path" param:"NodeKey"  validate:"required,min=1"`
}

type hostOnly struct {
	Hostname string `json:"hostname" in:"path" param:"Hostname" validate:"required,min=1"`
}

type limited struct {
	Name string `json:"name" in:"query" validate:"omitempty,max=3"`
}

type unknownRule struct {
	Skip string `json:"skip" in:"query" validate:"nosuchrule"`
}

type boundsInput struct {
	Paths []string `json:"paths" validate:"required,min=1,max=3"`
	Dir   string   `json:"dir"   validate:"omitempty,startswith=/etc"`
	Port  string   `json:"port"  validate:"omitempty,port_mapping"    doc:"A port"`
}

type badBound struct {
	Count int `json:"count" validate:"min=x"`
}

type keyInput struct {
	Hostname string `json:"hostname"        in:"path"  validate:"required,min=1,max=255" doc:"The host."`
	Force    bool   `json:"force"           in:"query" validate:"required"`
	Limit    int    `json:"limit,omitempty" in:"query" validate:"omitempty,min=1"`
	Hidden   string `json:"-"`
}

type bodyInput struct {
	Name  letter   `json:"name"  validate:"required,enum"`
	Count uint     `json:"count"`
	Ratio float32  `json:"ratio"`
	Tags  []string `json:"tags"`
}

type optionalBody struct {
	Note string `json:"note"`
}

type Request struct {
	Reason string `json:"reason"`
}

type formInput struct {
	Name string `json:"name" in:"form" validate:"required"`
	File []byte `json:"file" in:"form" validate:"required"`
}

type bytesInput struct {
	Data []byte `json:"data"`
}

type streamInput struct {
	Name   string    `json:"name"   in:"path"`
	Sha256 string    `json:"sha256" in:"query"`
	File   io.Reader `json:"file"   in:"body"  validate:"required"`
}

type streamNoDigestInput struct {
	File io.Reader `json:"file" in:"body" validate:"required"`
}

type readerInJSONInput struct {
	File io.Reader `json:"file" validate:"required"`
}

type namedBodyInput struct {
	Body Request `in:"body" validate:"required"`
}

type optionalNamedBodyInput struct {
	Body Request `in:"body"`
}

type Node struct {
	Name     string            `json:"name"`
	Seen     time.Time         `json:"seen,omitzero"`
	Labels   map[string]string `json:"labels,omitempty"`
	Facts    map[string]any    `json:"facts,omitempty"`
	Any      any               `json:"any,omitempty"`
	Parent   *Node             `json:"parent,omitempty"`
	Children []Node            `json:"children,omitempty"`
	Pair     [2]bool           `json:"pair,omitempty"`
	Done     *bool             `json:"done"`
	Ready    bool              `json:"ready,omitempty"`
	Inline   struct {
		Value int `json:"value"`
	} `json:"inline"`
	NoTag string
}

type badOut struct {
	C chan int `json:"c"`
}

type BadNamed struct {
	C chan int `json:"c"`
}

// EndpointNode repeats its package, endpoint, as agent.AgentInfo did.
type EndpointNode struct {
	Name string `json:"name"`
}

// omittedOut has a list of omittedItem, whose pointers with omitempty or
// omitzero lose a false or a 0 in the SDK. Done has neither, so it is
// nullable, and Level is a named type, a $ref.
type omittedOut struct {
	Items []omittedItem `json:"items"`
}

type omittedItem struct {
	Days  *int   `json:"days,omitempty"`
	Ready *bool  `json:"ready,omitzero"`
	Done  *bool  `json:"done"`
	Level *level `json:"level,omitempty"`
}

type level string

// tagged has the schema name of Twin, with a title for the CLI beside it.
type tagged struct {
	_ struct{} `title:"Tagged" schema:"Twin"`
	A string   `                             json:"a"`
}

// Twin is a second type with the schema name Twin.
type Twin struct {
	B string `json:"b"`
}

type twinOut struct {
	One tagged `json:"one"`
	Two Twin   `json:"two"`
}

type deps struct{}

func handleNode(
	_ context.Context,
	_ deps,
	_ noInput,
) (Node, error) {
	return Node{}, nil
}

type underIn struct {
	Vault string `json:"vault" in:"path" validate:"required"`
	Key   string `json:"key"   in:"path" validate:"required"`
}

type vaultIn struct {
	Vault string `json:"vault" in:"path" validate:"required"`
}

type pageIn struct {
	After string `json:"after" in:"query" validate:"omitempty"`
	Limit int    `json:"limit" in:"query" validate:"omitempty"`
}

type pageOut struct {
	Next string `json:"next"`
}

type secretKeyIn struct {
	Vault string       `json:"vault" in:"path" validate:"required"`
	Token secret.Value `json:"token" in:"path" validate:"required"`
}

type twoKeys struct {
	A string `json:"a" in:"path"`
	B string `json:"b" in:"path"`
}

type badMap struct {
	M map[string]chan int `json:"m"`
}

type badSlice struct {
	S []chan int `json:"s"`
}

type badQuery struct {
	C chan int `json:"c" in:"query"`
}

type badBody struct {
	C chan int `json:"c"`
}

type badNamedBody struct {
	Body BadNamed `in:"body"`
}

// contract is the contract lines of g's spec.
func (s *EndpointPublicTestSuite) contract(
	g *endpoint.Group,
) []string {
	doc, err := endpoint.OpenAPI(g)
	s.Require().NoError(err)
	raw, err := json.Marshal(doc)
	s.Require().NoError(err)
	var m map[string]any
	s.Require().NoError(json.Unmarshal(raw, &m))

	return apicontract.Lines(m)
}

// TestUsesAndHandle checks the deps and the handler of a group's methods.
//
//testshape:allow method one definition sets the deps and the handler, and each accessor reads one part of it
func (s *EndpointPublicTestSuite) TestUsesAndHandle() {
	m := endpoint.Get[noInput, Node]("list").Handle(handleNode)
	g := endpoint.Define("node", "The nodes", endpoint.Uses[deps](), m)

	s.Equal("endpoint_test.deps", g.Deps.String())
	s.NotNil(m.Handler())
	s.Nil(endpoint.Get[noInput, Node]("get").Handler())
	s.Same(m, g.Method("list"))
	s.Nil(g.Method("none"))

	e := endpoint.NotFound(errMissing, "gone")
	created := endpoint.Post[noInput, Node]("create").Status(http.StatusCreated).Errors(e)
	s.Equal(http.StatusCreated, created.SuccessStatus())
	s.Equal(http.StatusOK, m.SuccessStatus())
	s.Equal([]endpoint.Error{e}, created.Mapped())
}

func (s *EndpointPublicTestSuite) TestDeclared() {
	g := endpoint.Define("node", "Nodes",
		endpoint.Get[noInput, Node]("list"),
		endpoint.Post[keyInput, Node]("drain").AdminOnly(),
		endpoint.Get[noInput, Node]("trace").Permission("trace:read"),
		endpoint.Get[noInput, struct{}]("ping").Public(),
	)

	s.Equal([]endpoint.Declared{
		{Permission: "node:read", Where: "node list"},
		{Permission: "node:write", AdminOnly: true, Where: "node drain"},
		{Permission: "trace:read", Named: true, Where: "node trace"},
	}, g.Declared(), "a public method needs no permission")
}

// TestCommandHelp checks the help of a method's command.
//
//testshape:allow method one definition sets the help, and each accessor reads one part of it
func (s *EndpointPublicTestSuite) TestCommandHelp() {
	plain := endpoint.Get[noInput, Node]("get").Describe("Get a node").Explain("API words.")
	s.Equal("Get a node", plain.CommandShort())
	s.Equal("API words.", plain.CommandLong())
	s.Empty(plain.Examples())

	cli := endpoint.Get[noInput, Node]("list").
		Describe("List nodes").
		Command("List the nodes", "Shell words.").
		Example("").
		Example("--all")
	s.Equal("List the nodes", cli.CommandShort())
	s.Equal("Shell words.", cli.CommandLong())
	s.Equal([]endpoint.CommandExample{{Flags: ""}, {Flags: "--all"}}, cli.Examples())
	s.Empty(cli.PageNotes())
	s.Empty(cli.PageResult())

	paged := endpoint.Get[noInput, Node]("get").Notes("More in --json.").Result("Fails twice.")
	s.Equal("More in --json.", paged.PageNotes())
	s.Equal("Fails twice.", paged.PageResult())
}

func (s *EndpointPublicTestSuite) TestInternal() {
	m := endpoint.Get[noInput, Node]("get").Sub("trace")
	s.Empty(m.Saying())
	s.Equal("draining", endpoint.Post[noInput, struct{}]("drain").Says("draining").Saying())
	s.Equal(reflect.TypeFor[Node](), m.Output())
	s.Equal("trace", m.SubPath())
	s.Equal("vault",
		endpoint.Get[noInput, Node]("vaults").CommandSub("vault").Use("list").SubPath(),
		"the command's word, which the path does not have")
	s.Equal("get", m.CommandName())
	s.Equal("list", endpoint.Get[noInput, Node]("pending").Use("list").CommandName())

	probe := endpoint.Get[noInput, Node](
		"ready",
	).Answers(http.StatusServiceUnavailable, "Not ready.")
	s.Equal([]endpoint.Answered{{Code: http.StatusServiceUnavailable, Doc: "Not ready."}},
		probe.Answering())
	s.EqualError(endpoint.Answer(http.StatusServiceUnavailable), "Service Unavailable")

	cause := errors.New("dial tcp 192.0.2.9:16686: refused")
	err := endpoint.Internal("failed to read the trace", cause)
	s.EqualError(err, "failed to read the trace")
	s.ErrorIs(err, cause)
}

func (s *EndpointPublicTestSuite) TestErrorf() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "it is the message, and it wraps the error",
			validateFunc: func() {
				err := endpoint.Errorf(errMissing, "no node named %q", "web-01")

				s.EqualError(err, `no node named "web-01"`)
				s.ErrorIs(err, errMissing)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *EndpointPublicTestSuite) TestDefine() {
	g := endpoint.Define("node", "The nodes")
	s.Equal("node", g.Title)
	s.Equal("node", g.Tag)

	g = endpoint.Define("node", "The nodes",
		endpoint.Title("Node API"),
		endpoint.Tag("node_operations", "Node", "Operations on nodes."),
		endpoint.Get[noInput, Node]("list"),
	)
	s.Equal("Node API", g.Title)
	s.Equal([]string{"node_operations", "Node", "Operations on nodes."},
		[]string{g.Tag, g.TagDisplay, g.TagDoc})
	s.Len(g.Methods, 1)
}

// TestPath checks the path of each route, with the permission and the
// operation ID that the same definition gives it.
func (s *EndpointPublicTestSuite) TestPath() {
	tests := []struct {
		name   string
		group  string
		method *endpoint.Method
		path   string
		perm   string
		id     string
	}{
		{
			name:   "when the group is an extension's vendor.name, the path and the permission keep the dot",
			group:  "acme.node",
			method: endpoint.Get[noInput, Node]("list"),
			path:   "/api/acme.node",
			perm:   "acme.node:read",
			id:     "GetAcmeNodeList",
		},
		{
			name:   "when a GET has no key",
			method: endpoint.Get[noInput, Node]("list"),
			path:   "/api/node",
			perm:   "node:read",
			id:     "GetNodeList",
		},
		{
			name:   "when a GET has a sub-path and a key",
			method: endpoint.Get[keyInput, Node]("get").Sub("trace"),
			path:   "/api/node/trace/{hostname}",
			perm:   "node:read",
			id:     "GetNodeTraceGet",
		},
		{
			name: "when a POST has an action, an ID and a permission",
			method: endpoint.Post[keyInput, Node](
				"drain",
			).Action("drain").
				ID("drainNode").
				Permission("agent:write"),
			path: "/api/node/{hostname}/drain",
			perm: "agent:write",
			id:   "drainNode",
		},
		{
			name:   "when a GET has a key of two fields, in the order Key names",
			method: endpoint.Get[twoKeys, Node]("get").Key("b", "a"),
			path:   "/api/node/{b}/{a}",
			perm:   "node:read",
			id:     "GetNodeGet",
		},
		{
			name:   "when a list names only the field that holds the keys",
			method: endpoint.Get[keyInput, Node]("list").Key("hostname"),
			path:   "/api/node/{hostname}",
			perm:   "node:read",
			id:     "GetNodeList",
		},
		{
			name:   "when a PUT has the default permission",
			method: endpoint.Put[keyInput, Node]("update"),
			path:   "/api/node/{hostname}",
			perm:   "node:write",
			id:     "PutNodeUpdate",
		},
		{
			name:   "when a DELETE is public",
			method: endpoint.Delete[keyInput, Node]("remove").Public(),
			path:   "/api/node/{hostname}",
			perm:   "",
			id:     "DeleteNodeRemove",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			name := tc.group
			if name == "" {
				name = "node"
			}
			g := endpoint.Define(name, "The nodes", tc.method)

			s.Equal(tc.path, g.Path(tc.method))
			s.Equal(tc.perm, string(g.Permission(tc.method)))
			s.Equal(tc.id, tc.method.OperationID(g))
		})
	}
}

func (s *EndpointPublicTestSuite) TestRegistry() {
	const pkg = "github.com/osapi-io/osapi/internal/controller/endpoint_test"
	g := endpoint.Register(endpoint.Define("zzregistry", "A test group"))
	// A second run of the test, such as go test -count=2, registers them again.
	defer endpoint.Unregister("zzregistry")
	defer endpoint.Unregister("zzaregistry")

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the group is registered, the lookup and the list have it",
			validateFunc: func() {
				s.Same(g, endpoint.Lookup("zzregistry"))
				s.Contains(endpoint.All(), g)
			},
		},
		{
			name: "when the group is not registered, the lookup is nil",
			validateFunc: func() {
				s.Nil(endpoint.Lookup("zznone"))
			},
		},
		{
			name: "when a package registers the group, it is that package, and no other name has one",
			validateFunc: func() {
				s.Equal(pkg, endpoint.RegisteredBy("zzregistry"))
				s.Empty(endpoint.RegisteredBy("zznone"))
			},
		},
		{
			name: "when a group is registered twice, it is a wiring error, and the first stays",
			validateFunc: func() {
				s.Require().NoError(wiring.Take())
				endpoint.Register(endpoint.Define("zzregistry", "Again"))
				s.EqualError(
					wiring.Take(),
					`endpoint group "zzregistry" is registered by `+pkg+" and again by "+pkg+
						": rename one of them",
				)
				s.Same(g, endpoint.Lookup("zzregistry"), "the first group stays")
			},
		},
		{
			name: "when a test removes its group, a second run registers it again",
			validateFunc: func() {
				gone := endpoint.Define("zzgone", "A group that goes")
				endpoint.Register(gone)
				endpoint.Unregister("zzgone")
				s.Nil(endpoint.Lookup("zzgone"))
				endpoint.Register(gone)
				s.Same(gone, endpoint.Lookup("zzgone"))
				endpoint.Unregister("zzgone")
				s.NoError(wiring.Take())
			},
		},
		{
			name: "the list is in the order of the names",
			validateFunc: func() {
				endpoint.Register(endpoint.Define("zzaregistry", "Sorts first"))
				all := endpoint.All()
				for i := 1; i < len(all); i++ {
					s.Less(all[i-1].Name, all[i].Name)
				}
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *EndpointPublicTestSuite) TestOpenAPI() {
	tests := []struct {
		name    string
		methods []endpoint.Option
		want    []string
	}{
		{
			name: "when a method has a key, a query, errors and a status",
			methods: []endpoint.Option{
				endpoint.Post[keyInput, Node]("drain").
					Action("drain").
					Describe("Drain a node").
					Explain("A drained node takes no new jobs.").
					Returns("Drained.").
					Status(http.StatusCreated).
					Errors(
						endpoint.NotFound(errMissing, "No such node."),
						endpoint.Conflict(errMissing, "Already drained."),
						endpoint.Unavailable(errMissing, "Not ready."),
						endpoint.Invalid(errMissing, "Nothing to drain."),
						endpoint.Forbidden(errMissing, "Not this one."),
					),
			},
			want: []string{
				"op POST /api/node/{hostname}/drain id=PostNodeDrain tags=[node] " +
					"auth=BearerAuth:node:write " +
					"params=[path:hostname!:string query:force!:boolean query:limit:integer] body= " +
					"responses=[201=application/json:Node 400=application/json:ErrorResponse " +
					"401=application/json:ErrorResponse 403=application/json:ErrorResponse " +
					"404=application/json:ErrorResponse 409=application/json:ErrorResponse " +
					"500=application/json:ErrorResponse 503=application/json:ErrorResponse]",
			},
		},
		{
			name: "when the input is not a struct, it has no parameters",
			methods: []endpoint.Option{
				endpoint.Get[string, Node]("raw"),
			},
			want: []string{
				"op GET /api/node id=GetNodeRaw tags=[node] auth=BearerAuth:node:read params=[] body= " +
					"responses=[200=application/json:Node 401=application/json:ErrorResponse " +
					"403=application/json:ErrorResponse 500=application/json:ErrorResponse]",
			},
		},
		{
			name: "when a public method has no input and answers 204",
			methods: []endpoint.Option{
				endpoint.Get[noInput, struct{}]("ping").Public().Status(http.StatusNoContent),
				endpoint.Get[noInput, Node]("ready").Sub("ready").Public().
					Answers(http.StatusServiceUnavailable, "Not ready."),
			},
			want: []string{
				"op GET /api/node/ready id=GetNodeReadyReady tags=[node] auth=public params=[] body= " +
					"responses=[200=application/json:Node 500=application/json:ErrorResponse " +
					"503=application/json:Node]",
				"op GET /api/node id=GetNodePing tags=[node] auth=public params=[] body= " +
					"responses=[204=- 500=application/json:ErrorResponse]",
			},
		},
		{
			name: "when the body is the input's other fields",
			methods: []endpoint.Option{
				endpoint.Post[bodyInput, struct {
					OK bool `json:"ok"`
				}]("create"),
				endpoint.Put[optionalBody, struct{}]("note").Sub("note"),
			},
			want: []string{
				"op POST /api/node id=PostNodeCreate tags=[node] auth=BearerAuth:node:write params=[] " +
					"body=application/json:{count:integer,name!:letter,ratio:number,tags:[string]}! " +
					"responses=[200=application/json:{ok!:boolean} 400=application/json:ErrorResponse " +
					"401=application/json:ErrorResponse 403=application/json:ErrorResponse " +
					"500=application/json:ErrorResponse]",
				"op PUT /api/node/note id=PutNodeNoteNote tags=[node] auth=BearerAuth:node:write params=[] " +
					"body=application/json:{note:string} " +
					"responses=[200=application/json:{} 400=application/json:ErrorResponse " +
					"401=application/json:ErrorResponse 403=application/json:ErrorResponse " +
					"500=application/json:ErrorResponse]",
			},
		},
		{
			name: "when the body is a form, a []byte is the file",
			methods: []endpoint.Option{
				endpoint.Post[formInput, Node]("upload").Sub("upload"),
				endpoint.Post[bytesInput, Node]("raw").Sub("raw"),
			},
			want: []string{
				"op POST /api/node/upload id=PostNodeUploadUpload tags=[node] auth=BearerAuth:node:write " +
					"params=[] body=multipart/form-data:{file!:string/binary,name!:string}! " +
					"responses=[200=application/json:Node 400=application/json:ErrorResponse " +
					"401=application/json:ErrorResponse 403=application/json:ErrorResponse " +
					"500=application/json:ErrorResponse]",
				"op POST /api/node/raw id=PostNodeRawRaw tags=[node] auth=BearerAuth:node:write " +
					"params=[] body=application/json:{data:string/byte} " +
					"responses=[200=application/json:Node 400=application/json:ErrorResponse " +
					"401=application/json:ErrorResponse 403=application/json:ErrorResponse " +
					"500=application/json:ErrorResponse]",
			},
		},
		{
			name: "when the body is an io.Reader, it is a stream of bytes",
			methods: []endpoint.Option{
				endpoint.Post[streamInput, Node]("stream").Sub("stream"),
			},
			want: []string{
				"op POST /api/node/stream/{name} id=PostNodeStreamStream tags=[node] " +
					"auth=BearerAuth:node:write params=[path:name!:string query:sha256:string] " +
					"body=application/octet-stream:string/binary! " +
					"responses=[200=application/json:Node 400=application/json:ErrorResponse " +
					"401=application/json:ErrorResponse 403=application/json:ErrorResponse " +
					"500=application/json:ErrorResponse]",
			},
		},
		{
			name: "when the body is a named type",
			methods: []endpoint.Option{
				endpoint.Post[namedBodyInput, *Node]("retry"),
				endpoint.Post[optionalNamedBodyInput, *Node]("redo").Sub("redo"),
			},
			want: []string{
				"op POST /api/node id=PostNodeRetry tags=[node] auth=BearerAuth:node:write params=[] " +
					"body=application/json:Request! " +
					"responses=[200=application/json:Node 400=application/json:ErrorResponse " +
					"401=application/json:ErrorResponse 403=application/json:ErrorResponse " +
					"500=application/json:ErrorResponse]",
				"schema Request.reason! = string",
				"op POST /api/node/redo id=PostNodeRedoRedo tags=[node] auth=BearerAuth:node:write " +
					"params=[] body=application/json:Request " +
					"responses=[200=application/json:Node 400=application/json:ErrorResponse " +
					"401=application/json:ErrorResponse 403=application/json:ErrorResponse " +
					"500=application/json:ErrorResponse]",
			},
		},
		{
			// The nullable rule refuses such a pointer in an endpoint. Each
			// row field of a behavior is one.
			name:    "when an output has a pointer with omitempty, it is optional and not nullable",
			methods: []endpoint.Option{endpoint.Get[noInput, omittedOut]("list")},
			want: []string{
				"schema omittedItem.days = integer",
				"schema omittedItem.done! = boolean|null",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			opts := append([]endpoint.Option{endpoint.Tag("node", "Node", "Nodes.")}, tc.methods...)
			lines := s.contract(endpoint.Define("node", "The nodes", opts...))

			for _, w := range tc.want {
				s.Contains(lines, w)
			}
		})
	}

	errorsTests := []struct {
		name    string
		method  *endpoint.Method
		wantErr string
	}{
		{
			name:    "when the response has a type JSON cannot encode",
			method:  endpoint.Get[noInput, badOut]("get"),
			wantErr: "kind chan has no schema",
		},
		{
			name:    "when a parameter's validate rule has no schema",
			method:  endpoint.Get[unknownRule, Node]("get"),
			wantErr: `validate tag "nosuchrule" has no schema`,
		},
		{
			name:    "when a body field's bound is not a number",
			method:  endpoint.Post[badBound, Node]("make"),
			wantErr: "validate min=x: not a number",
		},
		{
			name:    "when a named type has a field JSON cannot encode",
			method:  endpoint.Get[noInput, BadNamed]("get"),
			wantErr: "BadNamed: C",
		},
		{
			name:    "when a map's values cannot be encoded",
			method:  endpoint.Get[noInput, badMap]("get"),
			wantErr: "kind chan has no schema",
		},
		{
			name:    "when a slice's items cannot be encoded",
			method:  endpoint.Get[noInput, badSlice]("get"),
			wantErr: "kind chan has no schema",
		},
		{
			name:    "when a query parameter cannot be encoded",
			method:  endpoint.Get[badQuery, Node]("get"),
			wantErr: "C: type chan int",
		},
		{
			name:    "when a body field cannot be encoded",
			method:  endpoint.Post[badBody, Node]("create"),
			wantErr: "C: type chan int",
		},
		{
			name:    "when a named body cannot be encoded",
			method:  endpoint.Post[badNamedBody, Node]("create"),
			wantErr: "BadNamed",
		},
	}

	for _, tc := range errorsTests {
		s.Run(tc.name, func() {
			_, err := endpoint.OpenAPI(endpoint.Define("node", "The nodes", tc.method))

			s.ErrorContains(err, tc.wantErr)
		})
	}

	lines := s.contract(endpoint.Define("node", "The nodes", endpoint.Get[noInput, Node]("get")))

	s.Subset(lines, []string{
		"schema Node.NoTag! = string",
		"schema Node.any = ",
		"schema Node.children = [Node]",
		"schema Node.done! = boolean|null",
		"schema Node.facts = map[any]",
		"schema Node.inline! = {value!:integer}",
		"schema Node.labels = map[string]",
		"schema Node.name! = string",
		"schema Node.pair = [boolean]",
		"schema Node.parent = Node",
		"schema Node.ready = boolean",
		"schema Node.seen = string/date-time",
	})

	s.Run("when a body has validate tags its schema has their limits", func() {
		doc, err := endpoint.OpenAPI(endpoint.Define("node", "The nodes",
			endpoint.Post[boundsInput, Node]("make")))
		s.Require().NoError(err)

		body := doc.Paths.Value("/api/node").Post.RequestBody.Value.
			Content.Get("application/json").Schema.Value
		paths := body.Properties["paths"].Value
		s.Equal(uint64(1), paths.MinItems)
		s.Equal(uint64(3), *paths.MaxItems)
		s.Equal(map[string]any{
			"x-oapi-codegen-extra-tags": map[string]string{"validate": "required,min=1,max=3"},
		}, paths.Extensions)
		s.Equal("^/etc", body.Properties["dir"].Value.Pattern)
		s.Equal("A port. Each port is from 1 to 65535.", body.Properties["port"].Value.Description)
	})

	s.Run("when a type has a doc and examples its schema has them", func() {
		g := endpoint.Define("node", "The nodes",
			endpoint.Doc[Sample]("A sample."),
			endpoint.Example[Sample]("name", `{"host":"web-01"}`),
			endpoint.Example[Sample]("nosuchfield", "x"),
			endpoint.Get[noInput, Sample]("get"),
		)
		doc, err := endpoint.OpenAPI(g)
		s.Require().NoError(err)

		sample := doc.Components.Schemas["Sample"].Value
		s.Equal("A sample.", sample.Description)
		s.Equal(int64(4), sample.Properties["count"].Value.Example)
		s.InEpsilon(0.32, sample.Properties["load"].Value.Example, 0.0001)
		s.Equal(true, sample.Properties["on"].Value.Example)
		s.Equal(`{"host":"web-01"}`, sample.Properties["name"].Value.Example)
		s.Equal("many", sample.Properties["bad"].Value.Example)
		s.Equal(map[string]any{"ok": float64(5)}, sample.Properties["counts"].Value.Example,
			"an object's example is an object, not a string")
		s.Equal([]any{"web"}, sample.Properties["tags"].Value.Example)
		s.Equal("not json", sample.Properties["odd"].Value.Example)
		s.Equal("x", sample.Properties["badf"].Value.Example)
		s.Equal("maybe", sample.Properties["badb"].Value.Example)
		s.Equal("^[0-9a-f]{32}$", sample.Properties["id"].Value.Pattern)
		s.Equal("double", sample.Properties["load"].Value.Format)
		s.Empty(sample.Properties["small"].Value.Format)
		s.Equal("uuid", sample.Properties["key"].Value.Format)
		s.Equal("int64", sample.Properties["took"].Value.Format)
		limit := sample.Properties["limit"].Value
		s.Empty(limit.Format)
		s.InDelta(1.0, *limit.Min, 0)
		s.InDelta(100.0, *limit.Max, 0)
		s.Equal(int64(20), limit.Default)
		s.InDelta(0.0, *sample.Properties["ratio"].Value.Min, 0)
	})
}

type Sample struct {
	Count int     `json:"count" example:"4"`
	Load  float64 `json:"load"  example:"0.32"`
	On    bool    `json:"on"    example:"true"`
	Name  string  `json:"name"  example:"web-01"`
	Bad   int     `json:"bad"   example:"many"`
	Badf  float64 `json:"badf"  example:"x"`
	Badb  bool    `json:"badb"  example:"maybe"`
	ID    string  `json:"id"                     pattern:"^[0-9a-f]{32}$"`
	Key   string  `json:"key"                                             validate:"uuid"`
	Took  int64   `json:"took"`
	Limit int     `json:"limit"                                           validate:"min=1,max=100" default:"20"`
	Ratio float64 `json:"ratio"                                           validate:"min=0"`
	Small float32 `json:"small"`
	// An object's and a list's examples are their JSON.
	Counts map[string]int `json:"counts" example:"{\"ok\":5}"`
	Tags   []string       `json:"tags"   example:"[\"web\"]"`
	Odd    map[string]int `json:"odd"    example:"not json"`
}

func (s *EndpointPublicTestSuite) TestReadBack() {
	m := endpoint.Post[noInput, Node]("make").
		Example("--name web-01").
		Check("client node get", "--name web-01", "name", "web-01").
		CheckFails("client node get", "--name web-02", "not found").
		NoCheck("a reason that is long enough to say why no read shows it")
	s.Equal([]command.ReadBack{
		{
			Command: "client node get", Flags: "--name web-01",
			Fields: []command.Field{{Path: "name", Want: "web-01"}},
		},
		{Command: "client node get", Flags: "--name web-02", Fails: "not found"},
	}, m.Examples()[0].Checks)
	s.Equal("a reason that is long enough to say why no read shows it", m.Unchecked())
}

// TestLocation gives a 201 the Location of what it created, and a 202 the
// Location of the job that it sent.
func (s *EndpointPublicTestSuite) TestLocation() {
	m := endpoint.Post[noInput, Node]("make").Status(http.StatusCreated).Location("name")
	s.Equal([]string{"name"}, m.LocationFields())
	sent := endpoint.Post[noInput, Node]("send").Sub("send").
		Answers(http.StatusAccepted, "Sent.").
		Answers(http.StatusServiceUnavailable, "Not ready.")

	doc, err := endpoint.OpenAPI(endpoint.Define("node", "The nodes", m, sent))
	s.Require().NoError(err)
	created := doc.Paths.Find("/api/node").Post.Responses.Value("201").Value
	s.Contains(created.Headers, "Location")
	responses := doc.Paths.Find("/api/node/send").Post.Responses
	s.Contains(responses.Value("202").Value.Headers, "Location")
	s.NotContains(responses.Value("503").Value.Headers, "Location")
}

// shade is a closed set: a named string type with Values and Valid.
type shade string

func (shade) Values() []shade { return []shade{"red", "blue"} }

func (c shade) Valid() bool { return c == "red" || c == "blue" }

// palette holds shades: in a field, in a list and in a map.
type palette struct {
	Main   shade            `json:"main"    doc:"The main shade."`
	Others []shade          `json:"others"  doc:"The other shades."`
	ByName map[string]shade `json:"by_name" doc:"The shades by name."`
}

// paint is an input with a shade, which the enum rule checks.
type paint struct {
	Shade shade `json:"shade" validate:"required,enum"`
}

// badPaint lists the values of a shade again, with oneof.
type badPaint struct {
	Shade shade `json:"shade" validate:"required,oneof=red blue"`
}

// TestEnum makes a closed set a schema of the components, once, with the
// values of its Values; the enum rule is its rule, and oneof is refused.
func (s *EndpointPublicTestSuite) TestEnum() {
	g := endpoint.Define("paint", "The paints",
		endpoint.Doc[shade]("A shade."),
		endpoint.Get[noInput, palette]("get"),
		endpoint.Post[paint, palette]("create"),
	)
	doc, err := endpoint.OpenAPI(g)
	s.Require().NoError(err)

	sh := doc.Components.Schemas["shade"].Value
	s.Equal("A shade.", sh.Description)
	s.Equal([]any{"red", "blue"}, sh.Enum)
	s.True(sh.Type.Is("string"))
	p := doc.Components.Schemas["palette"].Value
	s.Equal("#/components/schemas/shade", p.Properties["main"].Ref)
	s.Equal("#/components/schemas/shade", p.Properties["others"].Value.Items.Ref)
	s.Equal("#/components/schemas/shade",
		p.Properties["by_name"].Value.AdditionalProperties.Schema.Ref)

	_, err = endpoint.OpenAPI(endpoint.Define("paint", "The paints",
		endpoint.Post[badPaint, palette]("create")))
	s.ErrorContains(err, "the type has Values; use validate enum")

	// A closed set takes its description from its Doc when the group gives
	// none, so two groups that use it describe it the same way.
	docDoc, docErr := endpoint.OpenAPI(endpoint.Define("tint", "The tints",
		endpoint.Post[tinted, tinted]("create")))
	s.Require().NoError(docErr)

	s.Equal("A tint.", docDoc.Components.Schemas["tint"].Value.Description)
}

// tint is a closed set that describes itself, as a type of pkg/sdk/types
// does.
type tint string

func (tint) Values() []tint { return []tint{"warm", "cool"} }

func (t tint) Valid() bool { return t == "warm" || t == "cool" }

func (tint) Doc() string { return "A tint." }

// tinted holds a tint.
type tinted struct {
	Tint tint `json:"tint" validate:"required,enum"`
}

// grant is a set that an extension adds to, as the permissions are: a
// closed set with a Pattern.
type grant string

func (grant) Values() []grant { return []grant{"disk:read"} }

func (g grant) Valid() bool { return g == "disk:read" }

func (grant) Pattern() string { return `^[a-z]+\.[a-z]+:[a-z]+$` }

// granted holds a grant.
type granted struct {
	Grant grant `json:"grant" doc:"The grant."`
}

// TestOpenEnum makes a set that an extension adds to a schema that takes a
// value of its Values, or a value that matches its Pattern.
func (s *EndpointPublicTestSuite) TestOpenEnum() {
	doc, err := endpoint.OpenAPI(endpoint.Define("grants", "The grants",
		endpoint.Doc[grant]("A grant."),
		endpoint.Get[noInput, granted]("get"),
	))
	s.Require().NoError(err)
	g := doc.Components.Schemas["grant"].Value

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the schema is a string with its doc, and its Values are in the anyOf",
			validateFunc: func() {
				s.Equal("A grant.", g.Description)
				s.True(g.Type.Is("string"))
				s.Empty(g.Enum)
				s.Equal([]any{"disk:read"}, g.AnyOf[0].Value.Enum)
			},
		},
		{
			name: "when the value is one of its Values it passes",
			validateFunc: func() {
				s.NoError(g.VisitJSON("disk:read"))
			},
		},
		{
			name: "when the value is that of an extension it passes",
			validateFunc: func() {
				s.NoError(g.VisitJSON("acme.hello:read"))
			},
		},
		{
			name: "when the value is neither it fails",
			validateFunc: func() {
				s.Error(g.VisitJSON("helth:read"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestBodyValidateTags holds a body field to its whole validate tag: the
// items of an array, a pattern from startswith, and the tag in the extension.
// TestPrefix puts a group under a prefix whose {field} is a shared path
// parameter of each method, and keeps the method's own key after the name.
func (s *EndpointPublicTestSuite) TestPrefix() {
	g := endpoint.Define("sysctl", "Kernel parameters", endpoint.Prefix("/fleet/node/{hostname}/"),
		endpoint.Area(types.AreaConfig),
		endpoint.Get[hostOnly, Node]("list"),
		endpoint.Get[hostKey, Node]("get"),
	)

	s.Equal("fleet/node/{hostname}", g.Prefix)
	s.Equal(types.AreaConfig, g.Area)
	s.Equal("/api/fleet/node/{hostname}/sysctl", g.Path(g.Method("list")))
	s.Equal("/api/fleet/node/{hostname}/sysctl/{key}", g.Path(g.Method("get")))
	s.Empty(g.Method("list").KeyField(), "the prefix's field is not the key")
	s.Empty(g.Method("list").Keys())
	s.Equal("key", g.Method("get").KeyField())
	s.Equal([]string{"key"}, g.Method("get").Keys())
	two := endpoint.Get[underIn, Node]("get").Key("vault", "key")
	s.Equal([]string{"vault", "key"}, two.Keys())
	s.Equal("key", two.KeyField(), "the last field names what the method acts on")
	s.Empty(endpoint.Validate(g))

	doc, err := endpoint.OpenAPI(g)
	s.Require().NoError(err)
	s.Equal([]string{"Hostname", "NodeKey"}, func() []string {
		names := make([]string, 0, len(doc.Components.Parameters))
		for name := range doc.Components.Parameters {
			names = append(names, name)
		}
		slices.Sort(names)

		return names
	}())
	get := doc.Paths.Value("/api/fleet/node/{hostname}/sysctl/{key}").Get
	s.Equal("#/components/parameters/Hostname", get.Parameters[0].Ref)
	s.Equal("#/components/parameters/NodeKey", get.Parameters[1].Ref)
	s.Equal("config", get.Extensions[endpoint.AreaExtension], "the operation has its group's area")
	s.Equal("sysctl", doc.Tags[0].Extensions[endpoint.GroupExtension], "the tag names its group")

	missing := endpoint.Define(
		"sysctl",
		"Kernel parameters",
		endpoint.Prefix("next/node/{hostname}"),
		endpoint.Get[noInput, Node]("list"),
	)
	problems := endpoint.Validate(missing)
	msgs := make([]string, 0, len(problems))
	for _, p := range problems {
		msgs = append(msgs, p.Message)
	}
	s.Contains(msgs, "the prefix names {hostname}, and the input has no path field hostname.")
}

// TestCommandPath is the words of a group's command: the fixed segments of
// its prefix, then its name; and CommandNotes is its page's Notes.
func (s *EndpointPublicTestSuite) TestCommandPath() {
	g := endpoint.Define("sysctl", "Kernel parameters",
		endpoint.Prefix("next/node/{hostname}"),
		endpoint.CommandNotes("See the sysctl page."),
	)
	s.Equal([]string{"next", "node", "sysctl"}, g.CommandPath())
	s.Equal("See the sysctl page.", g.CommandNotes)
	s.Equal([]string{"job"}, endpoint.Define("job", "Jobs").CommandPath())

	m := endpoint.Get[noInput, Node]("list").Example("--all", "Every one", "of them").Example("")
	s.Equal([]endpoint.CommandExample{{Flags: "--all", Doc: "Every one of them"}, {}}, m.Examples())
}

// TestCommandLayer is the group and its methods as the command layer reads
// them.
//
//testshape:allow method one definition sets the group, and each accessor reads one part of it
func (s *EndpointPublicTestSuite) TestCommandLayer() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the group and its methods are as the definition sets them",
			validateFunc: func() {
				g := endpoint.Define("sysctl", "Kernel parameters",
					endpoint.Area(types.AreaConfig),
					endpoint.CommandNotes("See the sysctl page."),
					endpoint.CommandLong("Each parameter is a file under sysctl.d."),
					endpoint.SubDoc("files", "Read the files"),
					endpoint.SubDoc("keys", "Read the keys"),
					endpoint.Get[noInput, Node]("list"),
					endpoint.Put[noInput, Node]("set").Permission("sysctl:admin"),
				)
				s.Equal("sysctl", g.GroupName())
				s.Equal("Kernel parameters", g.GroupDoc())
				s.Equal(types.AreaConfig, g.GroupArea())
				s.Equal("See the sysctl page.", g.GroupNotes())
				s.Equal("Each parameter is a file under sysctl.d.", g.GroupLong())
				s.Equal("Read the files", g.SubDoc("files"))
				s.Equal("Read the keys", g.SubDoc("keys"))
				s.Empty(g.SubDoc("other"))

				methods := g.Commands()
				s.Require().Len(methods, 2)
				s.Equal("list", methods[0].MethodName())
				s.Equal(reflect.TypeFor[noInput](), methods[0].Input())
				s.Equal(types.Permission("sysctl:read"), g.CommandPermission(methods[0]))
				s.Equal(types.Permission("sysctl:admin"), g.CommandPermission(methods[1]))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestNoCommand is a method that a program calls: it has no command, and
// the spec marks it, so the SDK needs no example of it.
func (s *EndpointPublicTestSuite) TestNoCommand() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a method has no command, the commands skip it, and the spec marks it",
			validateFunc: func() {
				g := endpoint.Define("agent", "Agents",
					endpoint.Area(types.AreaFleet),
					endpoint.Get[noInput, Node]("list"),
					endpoint.Post[noInput, Node]("join").Sub("join").Public().NoCommand(),
				)

				methods := g.Commands()
				s.Require().Len(methods, 1, "join has no command")
				s.Equal("list", methods[0].MethodName())

				doc, err := endpoint.OpenAPI(g)
				s.Require().NoError(err)
				join := doc.Paths.Find("/api/agent/join").Post
				s.Require().NotNil(join)
				s.Equal(true, join.Extensions[endpoint.ProgramExtension])
				list := doc.Paths.Find("/api/agent").Get
				s.Require().NotNil(list)
				s.NotContains(list.Extensions, endpoint.ProgramExtension)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *EndpointPublicTestSuite) TestRefusals() {
	m := endpoint.Get[limited, Node]("get").Fails("a name over 3 characters", limited{Name: "abcd"})

	s.Equal([]endpoint.Refusal{
		{Doc: "a name over 3 characters", Input: limited{Name: "abcd"}},
	}, m.Refusals())
}

func (s *EndpointPublicTestSuite) TestParameterValidateTags() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "each parameter of the path has its validate tags",
			validateFunc: func() {
				doc, err := endpoint.OpenAPI(endpoint.Define("node", "The nodes",
					endpoint.Get[keyInput, Node]("get")))
				s.Require().NoError(err)

				params := doc.Paths.Value("/api/node/{hostname}").Get.Parameters
				s.Equal(map[string]any{
					"x-oapi-codegen-extra-tags": map[string]string{
						"validate": "required,min=1,max=255",
					},
				}, params[0].Value.Extensions)
				s.Equal(map[string]any{
					"x-oapi-codegen-extra-tags": map[string]string{"validate": "required"},
				}, params[1].Value.Extensions)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// sentEmptyIn has an optional body field with no json omitempty, a path
// field, which is not in the body, and an optional field that is omitted.
type sentEmptyIn struct {
	ID   string `json:"id"             in:"path" validate:"required"`
	Note string `json:"note"                     validate:"omitempty"`
	Kept string `json:"kept,omitempty"           validate:"omitempty"`
	Skip string `json:"-"                        validate:"omitempty"`
}

// sentEmptyBodyIn names its body with in:"body", whose field is sent empty.
type sentEmptyBodyIn struct {
	ID   string        `json:"id" in:"path" validate:"required"`
	Body sentEmptyBody `          in:"body" validate:"required"`
}

type sentEmptyBody struct {
	Reason string `json:"reason" validate:"omitempty"`
}

// sentEmptyQuery is a read's query, which a client leaves out when empty.
type sentEmptyQuery struct {
	Note string `json:"note" in:"query" validate:"omitempty"`
}

func (s *EndpointPublicTestSuite) TestValidate() {
	tests := []struct {
		name    string
		builtIn string
		group   *endpoint.Group
		want    []string
	}{
		{
			name:  "when the group is valid",
			group: endpoint.Define("node", "The nodes", endpoint.Get[noInput, Node]("list")),
		},
		{
			name: "when a group that Uses a type has handlers of the right shape",
			group: endpoint.Define("node", "The nodes",
				endpoint.Uses[deps](),
				endpoint.Get[noInput, Node]("list").Handle(handleNode),
			),
		},
		{
			name: "when handlers are missing, wrong or without Uses",
			group: endpoint.Define("node", "The nodes",
				endpoint.Uses[deps](),
				endpoint.SubDoc("one", "One node"),
				endpoint.Get[noInput, Node]("list"),
				endpoint.Get[noInput, Node]("get").Sub("one").Handle(func() {}),
			),
			want: []string{
				"the group Uses endpoint_test.deps, and the method has no handler.",
				"the handler is func(); it must be func(context.Context, endpoint_test.deps, endpoint_test.noInput) (endpoint_test.Node, error).",
			},
		},
		{
			name: "when an input field's in tag is not path, query, form or body",
			group: endpoint.Define("node", "The nodes",
				endpoint.Get[badInIn, Node]("list"),
			),
			want: []string{
				`input field q is tagged in:"qeury"; the values are path, query, form and body.`,
			},
		},
		{
			name: "when an io.Reader is the body, with its sha256 in the query, the stream rule passes",
			group: endpoint.Define("node", "The nodes",
				endpoint.Post[streamInput, Node]("stream").Sub("stream").Key("name").
					Fails("no file", streamInput{Name: "a"}),
			),
			// streamInput has no validate tags for its other fields.
			want: []string{
				"input field name has no validate tag.",
				"input field sha256 has no validate tag.",
			},
		},
		{
			name: "when an io.Reader is not the body, or the body has no sha256 in the query",
			group: endpoint.Define("node", "The nodes",
				endpoint.Post[streamNoDigestInput, Node]("bare").Sub("bare").
					Fails("no file", streamNoDigestInput{}),
				endpoint.Post[readerInJSONInput, Node]("json").Sub("json").
					Fails("no file", readerInJSONInput{}),
			),
			want: []string{
				`input field file is an io.Reader: tag it in:"body", with a string field sha256 ` +
					`tagged in:"query", the SHA-256 that the client hashes the stream into.`,
				`input field file is an io.Reader: tag it in:"body", with a string field sha256 ` +
					`tagged in:"query", the SHA-256 that the client hashes the stream into.`,
				"input field file holds a value of type any; a secret in it is sealed but never resolved.",
			},
		},
		{
			name: "when Key names each path field once and in order, it passes",
			group: endpoint.Define("node", "The nodes",
				endpoint.Get[underIn, Node]("get").Key("vault", "key"),
				endpoint.Get[vaultIn, Node]("list").Key("vault"),
			),
		},
		{
			name: "when Key breaks the key rule, it says how",
			group: endpoint.Define("node", "The nodes",
				endpoint.Get[underIn, Node]("get"),
				endpoint.Delete[underIn, Node]("delete").Key("vault", "nope"),
				endpoint.Put[underIn, Node]("update").Key("vault", "vault"),
				endpoint.Post[underIn, Node]("create").Key("key"),
				endpoint.Post[secretKeyIn, Node]("seal").Sub("seal").Key("vault", "token"),
			),
			want: []string{
				"the input has more than one path field besides the prefix; name each in order with .Key.",
				"Key names {nope}, and the input has no path field nope.",
				"path field key is not in Key or the prefix.",
				"Key names {vault} twice.",
				"path field key is not in Key or the prefix.",
				"path field vault is not in Key or the prefix.",
				"input field token is a secret in the path; a URL goes in logs.",
				"Key names {token}, which is a secret; a URL goes in logs.",
			},
		},
		{
			name: "when Pages names fields that are not the cursors",
			group: endpoint.Define("node", "The nodes",
				endpoint.Get[pageIn, pageOut]("list").Pages("after", "next"),
				endpoint.Get[pageIn, pageOut]("get").Sub("one").Pages("limit", "next"),
				endpoint.Get[pageIn, pageOut]("all").Sub("all").Pages("after", "nxt"),
				endpoint.SubDoc("one", "One node"),
				endpoint.SubDoc("all", "All nodes"),
			),
			want: []string{
				"Pages names limit and next, which are not a string query field of the input and a string field of the output.",
				"Pages names after and nxt, which are not a string query field of the input and a string field of the output.",
			},
		},
		{
			name: "when a secret is in the URL or on a span",
			group: endpoint.Define("node", "The nodes",
				endpoint.Get[secretInURLIn, Node]("get"),
			),
			want: []string{
				"input field id is a secret in the path; a URL goes in logs.",
				"input field token is a secret in the query; a URL goes in logs.",
				`input field token is a secret and tagged telemetry:"attr"; a secret is never recorded on a span.`,
			},
		},
		{
			name: "when an input field can hold a secret in a value of type any",
			group: endpoint.Define("node", "The nodes",
				endpoint.Post[anyIn, Node]("create"),
			),
			want: []string{
				"input field data holds a value of type any; a secret in it is sealed but never resolved.",
				"input field nested holds a value of type any; a secret in it is sealed but never resolved.",
			},
		},
		{
			name: "when an example names a flag that the command does not have",
			group: endpoint.Define("node", "The nodes",
				endpoint.SubDoc("one", "One node"),
				endpoint.Get[exampleIn, Node]("list").
					Example("--hostname web-01 --limit=5 -T _all --json").
					Example("--hostnme web-01"),
				endpoint.Post[exampleBodyIn, Node]("create").Sub("one").
					Example("--id a --reason why").
					Example("--resaon why"),
			),
			want: []string{
				`the example "--hostnme web-01" names --hostnme, which the command does not have.`,
				`the example "--resaon why" names --resaon, which the command does not have.`,
			},
		},
		{
			name: "when an error has a reason that types.Reason does not list",
			group: endpoint.Define("node", "The nodes",
				endpoint.Get[noInput, Node]("list").Errors(
					endpoint.Conflict(errors.New("x"), "A conflict").Because("not_manged"),
				),
			),
			want: []string{
				`an error of 409 has the reason "not_manged", which is not one of the values of types.Reason.`,
			},
		},
		{
			name: "when a type repeats its package",
			group: endpoint.Define("node", "The nodes",
				endpoint.Get[noInput, []EndpointNode]("list"),
			),
			want: []string{
				"type endpoint_test.EndpointNode repeats its package: name it Node, and give it " +
					"_ struct{} `schema:\"EndpointNode\"` to keep its schema name.",
			},
		},
		{
			name: "when an output has a pointer to a scalar with omitempty",
			group: endpoint.Define("node", "The nodes",
				endpoint.Get[noInput, omittedOut]("list"),
			),
			want: []string{
				"endpoint_test.omittedItem.Days is a *int with omitempty or omitzero: " +
					"the SDK cannot tell its false or 0 from not known.",
				"endpoint_test.omittedItem.Ready is a *bool with omitempty or omitzero: " +
					"the SDK cannot tell its false or 0 from not known.",
			},
		},
		{
			name: "when two types have one schema name",
			group: endpoint.Define("node", "The nodes",
				endpoint.Get[noInput, twinOut]("list"),
			),
			want: []string{
				"the spec does not build: node list: response: twinOut: Two: the schema Twin is " +
					"both endpoint_test.tagged and endpoint_test.Twin: give one of them a schema tag, " +
					"such as _ struct{} `schema:\"EndpointTwin\"`.",
			},
		},
		{
			name: "when Location or Example names a field that its type does not have",
			group: endpoint.Define("node", "The nodes",
				endpoint.Example[Node]("nmae", "web-01"),
				endpoint.Example[Node]("name", "web-01"),
				endpoint.Post[noInput, *Node]("create").Location("nmae"),
				endpoint.Post[noInput, Node]("update").Sub("one").Location("name"),
				endpoint.SubDoc("one", "One node"),
			),
			want: []string{
				"Example names nmae, which is not a json field of endpoint_test.Node.",
				"Location names nmae, which is not a json field of *endpoint_test.Node.",
			},
		},
		{
			name: "when Prints gives an example another type, or comes before any Example",
			group: endpoint.Define(
				"node",
				"The nodes",
				endpoint.Get[noInput, Node]("list").Prints(Node{}).Example("").Prints("web-01"),
				endpoint.Get[noInput, Node](
					"get",
				).Sub("one").
					Example("").
					Prints(Node{Name: "web-01"}).
					Example("--json"),
				endpoint.SubDoc("one", "One node"),
			),
			want: []string{
				"Prints comes before any Example; it gives the last Example its output.",
				`Prints gives the example "" a string, not a endpoint_test.Node.`,
			},
		},
		{
			name: "when Check or CheckFails comes before any Example",
			group: endpoint.Define(
				"node",
				"The nodes",
				endpoint.Get[noInput, Node]("list").
					Check("client node list", "", "name", "x").
					CheckFails("client node list", "", "not found").
					Example("").Prints(Node{}),
			),
			want: []string{"Check comes before any Example; it gives the last Example its read."},
		},
		{
			name: "when a method has a handler and the group Uses no type",
			group: endpoint.Define("node", "The nodes",
				endpoint.Get[noInput, Node]("list").Handle(handleNode),
			),
			want: []string{"the method has a handler, and the group Uses no type."},
		},
		{
			name: "when an optional body field is sent empty, in the input or in its body type",
			group: endpoint.Define("node", "The nodes",
				endpoint.SubDoc("one", "One node"),
				endpoint.Post[sentEmptyIn, Node]("create"),
				endpoint.Post[sentEmptyBodyIn, Node]("reject").Sub("one"),
				endpoint.Get[sentEmptyQuery, Node]("list"),
			),
			want: []string{
				"optional body field note is sent as its zero value when it is empty.",
				"optional body field reason is sent as its zero value when it is empty.",
			},
		},
		{
			name:  "when the group has a bad name and no methods",
			group: endpoint.Define("Node", "The nodes"),
			want: []string{
				`group name "Node" is not lowercase letters and digits, or <vendor>.<name> of two such words.`,
				"the group has no methods.",
			},
		},
		{
			name:  "when the group is an extension's vendor.name, it has no problem",
			group: endpoint.Define("acme.node", "The nodes", endpoint.Get[noInput, Node]("list")),
		},
		{
			name: "when the group has two dots, it is the name rule",
			group: endpoint.Define(
				"acme.node.list",
				"The nodes",
				endpoint.Get[noInput, Node]("list"),
			),
			want: []string{
				`group name "acme.node.list" is not lowercase letters and digits, or <vendor>.<name> of two such words.`,
			},
		},
		{
			name:    "when the vendor of the group is the name of a built-in group, it is the name rule",
			builtIn: "zzvendor",
			group: endpoint.Define(
				"zzvendor.node",
				"The nodes",
				endpoint.Get[noInput, Node]("list"),
			),
			want: []string{
				"the vendor zzvendor of zzvendor.node is the name of a built-in group.",
			},
		},
		{
			name:    "when the group's resource is the resource of another group, it is the resource rule",
			builtIn: "zzowner",
			group: endpoint.Define("node", "The nodes", endpoint.Resource("zzowner"),
				endpoint.Get[noInput, Node]("list")),
			want: []string{
				"the resource zzowner of the group's permissions is the resource of endpoint zzowner too.",
			},
		},
		{
			name: "when the resource of an extension's group has no vendor of the group, it is the resource rule",
			group: endpoint.Define("acme.node", "The nodes", endpoint.Resource("objectstore"),
				endpoint.Get[noInput, Node]("list")),
			want: []string{
				`resource "objectstore" is not lowercase letters and digits, or <vendor>.<name> with the vendor of the group.`,
			},
		},
		{
			name: "when the group's area is not one of area.All",
			group: endpoint.Define("node", "The nodes", endpoint.Area("kitchen"),
				endpoint.Get[noInput, Node]("list")),
			want: []string{
				`area "kitchen" is not one of services, software, config, node, logs, ` +
					`networking, security, containers, objectstore, secrets, command, hardware, audit, fleet.`,
			},
		},
		{
			name: "when a Sub segment makes a command with no SubDoc, it says so",
			group: endpoint.Define("node", "The nodes",
				endpoint.SubDoc("files", "Read the files"),
				endpoint.Get[noInput, Node]("get").Sub("trace"),
				endpoint.Get[noInput, Node]("list").Sub("files"),
				endpoint.Get[noInput, Node]("status").Sub("status"),
			),
			want: []string{`the Sub segment "trace" has no SubDoc.`},
		},
		{
			name: "when a CommandSub word has no SubDoc, or is not lowercase, it says so",
			group: endpoint.Define("node", "The nodes",
				endpoint.Get[noInput, Node]("vaults").CommandSub("vault").Use("list"),
				endpoint.Get[noInput, Node]("disks").Sub("disks").CommandSub("Disk").Use("list"),
			),
			want: []string{
				`the Sub segment "vault" has no SubDoc.`,
				`path segment "Disk" is not lowercase letters and digits.`,
				`the Sub segment "Disk" has no SubDoc.`,
			},
		},
		{
			name: "when methods break the rules",
			group: endpoint.Define("node", "The nodes",
				endpoint.Get[noInput, Node]("List"),
				endpoint.Get[noInput, Node]("list").ID("GetNodeList"),
				endpoint.Get[noInput, Node]("list").Sub("Bad"),
				endpoint.Post[noInput, Node]("act").Action("go"),
				endpoint.Get[twoKeys, Node]("two"),
				endpoint.Get[noInput, badOut]("bad").Sub("bad"),
				endpoint.Get[noInput, Node]("lower").Sub("lower").ID("getLower"),
				endpoint.Get[limited, Node]("short").Sub("short").Fails("not the input", "x"),
				endpoint.Get[limited, Node]("refused").Sub("refused").
					Fails("a name over 3 characters", limited{Name: "abcd"}),
			),
			want: []string{
				`method name "List" is not lowercase letters and digits.`,
				"operationId GetNodeList is also the ID of List.",
				"GET /api/node is also the route of List.",
				"two methods have the name list.",
				`path segment "Bad" is not lowercase letters and digits.`,
				`the Sub segment "Bad" has no SubDoc.`,
				"the method has an action but no key.",
				"the input has more than one path field besides the prefix; name each in order with .Key.",
				"input field a has no validate tag.",
				"input field b has no validate tag.",
				"operationId getLower starts with a small letter.",
				`the .Fails input "not the input" is string, not endpoint_test.limited.`,
				"no .Fails input breaks max=3 on Name.",
				"the spec does not build: node bad: response: badOut: C: type chan int: kind chan has no schema.",
			},
		},
	}

	seen := map[string]bool{}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.builtIn != "" {
				endpoint.Register(endpoint.Define(tc.builtIn, "A built-in group",
					endpoint.Get[noInput, Node]("list")))
				defer endpoint.Unregister(tc.builtIn)
			}
			// Each group but the one about its area has one, so the other
			// rules are what the case reads.
			if tc.group.Area == "" {
				tc.group.Area = types.AreaFleet
			}
			var got []string
			for _, p := range endpoint.Validate(tc.group) {
				got = append(got, p.Message)
				seen[p.Rule] = true
				s.Equal(endpoint.Checks.Fix(p.Rule), p.Fix, "every rule has a check")
				s.NotEmpty(p.Fix)
				s.Equal(p.Message+" Fix: "+p.Fix, p.String())
			}

			s.Equal(tc.want, got)
		})
	}

	// Each check is a rule that Validate applies, and each rule has a
	// check: the cases above trigger every one.
	checked := make([]string, 0, len(endpoint.Checks))
	for _, c := range endpoint.Checks {
		checked = append(checked, c.Rule)
		s.NotEmpty(c.Requires, c.Rule)
	}
	triggered := make([]string, 0, len(seen))
	for r := range seen {
		triggered = append(triggered, r)
	}
	s.ElementsMatch(
		checked,
		triggered,
		"each check is triggered by a case, and each rule has a check",
	)
}

func TestEndpointPublicTestSuite(t *testing.T) {
	suite.Run(t, new(EndpointPublicTestSuite))
}

type badInIn struct {
	Q string `json:"q,omitempty" in:"qeury" validate:"omitempty" doc:"A filter"`
}

type secretInURLIn struct {
	ID    secret.Value `json:"id"              in:"path"  validate:"required"`
	Token secret.Value `json:"token,omitempty" in:"query" validate:"omitempty" telemetry:"attr"`
	Body  secret.Value `json:"body,omitempty"             validate:"omitempty"`
}

// anyIn has fields that can hold a secret in a value of type any, which
// Resolve cannot write back through.
type anyIn struct {
	Data   any `json:"data,omitempty"   validate:"omitempty"`
	Nested struct {
		Inner []map[string]any `json:"inner,omitempty"`
	} `json:"nested,omitempty" validate:"omitempty"`
	Plain string   `json:"plain,omitempty"  validate:"omitempty"`
	Tree  *anyTree `json:"tree,omitempty"   validate:"omitempty"`
}

// anyTree refers to its own type and holds no value of type any.
type anyTree struct {
	Name     string     `json:"name"`
	Children []*anyTree `json:"children"`
}

type exampleIn struct {
	Hostname string `json:"hostname"                  in:"path"  validate:"required"  flag:"target"   short:"T" doc:"The host"`
	Name     string `json:"hostname_filter,omitempty" in:"query" validate:"omitempty" flag:"hostname"           doc:"A filter"`
	Limit    int    `json:"limit,omitempty"           in:"query" validate:"omitempty"                           doc:"The page size"`
}

type exampleBodyIn struct {
	ID   string      `json:"id" in:"path" validate:"required"`
	Body exampleBody `          in:"body" validate:"required"`
}

type exampleBody struct {
	Reason string `json:"reason,omitempty" validate:"omitempty" doc:"Why"`
}
