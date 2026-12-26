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
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/verify"
)

// verifyBehavior is OSAPI_INTEGRATION_BEHAVIOR: the one behavior whose
// reads and write examples the suite runs, or "" for each.
var verifyBehavior = os.Getenv("OSAPI_INTEGRATION_BEHAVIOR")

// verifies reports whether the suite runs the reads and the examples of b.
func verifies(
	b *behavior.Behavior,
) bool {
	return verifyBehavior == "" || b.Name == verifyBehavior
}

// runner is the runner of verify against the target, as osapi dsl
// behavior verify runs it: each command runs as runCLIStdin runs it, and
// goes to the log of the test.
func (s *BehaviorSmokeSuite) runner() verify.Runner {
	return verify.Runner{
		Run: func(_ context.Context, stdin string, args ...string) (string, string, int) {
			stdout, stderr, code := runCLIStdin(stdin, args...)
			s.T().Logf("%s: exit %d: %s", strings.Join(args, " "), code, stderr)
			s.T().Log(stdout)

			return stdout, stderr, code
		},
		Target:   target,
		Platform: s.platform(),
		Prefix:   s.prefix,
		Writes:   runWrites || os.Getenv("OSAPI_INTEGRATION_WRITE_BEHAVIORS") == "1",
		Dir:      s.T().TempDir(),
	}
}

// check keeps f for the report of verify, skips the subtest when f did not
// run, and fails it for each problem of f.
func (s *BehaviorSmokeSuite) check(
	f *verify.Finding,
) {
	s.findings = append(s.findings, f)
	if f.Skipped != "" {
		s.T().Skip(f.Skipped)
	}
	s.Empty(f.Problems)
}

// SetupSuite fails a run whose OSAPI_INTEGRATION_BEHAVIOR names no
// behavior: it would run nothing, and pass.
func (s *BehaviorSmokeSuite) SetupSuite() {
	s.started = time.Now()
	// The process ID makes two runs that start at once differ.
	s.prefix = fmt.Sprintf("int-%d-%06d-", os.Getpid(), time.Now().UnixNano()%1_000_000)
	if verifyBehavior != "" && behavior.Lookup(verifyBehavior) == nil {
		s.FailNow("OSAPI_INTEGRATION_BEHAVIOR names no behavior: " + verifyBehavior)
	}
}

// TearDownSuite prints the report of verify, as osapi dsl behavior verify
// --json prints it: each example that failed or that the agent's policy
// recorded, with the declaration that its evidence points to. It reads the
// records of the policy as root on the target: over
// OSAPI_INTEGRATION_HOST_SHELL, such as the lab's
// `ssh -F .lab/ssh/config ubuntu-1`, against a deployment; or on this host
// when the suite runs its own server.
func (s *BehaviorSmokeSuite) TearDownSuite() {
	shell := strings.Fields(os.Getenv("OSAPI_INTEGRATION_HOST_SHELL"))
	var records []verify.Record
	from := "not read: set OSAPI_INTEGRATION_HOST_SHELL to the command that reaches the target"
	if len(shell) > 0 || os.Getenv("OSAPI_INTEGRATION_OSAPIFILE") == "" {
		records, from = verify.Records(context.Background(), verify.Output, shell, os.Geteuid(),
			s.started)
	}
	scope := "each behavior"
	if verifyBehavior != "" {
		scope = verifyBehavior
	}
	// A report is JSON data.
	//nolint:errcheck // see above
	out, _ := json.MarshalIndent(verify.NewReport(scope, target, from, s.findings, records),
		"", "  ")
	fmt.Fprintf(os.Stderr, "\nthe report of verify:\n%s\n", out)
}
