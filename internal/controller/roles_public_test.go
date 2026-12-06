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

package controller_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type RolesPublicTestSuite struct {
	suite.Suite
}

func TestRolesPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RolesPublicTestSuite))
}

// TestRecordPrivilegedRoles: a custom role that names a permission that no
// built-in role but admin grants is an audit entry with the role and the
// permission, such as docker:exec. A role without one is not.
func (s *RolesPublicTestSuite) TestRecordPrivilegedRoles() {
	roles := map[types.Role]config.CustomRole{
		"deployer": {Permissions: []types.Permission{"sysctl:read", "docker:exec"}},
		"viewer":   {Permissions: []types.Permission{"sysctl:read"}},
	}
	tests := []struct {
		name string
		err  error
	}{
		{name: "when the store writes the entry"},
		{name: "when the store fails, it warns", err: errors.New("boom")},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			store := auditmocks.NewMockStore(gomock.NewController(s.T()))
			store.EXPECT().Write(gomock.Any(), gomock.Cond(func(e audit.Entry) bool {
				return e.Action == "role.load" && e.Target == "deployer" &&
					e.RequestSummary == "privileged=[docker:exec]" &&
					e.Actor == audit.ActorSystem
			})).Return(tc.err)
			controller.ExportRecordPrivilegedRoles(context.Background(), slog.Default(),
				store, roles)
		})
	}
	s.Run("when the controller keeps no audit log, it writes nothing", func() {
		controller.ExportRecordPrivilegedRoles(context.Background(), slog.Default(), nil, roles)
	})
}
