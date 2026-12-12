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

package natsconn_test

import (
	"testing"
	"time"

	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/natsconn"
)

type NatsconnPublicTestSuite struct {
	suite.Suite
}

func TestNatsconnPublicTestSuite(t *testing.T) {
	suite.Run(t, new(NatsconnPublicTestSuite))
}

func (s *NatsconnPublicTestSuite) TestFrom() {
	at := time.Date(2026, 12, 12, 9, 14, 3, 0, time.UTC)

	tests := []struct {
		name string
		in   natsclient.Connection
		want *natsconn.Connection
	}{
		{
			name: "when the client is on a server, each field of the server",
			in: natsclient.Connection{
				Configured:    []string{"tls://nats.example.com:4222"},
				URL:           "tls://nats.example.com:4222",
				ServerName:    "nats-2",
				ServerID:      "NAIW73FSL",
				Addr:          "192.0.2.12:4222",
				Version:       "2.15.3",
				Known:         []string{"nats://192.0.2.11:4222"},
				ReconnectedAt: at,
			},
			want: &natsconn.Connection{
				Configured:    []string{"tls://nats.example.com:4222"},
				URL:           "tls://nats.example.com:4222",
				ServerName:    "nats-2",
				ServerID:      "NAIW73FSL",
				Addr:          "192.0.2.12:4222",
				Version:       "2.15.3",
				Known:         []string{"nats://192.0.2.11:4222"},
				ReconnectedAt: at,
			},
		},
		{
			name: "when the client is not connected, only the configured URL",
			in:   natsclient.Connection{Configured: []string{"nats://localhost:4222"}},
			want: &natsconn.Connection{Configured: []string{"nats://localhost:4222"}},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, natsconn.From(tc.in))
		})
	}
}
