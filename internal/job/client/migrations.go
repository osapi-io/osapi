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

package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// installUpdate is the operation of the install behavior's update.
const installUpdate = job.OperationType(job.CategoryBehavior + ".install.update")

// recordMigrations writes the audit entry install.migrate of each migration
// that the install update of req ran on the host of r, as osapi cluster
// apply does for a host over SSH, with the actor of the job (job.ActorOf).
// The target is the name of the migration, and the code is 200, or 500 with
// the error. A write that fails is a warning. A failed install answers no
// result: its error names the migration that failed, with no module and no
// build, and the migrations that ran before it in the run have no entry.
func (c *Client) recordMigrations(
	ctx context.Context,
	req *job.Request,
	r *job.Response,
) {
	if req.Operation != installUpdate {
		return
	}
	var out struct {
		Migrations []install.Migration `json:"migrations"`
	}
	if m, ok := install.FailedMigration(r.Error); ok {
		out.Migrations = []install.Migration{m}
	} else if json.Unmarshal(r.Data, &out) != nil {
		return
	}
	actor := job.ActorOf(ctx)
	for _, m := range out.Migrations {
		summary := fmt.Sprintf("host=%s number=%d", r.Hostname, m.Number)
		if m.Module != "" {
			summary += fmt.Sprintf(" module=%s build=%s changes=%d", m.Module, m.Build,
				len(m.Changes))
		}
		code := http.StatusOK
		if m.State == string(migration.StateFailed) {
			code, summary = http.StatusInternalServerError, summary+" error="+m.Why
		}
		_ = c.recordChange(ctx, audit.Actor(actor.Kind), actor.Name,
			string(types.LocalActionInstallMigrate), m.Name, code, summary)
	}
}
