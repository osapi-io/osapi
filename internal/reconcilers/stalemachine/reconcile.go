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

package stalemachine

import (
	"context"
	"strings"

	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconcile deletes the machine of the key, accepted.<machine ID>, when it
// has not reported for d.After. A machine with a deadline that is not past
// runs again at that deadline. It frees the record of a name, name.<the name
// in base64>, that no admitted machine has, and runs a record that is younger
// than d.Grace again when it is older. A read that fails runs again after a
// backoff.
func Reconcile(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
) (reconciler.Result, error) {
	if strings.HasPrefix(r.Key, admission.NameKVPrefix) {
		wait, err := d.Names.FreeStaleName(ctx, "reconciler:"+name, r.Key, d.Grace)

		return reconciler.Result{RequeueAfter: wait}, err
	}
	if d.Admission == nil {
		return reconciler.Result{}, nil
	}
	_, machineID, _ := strings.Cut(r.Key, ".")
	wait, err := d.Admission.DeleteStale(ctx, d.Seen, machineID, d.After)

	return reconciler.Result{RequeueAfter: wait}, err
}
