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

package behavior

import (
	"context"
	"io"
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// MaxLimit is the most items of a list on each host that a request can ask
// for.
const MaxLimit = behavior.MaxLimit

// JobCreated is when the controller made the job that runs in ctx, or the
// zero time when no job runs.
func JobCreated(
	ctx context.Context,
) time.Time {
	return behavior.JobCreated(ctx)
}

// TemplateData is the data of a template that a behavior renders, such as
// a file of a configuration with the facts of the host in it.
type TemplateData struct {
	// Facts are the facts of the host, or nil.
	Facts *types.Facts
	// Vars are the variables that the input of the call gives.
	Vars map[string]string
	// Hostname is the hostname of the host.
	Hostname string
}

// Render renders text, a Go template, with data. A key that data does not
// have is an error, not an empty value.
func Render(
	text string,
	data TemplateData,
) (string, error) {
	return behavior.Render(text, behavior.TemplateData(data))
}

// RenderTo renders text, a Go template, with data to w, as Render does. A
// writer with a limit stops the render at its error.
func RenderTo(
	w io.Writer,
	text string,
	data TemplateData,
) error {
	return behavior.RenderTo(w, text, behavior.TemplateData(data))
}
