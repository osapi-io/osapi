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

package reconcilers_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	"github.com/osapi-io/osapi/internal/controller/endpoints/reconcilers"
	"github.com/osapi-io/osapi/internal/controller/endpoints/reconcilers/gen"
	"github.com/osapi-io/osapi/internal/controller/endpoints/reconcilers/mocks"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-reconciler-group"}

// ReconcilersPublicTestSuite runs requests through the group's generated
// routes, with the auth, the decoding and the status mapping of the
// endpoint runtime, as the controller serves them.
type ReconcilersPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	recs *mocks.MockReconcilers
}

func (s *ReconcilersPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.recs = mocks.NewMockReconcilers(s.ctrl)
}

func (s *ReconcilersPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func token(
	role types.Role,
) string {
	//nolint:errcheck // the signing key of the tests is valid
	t, _ := authtoken.New().Generate(signingKey, []types.Role{role}, "test", nil, nil)

	return t
}

func (s *ReconcilersPublicTestSuite) serve(
	method string,
	path string,
	body string,
	tok string,
) *httptest.ResponseRecorder {
	srv := server.New(slog.New(slog.DiscardHandler), authtoken.Keys{signingKey}, nil,
		reconcilers.Deps{Reconcilers: s.recs})
	e := echo.New()
	srv.Mount(e, gen.Routes(srv))
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	return rec
}

func (s *ReconcilersPublicTestSuite) TestRoutes() {
	tests := []struct {
		name     string
		method   string
		path     string
		body     string
		token    string
		setup    func()
		wantCode int
	}{
		{
			name:   "when the limit of a timeline is 0, it is a 400",
			method: http.MethodGet, path: "/api/reconciler/hostname/timeline?limit=0",
			token:    token(types.RoleRead),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:   "when a reader lists the reconcilers, it is a 200",
			method: http.MethodGet, path: "/api/reconciler", token: token(types.RoleRead),
			setup:    func() { s.recs.EXPECT().List(gomock.Any()).Return(nil, nil) },
			wantCode: http.StatusOK,
		},
		{
			name:   "when no reconciler has the name, it is a 404",
			method: http.MethodGet, path: "/api/reconciler/nosuch", token: token(types.RoleRead),
			setup: func() {
				s.recs.EXPECT().
					Get(gomock.Any(), "nosuch").
					Return(reconciler.Details{}, reconciler.ErrNoReconciler)
			},
			wantCode: http.StatusNotFound,
		},
		{
			name:     "when an operator pauses one, it is a 403",
			method:   http.MethodPost,
			path:     "/api/reconciler/hostname/pause",
			token:    token(types.RoleOperator),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:     "when an admin pauses one, it is a 204",
			method:   http.MethodPost,
			path:     "/api/reconciler/hostname/pause",
			token:    token(types.RoleAdmin),
			setup:    func() { s.recs.EXPECT().Pause(gomock.Any(), "hostname", true).Return(nil) },
			wantCode: http.StatusNoContent,
		},
		{
			name:     "when the key is over 1024 characters, it is a 400",
			method:   http.MethodPost,
			path:     "/api/reconciler/hostname/run",
			token:    token(types.RoleAdmin),
			body:     `{"key":"` + strings.Repeat("a", 1025) + `"}`,
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when an admin runs one key, it is a 204",
			method:   http.MethodPost,
			path:     "/api/reconciler/hostname/run",
			token:    token(types.RoleAdmin),
			body:     `{"key":"agents.web-01"}`,
			setup:    func() { s.recs.EXPECT().Run(gomock.Any(), "hostname", "agents.web-01").Return(nil) },
			wantCode: http.StatusNoContent,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			rec := s.serve(tc.method, tc.path, tc.body, tc.token)

			s.Equal(tc.wantCode, rec.Code)
		})
	}
}

func TestReconcilersPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilersPublicTestSuite))
}
