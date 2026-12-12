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

package audittest_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
)

type LeaksPublicTestSuite struct {
	suite.Suite
}

// The synthetic secrets of the rows: a PEM key of three lines, and a
// one-line key.
var (
	keyLines = []string{
		"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/",
		"/+9876543210zyxwvutsrqponmlkjihgfedcbaZYXWVUTSRQPONMLKJIHGFEDCBA",
		"Z2VBTUJNR0J5cUdT",
	}
	pemKey = "-----BEGIN PRIVATE KEY-----\n" + strings.Join(keyLines, "\n") +
		"\n-----END PRIVATE KEY-----\n"
	oneLine = strings.Repeat("ab", 32)
)

// span is a span name with attrs.
func span(
	name string,
	attrs ...attribute.KeyValue,
) sdktrace.ReadOnlySpan {
	return tracetest.SpanStub{Name: name, Attributes: attrs}.Snapshot()
}

func (s *LeaksPublicTestSuite) TestLeaks() {
	tests := []struct {
		name         string
		secret       string
		entries      []audit.Entry
		spans        []sdktrace.ReadOnlySpan
		validateFunc func(leaks []string)
	}{
		{
			name:   "when no entry and no span holds the key, there is no leak",
			secret: pemKey,
			entries: []audit.Entry{
				{Action: "cert.create", Target: "api", RequestSummary: "file=/ctl/api.crt"},
			},
			spans: []sdktrace.ReadOnlySpan{
				span("controller.api_cert.create", attribute.String("osapi.path", "/ctl/api.crt")),
			},
			validateFunc: func(leaks []string) { s.Empty(leaks) },
		},
		{
			name:   "when the summary of an entry holds the key file, it is a leak",
			secret: pemKey,
			entries: []audit.Entry{
				{Action: "cert.create", Target: "api", RequestSummary: pemKey},
			},
			validateFunc: func(leaks []string) {
				s.Equal([]string{"the entry cert.create of api"}, leaks)
			},
		},
		{
			name:   "when a span attribute holds a part of a line of the key, it is a leak",
			secret: pemKey,
			spans: []sdktrace.ReadOnlySpan{
				span("metrics.cert.create", attribute.String("short", keyLines[1][3:13])),
				span("metrics.cert.create", attribute.String("part", "x"+keyLines[0][5:36])),
			},
			validateFunc: func(leaks []string) {
				s.Equal([]string{"the attribute part of the span metrics.cert.create"}, leaks)
			},
		},
		{
			name:   "when an entry holds a one-line key, it is a leak",
			secret: oneLine + "\n",
			entries: []audit.Entry{
				{Action: "key.create", Target: "jetstream", RequestSummary: "key=" + oneLine},
			},
			validateFunc: func(leaks []string) {
				s.Equal([]string{"the entry key.create of jetstream"}, leaks)
			},
		},
		{
			name:         "when the secret has no line to look for, the check says so",
			secret:       "-----BEGIN PRIVATE KEY-----\nshort\n",
			validateFunc: func(leaks []string) { s.Equal([]string{"the secret has no line to look for"}, leaks) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(audittest.Leaks(tc.secret, tc.entries, tc.spans))
		})
	}
}

func TestLeaksPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(LeaksPublicTestSuite))
}
