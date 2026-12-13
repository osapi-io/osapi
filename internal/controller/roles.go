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

package controller

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// recordPrivilegedRoles writes an audit entry for each custom role of the
// config that names a permission that no built-in role but admin grants,
// such as sysctl:write. The entry names the role and the permissions. A
// role replaces a built-in role of its name, so a custom automation that
// gives a write back to automation shows here. A nil store writes nothing.
func recordPrivilegedRoles(
	ctx context.Context,
	log *slog.Logger,
	store audit.Writer,
	roles map[types.Role]config.CustomRole,
) {
	if store == nil {
		return
	}
	names := make([]types.Role, 0, len(roles))
	for name := range roles {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		priv := authtoken.Privileged(roles[name].Permissions)
		if len(priv) == 0 {
			continue
		}
		e := audit.Change(ctx, audit.ActorSystem, componentController, "role.load", string(name),
			http.StatusOK, fmt.Sprintf("privileged=%v", priv))
		if err := store.Write(ctx, e); err != nil {
			log.WarnContext(ctx, "the audit entry of a privileged role was not written",
				slog.String("subsystem", "audit"),
				slog.String("role", string(name)),
				slog.String("error", err.Error()),
			)
		}
	}
}
