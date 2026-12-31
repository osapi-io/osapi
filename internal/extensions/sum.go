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

package extensions

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/mod/module"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// tracerName is the tracer of the lookups in the checksum database.
const tracerName = "osapi-extensions"

// sumDB is the URL of the Go checksum database, which a test replaces.
var sumDB = "https://sum.golang.org"

// sumClient asks the checksum database. A lookup that takes longer than its
// timeout is a log that cannot be reached.
var sumClient = &http.Client{Timeout: 3 * time.Second}

// How long a status stays in the cache: an answer of the log for an hour,
// and a lookup that failed for five minutes, so a log that cannot be
// reached does not hold each request.
const (
	answerFor  = time.Hour
	failureFor = 5 * time.Minute
)

// now is time.Now, which a test replaces.
var now = time.Now

var (
	cacheMu sync.Mutex
	cache   = map[string]cached{}
)

// cached is the status of a hash, until a time.
type cached struct {
	status types.SumStatus
	until  time.Time
}

// Verify is items, each with what the Go checksum database says of its
// hash: devel for a module with no hash, verified when the public log has
// the hash for the module at its version, and private when it does not, or
// when the log cannot be reached. A module of GONOSUMDB, or of GOPRIVATE
// when GONOSUMDB is empty, and each module when GOSUMDB is off, is private
// with no lookup: the path of a private module does not leave the process.
func Verify(
	ctx context.Context,
	items []types.Extension,
) []types.Extension {
	out := slices.Clone(items)
	for i := range out {
		out[i].SumStatus = status(ctx, out[i])
	}

	return out
}

// status is the status of the hash of e, from the cache or from the log.
func status(
	ctx context.Context,
	e types.Extension,
) types.SumStatus {
	switch {
	case e.Sum == "":
		return types.SumDevel
	case os.Getenv("GOSUMDB") == "off" || module.MatchPrefixPatterns(noSumDB(), e.Module):
		return types.SumPrivate
	}
	key := e.Module + "@" + e.ModuleVersion + " " + e.Sum
	cacheMu.Lock()
	c, ok := cache[key]
	cacheMu.Unlock()
	if ok && now().Before(c.until) {
		return c.status
	}
	s, err := lookup(ctx, e)
	c = cached{status: s, until: now().Add(answerFor)}
	if err != nil {
		c.until = now().Add(failureFor)
	}
	cacheMu.Lock()
	cache[key] = c
	cacheMu.Unlock()

	return s
}

// noSumDB are the patterns of the modules that the checksum database does
// not check, as the go command reads them.
func noSumDB() string {
	if v := os.Getenv("GONOSUMDB"); v != "" {
		return v
	}

	return os.Getenv("GOPRIVATE")
}

// lookup asks the log for the module of e at its version, in an
// extension.sum.lookup span: verified when the log has the hash of e. A log
// that does not have the module answers 404 or 410, which is private and
// no error. Any other answer is private, and the error.
//
// shortcut: it trusts the TLS of the log and does not check the proof of
// inclusion of the record; use the client of golang.org/x/mod/sumdb when
// a status must hold against a log server that lies.
func lookup(
	ctx context.Context,
	e types.Extension,
) (_ types.SumStatus, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "extension.sum.lookup",
		trace.WithAttributes(
			attribute.String("osapi.extension.module", e.Module),
			attribute.String("osapi.extension.module_version", e.ModuleVersion),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	path, err := module.EscapePath(e.Module)
	if err != nil {
		return types.SumPrivate, err
	}
	version, err := module.EscapeVersion(e.ModuleVersion)
	if err != nil {
		return types.SumPrivate, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		sumDB+"/lookup/"+path+"@"+version, nil)
	if err != nil {
		return types.SumPrivate, err
	}
	resp, err := sumClient.Do(req)
	if err != nil {
		return types.SumPrivate, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusGone:
		return types.SumPrivate, nil
	default:
		return types.SumPrivate, fmt.Errorf("the checksum database answered %s", resp.Status)
	}
	// A record is a few lines; a larger answer is not a record.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return types.SumPrivate, err
	}
	want := e.Module + " " + e.ModuleVersion + " " + e.Sum
	for line := range strings.Lines(string(body)) {
		if strings.TrimSpace(line) == want {
			return types.SumVerified, nil
		}
	}

	return types.SumPrivate, nil
}
