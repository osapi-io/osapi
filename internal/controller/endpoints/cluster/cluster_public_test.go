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

package cluster_test

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	// The owner of each section of the config, whose defaults the check of
	// the config of each host of a spec applies.
	"github.com/osapi-io/osapi/internal/authtoken"
	_ "github.com/osapi-io/osapi/internal/cli/commands/all"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster/gen"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-cluster-group"}

// ClusterPublicTestSuite runs requests through the group's generated
// routes, with the auth, the decoding and the status mapping of the
// endpoint runtime, as the controller serves them.
type ClusterPublicTestSuite struct {
	suite.Suite

	ctrl       *gomock.Controller
	store      *mocks.MockStore
	components *mocks.MockComponents
}

func (s *ClusterPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.store = mocks.NewMockStore(s.ctrl)
	s.components = mocks.NewMockComponents(s.ctrl)
}

// nats makes the registry answer with the NATS servers rs.
func (s *ClusterPublicTestSuite) nats(
	rs ...job.ComponentRegistration,
) {
	s.components.EXPECT().ListComponents(gomock.Any()).Return(rs, nil)
}

// stored makes the registry answer with NATS on the host of specYAML, and the
// store with the spec of data, or with none.
func (s *ClusterPublicTestSuite) stored(
	data string,
) {
	s.nats(natsHost)
	var sp clusterspec.Spec
	if data != "" {
		var err error
		sp, err = clusterspec.Parse(context.Background(), []byte(data))
		s.Require().NoError(err)
	}
	s.store.EXPECT().Get(gomock.Any()).Return(sp, uint64(3), nil)
}

// splitYAML is a spec with NATS on the host nats, whose machine ID is natsID,
// and the controller on a second host, whose machine ID is controllerID.
func splitYAML(
	nats string,
	natsID string,
	controllerID string,
) string {
	return fmt.Sprintf(`
url: https://ops.example.com
version: 0.3.0
hosts:
  - { address: %s, machine_id: %s, roles: [nats, agent] }
  - { address: 192.0.2.11, machine_id: %s, roles: [controller, agent] }
`, nats, natsID, controllerID)
}

// otherID is the machine ID of a host that has not the NATS of natsHost.
const otherID = "d530664edc1c431eb5ef1e9dfd6617a5"

func token(
	role types.Role,
) string {
	//nolint:errcheck // a token with no role is a 401, which fails its row
	t, _ := authtoken.New().Generate(signingKey, []types.Role{role}, "test", nil, nil)

	return t
}

// form is a multipart form with the spec as the file, and the revision
// that the writer read when it is not "".
func (s *ClusterPublicTestSuite) form(
	spec string,
	revision string,
) (*bytes.Buffer, string) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if revision != "" {
		s.Require().NoError(w.WriteField("revision", revision))
	}
	part, err := w.CreateFormFile("file", "cluster.yaml")
	s.Require().NoError(err)
	_, err = part.Write([]byte(spec))
	s.Require().NoError(err)
	s.Require().NoError(w.Close())

	return &body, w.FormDataContentType()
}

func (s *ClusterPublicTestSuite) serve(
	method string,
	path string,
	spec string,
	revision string,
	tok string,
	machineID string,
) *httptest.ResponseRecorder {
	deps := cluster.Deps{Store: s.store, Components: s.components, MachineID: machineID}
	// The controller gives the rule cluster_servers its lookup, as here.
	validation.RegisterLookup(validation.RuleClusterServers, cluster.RefuseServers(deps))
	defer validation.RegisterLookup(validation.RuleClusterServers, nil)
	srv := server.New(slog.New(slog.DiscardHandler), authtoken.Keys{signingKey}, nil, deps)
	e := echo.New()
	srv.Mount(e, gen.Routes(srv))
	body, contentType := s.form(spec, revision)
	req := httptest.NewRequest(method, path, body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	return rec
}

func (s *ClusterPublicTestSuite) TestRoutes() {
	tests := []struct {
		name     string
		method   string
		path     string
		spec     string
		revision string
		token    string
		// controller is the machine ID of the controller; "" is that of specYAML.
		controller string
		setup      func()
		wantCode   int
		wantBody   string
		// wantError is in the error of the body.
		wantError string
	}{
		{
			name:   "when a reader gets the spec, it is a 200",
			method: http.MethodGet, path: "/api/cluster", token: token(types.RoleRead),
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(1), nil)
			},
			wantCode: http.StatusOK,
		},
		{
			name:   "when a reader gets the rollout of a spec with no plan, it is a 200 with the state none",
			method: http.MethodGet,
			path:   "/api/cluster/rollout",
			token:  token(types.RoleRead),
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(1), nil)
				s.store.EXPECT().
					Progress(gomock.Any()).
					Return(clusterspec.Progress{}, uint64(0), nil)
			},
			wantCode: http.StatusOK,
			wantBody: `{"revision":0,"state":"none","failures":0,"max_failures":0,"batches":[]}`,
		},
		{
			name:     "when a reader approves a gate, it is a 403: only an admin decides",
			method:   http.MethodPost,
			path:     "/api/cluster/rollout/7-2/approve",
			token:    token(types.RoleRead),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:   "when an admin approves a gate that is not pending, it is a 404",
			method: http.MethodPost,
			path:   "/api/cluster/rollout/7-2/approve",
			token:  token(types.RoleAdmin),
			setup: func() {
				s.store.EXPECT().ChangeProgress(gomock.Any(), gomock.Any()).
					DoAndReturn(func(
						_ context.Context,
						change func(*clusterspec.Progress) (bool, error),
					) (clusterspec.Progress, error) {
						p := clusterspec.Progress{}
						_, err := change(&p)

						return p, err
					})
			},
			wantCode:  http.StatusNotFound,
			wantError: "the rollout has no pending gate with the ID 7-2",
		},
		{
			name:   "when an admin resumes a rollout with nothing to resume, it is a 409",
			method: http.MethodPost,
			path:   "/api/cluster/rollout/7/resume",
			token:  token(types.RoleAdmin),
			setup: func() {
				s.store.EXPECT().ChangeProgress(gomock.Any(), gomock.Any()).
					DoAndReturn(func(
						_ context.Context,
						change func(*clusterspec.Progress) (bool, error),
					) (clusterspec.Progress, error) {
						p := clusterspec.Progress{Revision: 7}
						_, err := change(&p)

						return p, err
					})
			},
			wantCode:  http.StatusConflict,
			wantError: "the rollout has no failed host, no held host and no denied gate",
		},
		{
			name:     "when a reader resumes a rollout, it is a 403",
			method:   http.MethodPost,
			path:     "/api/cluster/rollout/7/resume",
			token:    token(types.RoleRead),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:   "when the controller has no spec, it is a 200 at revision 0",
			method: http.MethodGet, path: "/api/cluster", token: token(types.RoleRead),
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
			},
			wantCode: http.StatusOK,
			wantBody: `{"revision":0}`,
		},
		{
			name:   "when an operator writes the spec, it is a 403",
			method: http.MethodPut, path: "/api/cluster", spec: specYAML,
			token: token(types.RoleOperator), setup: func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:     "when automation, which writes the config of hosts, writes the spec, it is a 403",
			method:   http.MethodPut,
			path:     "/api/cluster",
			spec:     specYAML,
			revision: "3",
			token:    token(types.RoleAutomation),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:   "when an admin writes the spec on the revision that it read, it is a 200",
			method: http.MethodPut, path: "/api/cluster", spec: specYAML, revision: "3",
			token: token(types.RoleAdmin),
			setup: func() {
				s.stored("")
				s.store.EXPECT().Put(gomock.Any(), gomock.Any(), uint64(3)).Return(uint64(4), nil)
			},
			wantCode: http.StatusOK,
		},
		{
			name:   "when NATS and the controller are on two hosts, it is a 200",
			method: http.MethodPut, path: "/api/cluster", revision: "3",
			spec:  splitYAML("192.0.2.10", opsID, otherID),
			token: token(types.RoleAdmin), controller: otherID,
			setup: func() {
				s.stored(splitYAML("192.0.2.10", opsID, otherID))
				s.store.EXPECT().Put(gomock.Any(), gomock.Any(), uint64(3)).Return(uint64(4), nil)
			},
			wantCode: http.StatusOK,
		},
		{
			name:       "when one host has the two roles and NATS is on another one, it is a 400 on hosts",
			method:     http.MethodPut,
			path:       "/api/cluster",
			revision:   "3",
			spec:       strings.Replace(specYAML, opsID, otherID, 1),
			token:      token(types.RoleAdmin),
			controller: otherID,
			setup:      func() { s.stored("") },
			wantCode:   http.StatusBadRequest,
			wantError: "hosts: 192.0.2.10 has the role nats and the machine ID " + otherID +
				", and nats runs on the machine " + opsID,
		},
		{
			name:       "when one host has the two roles and the controller is on another one, it is a 400 on hosts",
			method:     http.MethodPut,
			path:       "/api/cluster",
			spec:       specYAML,
			revision:   "3",
			token:      token(types.RoleAdmin),
			controller: otherID,
			setup:      func() { s.stored("") },
			wantCode:   http.StatusBadRequest,
			wantError: "hosts: 192.0.2.10 has the role controller and the machine ID " + opsID +
				", and controller runs on the machine " + otherID,
		},
		{
			name:   "when NATS moves from its host of two, it is a 400 on hosts",
			method: http.MethodPut, path: "/api/cluster", revision: "3",
			spec:  splitYAML("192.0.2.10", "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46", otherID),
			token: token(types.RoleAdmin), controller: otherID,
			setup:     func() { s.stored("") },
			wantCode:  http.StatusBadRequest,
			wantError: "hosts: 192.0.2.10 has the role nats",
		},
		{
			name:   "when the controller moves from its host of two, it is a 400 on hosts",
			method: http.MethodPut, path: "/api/cluster", revision: "3",
			spec:  splitYAML("192.0.2.10", opsID, otherID),
			token: token(types.RoleAdmin), controller: "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46",
			setup:     func() { s.stored("") },
			wantCode:  http.StatusBadRequest,
			wantError: "hosts: 192.0.2.11 has the role controller",
		},
		{
			name:   "when the host with NATS of two gets a new address, it is a 400 on hosts",
			method: http.MethodPut, path: "/api/cluster", revision: "3",
			spec:  splitYAML("192.0.2.20", opsID, otherID),
			token: token(types.RoleAdmin), controller: otherID,
			setup:     func() { s.stored(splitYAML("192.0.2.10", opsID, otherID)) },
			wantCode:  http.StatusBadRequest,
			wantError: "hosts: 192.0.2.20 has the role nats, and the address of NATS is 192.0.2.10",
		},
		{
			name:   "when the spec breaks a rule, it is a 400 on file, and nothing is read",
			method: http.MethodPut, path: "/api/cluster", spec: "url: x\nhosts: []\n",
			token: token(types.RoleAdmin), setup: func() {},
			wantCode:  http.StatusBadRequest,
			wantError: "file: the Cluster spec is not valid",
		},
		{
			name:   "when the spec changed after the read, it is a 409",
			method: http.MethodPut, path: "/api/cluster", spec: specYAML, revision: "3",
			token: token(types.RoleAdmin),
			setup: func() {
				s.stored("")
				s.store.EXPECT().Put(gomock.Any(), gomock.Any(), uint64(3)).
					Return(uint64(0), clusterspec.ErrConflict)
			},
			wantCode: http.StatusConflict,
		},
		{
			name:   "when the registry has no NATS server, it is a 400 that says to try again",
			method: http.MethodPut, path: "/api/cluster", spec: specYAML, revision: "3",
			token: token(types.RoleAdmin), setup: func() { s.nats() },
			wantCode:  http.StatusBadRequest,
			wantError: "try again (rule cluster_servers)",
		},
		{
			name:       "when the controller cannot read its machine ID, it is a 400 that says to try again",
			method:     http.MethodPut,
			path:       "/api/cluster",
			spec:       specYAML,
			revision:   "3",
			token:      token(types.RoleAdmin),
			controller: "none",
			setup:      func() { s.nats(natsHost) },
			wantCode:   http.StatusBadRequest,
			wantError:  "try again (rule cluster_servers)",
		},
		{
			name:     "when an admin deletes the spec at the revision that it read, it is a 204",
			method:   http.MethodDelete,
			path:     "/api/cluster?revision=3",
			token:    token(types.RoleAdmin),
			setup:    func() { s.store.EXPECT().Delete(gomock.Any(), uint64(3)).Return(nil) },
			wantCode: http.StatusNoContent,
		},
		{
			name:   "when the spec to delete changed after the read, it is a 409",
			method: http.MethodDelete,
			path:   "/api/cluster?revision=3",
			token:  token(types.RoleAdmin),
			setup: func() {
				s.store.EXPECT().Delete(gomock.Any(), uint64(3)).Return(clusterspec.ErrConflict)
			},
			wantCode: http.StatusConflict,
		},
		{
			name:   "when a delete names no revision, it is a 400",
			method: http.MethodDelete, path: "/api/cluster", token: token(types.RoleAdmin),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when an operator deletes the spec, it is a 403",
			method:   http.MethodDelete,
			path:     "/api/cluster?revision=3",
			token:    token(types.RoleOperator),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:     "when automation deletes the spec, it is a 403",
			method:   http.MethodDelete,
			path:     "/api/cluster?revision=3",
			token:    token(types.RoleAutomation),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			machineID := cmp.Or(tc.controller, opsID)
			if machineID == "none" {
				machineID = ""
			}

			rec := s.serve(tc.method, tc.path, tc.spec, tc.revision, tc.token, machineID)

			s.Equal(tc.wantCode, rec.Code)
			s.Contains(rec.Body.String(), tc.wantError)
			if tc.wantBody != "" {
				s.JSONEq(tc.wantBody, rec.Body.String())
			}
		})
	}
}

func (s *ClusterPublicTestSuite) TestOff() {
	tests := []struct {
		name     string
		method   string
		wantCode int
	}{
		{
			name:     "when there is no bucket, a read is a 503",
			method:   http.MethodGet,
			wantCode: http.StatusServiceUnavailable,
		},
		{
			name:     "when there is no bucket, a write is a 503",
			method:   http.MethodPut,
			wantCode: http.StatusServiceUnavailable,
		},
		{
			name:     "when there is no bucket, a delete is a 503",
			method:   http.MethodDelete,
			wantCode: http.StatusServiceUnavailable,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			srv := server.New(slog.New(slog.DiscardHandler), authtoken.Keys{signingKey}, nil,
				cluster.Deps{})
			e := echo.New()
			srv.Mount(e, gen.Routes(srv))
			body, contentType := s.form(specYAML, "")
			req := httptest.NewRequest(tc.method, "/api/cluster?revision=3", body)
			req.Header.Set("Content-Type", contentType)
			req.Header.Set("Authorization", "Bearer "+token(types.RoleAdmin))
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			s.Equal(tc.wantCode, rec.Code)
		})
	}
}

func TestClusterPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ClusterPublicTestSuite))
}
