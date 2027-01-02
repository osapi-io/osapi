//go:build integration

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

package integration_test

import (
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoints/audit"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// TestAuditLocal gives the controller the entry of a run of osapi cluster,
// as a run does at its end, over raw HTTP: the route has no command. The
// entry is in the log with the actor local, the subject of the token as its
// user and the user of the run as run_user, and a second send of its ID
// writes nothing.
func (s *AuthorizationSuite) TestAuditLocal() {
	id := uuid.NewString()
	body := fmt.Sprintf(`{"id":%q,"timestamp":%q,"user":"ops","action":"cluster.apply",`+
		`"target":"https://controller.example.com:8080","response_code":200,`+
		`"summary":"machine=laptop version=v1.0.0 hosts=controller.example.com"}`,
		id, time.Now().UTC().Format(time.RFC3339))
	admin, err := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleAdmin}, "audit-local@test", nil, nil)
	s.Require().NoError(err)
	auditor, err := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleAuditor}, "audit-local@test", nil, nil)
	s.Require().NoError(err)
	tests := []struct {
		name     string
		method   string
		path     string
		body     string
		token    string
		wantCode int
		want     []string
	}{
		{
			name:   "an admin gives the entry of a run",
			method: http.MethodPost, path: "/api/audit/local", body: body, token: admin,
			wantCode: http.StatusNoContent,
		},
		{
			name:   "a second send of the same ID writes nothing",
			method: http.MethodPost, path: "/api/audit/local", body: body, token: admin,
			wantCode: http.StatusNoContent,
		},
		{
			name:   "the log has the entry of the actor local, with the user of the token",
			method: http.MethodGet, path: "/api/audit/" + audit.LocalID("audit-local@test", id),
			token:    admin,
			wantCode: http.StatusOK,
			want: []string{
				`"actor":"local"`, `"action":"cluster.apply"`,
				`"user":"audit-local@test"`, `"run_user":"ops"`, `"occurred_at":`,
			},
		},
		{
			name:   "an admin gives the entry of a migration that the install of a host ran",
			method: http.MethodPost, path: "/api/audit/local", token: admin,
			body: fmt.Sprintf(`{"id":%q,"timestamp":%q,"user":"ops","action":"install.migrate",`+
				`"target":"move-audit-log","response_code":200,`+
				`"summary":"host=controller.example.com number=5 module=m build=v1.0.0 changes=1"}`,
				uuid.NewString(), time.Now().UTC().Format(time.RFC3339)),
			wantCode: http.StatusNoContent,
		},
		{
			name:   "an auditor reads the log, and cannot write to it",
			method: http.MethodPost, path: "/api/audit/local", body: body, token: auditor,
			wantCode: http.StatusForbidden,
		},
		{
			name:   "an action of no run of osapi cluster is refused",
			method: http.MethodPost, path: "/api/audit/local", token: admin,
			body:     `{"id":"` + uuid.NewString() + `","action":"token.generate"}`,
			wantCode: http.StatusBadRequest,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			code, data := s.sendBody(route{method: tc.method, path: tc.path}, tc.token, tc.body)
			s.T().Logf("%s %s: %d %s", tc.method, tc.path, code, data)
			s.Equal(tc.wantCode, code)
			for _, w := range tc.want {
				s.Contains(string(data), w)
			}
		})
	}
}
