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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/osapi-io/osapi/pkg/sdk/client"
)

// sentJobs are the IDs of the jobs that the suite sent to its controller,
// as the answers of the controller give them. deleteJobs deletes them at
// the end of the run.
var sentJobs struct {
	sync.Mutex
	ids []string
}

// jobRecorder sends a request to the controller and records the job_id of
// its answer. The spec proxy sends each request of the suite through it:
// the CLI's, the SDK's, and the requests of runDirect, which the spec does
// not check.
type jobRecorder struct {
	next http.RoundTripper
}

func (t jobRecorder) RoundTrip(
	r *http.Request,
) (*http.Response, error) {
	resp, err := t.next.RoundTrip(r)
	if err != nil || !sendsJob(r) ||
		!strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		return resp, err
	}
	body, err := io.ReadAll(resp.Body)
	//nolint:errcheck // a close of a body that was read has nothing to tell
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	var answer struct {
		JobID string `json:"job_id"`
	}
	if json.Unmarshal(body, &answer) == nil && answer.JobID != "" {
		sentJobs.Lock()
		sentJobs.ids = append(sentJobs.ids, answer.JobID)
		sentJobs.Unlock()
	}

	return resp, nil
}

// sendsJob reports whether the answer to r can name a job that r sent. A
// read of a job or of the audit log names a job that it reads, which can be
// the job of a different run.
func sendsJob(
	r *http.Request,
) bool {
	path := r.URL.Path

	return strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/api/audit") &&
		(r.Method != http.MethodGet || !strings.HasPrefix(path, "/api/job"))
}

// deleteJobs deletes each job that the suite sent, with the job delete of
// the SDK, so that a run leaves the job list and the dashboard of its
// controller as it found them. A test that checks a refusal or an absence
// makes a failed job on purpose. It runs after the tests, so a test that
// reads the job of an earlier step reads it first. A job that a test
// deleted is not found, which is not an error. It returns 1 when it cannot
// delete a job.
func deleteJobs() int {
	sentJobs.Lock()
	ids := slices.Compact(slices.Sorted(slices.Values(sentJobs.ids)))
	sentJobs.ids = nil
	sentJobs.Unlock()
	if len(ids) == 0 {
		return 0
	}

	c := client.New(controllerURL, token, client.WithHTTPTransport(&certTransport{
		file: filepath.Join(keyDirOf(tempDir, "controller"), "api.crt"),
	}))
	failed := 0
	for _, id := range ids {
		var notFound *client.NotFoundError
		if err := c.Job.Delete(context.Background(), id); err != nil &&
			!errors.As(err, &notFound) {
			failed++
			fmt.Fprintf(os.Stderr, "delete the job %s: %v\n", id, err)
		}
	}
	fmt.Fprintf(os.Stderr, "integration: deleted %d of the %d jobs that the suite sent\n",
		len(ids)-failed, len(ids))
	if failed > 0 {
		return 1
	}

	return 0
}
