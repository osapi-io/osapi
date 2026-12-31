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

package verify_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/behavior/verify"
)

type ReportPublicTestSuite struct {
	suite.Suite
}

// at is a time of the tests, s seconds after the first.
func at(
	s int,
) time.Time {
	return time.Unix(1765443000+int64(s), 0)
}

func (s *ReportPublicTestSuite) TestNewReport() {
	tests := []struct {
		name         string
		findings     []*verify.Finding
		records      []verify.Record
		validateFunc func(got verify.Report)
	}{
		{
			name: "when each example passed and the policy recorded nothing, it is valid",
			findings: []*verify.Finding{
				{Name: "motd list", Start: at(0), End: at(1)},
				{Name: "motd get", Skipped: "not live"},
			},
			validateFunc: func(got verify.Report) {
				s.True(got.Valid)
				s.Equal(1, got.Examples)
				s.Empty(got.Problems)
				s.Nil(got.Fixes)
				s.Equal("motd", got.Behavior)
				s.Equal("web-01", got.Target)
				s.Equal("on this host", got.Records)
			},
		},
		{
			name: "when evidence names a declaration, the problem has its rule and its fix",
			findings: []*verify.Finding{
				{Name: "motd update", Start: at(0), End: at(1), Evidence: []string{
					"web-01: a: the step does not declare this path with Writes",
					"web-01: b: the guard of the step refuses it",
					"web-01: c: exit status 226",
					"web-01: d: no space",
				}, Problems: []string{"a step failed"}},
			},
			validateFunc: func(got verify.Report) {
				s.False(got.Valid)
				rules := make([]string, 0, len(got.Problems))
				for _, p := range got.Problems {
					rules = append(rules, p.Rule)
					s.Equal("motd update", p.Example)
					s.NotEmpty(p.Fix)
				}
				s.Equal([]string{
					verify.RuleNotDeclared,
					verify.RuleRefused,
					verify.RuleUnitFailed,
					verify.RuleFailed,
				}, rules)
				s.Len(got.Fixes, 4)
			},
		},
		{
			name: "when the policy recorded during an example and outside each, each is a problem once",
			findings: []*verify.Finding{
				{Name: "motd update", Start: at(0), End: at(10)},
			},
			records: []verify.Record{
				{At: at(5), Text: "apparmor=ALLOWED name=/etc/motd"},
				{At: at(6), Text: "apparmor=ALLOWED name=/etc/motd"},
				{At: at(20), Text: "apparmor=ALLOWED name=/etc/shadow"},
			},
			validateFunc: func(got verify.Report) {
				s.Equal([]verify.Problem{
					{
						Example: "motd update",
						Rule:    verify.RuleRecorded,
						Message: "apparmor=ALLOWED name=/etc/motd",
						Fix:     "Declare the collector read, the program or the label of the record.",
					},
					{
						Rule: verify.RuleRecorded, Message: "apparmor=ALLOWED name=/etc/shadow",
						Fix: "Declare the collector read, the program or the label of the record.",
					},
				}, got.Problems)
			},
		},
		{
			name: "when an example failed with no evidence, each failure is a problem",
			findings: []*verify.Finding{{
				Name: "motd update", Start: at(0), End: at(1),
				Problems: []string{"changed is false", "no row has the value"},
			}},
			validateFunc: func(got verify.Report) {
				s.Len(got.Problems, 2)
				s.Equal(verify.RuleFailed, got.Problems[1].Rule)
				s.Equal("no row has the value", got.Problems[1].Message)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(
				verify.NewReport("motd", "web-01", "on this host", tt.findings, tt.records),
			)
		})
	}
}

func (s *ReportPublicTestSuite) TestInterrupted() {
	tests := []struct {
		name         string
		rep          verify.Report
		validateFunc func(got verify.Report)
	}{
		{
			name: "when the report was valid, it is not, with the problem of the interrupt",
			rep:  verify.Report{Behavior: "motd", Examples: 3, Valid: true},
			validateFunc: func(got verify.Report) {
				s.False(got.Valid)
				s.Equal(3, got.Examples)
				s.Require().Len(got.Problems, 1)
				s.Equal(verify.RuleInterrupted, got.Problems[0].Rule)
				s.Equal("the run was interrupted: context canceled", got.Problems[0].Message)
				s.Equal(got.Problems[0].Fix, got.Fixes[verify.RuleInterrupted])
			},
		},
		{
			name: "when the report has problems, the interrupt is one more",
			rep: verify.Report{
				Problems: []verify.Problem{{Rule: verify.RuleFailed, Message: "changed is false"}},
				Fixes:    map[string]any{verify.RuleFailed: "read the error"},
			},
			validateFunc: func(got verify.Report) {
				s.Len(got.Problems, 2)
				s.Len(got.Fixes, 2)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(tt.rep.Interrupted(context.Canceled))
		})
	}
}

func (s *ReportPublicTestSuite) TestRecordsScript() {
	tests := []struct {
		name string
		want []string
	}{
		{
			name: "when it runs, it reads AppArmor since the time and SELinux",
			want: []string{
				"--since @1765443000",
				"grep -E 'osapi-agent|osapi-(call|step)-'",
				"ausearch -m AVC,USER_AVC",
				"grep -E 'osapi_agent_t|osapi_(call|step)_[a-z0-9_]+_t'",
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got := verify.RecordsScript(at(0))
			for _, w := range tt.want {
				s.Contains(got, w)
			}
		})
	}
}

func (s *ReportPublicTestSuite) TestParseRecords() {
	tests := []struct {
		name    string
		out     string
		want    []verify.Record
		wantErr string
	}{
		{
			name:    "when the time of a record does not parse, the parse fails",
			out:     "audit: type=1400 audit(99999999999999999999.000:1): too late\n",
			wantErr: "value out of range",
		},
		{
			name: "when a line has the time of a record since the start, it is a record without it",
			out: "no record\n" +
				"audit: type=1400 audit(1765442999.000:1): before the start\n" +
				"audit: type=1400 audit(1765443005.250:2): apparmor=\"ALLOWED\" name=/etc/motd\n",
			want: []verify.Record{{
				At:   time.Unix(1765443005, 250*int64(time.Millisecond)),
				Text: "audit: type=1400 : apparmor=\"ALLOWED\" name=/etc/motd",
			}},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, err := verify.ParseRecords(tt.out, at(0))
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.want, got)
		})
	}
}

func (s *ReportPublicTestSuite) TestRootCommand() {
	tests := []struct {
		name     string
		shell    []string
		euid     int
		wantArgv []string
		wantFrom string
	}{
		{
			name:  "when a shell reaches the target, the script is one quoted word over it",
			shell: []string{"ssh", "ubuntu-1"},
			euid:  1000,
			wantArgv: []string{
				"ssh", "ubuntu-1", "sudo", "-n", "sh", "-c",
				`'echo '\''x'\'''`,
			},
			wantFrom: "over ssh ubuntu-1",
		},
		{
			name:     "when root runs it on this host, it is the shell",
			wantArgv: []string{"sh", "-c", "echo 'x'"},
			wantFrom: "on this host",
		},
		{
			name:     "when another user runs it on this host, it is sudo",
			euid:     1000,
			wantArgv: []string{"sudo", "-n", "sh", "-c", "echo 'x'"},
			wantFrom: "on this host with sudo",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			argv, from := verify.RootCommand(tt.shell, tt.euid, "echo 'x'")
			s.Equal(tt.wantArgv, argv)
			s.Equal(tt.wantFrom, from)
		})
	}
}

func (s *ReportPublicTestSuite) TestOutput() {
	tests := []struct {
		name         string
		argv         []string
		validateFunc func(out []byte, err error)
	}{
		{
			name: "when the command runs, it is its standard output",
			argv: []string{"sh", "-c", "echo out; echo err >&2"},
			validateFunc: func(out []byte, err error) {
				s.Require().NoError(err)
				s.Equal("out\n", string(out))
			},
		},
		{
			name: "when the command fails, it is the error",
			argv: []string{"sh", "-c", "exit 2"},
			validateFunc: func(_ []byte, err error) {
				s.ErrorContains(err, "exit status 2")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(verify.Output(context.Background(), tt.argv))
		})
	}
}

func (s *ReportPublicTestSuite) TestRecords() {
	tests := []struct {
		name         string
		out          string
		err          error
		validateFunc func(records []verify.Record, from string, argv []string, span sdktrace.ReadOnlySpan)
	}{
		{
			name: "when the read runs, it is the records since the start, with sudo, and its span",
			out:  "audit: type=1400 audit(1765443005.000:2): apparmor=\"DENIED\"\n",
			validateFunc: func(records []verify.Record, from string, argv []string, span sdktrace.ReadOnlySpan) {
				s.Len(records, 1)
				s.Equal("on this host with sudo", from)
				s.Equal("sudo", argv[0])
				s.Equal("behavior.verify.records", span.Name())
				s.Equal(codes.Unset, span.Status().Code)
				s.Contains(
					span.Attributes(),
					attribute.String("osapi.records.from", "on this host with sudo"),
				)
				s.Contains(span.Attributes(), attribute.Int("osapi.records.count", 1))
			},
		},
		{
			name: "when the read fails, it says why, and its span failed",
			err:  errors.New("a password is required"),
			validateFunc: func(records []verify.Record, from string, _ []string, span sdktrace.ReadOnlySpan) {
				s.Nil(records)
				s.Equal("on this host with sudo failed: a password is required", from)
				s.Equal(codes.Error, span.Status().Code)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			spans := tracetest.NewSpanRecorder()
			before := otel.GetTracerProvider()
			defer otel.SetTracerProvider(before)
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
			ctx, root := otel.Tracer("test").Start(context.Background(), "root")
			var argv []string
			records, from := verify.Records(ctx,
				func(_ context.Context, a []string) ([]byte, error) {
					argv = a

					return []byte(tt.out), tt.err
				}, nil, 1000, at(0))
			root.End()
			s.Require().Len(spans.Ended(), 2)
			tt.validateFunc(records, from, argv, spans.Ended()[0])
		})
	}
}

func TestReportPublicTestSuite(t *testing.T) { suite.Run(t, new(ReportPublicTestSuite)) }
