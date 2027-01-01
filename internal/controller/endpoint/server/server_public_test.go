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

package server_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/api"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	servermocks "github.com/osapi-io/osapi/internal/controller/endpoint/server/mocks"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/secret/vault"
	vaultmocks "github.com/osapi-io/osapi/internal/secret/vault/mocks"
	"github.com/osapi-io/osapi/internal/wiring"
	kitvault "github.com/osapi-io/osapi/pkg/sdk/extension/vault"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-endpoint-server"}

var (
	errMissing = errors.New("no such thing")
	errBusy    = errors.New("busy")
)

type deps struct {
	result string
	err    error
}

type getInput struct {
	Name string `json:"name" in:"path" validate:"required,max=5"`
}

type thing struct {
	Name string `json:"name"`
}

func get(
	_ context.Context,
	d deps,
	in getInput,
) (thing, error) {
	return thing{Name: in.Name + d.result}, d.err
}

// pair is an output whose ID is two fields, such as a vault and a key.
type pair struct {
	Vault string `json:"vault"`
	Key   string `json:"key"`
}

func makePair(
	_ context.Context,
	d deps,
	in getInput,
) (pair, error) {
	return pair{Vault: "default", Key: in.Name + d.result}, d.err
}

// names is an output that is not an object, so it has no field.
func names(
	_ context.Context,
	d deps,
	in getInput,
) ([]string, error) {
	return []string{in.Name}, d.err
}

// sent is the output of a job that a request does not wait for.
type sent struct {
	JobID string `json:"job_id"`
}

func send(
	_ context.Context,
	d deps,
	in getInput,
) (sent, error) {
	return sent{JobID: in.Name}, d.err
}

func remove(
	_ context.Context,
	d deps,
	_ getInput,
) (struct{}, error) {
	return struct{}{}, d.err
}

func decodeGet(
	c *echo.Context,
) (getInput, string, bool) {
	var in getInput
	if msg, ok := server.Param(c, "name", &in.Name); !ok {
		return in, msg, false
	}
	if in.Name == "bad" {
		return in, "bad name", false
	}

	return in, "", true
}

var group = endpoint.Define("thing", "Things",
	endpoint.Uses[deps](),
	endpoint.Get[getInput, thing]("get").
		Handle(get).
		Errors(
			endpoint.NotFound(errMissing, "No such thing."),
			endpoint.Conflict(errBusy, "Busy."),
		),
	endpoint.Delete[getInput, struct{}]("remove").Handle(remove).Status(http.StatusNoContent),
	endpoint.Post[getInput, thing]("make").Sub("make").Handle(get).Public().
		Status(http.StatusCreated).Location("name"),
	endpoint.Post[getInput, pair]("pair").Sub("pair").Handle(makePair).Public().
		Status(http.StatusCreated).Location("vault", "key"),
	endpoint.Get[getInput, thing]("open").Sub("open").Handle(get).Public().
		Answers(http.StatusServiceUnavailable, "Not ready."),
	endpoint.Post[getInput, sent]("send").Sub("send").Handle(send).Public().
		Answers(http.StatusAccepted, "Sent."),
	endpoint.Post[getInput, []string]("sendnames").Sub("sendnames").Handle(names).Public().
		Answers(http.StatusAccepted, "Sent."),
	endpoint.Post[getInput, []string]("makenames").Sub("makenames").Handle(names).Public().
		Status(http.StatusCreated).Location("name"),
)

// extGroup is the group of an extension, which the gate of the server
// checks.
var extGroup = endpoint.Define("acme.thing", "The things of acme",
	endpoint.Uses[deps](),
	endpoint.Get[getInput, thing]("get").Handle(get).Public(),
)

func token(
	perms ...string,
) string {
	t, _ := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleRead}, "test", perms, nil)

	return t
}

type ServerPublicTestSuite struct {
	suite.Suite

	// gate is the gate of the extensions that serve gives the server.
	gate server.Gate
}

func (s *ServerPublicTestSuite) TearDownSubTest() {
	server.ResetMaxFormBody()
}

// serve mounts the group's routes on a new echo with d, and runs one
// request. It gives the answer and the operationId that the request's
// context has after the route, where the audit middleware reads it.
func (s *ServerPublicTestSuite) serve(
	d deps,
	method string,
	path string,
	tok string,
) (*httptest.ResponseRecorder, string) {
	srv := server.New(slog.Default(), authtoken.Keys{signingKey}, nil, d, s.gate)
	e := echo.New()
	var operationID string
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			err := next(c)
			operationID, _ = c.Get(api.ContextKeyOperationID).(string)

			return err
		}
	})
	routes := make([]server.Route, 0, len(group.Methods)+1)
	routes = append(routes, server.Route{
		Method: http.MethodGet, Path: server.Path(extGroup, extGroup.Methods[0]),
		Handler: server.Serve(srv, extGroup, "get", get, decodeGet),
	})
	for _, m := range group.Methods {
		r := server.Route{
			Method:      m.HTTPMethod(),
			Path:        server.Path(group, m),
			OperationID: m.OperationID(group),
			Permission:  string(group.Permission(m)),
		}
		switch m.Name {
		case "remove":
			r.Handler = server.Serve(srv, group, m.Name, remove, decodeGet)
		case "pair":
			r.Handler = server.Serve(srv, group, m.Name, makePair, decodeGet)
		case "send":
			r.Handler = server.Serve(srv, group, m.Name, send, decodeGet)
		case "sendnames", "makenames":
			r.Handler = server.Serve(srv, group, m.Name, names, decodeGet)
		default:
			r.Handler = server.Serve(srv, group, m.Name, get, decodeGet)
		}
		routes = append(routes, r)
	}
	srv.Mount(e, routes)

	req := httptest.NewRequest(method, path, nil)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	return rec, operationID
}

func (s *ServerPublicTestSuite) TestServe() {
	tests := []struct {
		name     string
		deps     deps
		method   string
		path     string
		token    string
		wantCode int
		wantBody string
		wantLoc  string
		// wantWiring is the mistake that making the route of an input
		// whose pattern does not compile reports, for a row with no
		// request.
		wantWiring string
		// unregistered makes the route of a group that nothing registered.
		unregistered bool
		// refusal is the refusal of the gate of the extensions, and
		// refusalErr its error. Nil is no gate.
		refusal    *string
		refusalErr error
		// validateFunc checks the operationId in the context after the route.
		validateFunc func(operationID string)
	}{
		{
			name: "when a person disabled the extension of the route, it is a 409 that says " +
				"who and why, and the handler does not run",
			deps:     deps{err: errors.New("the handler ran")},
			method:   http.MethodGet,
			path:     "/api/acme.thing/web",
			refusal:  new("the extension acme.thing is disabled in the fleet, by alice"),
			wantCode: http.StatusConflict,
			wantBody: `{"error":"the extension acme.thing is disabled in the fleet, by alice",` +
				`"reason":"conflict"}`,
		},
		{
			name:       "when the deny list does not read, the route of the extension is a 503",
			method:     http.MethodGet,
			path:       "/api/acme.thing/web",
			refusal:    new(""),
			refusalErr: errors.New("nats: timeout"),
			wantCode:   http.StatusServiceUnavailable,
			wantBody: `{"error":"the controller could not read the deny list of the extensions: ` +
				`try again","reason":"unavailable"}`,
		},
		{
			name:     "when the gate does not refuse the extension, its route runs",
			deps:     deps{result: "!"},
			method:   http.MethodGet,
			path:     "/api/acme.thing/web",
			refusal:  new(""),
			wantCode: http.StatusOK,
			wantBody: `{"name":"web!"}`,
		},
		{
			name:     "when the server has no gate, the route of an extension runs",
			deps:     deps{result: "!"},
			method:   http.MethodGet,
			path:     "/api/acme.thing/web",
			wantCode: http.StatusOK,
			wantBody: `{"name":"web!"}`,
		},
		{
			name:     "when a built-in has a gate that refuses, the gate does not ask, and it runs",
			deps:     deps{result: "!"},
			method:   http.MethodGet,
			path:     "/api/thing/web",
			token:    token("thing:read"),
			refusal:  new("refused"),
			wantCode: http.StatusOK,
			wantBody: `{"name":"web!"}`,
		},
		{
			name:       "when a pattern of the input does not compile, making the route reports it",
			wantWiring: "endpoint thing get: the pattern of server_test.badPattern.ID",
		},
		{
			name:         "when the group of the route is not registered, making the route reports it",
			wantWiring:   "endpoint get: the group of the route is not registered",
			unregistered: true,
		},
		{
			name:     "when a method creates a resource, the Location header names it",
			deps:     deps{result: "7"},
			method:   http.MethodPost,
			path:     "/api/thing/make/web",
			wantCode: http.StatusCreated,
			wantBody: `{"name":"web7"}`,
			wantLoc:  "/api/thing/web7",
		},
		{
			name:     "when the ID of a resource is two fields, the Location header joins them, escaped",
			deps:     deps{result: " x"},
			method:   http.MethodPost,
			path:     "/api/thing/pair/web",
			wantCode: http.StatusCreated,
			wantBody: `{"vault":"default","key":"web x"}`,
			wantLoc:  "/api/thing/default/web%20x",
		},
		{
			name:     "when the token grants the permission, the handler's output is the body",
			deps:     deps{result: "!"},
			method:   http.MethodGet,
			path:     "/api/thing/web",
			token:    token("thing:read"),
			wantCode: http.StatusOK,
			wantBody: `{"name":"web!"}`,
		},
		{
			name:     "when there is no token, it is a 401",
			method:   http.MethodGet,
			path:     "/api/thing/web",
			wantCode: http.StatusUnauthorized,
		},
		{
			name:     "when the token lacks the permission, it is a 403",
			method:   http.MethodGet,
			path:     "/api/thing/web",
			token:    token("thing:write"),
			wantCode: http.StatusForbidden,
		},
		{
			name:     "when the token grants the permission, the context has the operationId of the route",
			deps:     deps{result: "!"},
			method:   http.MethodGet,
			path:     "/api/thing/web",
			token:    token("thing:read"),
			wantCode: http.StatusOK,
			wantBody: `{"name":"web!"}`,
			validateFunc: func(operationID string) {
				s.Equal("GetThingGet", operationID)
			},
		},
		{
			name:     "when the token lacks the permission, the context has the operationId of the route for the entry of the 403",
			method:   http.MethodGet,
			path:     "/api/thing/web",
			token:    token("thing:write"),
			wantCode: http.StatusForbidden,
			validateFunc: func(operationID string) {
				s.Equal("GetThingGet", operationID)
			},
		},
		{
			name:     "when the input does not decode, it is a 400 with the reason",
			method:   http.MethodGet,
			path:     "/api/thing/bad",
			token:    token("thing:read"),
			wantCode: http.StatusBadRequest,
			wantBody: `{"error":"bad name","reason":"invalid_request"}`,
		},
		{
			name:     "when the handler answers a status with its output, the output is the body",
			deps:     deps{result: "?", err: endpoint.Answer(http.StatusServiceUnavailable)},
			method:   http.MethodGet,
			path:     "/api/thing/open/web",
			wantCode: http.StatusServiceUnavailable,
			wantBody: `{"name":"web?"}`,
		},
		{
			name:     "when the handler answers 202, the Location header names the job",
			deps:     deps{err: endpoint.Answer(http.StatusAccepted)},
			method:   http.MethodPost,
			path:     "/api/thing/send/job-1",
			wantCode: http.StatusAccepted,
			wantBody: `{"job_id":"job-1"}`,
			wantLoc:  "/api/job/job-1",
		},
		{
			name:     "when the output of a 202 is not an object, it has no job and is an error",
			deps:     deps{err: endpoint.Answer(http.StatusAccepted)},
			method:   http.MethodPost,
			path:     "/api/thing/sendnames/job-1",
			wantCode: http.StatusInternalServerError,
			wantBody: `{"message":"Internal Server Error"}`,
		},
		{
			name:     "when the output of a Location is not an object, it is an error",
			method:   http.MethodPost,
			path:     "/api/thing/makenames/web",
			wantCode: http.StatusInternalServerError,
			wantBody: `{"message":"Internal Server Error"}`,
		},
		{
			name:     "when the handler returns a mapped error, it is that status",
			deps:     deps{err: errMissing},
			method:   http.MethodGet,
			path:     "/api/thing/web",
			token:    token("thing:read"),
			wantCode: http.StatusNotFound,
			wantBody: `{"error":"no such thing","reason":"not_found"}`,
		},
		{
			name:     "when the handler wraps a mapped error, errors.Is finds it",
			deps:     deps{err: errors.Join(errors.New("lookup"), errBusy)},
			method:   http.MethodGet,
			path:     "/api/thing/web",
			token:    token("thing:read"),
			wantCode: http.StatusConflict,
		},
		{
			name:     "when the handler returns any other error, it is a 500 that does not give the cause",
			deps:     deps{err: errors.New("nats: timeout")},
			method:   http.MethodGet,
			path:     "/api/thing/web",
			token:    token("thing:read"),
			wantCode: http.StatusInternalServerError,
			wantBody: `{"error":"the controller failed: its log has the cause, under the X-Request-Id of the response","reason":"server_error"}`,
		},
		{
			name:     "when the handler returns an Internal error, the caller gets only its message",
			deps:     deps{err: endpoint.Internal("could not read", errors.New("dial 192.0.2.9"))},
			method:   http.MethodGet,
			path:     "/api/thing/web",
			token:    token("thing:read"),
			wantCode: http.StatusInternalServerError,
			wantBody: `{"error":"could not read","reason":"server_error"}`,
		},
		{
			name:     "when an Internal error has no cause, its message is logged",
			deps:     deps{err: endpoint.Internal("could not read", nil)},
			method:   http.MethodGet,
			path:     "/api/thing/web",
			token:    token("thing:read"),
			wantCode: http.StatusInternalServerError,
			wantBody: `{"error":"could not read","reason":"server_error"}`,
		},
		{
			name:     "when the success status is 204, there is no body",
			method:   http.MethodDelete,
			path:     "/api/thing/web",
			token:    token("thing:write"),
			wantCode: http.StatusNoContent,
		},
		{
			name:     "when the method is public, no token is needed",
			method:   http.MethodGet,
			path:     "/api/thing/open/web",
			wantCode: http.StatusOK,
			wantBody: `{"name":"web"}`,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.wantWiring != "" {
				srv := server.New(slog.Default(), authtoken.Keys{signingKey}, nil, deps{})
				s.Require().NoError(wiring.Take())
				g := group
				if tc.unregistered {
					g = nil
				}
				h := server.Serve(
					srv,
					g,
					"get",
					func(context.Context, deps, badPattern) (thing, error) { return thing{}, nil },
					func(*echo.Context) (badPattern, string, bool) { return badPattern{}, "", true },
				)
				s.ErrorContains(wiring.Take(), tc.wantWiring)
				if tc.unregistered {
					var internal *endpoint.InternalError
					s.ErrorAs(h(nil), &internal)
				}

				return
			}
			s.gate = server.Gate{}
			if tc.refusal != nil {
				s.gate.Refusal = func(_ context.Context, name string) (string, error) {
					s.Equal("acme.thing", name)

					return *tc.refusal, tc.refusalErr
				}
			}
			rec, operationID := s.serve(tc.deps, tc.method, tc.path, tc.token)

			s.Equal(tc.wantCode, rec.Code, rec.Body.String())
			if tc.wantBody != "" {
				s.JSONEq(tc.wantBody, rec.Body.String())
			}
			if tc.wantCode == http.StatusNoContent {
				s.Empty(rec.Body.String())
			}
			s.Equal(tc.wantLoc, rec.Header().Get("Location"))
			if tc.validateFunc != nil {
				tc.validateFunc(operationID)
			}
		})
	}

	// The route resolves each reference from its
	// vault, after the limits of use, and gives the handler the value. Each
	// refusal names the reference, never a value.
	// A secret reference in the input of a method is resolved before the
	// handler runs.
	g := endpoint.Define("login", "Logins",
		endpoint.Uses[deps](),
		endpoint.Post[loginInput, thing]("make").Public().
			Handle(func(context.Context, deps, loginInput) (thing, error) { return thing{}, nil }),
	)
	vaults := newVaults(gomock.NewController(s.T()), map[string]vaultOf{
		"default": {
			spec: vault.Spec{Name: "default", Type: "nats"},
			keys: map[string]string{"pw": "hunter2", "nl": "a\nb"},
		},
		"prod": {
			spec: vault.Spec{
				Name:    "prod",
				Type:    "nats",
				Targets: []string{"web-01", "group:prod"},
			},
			keys: map[string]string{"pw": "prod-pw"},
		},
		"down": {
			spec: vault.Spec{Name: "down", Type: "nats"},
			err:  errors.New("nats: timeout"),
		},
	})
	// leaky is a vault of the type of an extension whose read fails with the
	// value in its error: neither the answer nor the log line has it.
	leakyCtrl := gomock.NewController(s.T())
	kitvault.Register(kitvault.Define("acme.leaky", "Each secret in the store of the tests.", nil,
		func(context.Context, struct{}, kitvault.Env) (kitvault.Vault, error) {
			m := vaultmocks.NewMockVault(leakyCtrl)
			m.EXPECT().Get(gomock.Any(), gomock.Any()).
				Return([]byte("hunter2"), vault.Meta{}, fmt.Errorf("refused hunter2")).AnyTimes()

			return m, nil
		}))
	defer vault.Unregister("acme.leaky")
	leaky, err := vault.Open(context.Background(), vault.Env{},
		[]vault.Spec{{Name: "leaky", Type: "acme.leaky"}})
	s.Require().NoError(err)
	user := token("login:write", "secret:use")
	references := []struct {
		name     string
		vaults   server.Vaults
		host     string
		token    string
		password secret.Value
		env      map[string]secret.Value
		extra    any
		wantCode int
		wantBody string
		wantGot  loginInput
	}{
		{
			name:     "when the secret is a reference, the handler gets its value",
			vaults:   vaults,
			host:     "web-01",
			token:    user,
			password: "secret://default/pw",
			env:      map[string]secret.Value{"A": "secret://default/pw", "B": "literal"},
			wantCode: http.StatusOK,
			wantGot: loginInput{
				Hostname: "web-01", Password: "hunter2",
				Env: map[string]secret.Value{"A": "hunter2", "B": "literal"},
			},
		},
		{
			name:     "when the secret is a value, the handler gets it",
			host:     "web-01",
			token:    token("login:write"),
			password: "hunter2",
			wantCode: http.StatusOK,
			wantGot:  loginInput{Hostname: "web-01", Password: "hunter2"},
		},
		{
			name:     "when the controller has no vault, it is a 400 that names the vault",
			host:     "web-01",
			token:    user,
			password: "secret://default/pw",
			wantCode: http.StatusBadRequest,
			wantBody: `{"error":"secret://default/pw: the vault \"default\" does not exist","reason":"invalid_request"}`,
		},
		{
			name:     "when the vault does not exist, it is a 400 that names it",
			vaults:   vaults,
			host:     "web-01",
			token:    user,
			password: "secret://other/pw",
			wantCode: http.StatusBadRequest,
			wantBody: `{"error":"secret://other/pw: the vault \"other\" does not exist","reason":"invalid_request"}`,
		},
		{
			name:     "when the reference has no key, it is a 400 that gives the form",
			vaults:   vaults,
			host:     "web-01",
			token:    user,
			password: "secret://default",
			wantCode: http.StatusBadRequest,
			wantBody: `{"error":"secret://default: a reference is secret://<vault>/<key>","reason":"invalid_request"}`,
		},
		{
			name:     "when the key is not a name that a vault takes, it is a 400",
			vaults:   vaults,
			host:     "web-01",
			token:    user,
			password: "secret://default/a.b",
			wantCode: http.StatusBadRequest,
			wantBody: `{"error":"secret://default/a.b: key \"a.b\": a key is 1 to 128 letters, digits, - or _, such as registry-token","reason":"invalid_request"}`,
		},
		{
			name:     "when the token does not have secret:use, it is a 403",
			vaults:   vaults,
			host:     "web-01",
			token:    token("login:write"),
			password: "secret://default/pw",
			wantCode: http.StatusForbidden,
			wantBody: `{"error":"secret://default/pw: the token does not have the permission secret:use","reason":"forbidden"}`,
		},
		{
			name:     "when the token does not have secret:use, a key that is not there is a 403 too",
			vaults:   vaults,
			host:     "web-01",
			token:    token("login:write"),
			password: "secret://default/none",
			wantCode: http.StatusForbidden,
			wantBody: `{"error":"secret://default/none: the token does not have the permission secret:use","reason":"forbidden"}`,
		},
		{
			name:     "when the host is in the targets of the vault, the handler gets the value",
			vaults:   vaults,
			host:     "web-01",
			token:    user,
			password: "secret://prod/pw",
			wantCode: http.StatusOK,
			wantGot:  loginInput{Hostname: "web-01", Password: "prod-pw"},
		},
		{
			name:     "when the host is outside the targets of the vault, it is a 403",
			vaults:   vaults,
			host:     "db-01",
			token:    user,
			password: "secret://prod/pw",
			wantCode: http.StatusForbidden,
			wantBody: `{"error":"secret://prod/pw: the vault \"prod\" gives its secrets only to web-01, group:prod, not to \"db-01\"","reason":"forbidden"}`,
		},
		{
			name:     "when the target is _all and the vault has targets, it is a 403",
			vaults:   vaults,
			host:     "_all",
			token:    user,
			password: "secret://prod/pw",
			wantCode: http.StatusForbidden,
			wantBody: `{"error":"secret://prod/pw: the vault \"prod\" gives its secrets only to web-01, group:prod, not to \"_all\"","reason":"forbidden"}`,
		},
		{
			name:     "when the request names no host and the vault has targets, it is a 403",
			vaults:   vaults,
			token:    user,
			password: "secret://prod/pw",
			wantCode: http.StatusForbidden,
			wantBody: `{"error":"secret://prod/pw: the vault \"prod\" gives its secrets only to web-01, group:prod, and the request names no host","reason":"forbidden"}`,
		},
		{
			name:     "when the key is not there, it is a 400 that names it",
			vaults:   vaults,
			host:     "web-01",
			token:    user,
			password: "secret://default/none",
			wantCode: http.StatusBadRequest,
			wantBody: `{"error":"secret://default/none: the vault \"default\" has no key \"none\"","reason":"invalid_request"}`,
		},
		{
			name:     "when the vault does not answer, it is a 500 that does not give the cause",
			vaults:   vaults,
			host:     "web-01",
			token:    user,
			password: "secret://down/pw",
			wantCode: http.StatusInternalServerError,
			wantBody: `{"error":"secret://down/pw: the vault could not be read","reason":"server_error"}`,
		},
		{
			name:     "when a vault of an extension fails with the value in its error, no answer and no log line has it",
			vaults:   leaky,
			host:     "web-01",
			token:    user,
			password: "secret://leaky/pw",
			wantCode: http.StatusInternalServerError,
			wantBody: `{"error":"secret://leaky/pw: the vault could not be read","reason":"server_error"}`,
		},
		{
			name:     "when a reference is in a field of type any, it is a 500 and the handler does not run",
			vaults:   vaults,
			host:     "web-01",
			token:    user,
			password: "secret://default/pw",
			extra:    secret.Value("secret://default/pw"),
			wantCode: http.StatusInternalServerError,
			wantBody: `{"error":"the controller failed: its log has the cause, under the X-Request-Id of the response","reason":"server_error"}`,
		},
		{
			name:     "when the value fails a validate tag of its field, it is a 400 without the value",
			vaults:   vaults,
			host:     "web-01",
			token:    user,
			password: "secret://default/nl",
			wantCode: http.StatusBadRequest,
		},
	}

	for _, tc := range references {
		s.Run(tc.name, func() {
			given := []any{deps{}}
			if tc.vaults != nil {
				given = append(given, server.Secrets{Vaults: tc.vaults})
			}
			var logs bytes.Buffer
			srv := server.New(slog.New(slog.NewTextHandler(&logs, nil)),
				authtoken.Keys{signingKey}, nil, given...)
			e := echo.New()
			m := g.Method("make")
			route, path := "/api/login/:hostname", "/api/login/"+tc.host
			if tc.host == "" {
				route, path = "/api/login", "/api/login"
			}
			var got loginInput
			srv.Mount(e, []server.Route{{
				Method:     m.HTTPMethod(),
				Path:       route,
				Permission: "login:write",
				Handler: server.Serve(srv, g, "make",
					func(_ context.Context, _ deps, in loginInput) (thing, error) {
						got = in

						return thing{}, nil
					},
					func(c *echo.Context) (loginInput, string, bool) {
						return loginInput{
							Hostname: c.Param("hostname"), Password: tc.password, Env: tc.env,
							Extra: tc.extra,
						}, "", true
					}),
			}})
			req := httptest.NewRequest(m.HTTPMethod(), path, nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			s.Equal(tc.wantCode, rec.Code, rec.Body.String())
			if tc.wantBody != "" {
				s.JSONEq(tc.wantBody, rec.Body.String())
			}
			s.NotContains(rec.Body.String(), "hunter2", "a refusal never gives a value")
			s.NotContains(rec.Body.String(), "a\\nb", "a refusal never gives a value")
			s.NotContains(logs.String(), "hunter2")
			s.Equal(tc.wantGot, got)
		})
	}
}

// badPattern is an input whose pattern does not compile.
type badPattern struct {
	ID string `pattern:"(x"`
}

type loginInput struct {
	Hostname string                  `json:"-"`
	Password secret.Value            `json:"password"        validate:"required,no_linebreak"`
	Env      map[string]secret.Value `json:"env,omitempty"`
	Extra    any                     `json:"extra,omitempty"`
}

// vaultOf is a vault of the tests: its spec, the keys that its Get
// answers, and an error for each Get when err is set.
type vaultOf struct {
	spec vault.Spec
	keys map[string]string
	err  error
}

// newVaults is a configured mock of server.Vaults. Each name answers with
// its spec and a generated MockVault that reads its keys.
func newVaults(
	ctrl *gomock.Controller,
	byName map[string]vaultOf,
) *servermocks.MockVaults {
	vaults := servermocks.NewMockVaults(ctrl)
	vaults.EXPECT().Spec(gomock.Any()).DoAndReturn(
		func(name string) (vault.Spec, bool) {
			v, ok := byName[name]

			return v.spec, ok
		},
	).AnyTimes()
	vaults.EXPECT().Get(gomock.Any()).DoAndReturn(
		func(name string) (vault.Vault, bool) {
			v, ok := byName[name]
			if !ok {
				return nil, false
			}
			m := vaultmocks.NewMockVault(ctrl)
			m.EXPECT().Get(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, key string) ([]byte, vault.Meta, error) {
					if v.err != nil {
						return nil, vault.Meta{}, v.err
					}
					value, ok := v.keys[key]
					if !ok {
						return nil, vault.Meta{}, vault.ErrNotFound
					}

					return []byte(value), vault.Meta{Key: key, Version: 1}, nil
				},
			).AnyTimes()

			return m, true
		},
	).AnyTimes()

	return vaults
}

func (s *ServerPublicTestSuite) TestRefusal() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "it is the message of the error",
			validateFunc: func() {
				s.Equal(
					"secret://v/k: gone",
					server.ExportRefusal(errors.New("secret://v/k: gone")),
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *ServerPublicTestSuite) TestDeps() {
	srv := server.New(slog.Default(), authtoken.Keys{signingKey}, nil, deps{result: "x"})

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the server has the deps, it is them",
			validateFunc: func() {
				s.Equal("x", server.Deps[deps](srv).result)
			},
		},
		{
			name: "when the server has no deps of the type, it is a wiring error",
			validateFunc: func() {
				s.Require().NoError(wiring.Take())
				s.Empty(server.Deps[string](srv))
				s.EqualError(wiring.Take(), "endpoint: no string given to the server")
			},
		},
		{
			name: "when the server has no deps, it is a wiring error",
			validateFunc: func() {
				s.Require().NoError(wiring.Take())
				server.Deps[deps](server.New(slog.Default(), authtoken.Keys{signingKey}, nil))
				s.EqualError(wiring.Take(), "endpoint: no server_test.deps given to the server")
			},
		},
		{
			name: "when the deps are an empty struct, they need no wiring",
			validateFunc: func() {
				s.Equal(struct{}{}, server.Deps[struct{}](srv), "an empty struct needs no wiring")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *ServerPublicTestSuite) TestHandler() {
	called := 0
	server.Register(func(_ *server.Server) []server.Route {
		called++

		return []server.Route{{
			Method:  http.MethodGet,
			Path:    "/api/zzhandler",
			Handler: func(c *echo.Context) error { return c.String(http.StatusOK, "ok") },
		}}
	})
	e := echo.New()
	for _, register := range server.Handler(slog.Default(), authtoken.Keys{signingKey}, nil) {
		register(e)
	}
	s.Equal(1, called)

	tests := []struct {
		name         string
		method       string
		path         string
		token        string
		body         string
		validateFunc func(rec *httptest.ResponseRecorder)
	}{
		{
			name:   "when a route of a registered group is served",
			method: http.MethodGet,
			path:   "/api/zzhandler",
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusOK, rec.Code)
				s.True(strings.HasPrefix(rec.Body.String(), "ok"))
			},
		},
		{
			name:   "when /mcp refuses a token that is not valid with the 401 of a route",
			method: http.MethodPost,
			path:   "/mcp",
			token:  "not-a-token",
			body:   `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`,
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusUnauthorized, rec.Code)
				s.Contains(rec.Body.String(), "Invalid token: ")
			},
		},
		{
			name:   "when /mcp serves a valid token",
			method: http.MethodPost,
			path:   "/mcp",
			token:  token("sysctl:read"),
			body:   `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`,
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusOK, rec.Code)
				s.Contains(rec.Body.String(), `"tools"`)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			tc.validateFunc(rec)
		})
	}
}

func TestServerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ServerPublicTestSuite))
}
