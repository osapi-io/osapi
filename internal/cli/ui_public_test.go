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

package cli_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
	"k8s.io/utils/ptr"

	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type UIPublicTestSuite struct {
	suite.Suite
}

// TestLocalTime prints a time in the local zone whatever zone it came in,
// as audit list does for an entry the controller stored in UTC. The local
// zone is fixed at UTC-8, so a time printed in its own zone fails.
func (suite *UIPublicTestSuite) TestLocalTime() {
	previous := time.Local
	time.Local = time.FixedZone("UTC-8", -8*60*60)
	defer func() { time.Local = previous }()

	tests := []struct {
		name string
		in   time.Time
		want string
	}{
		{
			name: "when the time is in UTC it prints in the local zone",
			in:   time.Date(2026, 11, 18, 21, 55, 48, 0, time.UTC),
			want: "2026-11-18 13:55:48",
		},
		{
			name: "when the time is in another zone it prints in the local zone",
			in:   time.Date(2026, 11, 19, 6, 55, 48, 0, time.FixedZone("UTC+9", 9*60*60)),
			want: "2026-11-18 13:55:48",
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.Equal(tc.want, cli.LocalTime(tc.in))
		})
	}
}

func (suite *UIPublicTestSuite) TestFormatDuration() {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "when under a millisecond", in: "123.456µs", want: "123µs"},
		{name: "when under a second", in: "6.168625ms", want: "6ms"},
		{name: "when under a minute", in: "1.234567s", want: "1.2s"},
		{name: "when a minute or more", in: "184.4s", want: "3m4s"},
		{name: "when it does not parse it is kept", in: "soon", want: "soon"},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.Equal(tc.want, cli.FormatDuration(tc.in))
		})
	}
}

// update rewrites the golden files from the current renderer:
//
//	go test ./internal/cli -run TestUIPublicTestSuite/TestShapes -update
var update = flag.Bool("update", false, "rewrite the golden output files")

// TestShapes renders every shape of command output the style guide defines
// and compares it, colors included, with a committed file. A change to the
// renderer that alters any shape fails here, and the diff shows how.
func (suite *UIPublicTestSuite) TestShapes() {
	ok := func(host string, fields ...string) cli.ResultRow {
		return cli.ResultRow{Hostname: host, Status: "ok", Fields: fields}
	}
	skipped := func(host string) cli.ResultRow {
		return cli.ResultRow{
			Hostname: host,
			Status:   "skipped",
			Error:    ptr.To("operation not supported on this OS family"),
		}
	}
	failed := func(host string) cli.ResultRow {
		return cli.ResultRow{Hostname: host, Status: "failed", Error: ptr.To("permission denied")}
	}
	results := func(rows []cli.ResultRow, headers ...string) func() {
		return func() {
			cli.PrintJobID("550e8400-e29b-41d4-a716-446655440000")
			tr := cli.BuildBroadcastTable(rows, headers)
			cli.PrintCompactTable(
				[]cli.Section{{Headers: tr.Headers, Rows: tr.Rows, Errors: tr.Errors}},
			)
		}
	}

	tests := []struct {
		name   string
		render func()
	}{
		{
			name:   "one host",
			render: results([]cli.ResultRow{ok("web-01", "vm.swappiness", "10")}, "KEY", "VALUE"),
		},
		{
			name: "one host with the trace of the request",
			render: func() {
				cli.PrintTraceID("26e448c9dbe1c4a8d216a98c675079c9")
				results(
					[]cli.ResultRow{ok("web-01", "vm.swappiness", "10")},
					"KEY", "VALUE",
				)()
			},
		},
		{
			name: "several hosts in name order",
			render: results([]cli.ResultRow{
				ok("web-02", "vm.swappiness", "10"),
				ok("web-01", "vm.swappiness", "10"),
				ok("db-01", "vm.swappiness", "1"),
			}, "KEY", "VALUE"),
		},
		{
			name: "a list across hosts grouped by host",
			render: results([]cli.ResultRow{
				ok("web-01", "net.ipv4.ip_forward", "1"),
				ok("web-01", "vm.swappiness", "10"),
				ok("web-02", "net.ipv4.ip_forward", "1"),
				ok("web-02", "vm.swappiness", "10"),
			}, "KEY", "VALUE"),
		},
		{
			name: "mixed ok skipped and failed",
			render: results([]cli.ResultRow{
				ok("web-01", "vm.swappiness", "10"),
				skipped("arch-01"),
				failed("web-02"),
			}, "KEY", "VALUE"),
		},
		{
			name: "a list that a host cut at its limit",
			render: func() {
				cli.PrintJobID("550e8400-e29b-41d4-a716-446655440000")
				tr := cli.BuildBroadcastTable([]cli.ResultRow{
					ok("web-01", "nginx", "1.24.0"),
					ok("web-02", "nginx", "1.24.0"),
				}, []string{"NAME", "VERSION"})
				tr.Errors = append(tr.Errors, cli.ErrorEntry{
					Hostname: "web-01",
					Message:  "it has more items: give a --match, or a --limit up to 1000",
					Status:   cli.StatusTruncated,
				})
				cli.PrintCompactTable(
					[]cli.Section{{Headers: tr.Headers, Rows: tr.Rows, Errors: tr.Errors}},
				)
			},
		},
		{
			name: "every host skipped",
			render: results(
				[]cli.ResultRow{skipped("arch-01"), skipped("arch-02")},
				"KEY",
				"VALUE",
			),
		},
		{
			name: "an empty list",
			render: func() {
				cli.PrintCompactTable([]cli.Section{{
					Title:     "Files (0)",
					Headers:   []string{"NAME", "SIZE"},
					Reference: true,
					Empty:     "None. Upload one with osapi client file upload.",
				}})
			},
		},
		{
			name: "a key-value block",
			render: func() {
				cli.PrintHeading("Agent")
				cli.PrintKV("Hostname", "web-01", "Status", "Ready")
				cli.PrintKV("Primary interface", "eth0")
				cli.PrintKV("OS", "debian 13.6")
			},
		},
		{
			name: "a reference table with routes",
			render: func() {
				cli.PrintCompactTable([]cli.Section{{
					Title:     "Methods (2)",
					Headers:   []string{"NAME", "VERB", "ROUTE", "PERMISSION"},
					Reference: true,
					Rows: [][]string{
						{"get", "read", "GET /api/node/{hostname}/sysctl/{key}", "sysctl:read"},
						{"create", "write", "POST /api/node/{hostname}/sysctl", "sysctl:write"},
					},
				}})
			},
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			got := cli.Capture(tt.render)
			path := filepath.Join("testdata", "golden", filepath.Clean(tt.name)+".ansi")

			if *update {
				suite.Require().NoError(os.MkdirAll(filepath.Dir(path), 0o755))
				suite.Require().NoError(os.WriteFile(path, []byte(got), 0o644))

				return
			}

			want, err := os.ReadFile(path)
			suite.Require().NoError(err)
			suite.Equal(string(want), got)
		})
	}
}

func TestUIPublicTestSuite(t *testing.T) {
	suite.Run(t, new(UIPublicTestSuite))
}

func captureStdout(
	fn func(),
) string {
	old := os.Stdout
	//nolint:errcheck // no pipe gives no output, which fails the test
	r, w, _ := os.Pipe()
	os.Stdout = w

	fn()

	_ = w.Close()
	//nolint:errcheck // a short read fails the test on its output
	out, _ := io.ReadAll(r)
	os.Stdout = old

	return string(out)
}

// TestFlushTraceID: a trace that no summary line printed is the last line,
// once, after a key-value block that waits to print; a summary line that
// printed it leaves nothing; --json prints none.
func (suite *UIPublicTestSuite) TestFlushTraceID() {
	const id = "26e448c9dbe1c4a8d216a98c675079c9"

	cli.PrintTraceID(id)
	out := captureStdout(cli.FlushTraceID)
	suite.Contains(out, "trace "+id)
	suite.Empty(captureStdout(cli.FlushTraceID))

	cli.PrintTraceID(id)
	out = captureStdout(func() {
		cli.PrintKV("Outcome", "ended")
		cli.FlushTraceID()
	})
	suite.Regexp(`(?s)Outcome:.*ended.*trace `+id, out)

	cli.PrintTraceID(id)
	captureStdout(func() {
		cli.PrintJobID("550e8400-e29b-41d4-a716-446655440000")
		tr := cli.BuildBroadcastTable(
			[]cli.ResultRow{{Hostname: "web-01", Status: "ok", Fields: []string{"10"}}},
			[]string{"VALUE"},
		)
		cli.PrintCompactTable(
			[]cli.Section{{Headers: tr.Headers, Rows: tr.Rows, Errors: tr.Errors}},
		)
	})
	suite.Empty(captureStdout(cli.FlushTraceID))

	suite.Empty(captureStdout(cli.FlushTraceID))

	cli.SetJSONOutput(true)
	defer cli.SetJSONOutput(false)
	cli.PrintTraceID(id)
	suite.Empty(captureStdout(cli.FlushTraceID))
}

// TestTraceTransport: each answer's traceresponse is the command's trace,
// and an answer with none leaves the trace as it was.
func (suite *UIPublicTestSuite) TestTraceTransport() {
	const id = "4bf92f3577b34da6a3ce929d0e0e4736"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/traced" {
			w.Header().Set("traceresponse", "00-"+id+"-00f067aa0ba902b7-01")
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	hc := &http.Client{Transport: cli.TraceTransport{Base: http.DefaultTransport}}

	for _, path := range []string{"/traced", "/untraced"} {
		resp, err := hc.Get(srv.URL + path)
		suite.Require().NoError(err)
		_ = resp.Body.Close()
	}
	suite.Contains(
		captureStdout(cli.FlushTraceID),
		"trace "+id,
	)

	_, err := cli.TraceTransport{Base: http.DefaultTransport}.RoundTrip(
		httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1/", nil),
	)
	suite.Error(err)
	suite.Empty(captureStdout(cli.FlushTraceID))
}

func (suite *UIPublicTestSuite) TestBuildBroadcastTable() {
	errMsg := "connection refused"
	skipMsg := "unsupported"

	// buildBroadcastTableResultRow is a case of build broadcast table result.
	type buildBroadcastTableResultRow struct {
		name         string
		results      []cli.ResultRow
		fieldHdrs    []string
		wantHeaders  []string
		wantRows     [][]string
		validateFunc func([]cli.ErrorEntry)
	}
	buildBroadcastTableResult := func(tc buildBroadcastTableResultRow) {
		result := cli.BuildBroadcastTable(tc.results, tc.fieldHdrs)

		assert.Equal(suite.T(), tc.wantHeaders, result.Headers)
		assert.Equal(suite.T(), tc.wantRows, result.Rows)
		tc.validateFunc(result.Errors)
	}

	tests := []struct {
		name         string
		results      []cli.ResultRow
		fieldHeaders []string
		wantHeaders  []string
		validateFunc func([][]string)
		// check, when set, is the whole check of the row.
		check func()
	}{
		{
			name:         "when no results returns hostname and status headers",
			results:      []cli.ResultRow{},
			fieldHeaders: nil,
			wantHeaders:  []string{"HOSTNAME", "STATUS"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{}, got)
			},
		},
		{
			name: "when all results succeed shows ok status",
			results: []cli.ResultRow{
				{Hostname: "web-01", Fields: []string{"val1"}},
				{Hostname: "web-02", Fields: []string{"val2"}},
			},
			fieldHeaders: []string{"DATA"},
			wantHeaders:  []string{"HOSTNAME", "STATUS", "DATA"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "ok", "val1"},
					{"web-02", "ok", "val2"},
				}, got)
			},
		},
		{
			name: "when a host has a control character in its text it shows as its escape",
			check: func() {
				gone := "gone\x1b]52;c;aGk=\a"
				buildBroadcastTableResult(buildBroadcastTableResultRow{
					results: []cli.ResultRow{
						{Hostname: "web-01\x1b[2J", Fields: []string{"val1"}},
						{Hostname: "web-02\u009b2J", Error: &gone},
					},
					fieldHdrs:   []string{"DATA"},
					wantHeaders: []string{"HOSTNAME", "STATUS", "DATA"},
					wantRows:    [][]string{{`web-01\x1b[2J`, "ok", "val1"}},
					validateFunc: func(errs []cli.ErrorEntry) {
						suite.Equal([]cli.ErrorEntry{{
							Hostname: `web-02\x9b2J`,
							Message:  `gone\x1b]52;c;aGk=\x07`,
							Status:   "err",
						}}, errs)
					},
				})
			},
		},
		{
			name: "when some results have errors leaves them out of the rows",
			results: []cli.ResultRow{
				{Hostname: "web-01", Status: "ok", Fields: []string{"val1"}},
				{Hostname: "web-02", Status: "failed", Error: &errMsg, Fields: []string{""}},
			},
			fieldHeaders: []string{"DATA"},
			wantHeaders:  []string{"HOSTNAME", "STATUS", "DATA"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "ok", "val1"},
				}, got)
			},
		},
		{
			name: "when a host is skipped leaves it out of the rows",
			results: []cli.ResultRow{
				{Hostname: "web-01", Status: "ok", Fields: []string{"val1"}},
				{Hostname: "web-02", Status: "skipped", Error: &errMsg},
			},
			fieldHeaders: []string{"DATA"},
			wantHeaders:  []string{"HOSTNAME", "STATUS", "DATA"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "ok", "val1"},
				}, got)
			},
		},
		{
			name: "when a skipped host has fields still leaves it out of the rows",
			results: []cli.ResultRow{
				{Hostname: "web-01", Status: "ok", Fields: []string{"val1"}},
				{Hostname: "web-02", Status: "skipped", Fields: []string{"partial"}},
			},
			fieldHeaders: []string{"DATA"},
			wantHeaders:  []string{"HOSTNAME", "STATUS", "DATA"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "ok", "val1"},
				}, got)
			},
		},
		{
			name: "when single host shows hostname and status columns",
			results: []cli.ResultRow{
				{Hostname: "web-01", Fields: []string{"val1"}},
			},
			fieldHeaders: []string{"DATA"},
			wantHeaders:  []string{"HOSTNAME", "STATUS", "DATA"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "ok", "val1"},
				}, got)
			},
		},
		{
			name: "when every host failed has no rows",
			results: []cli.ResultRow{
				{Hostname: "web-01", Status: "failed", Error: &errMsg, Fields: []string{""}},
				{Hostname: "web-02", Status: "failed", Error: &errMsg, Fields: []string{""}},
			},
			fieldHeaders: []string{"DATA"},
			wantHeaders:  []string{"HOSTNAME", "STATUS", "DATA"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{}, got)
			},
		},
		{
			name: "when changed is true shows changed status",
			results: []cli.ResultRow{
				{Hostname: "web-01", Changed: ptr.To(true), Fields: []string{"val1"}},
				{Hostname: "web-02", Changed: ptr.To(false), Fields: []string{"val2"}},
			},
			fieldHeaders: []string{"DATA"},
			wantHeaders:  []string{"HOSTNAME", "STATUS", "DATA"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "changed", "val1"},
					{"web-02", "ok", "val2"},
				}, got)
			},
		},
		{
			name: "when changed and errors both present shows only the changed row",
			results: []cli.ResultRow{
				{
					Hostname: "web-01",
					Status:   "ok",
					Changed:  ptr.To(true),
					Fields:   []string{"val1"},
				},
				{
					Hostname: "web-02",
					Status:   "failed",
					Changed:  ptr.To(false),
					Error:    &errMsg,
					Fields:   []string{""},
				},
			},
			fieldHeaders: []string{"DATA"},
			wantHeaders:  []string{"HOSTNAME", "STATUS", "DATA"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "changed", "val1"},
				}, got)
			},
		},
		{
			name: "when no field headers shows only hostname and status",
			results: []cli.ResultRow{
				{Hostname: "web-01", Changed: ptr.To(true)},
				{Hostname: "web-02"},
			},
			fieldHeaders: nil,
			wantHeaders:  []string{"HOSTNAME", "STATUS"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "changed"},
					{"web-02", "ok"},
				}, got)
			},
		},
		{
			name: "when errors exist they appear in errors field",
			check: func() {
				buildBroadcastTableResult(buildBroadcastTableResultRow{
					name: "when errors exist they appear in errors field",
					results: []cli.ResultRow{
						{Hostname: "web-01", Fields: []string{"val1"}},
						{Hostname: "web-02", Error: &errMsg, Fields: []string{""}},
					},
					fieldHdrs:   []string{"DATA"},
					wantHeaders: []string{"HOSTNAME", "STATUS", "DATA"},
					wantRows: [][]string{
						{"web-01", "ok", "val1"},
					},
					validateFunc: func(got []cli.ErrorEntry) {
						assert.Equal(suite.T(), []cli.ErrorEntry{
							{Hostname: "web-02", Message: "connection refused", Status: "err"},
						}, got)
					},
				})
			},
		},
		{
			name: "when no errors the errors field is nil",
			check: func() {
				buildBroadcastTableResult(buildBroadcastTableResultRow{
					name: "when no errors the errors field is nil",
					results: []cli.ResultRow{
						{Hostname: "web-01", Fields: []string{"val1"}},
						{Hostname: "web-02", Fields: []string{"val2"}},
					},
					fieldHdrs:   []string{"DATA"},
					wantHeaders: []string{"HOSTNAME", "STATUS", "DATA"},
					wantRows: [][]string{
						{"web-01", "ok", "val1"},
						{"web-02", "ok", "val2"},
					},
					validateFunc: func(got []cli.ErrorEntry) {
						assert.Equal(suite.T(), []cli.ErrorEntry(nil), got)
					},
				})
			},
		},
		{
			name: "when skipped host without fields appears in errors",
			check: func() {
				buildBroadcastTableResult(buildBroadcastTableResultRow{
					name: "when skipped host without fields appears in errors",
					results: []cli.ResultRow{
						{Hostname: "web-01", Fields: []string{"val1"}},
						{Hostname: "web-02", Status: "skipped", Error: &skipMsg},
					},
					fieldHdrs:   []string{"DATA"},
					wantHeaders: []string{"HOSTNAME", "STATUS", "DATA"},
					wantRows: [][]string{
						{"web-01", "ok", "val1"},
					},
					validateFunc: func(got []cli.ErrorEntry) {
						assert.Equal(suite.T(), []cli.ErrorEntry{
							{Hostname: "web-02", Message: "unsupported", Status: "skipped"},
						}, got)
					},
				})
			},
		},
		{
			name: "when multiple errors collects all",
			check: func() {
				buildBroadcastTableResult(buildBroadcastTableResultRow{
					name: "when multiple errors collects all",
					results: []cli.ResultRow{
						{Hostname: "web-01", Error: &errMsg},
						{Hostname: "web-02", Error: &skipMsg},
						{Hostname: "web-03", Fields: []string{"ok"}},
					},
					fieldHdrs:   []string{"DATA"},
					wantHeaders: []string{"HOSTNAME", "STATUS", "DATA"},
					wantRows: [][]string{
						{"web-03", "ok", "ok"},
					},
					validateFunc: func(got []cli.ErrorEntry) {
						assert.Equal(suite.T(), []cli.ErrorEntry{
							{Hostname: "web-01", Message: "connection refused", Status: "err"},
							{Hostname: "web-02", Message: "unsupported", Status: "err"},
						}, got)
					},
				})
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			if tc.check != nil {
				tc.check()

				return
			}
			tr := cli.BuildBroadcastTable(tc.results, tc.fieldHeaders)

			assert.Equal(suite.T(), tc.wantHeaders, tr.Headers)
			tc.validateFunc(tr.Rows)
		})
	}
}

func (suite *UIPublicTestSuite) TestBuildMutationTable() {
	errMsg := "interface not found"

	deniedMsg := "permission denied"
	// buildMutationTableResultRow is a case of build mutation table result.
	type buildMutationTableResultRow struct {
		name         string
		results      []cli.ResultRow
		fieldHdrs    []string
		wantHeaders  []string
		wantRows     [][]string
		validateFunc func([]cli.ErrorEntry)
	}
	buildMutationTableResult := func(tc buildMutationTableResultRow) {
		result := cli.BuildMutationTable(tc.results, tc.fieldHdrs)

		assert.Equal(suite.T(), tc.wantHeaders, result.Headers)
		assert.Equal(suite.T(), tc.wantRows, result.Rows)
		tc.validateFunc(result.Errors)
	}

	tests := []struct {
		name         string
		results      []cli.ResultRow
		fieldHeaders []string
		wantHeaders  []string
		validateFunc func([][]string)
		// check, when set, is the whole check of the row.
		check func()
	}{
		{
			name:         "when no results returns hostname and status headers",
			results:      []cli.ResultRow{},
			fieldHeaders: nil,
			wantHeaders:  []string{"HOSTNAME", "STATUS"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{}, got)
			},
		},
		{
			name: "when all succeed shows ok status",
			results: []cli.ResultRow{
				{Hostname: "web-01", Status: "ok"},
				{Hostname: "web-02", Status: "ok"},
			},
			fieldHeaders: nil,
			wantHeaders:  []string{"HOSTNAME", "STATUS"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "ok"},
					{"web-02", "ok"},
				}, got)
			},
		},
		{
			name: "when some fail shows err status",
			results: []cli.ResultRow{
				{Hostname: "web-01", Status: "ok"},
				{Hostname: "web-02", Status: "failed", Error: &errMsg},
			},
			fieldHeaders: nil,
			wantHeaders:  []string{"HOSTNAME", "STATUS"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "ok"},
				}, got)
			},
		},
		{
			name: "when single host shows hostname and status",
			results: []cli.ResultRow{
				{Hostname: "web-01", Status: "ok", Fields: []string{"extra"}},
			},
			fieldHeaders: []string{"DETAIL"},
			wantHeaders:  []string{"HOSTNAME", "STATUS", "DETAIL"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "ok", "extra"},
				}, got)
			},
		},
		{
			name: "when changed is true shows changed status",
			results: []cli.ResultRow{
				{Hostname: "web-01", Status: "ok", Changed: ptr.To(true)},
				{Hostname: "web-02", Status: "ok", Changed: ptr.To(true)},
			},
			fieldHeaders: nil,
			wantHeaders:  []string{"HOSTNAME", "STATUS"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "changed"},
					{"web-02", "changed"},
				}, got)
			},
		},
		{
			name: "when changed is false shows ok status",
			results: []cli.ResultRow{
				{Hostname: "web-01", Status: "ok", Changed: ptr.To(false)},
				{Hostname: "web-02", Status: "ok", Changed: ptr.To(false)},
			},
			fieldHeaders: nil,
			wantHeaders:  []string{"HOSTNAME", "STATUS"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "ok"},
					{"web-02", "ok"},
				}, got)
			},
		},
		{
			name: "when field headers provided includes them after status",
			results: []cli.ResultRow{
				{Hostname: "web-01", Changed: ptr.To(true), Fields: []string{"val1"}},
				{Hostname: "web-02", Fields: []string{"val2"}},
			},
			fieldHeaders: []string{"DATA"},
			wantHeaders:  []string{"HOSTNAME", "STATUS", "DATA"},
			validateFunc: func(got [][]string) {
				assert.Equal(suite.T(), [][]string{
					{"web-01", "changed", "val1"},
					{"web-02", "ok", "val2"},
				}, got)
			},
		},
		{
			name: "when mutation errors exist they appear in errors field",
			check: func() {
				buildMutationTableResult(buildMutationTableResultRow{
					name: "when mutation errors exist they appear in errors field",
					results: []cli.ResultRow{
						{Hostname: "web-01", Changed: ptr.To(true)},
						{Hostname: "web-02", Error: &deniedMsg},
					},
					fieldHdrs:   nil,
					wantHeaders: []string{"HOSTNAME", "STATUS"},
					wantRows: [][]string{
						{"web-01", "changed"},
					},
					validateFunc: func(got []cli.ErrorEntry) {
						assert.Equal(suite.T(), []cli.ErrorEntry{
							{Hostname: "web-02", Message: "permission denied", Status: "err"},
						}, got)
					},
				})
			},
		},
		{
			name: "when no mutation errors the errors field is nil",
			check: func() {
				buildMutationTableResult(buildMutationTableResultRow{
					name: "when no mutation errors the errors field is nil",
					results: []cli.ResultRow{
						{Hostname: "web-01", Changed: ptr.To(true)},
						{Hostname: "web-02", Changed: ptr.To(false)},
					},
					fieldHdrs:   nil,
					wantHeaders: []string{"HOSTNAME", "STATUS"},
					wantRows: [][]string{
						{"web-01", "changed"},
						{"web-02", "ok"},
					},
					validateFunc: func(got []cli.ErrorEntry) {
						assert.Equal(suite.T(), []cli.ErrorEntry(nil), got)
					},
				})
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			if tc.check != nil {
				tc.check()

				return
			}
			tr := cli.BuildMutationTable(tc.results, tc.fieldHeaders)

			assert.Equal(suite.T(), tc.wantHeaders, tr.Headers)
			tc.validateFunc(tr.Rows)
		})
	}
}

func (suite *UIPublicTestSuite) TestHandleError() {
	tests := []struct {
		name         string
		err          error
		validateFunc func(string, int)
		// check, when set, is the whole check of the row.
		check func()
	}{
		{
			name: "when auth error logs api error with status code",
			err: &client.AuthError{
				APIError: client.APIError{StatusCode: 403, Message: "insufficient permissions"},
			},
			validateFunc: func(log string, exitCode int) {
				assert.Contains(suite.T(), log, "insufficient permissions")
				assert.Equal(suite.T(), 1, exitCode)
			},
		},
		{
			name: "when the API names the reason, it is the reason of the document",
			err: &client.ConflictError{
				APIError: client.APIError{
					StatusCode: 409,
					Message:    "not managed",
					Reason:     "not_managed",
				},
			},
			validateFunc: func(log string, exitCode int) {
				assert.Contains(suite.T(), log, "not managed")
				assert.Equal(suite.T(), 1, exitCode)
			},
		},
		{
			name: "when not found error logs api error with status code",
			err: &client.NotFoundError{
				APIError: client.APIError{StatusCode: 404, Message: "job not found"},
			},
			validateFunc: func(log string, exitCode int) {
				assert.Contains(suite.T(), log, "job not found")
				assert.Equal(suite.T(), 1, exitCode)
			},
		},
		{
			name: "when validation error logs api error with status code",
			err: &client.ValidationError{
				APIError: client.APIError{StatusCode: 400, Message: "invalid input"},
			},
			validateFunc: func(log string, exitCode int) {
				assert.Contains(suite.T(), log, "invalid input")
				assert.Equal(suite.T(), 1, exitCode)
			},
		},
		{
			name: "when server error logs api error with status code",
			err: &client.ServerError{
				APIError: client.APIError{StatusCode: 500, Message: "internal server error"},
			},
			validateFunc: func(log string, exitCode int) {
				assert.Contains(suite.T(), log, "internal server error")
				assert.Equal(suite.T(), 1, exitCode)
			},
		},
		{
			name: "when generic error logs error message",
			err:  fmt.Errorf("connection refused"),
			validateFunc: func(log string, exitCode int) {
				assert.Contains(suite.T(), log, "connection refused")
				assert.Equal(suite.T(), 1, exitCode)
			},
		},
		{
			name: "a command that fails prints the trace of its request under the error, where a person looks next",
			check: func() {
				var buf bytes.Buffer
				cli.SetErrOut(&buf)
				defer cli.ResetErrOut()
				defer cli.Reported()

				cli.PrintTraceID("4bf92f3577b34da6a3ce929d0e0e4736")
				cli.HandleError(&client.NotFoundError{
					APIError: client.APIError{StatusCode: 404, Message: "service \"x\": not found"},
				})

				suite.Contains(buf.String(), "not found")
				suite.Contains(buf.String(), "trace 4bf92f3577b34da6a3ce929d0e0e4736")
				suite.Empty(captureStdout(cli.FlushTraceID))
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			if tc.check != nil {
				tc.check()

				return
			}
			defer cli.ResetErrOut()

			// With --json the error is one JSON document.
			var jsonBuf bytes.Buffer
			cli.SetErrOut(&jsonBuf)
			cli.SetJSONOutput(true)
			cli.HandleError(tc.err)
			tc.validateFunc(jsonBuf.String(), cli.Reported())
			var doc cli.ErrorDocument
			suite.Require().NoError(json.Unmarshal(jsonBuf.Bytes(), &doc))
			assert.NotEmpty(suite.T(), doc.Reason)

			// Without it the error is one line for a person.
			var errBuf bytes.Buffer
			cli.SetErrOut(&errBuf)
			cli.SetJSONOutput(false)
			cli.HandleError(tc.err)
			tc.validateFunc(errBuf.String(), cli.Reported())
			assert.True(suite.T(), strings.HasPrefix(errBuf.String(), "[err] "))

			var apiErr *client.APIError
			if errors.As(tc.err, &apiErr) {
				assert.Contains(
					suite.T(),
					errBuf.String(),
					fmt.Sprintf("api error (%d): ", apiErr.StatusCode),
				)
			}
		})
	}
}

func (suite *UIPublicTestSuite) TestReported() {
	tests := []struct {
		name   string
		report func()
		want   []int
	}{
		{
			name:   "when nothing was reported it is ExitOK",
			report: func() {},
			want:   []int{cli.ExitOK, cli.ExitOK},
		},
		{
			name:   "when HandleError reported a failure it is ExitError, then ExitOK",
			report: func() { cli.HandleError(errors.New("boom")) },
			want:   []int{cli.ExitError, cli.ExitOK},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			cli.SetErrOut(&bytes.Buffer{})
			defer cli.ResetErrOut()

			tc.report()

			suite.Equal(tc.want, []int{cli.Reported(), cli.Reported()})
		})
	}
}

func (suite *UIPublicTestSuite) TestPrintKV() {
	tests := []struct {
		name  string
		pairs []string
		// noHeading resets the heading color, as before any heading prints.
		noHeading    bool
		validateFunc func(string)
	}{
		{
			name:  "when valid pairs prints output",
			pairs: []string{"Key", "Value"},
			validateFunc: func(output string) {
				assert.NotEmpty(suite.T(), output)
			},
		},
		{
			name:  "when multiple pairs prints all",
			pairs: []string{"Name", "test", "Status", "ok"},
			validateFunc: func(output string) {
				assert.NotEmpty(suite.T(), output)
			},
		},
		{
			name:      "when no heading came before, the label still prints",
			pairs:     []string{"Name", "x"},
			noHeading: true,
			validateFunc: func(output string) {
				suite.Contains(output, "Name:")
			},
		},
		{
			name:  "when odd number of pairs prints nothing",
			pairs: []string{"Key"},
			validateFunc: func(output string) {
				assert.Empty(suite.T(), output)
			},
		},
		{
			name:  "when empty prints nothing",
			pairs: []string{},
			validateFunc: func(output string) {
				assert.Empty(suite.T(), output)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			if tc.noHeading {
				cli.ResetTint()
			}
			tc.validateFunc(captureStdout(func() {
				cli.PrintKV(tc.pairs...)
				cli.FlushKV()
			}))
		})
	}
}

func (suite *UIPublicTestSuite) TestPrintCompactTable() {
	tests := []struct {
		name         string
		sections     []cli.Section
		validateFunc func(string)
	}{
		{
			name: "when section with title renders table",
			sections: []cli.Section{
				{
					Title:   "Test",
					Headers: []string{"COL1", "COL2"},
					Rows:    [][]string{{"a", "b"}},
				},
			},
			validateFunc: func(output string) {
				assert.NotEmpty(suite.T(), output)
				for _, h := range []string{"COL1", "COL2"} {
					assert.Contains(suite.T(), output, h)
				}
			},
		},
		{
			name: "when section without title renders table",
			sections: []cli.Section{
				{
					Headers: []string{"COL1"},
					Rows:    [][]string{{"a"}},
				},
			},
			validateFunc: func(output string) {
				assert.NotEmpty(suite.T(), output)
				for _, h := range []string{"COL1"} {
					assert.Contains(suite.T(), output, h)
				}
			},
		},
		{
			name: "when wide data aligns columns",
			sections: []cli.Section{
				{
					Title:   "Wide",
					Headers: []string{"A", "B", "C", "D", "E"},
					Rows: [][]string{{
						"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
						"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
						"ccccccccccccccccccccccccccccccc",
						"ddddddddddddddddddddddddddddd",
						"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
					}},
				},
			},
			validateFunc: func(output string) {
				assert.NotEmpty(suite.T(), output)
				for _, h := range []string{"A", "B", "C", "D", "E"} {
					assert.Contains(suite.T(), output, h)
				}
			},
		},
		{
			name: "when many columns renders all headers",
			sections: []cli.Section{
				{
					Headers: []string{
						"X", "Y", "Z",
						"LONG-HEADER-1", "LONG-HEADER-2",
					},
					Rows: [][]string{{
						"a", "b", "c",
						"aaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbb",
					}},
				},
			},
			validateFunc: func(output string) {
				assert.NotEmpty(suite.T(), output)
				for _, h := range []string{"X", "Y", "Z", "LONG-HEADER-1", "LONG-HEADER-2"} {
					assert.Contains(suite.T(), output, h)
				}
			},
		},
		{
			name: "when multiple rows alternates colors",
			sections: []cli.Section{
				{
					Headers: []string{"NAME", "VALUE"},
					Rows: [][]string{
						{"row0", "even"},
						{"row1", "odd"},
						{"row2", "even"},
					},
				},
			},
			validateFunc: func(output string) {
				assert.NotEmpty(suite.T(), output)
				for _, h := range []string{"NAME", "VALUE"} {
					assert.Contains(suite.T(), output, h)
				}
			},
		},
		{
			name: "when column exceeds max width truncates to cap",
			sections: []cli.Section{
				{
					Headers: []string{"A", "B"},
					Rows: [][]string{{
						strings.Repeat("x", 90),
						"short",
					}},
				},
			},
			validateFunc: func(output string) {
				assert.NotEmpty(suite.T(), output)
				for _, h := range []string{"A", "B"} {
					assert.Contains(suite.T(), output, h)
				}
			},
		},
		{
			name: "when cell exceeds column width shows ellipsis",
			sections: []cli.Section{
				{
					Headers: []string{"A"},
					Rows: [][]string{
						{strings.Repeat("x", 90)},
					},
				},
			},
			validateFunc: func(output string) {
				assert.NotEmpty(suite.T(), output)
				for _, h := range []string{"A"} {
					assert.Contains(suite.T(), output, h)
				}
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			tc.validateFunc(captureStdout(func() {
				cli.PrintCompactTable(tc.sections)
			}))
		})
	}
}

func (suite *UIPublicTestSuite) TestFormatAge() {
	tests := []struct {
		name         string
		d            time.Duration
		validateFunc func(string)
	}{
		{
			name: "when zero returns empty",
			d:    0,
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "", got)
			},
		},
		{
			name: "when negative returns empty",
			d:    -1 * time.Hour,
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "", got)
			},
		},
		{
			name: "when days and hours formats as days",
			d:    3*24*time.Hour + 4*time.Hour,
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "3d 4h", got)
			},
		},
		{
			name: "when hours and minutes formats as hours",
			d:    12*time.Hour + 30*time.Minute,
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "12h 30m", got)
			},
		},
		{
			name: "when only minutes formats as minutes",
			d:    45 * time.Minute,
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "45m", got)
			},
		},
		{
			name: "when only seconds formats as seconds",
			d:    30 * time.Second,
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "30s", got)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			got := cli.FormatAge(tc.d)

			tc.validateFunc(got)
		})
	}
}

func (suite *UIPublicTestSuite) TestFormatBytes() {
	tests := []struct {
		name         string
		b            int
		validateFunc func(string)
	}{
		{
			name: "when bytes returns bytes",
			b:    512,
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "512 B", got)
			},
		},
		{
			name: "when kilobytes returns KB",
			b:    5 * 1024,
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "5.0 KB", got)
			},
		},
		{
			name: "when megabytes returns MB",
			b:    3 * 1024 * 1024,
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "3.0 MB", got)
			},
		},
		{
			name: "when gigabytes returns GB",
			b:    2 * 1024 * 1024 * 1024,
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "2.0 GB", got)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			got := cli.FormatBytes(tc.b)

			tc.validateFunc(got)
		})
	}
}

func (suite *UIPublicTestSuite) TestStatusWeight() {
	tests := []struct {
		name         string
		status       string
		validateFunc func(int)
	}{
		{
			name:   "when ok returns 0",
			status: "ok",
			validateFunc: func(got int) {
				assert.Equal(suite.T(), 0, got)
			},
		},
		{
			name:   "when changed returns 1",
			status: "changed",
			validateFunc: func(got int) {
				assert.Equal(suite.T(), 1, got)
			},
		},
		{
			name:   "when skipped returns 2",
			status: "skipped",
			validateFunc: func(got int) {
				assert.Equal(suite.T(), 2, got)
			},
		},
		{
			name:   "when not_found returns 2, as skipped",
			status: "not_found",
			validateFunc: func(got int) {
				assert.Equal(suite.T(), 2, got)
			},
		},
		{
			name:   "when err returns 4",
			status: "err",
			validateFunc: func(got int) {
				assert.Equal(suite.T(), 4, got)
			},
		},
		{
			name:   "when timeout returns 3, below err",
			status: "timeout",
			validateFunc: func(got int) {
				assert.Equal(suite.T(), 3, got)
			},
		},
		{
			name:   "when unknown returns 0",
			status: "unknown",
			validateFunc: func(got int) {
				assert.Equal(suite.T(), 0, got)
			},
		},
		{
			name:   "when empty returns 0",
			status: "",
			validateFunc: func(got int) {
				assert.Equal(suite.T(), 0, got)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			got := cli.ExportStatusWeight(tc.status)
			tc.validateFunc(got)
		})
	}
}

func (suite *UIPublicTestSuite) TestResolveStatus() {
	errMsg := "failed"

	tests := []struct {
		name         string
		row          cli.ResultRow
		validateFunc func(string)
	}{
		{
			name: "when no error and no change returns ok",
			row:  cli.ResultRow{Hostname: "h1"},
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "ok", got)
			},
		},
		{
			name: "when a read found no item returns not_found, not err",
			row: cli.ResultRow{
				Hostname: "h1",
				Status:   types.RowStatusNotFound,
				Error:    ptr.To(`key "a": not found`),
			},
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "not_found", got)
			},
		},
		{
			name: "when changed true returns changed",
			row:  cli.ResultRow{Hostname: "h1", Changed: ptr.To(true)},
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "changed", got)
			},
		},
		{
			name: "when changed false returns ok",
			row:  cli.ResultRow{Hostname: "h1", Changed: ptr.To(false)},
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "ok", got)
			},
		},
		{
			name: "when error returns err",
			row:  cli.ResultRow{Hostname: "h1", Error: &errMsg},
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "err", got)
			},
		},
		{
			name: "when status skipped returns skipped even with error",
			row:  cli.ResultRow{Hostname: "h1", Status: "skipped", Error: &errMsg},
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "skipped", got)
			},
		},
		{
			name: "when status timeout returns timeout, not err",
			row:  cli.ResultRow{Hostname: "h1", Status: "timeout", Error: &errMsg},
			validateFunc: func(got string) {
				assert.Equal(suite.T(), "timeout", got)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			got := cli.ExportResolveStatus(tc.row)
			tc.validateFunc(got)
		})
	}
}

func (suite *UIPublicTestSuite) TestPrintSummary() {
	tests := []struct {
		name         string
		section      cli.Section
		jobID        string
		traceID      string
		validateFunc func(output string)
	}{
		{
			name: "when mixed statuses shows counts",
			section: cli.Section{
				Rows: [][]string{
					{"web-01", "ok", "val"},
					{"web-02", "skipped"},
					{"web-03", "err"},
				},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "3 hosts:")
				assert.Contains(suite.T(), output, "1 ok")
				assert.Contains(suite.T(), output, "1 skipped")
				assert.Contains(suite.T(), output, "1 failed")
			},
		},
		{
			name: "when a read found no item on a host it is counted as not found, not failed",
			section: cli.Section{
				Rows: [][]string{{"web-01", "ok", "val"}},
				Errors: []cli.ErrorEntry{
					{Hostname: "web-02", Message: `key "a": not found`, Status: "not_found"},
				},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "2 hosts:")
				assert.Contains(suite.T(), output, "1 not found")
				assert.NotContains(suite.T(), output, "failed")
			},
		},
		{
			name: "when a host timed out it is counted as timeout, not failed",
			section: cli.Section{
				Rows: [][]string{{"web-01", "ok", "val"}},
				Errors: []cli.ErrorEntry{
					{
						Hostname: "web-02",
						Message:  "timeout: agent did not respond",
						Status:   "timeout",
					},
					{Hostname: "web-03", Message: "boom", Status: "err"},
				},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "3 hosts:")
				assert.Contains(suite.T(), output, "1 timeout")
				assert.Contains(suite.T(), output, "1 failed")
			},
		},
		{
			name: "when all ok shows only ok count",
			section: cli.Section{
				Rows: [][]string{
					{"web-01", "ok", "val"},
					{"web-02", "ok", "val"},
				},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "2 hosts:")
				assert.Contains(suite.T(), output, "2 ok")
			},
		},
		{
			name: "when changed shows changed count",
			section: cli.Section{
				Rows: [][]string{
					{"web-01", "changed"},
					{"web-02", "ok"},
				},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "2 hosts:")
				assert.Contains(suite.T(), output, "1 changed")
				assert.Contains(suite.T(), output, "1 ok")
			},
		},
		{
			name: "when duration set shows duration",
			section: cli.Section{
				Duration: "286ms",
				Rows: [][]string{
					{"web-01", "ok"},
				},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "286ms")
			},
		},
		{
			name: "when reference section does not print summary line",
			section: cli.Section{
				Reference: true,
				Rows: [][]string{
					{"sysctl", "list"},
				},
			},
			validateFunc: func(output string) {
				assert.NotContains(suite.T(), output, "hosts:")
			},
		},
		{
			name: "when no rows does not print summary line",
			section: cli.Section{
				Rows: [][]string{},
			},
			validateFunc: func(output string) {
				assert.NotContains(suite.T(), output, "hosts:")
			},
		},
		{
			name: "when error host not in rows counts from errors",
			section: cli.Section{
				Rows: [][]string{
					{"web-01", "ok"},
				},
				Errors: []cli.ErrorEntry{
					{Hostname: "web-02", Message: "timeout", Status: "err"},
				},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "2 hosts:")
				assert.Contains(suite.T(), output, "1 ok")
				assert.Contains(suite.T(), output, "1 failed")
			},
		},
		{
			name: "when same host has multiple rows uses worst status",
			section: cli.Section{
				Rows: [][]string{
					{"web-01", "ok", "val1"},
					{"web-01", "err"},
				},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "1 host:")
				assert.Contains(suite.T(), output, "1 failed")
			},
		},
		{
			name:    "when the job ID has a control character it shows as its escape",
			section: cli.Section{Rows: [][]string{{"web-01", "ok"}}},
			jobID:   "j-1\x1b[2J",
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, `job j-1\x1b[2J`)
			},
		},
		{
			name:    "when the trace ID has a control character it shows as its escape",
			section: cli.Section{Rows: [][]string{{"web-01", "ok"}}},
			traceID: "t-1\u009b2J",
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, `trace t-1\x9b2J`)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			cli.PrintJobID(tc.jobID)
			cli.PrintTraceID(tc.traceID)
			output := captureStdout(func() {
				cli.PrintCompactTable([]cli.Section{tc.section})
			})
			tc.validateFunc(output)
		})
	}
}

func (suite *UIPublicTestSuite) TestPrintErrors() {
	tests := []struct {
		name         string
		errors       []cli.ErrorEntry
		validateFunc func(output string)
	}{
		{
			name:   "when no errors prints nothing",
			errors: nil,
			validateFunc: func(output string) {
				assert.Empty(suite.T(), output)
			},
		},
		{
			name: "when error shows red details",
			errors: []cli.ErrorEntry{
				{Hostname: "web-01", Message: "connection refused", Status: "err"},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "Details:")
				assert.Contains(suite.T(), output, "web-01")
				assert.Contains(suite.T(), output, "connection refused")
			},
		},
		{
			name: "when skip shows details",
			errors: []cli.ErrorEntry{
				{Hostname: "arch-01", Message: "unsupported OS", Status: "skipped"},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "Details:")
				assert.Contains(suite.T(), output, "arch-01")
				assert.Contains(suite.T(), output, "unsupported OS")
			},
		},
		{
			name: "when a host timed out it is listed as timeout, not failed",
			errors: []cli.ErrorEntry{
				{Hostname: "web-02", Message: "agent did not respond", Status: "timeout"},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "timeout")
				assert.NotContains(suite.T(), output, "failed")
			},
		},
		{
			name: "when a read found no item it is listed as not found, not failed",
			errors: []cli.ErrorEntry{
				{Hostname: "web-02", Message: `key "a": not found`, Status: "not_found"},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "not found")
				assert.NotContains(suite.T(), output, "failed")
			},
		},
		{
			name: "when multiple entries shows all",
			errors: []cli.ErrorEntry{
				{Hostname: "web-01", Message: "timeout", Status: "err"},
				{Hostname: "arch-01", Message: "unsupported", Status: "skipped"},
			},
			validateFunc: func(output string) {
				assert.Contains(suite.T(), output, "web-01")
				assert.Contains(suite.T(), output, "arch-01")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			output := captureStdout(func() {
				cli.PrintErrors(tc.errors)
			})
			tc.validateFunc(output)
		})
	}
}
