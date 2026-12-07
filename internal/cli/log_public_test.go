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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli"
)

type LogPublicTestSuite struct {
	suite.Suite
}

func (suite *LogPublicTestSuite) TearDownTest() {
	cli.ResetErrOut()
	cli.SetJSONOutput(false)
}

func (suite *LogPublicTestSuite) TestFatal() {
	cause := fmt.Errorf("connection refused")
	tests := []struct {
		name         string
		err          error
		validateFunc func(error)
	}{
		{
			name: "when a cause is given it follows the message, and unwraps",
			err:  cause,
			validateFunc: func(err error) {
				suite.Equal("startup failed: connection refused", err.Error())
				suite.ErrorIs(err, cause)
			},
		},
		{
			name: "when no cause is given it is the message",
			validateFunc: func(err error) {
				suite.Equal("startup failed", err.Error())
				suite.NoError(errors.Unwrap(err))
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			err := cli.Fatal("startup failed", tc.err, slog.String("host", "example.com"))

			var fatal *cli.FatalError
			suite.Require().ErrorAs(err, &fatal)
			suite.Equal([]slog.Attr{slog.String("host", "example.com")}, fatal.Details)
			tc.validateFunc(err)
		})
	}
}

func (suite *LogPublicTestSuite) TestPrintFatal() {
	tests := []struct {
		name         string
		json         bool
		details      []slog.Attr
		validateFunc func(string)
	}{
		{
			name:    "when --json is given it is the document with reason fatal and the details",
			json:    true,
			details: []slog.Attr{slog.String("osapiFile", "/etc/osapi/osapi.yaml")},
			validateFunc: func(out string) {
				var doc cli.ErrorDocument
				suite.Require().NoError(json.Unmarshal([]byte(out), &doc))
				suite.Equal(cli.ErrorDocument{
					Error:   "invalid config: bad yaml",
					Reason:  cli.ReasonFatal,
					Details: map[string]string{"osapiFile": "/etc/osapi/osapi.yaml"},
				}, doc)
			},
		},
		{
			name: "when --json is given and there are no details the document has none",
			json: true,
			validateFunc: func(out string) {
				var doc cli.ErrorDocument
				suite.Require().NoError(json.Unmarshal([]byte(out), &doc))
				suite.Nil(doc.Details)
			},
		},
		{
			name:    "without --json it is a line for a person, each detail beneath",
			details: []slog.Attr{slog.String("osapiFile", "/etc/osapi/osapi.yaml")},
			validateFunc: func(out string) {
				suite.Equal(
					"[err] invalid config: bad yaml\n  osapiFile: /etc/osapi/osapi.yaml\n",
					out,
				)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			var buf bytes.Buffer
			cli.SetErrOut(&buf)
			cli.SetJSONOutput(tc.json)

			cli.PrintFatal(&cli.FatalError{
				Msg:     "invalid config",
				Err:     errors.New("bad yaml"),
				Details: tc.details,
			})

			tc.validateFunc(buf.String())
		})
	}
}

func (suite *LogPublicTestSuite) TestLogHandler() {
	at := time.Date(2026, time.January, 15, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		level  slog.Level
		asJSON bool
		color  bool
		want   string
	}{
		{
			name:  "when color is on, the time and keys are faint and the level is green",
			level: slog.LevelInfo,
			color: true,
			want:  "\x1b[2m10:00AM\x1b[0m \x1b[92mINF\x1b[0m started \x1b[2mport=\x1b[0m4222\n",
		},
		{
			name:  "when color is off, plain text",
			level: slog.LevelInfo,
			want:  "10:00AM INF started port=4222\n",
		},
		{
			name:  "when the level is above the line's, nothing",
			level: slog.LevelWarn,
			want:  "",
		},
		{
			name:   "when --json is set, a JSON object",
			level:  slog.LevelInfo,
			asJSON: true,
			want:   `{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"started","port":4222}` + "\n",
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			var buf bytes.Buffer
			h := cli.LogHandler(&buf, tc.level, tc.asJSON, tc.color)
			r := slog.NewRecord(at, slog.LevelInfo, "started", 0)
			r.AddAttrs(slog.Int("port", 4222))
			if h.Enabled(context.Background(), r.Level) {
				suite.Require().NoError(h.Handle(context.Background(), r))
			}
			suite.Equal(tc.want, buf.String())
		})
	}
}

func TestLogPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(LogPublicTestSuite))
}
