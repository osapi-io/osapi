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

package audit_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit"
)

// WordsPublicTestSuite covers what an audit entry did, in plain words.
type WordsPublicTestSuite struct {
	suite.Suite
}

func (s *WordsPublicTestSuite) TestWords() {
	tests := []struct {
		name  string
		entry audit.Entry
		want  string
	}{
		{
			name:  "when the path ends in a verb, it is the verb in the past, then the thing",
			entry: audit.Entry{Method: "POST", Path: "/api/reconciler/cluster/pause"},
			want:  "Paused reconciler cluster",
		},
		{
			name:  "when the path has a query, the query is not in the words",
			entry: audit.Entry{Method: "POST", Path: "/api/reconciler/cluster/run?x=1"},
			want:  "Ran reconciler cluster",
		},
		{
			name:  "when the path is an admission, the thing is the machine",
			entry: audit.Entry{Method: "POST", Path: "/api/admission/5f3c9a2b/admit"},
			want:  "Admitted machine 5f3c9a2b",
		},
		{
			name:  "when the path approves an extension, it is Approved and the entry",
			entry: audit.Entry{Method: "POST", Path: "/api/extension/approval/3f2a9c1d/approve"},
			want:  "Approved extension approval 3f2a9c1d",
		},
		{
			name:  "when the path denies an extension, it is Denied and the entry",
			entry: audit.Entry{Method: "POST", Path: "/api/extension/approval/3f2a9c1d/deny"},
			want:  "Denied extension approval 3f2a9c1d",
		},
		{
			name:  "when the write starts a rotation of the certificate of NATS",
			entry: audit.Entry{Method: "POST", Path: "/api/pki/nats"},
			want:  "Started the rotation of the certificate",
		},
		{
			name: "when the write is of a secret, it is wrote a secret",
			entry: audit.Entry{
				Method: "PUT", Path: "/api/secret/app/token", OperationID: "PutSecret",
			},
			want: "Wrote a secret",
		},
		{
			name: "when the method is delete, it is deleted",
			entry: audit.Entry{
				Method:      "DELETE",
				Path:        "/api/job/7c9e6679",
				OperationID: "DeleteJobByID",
			},
			want: "Deleted job 7c9e6679",
		},
		{
			name: "when a write that is not a POST ends in a verb, the verb is a name",
			entry: audit.Entry{
				Method:      "PUT",
				Path:        "/api/file/pause",
				OperationID: "PutFileByName",
			},
			want: "Put file by name",
		},
		{
			name: "when no rule matches, it is the operation ID in words",
			entry: audit.Entry{
				Method:      "PUT",
				Path:        "/api/agent/config/web-01",
				OperationID: "PutAgentConfig",
			},
			want: "Put agent config",
		},
		{
			name:  "when the operation ID has an acronym, it stays one word",
			entry: audit.Entry{Method: "GET", Path: "/api/pki/cert", OperationID: "ListPKICerts"},
			want:  "List PKI certs",
		},
		{
			name:  "when a read has no operation ID, it is read",
			entry: audit.Entry{Method: "GET", Path: "/api/x"},
			want:  "Read",
		},
		{
			name:  "when a put has no operation ID, it is updated",
			entry: audit.Entry{Method: "PUT", Path: "/api/x"},
			want:  "Updated",
		},
		{
			name:  "when an entry has no path and no action, it has no words",
			entry: audit.Entry{},
			want:  "",
		},
		{
			name:  "when a write has no operation ID, it is changed",
			entry: audit.Entry{Method: "POST", Path: "/api/x"},
			want:  "Changed",
		},
		{
			name:  "when an action makes a certificate, it names the certificate",
			entry: audit.Entry{Actor: audit.ActorSystem, Action: "cert.create"},
			want:  "Made a certificate",
		},
		{
			name:  "when a run of osapi cluster applies a file, it is an apply of the cluster",
			entry: audit.Entry{Actor: audit.ActorLocal, Action: "cluster.apply"},
			want:  "Applied cluster",
		},
		{
			name:  "when a run of osapi cluster resets the cluster, it is a reset",
			entry: audit.Entry{Actor: audit.ActorLocal, Action: "cluster.reset"},
			want:  "Reset cluster",
		},
		{
			name:  "when a host uninstalls osapi, it is an uninstall",
			entry: audit.Entry{Actor: audit.ActorLocal, Action: "osapi.uninstall"},
			want:  "Uninstalled osapi",
		},
		{
			name:  "when a run gives its entry to the controller, it names the entry",
			entry: audit.Entry{Method: "POST", Path: "/api/audit/local"},
			want:  "Wrote the entry of a run of osapi cluster",
		},
		{
			name:  "when an action deletes the consumer of a sink, it names an audit sink",
			entry: audit.Entry{Actor: audit.ActorSystem, Action: "audit_sink.delete"},
			want:  "Deleted an audit sink",
		},
		{
			name:  "when an action has a known verb, it is the verb, then the thing",
			entry: audit.Entry{Actor: audit.ActorAgent, Action: "agent.key.rotate"},
			want:  "Rotated agent key",
		},
		{
			name:  "when an action has a verb with no word, it is the action in words",
			entry: audit.Entry{Actor: audit.ActorSystem, Action: "nats.tls_cert.next"},
			want:  "Nats tls cert next",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, tt.entry.Words())
		})
	}
}

func (s *WordsPublicTestSuite) TestResult() {
	tests := []struct {
		name string
		code int
		want string
	}{
		{name: "when the request is done, it is ok", code: 200, want: audit.ResultOK},
		{name: "when no token is given, it is refused", code: 401, want: audit.ResultRefused},
		{
			name: "when the token lacks a permission, it is refused",
			code: 403,
			want: audit.ResultRefused,
		},
		{name: "when another 4xx answers, it is rejected", code: 400, want: audit.ResultRejected},
		{name: "when a 5xx answers, it is failed", code: 503, want: audit.ResultFailed},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, audit.Entry{ResponseCode: tt.code}.Result())
		})
	}
}

// In order for `go test` to run this suite, we need to create
// a normal test function and pass our suite to suite.Run.
func TestWordsPublicTestSuite(t *testing.T) {
	t.Parallel()
	suite.Run(t, new(WordsPublicTestSuite))
}
