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

package sinks_test

import (
	"context"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	grpcstatus "google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/sinks"
)

// otlpToken is the token of the header of each OTLP sink of the tests, and
// otlpRef its reference.
const (
	otlpToken = "Bearer 6c1f0a2e9d4b7c3a"
	otlpRef   = "secret://default/otlp-token"
)

// resolveOTLP gives otlpToken for otlpRef, and hookKey for hookRef.
func resolveOTLP(
	ctx context.Context,
	ref vault.Reference,
) ([]byte, error) {
	if ref.Key == "otlp-token" {
		return []byte(otlpToken), nil
	}

	return resolveHook(ctx, ref)
}

// otlpExport is one export that an otlpReceiver took: its authorization
// header and its request.
type otlpExport struct {
	auth string
	req  *collogspb.ExportLogsServiceRequest
}

// otlpReceiver is a fake OTLP log receiver over TLS, of HTTP or of gRPC,
// which records each export and answers it with fail when fail is set.
type otlpReceiver struct {
	collogspb.UnimplementedLogsServiceServer
	srv    *httptest.Server
	caFile string
	grpc   bool

	mu      sync.Mutex
	exports []otlpExport
	fail    bool
	// redirect answers each export over HTTP with a redirect.
	redirect bool
	// code, when it is set, answers each export over HTTP with it.
	code int
}

// newOTLPReceiver starts an otlpReceiver of gRPC, or of HTTP, and stops it
// when the test ends.
func newOTLPReceiver(
	t *testing.T,
	overGRPC bool,
	fail bool,
) *otlpReceiver {
	o := &otlpReceiver{grpc: overGRPC, fail: fail}
	if overGRPC {
		gs := grpc.NewServer()
		collogspb.RegisterLogsServiceServer(gs, o)
		o.srv = httptest.NewUnstartedServer(gs)
		o.srv.EnableHTTP2 = true
		o.srv.StartTLS()
	} else {
		o.srv = httptest.NewTLSServer(http.HandlerFunc(o.serveHTTP))
	}
	t.Cleanup(o.srv.Close)
	o.caFile = filepath.Join(t.TempDir(), "ca.pem")
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: o.srv.Certificate().Raw})
	if err := os.WriteFile(o.caFile, data, 0o600); err != nil {
		t.Fatal(err)
	}

	return o
}

// serveHTTP takes one export over HTTP.
func (o *otlpReceiver) serveHTTP(
	w http.ResponseWriter,
	r *http.Request,
) {
	data, _ := io.ReadAll(r.Body)
	req := &collogspb.ExportLogsServiceRequest{}
	if r.Header.Get("Content-Type") != "application/x-protobuf" ||
		proto.Unmarshal(data, req) != nil {
		w.WriteHeader(http.StatusBadRequest)

		return
	}
	if o.redirect {
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(http.StatusTemporaryRedirect)

		return
	}
	if o.code != 0 {
		w.WriteHeader(o.code)

		return
	}
	if o.take(r.Header.Get("Authorization"), req) {
		w.WriteHeader(http.StatusServiceUnavailable)

		return
	}
	w.WriteHeader(http.StatusOK)
}

// Export takes one export over gRPC.
func (o *otlpReceiver) Export(
	ctx context.Context,
	req *collogspb.ExportLogsServiceRequest,
) (*collogspb.ExportLogsServiceResponse, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	if o.take(strings.Join(md.Get("authorization"), ","), req) {
		return nil, grpcstatus.Error(codes.Unavailable, "the receiver is full")
	}

	return &collogspb.ExportLogsServiceResponse{}, nil
}

// take records the export, and says whether it fails.
func (o *otlpReceiver) take(
	auth string,
	req *collogspb.ExportLogsServiceRequest,
) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.exports = append(o.exports, otlpExport{auth: auth, req: req})

	return o.fail
}

// taken are the exports so far.
func (o *otlpReceiver) taken() []otlpExport {
	o.mu.Lock()
	defer o.mu.Unlock()

	return append([]otlpExport(nil), o.exports...)
}

// spec is an OTLP sink of o, named name.
func (o *otlpReceiver) spec(
	name string,
) config.AuditSink {
	u, protocol := o.srv.URL+"/v1/logs?tenant=a", "http"
	if o.grpc {
		u, protocol = o.srv.URL, "grpc"
	}

	return config.AuditSink{Name: name, Type: "otlp", Config: map[string]any{
		"url": u, "protocol": protocol,
		"headers": map[string]any{"authorization": otlpRef},
		"tls":     map[string]any{"ca_file": o.caFile},
	}}
}

type OTLPPublicTestSuite struct {
	suite.Suite
}

func TestOTLPPublicTestSuite(t *testing.T) {
	suite.Run(t, new(OTLPPublicTestSuite))
}

func (s *OTLPPublicTestSuite) TestSend() {
	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		grpc     bool
		fail     bool
		redirect bool
		// code is the answer of the receiver over HTTP.
		code int
		// wantRefused is an error that refuses the batch for good.
		wantRefused bool
		spec        func(spec *config.AuditSink)
		entries     []string
		wantErr     string
		wantCode    codes.Code
		validate    func(o *otlpReceiver)
	}{
		{
			name: "when the receiver takes a batch over HTTP each entry is one log record",
			validate: func(o *otlpReceiver) {
				s.checkExport(o, at)
			},
		},
		{
			name: "when the receiver takes a batch over gRPC each entry is one log record",
			grpc: true,
			validate: func(o *otlpReceiver) {
				s.checkExport(o, at)
			},
		},
		{
			name:    "when the receiver refuses a batch over HTTP the error has the status and no query",
			fail:    true,
			wantErr: "the receiver answered 503 Service Unavailable",
		},
		{
			name:        "when the receiver answers 400 over HTTP the batch is refused for good",
			code:        http.StatusBadRequest,
			wantErr:     "the receiver answered 400 Bad Request",
			wantRefused: true,
		},
		{
			name:     "when the receiver answers with a redirect the post does not follow it",
			redirect: true,
			wantErr:  "the receiver answered 307 Temporary Redirect",
			validate: func(o *otlpReceiver) {
				s.Empty(o.taken())
			},
		},
		{
			name:     "when the receiver refuses a batch over gRPC the error wraps its status",
			grpc:     true,
			fail:     true,
			wantErr:  "the receiver is full",
			wantCode: codes.Unavailable,
		},
		{
			name:    "when an entry is not UTF-8 the batch is not sent",
			entries: []string{"\xff"},
			wantErr: "encode the batch",
			validate: func(o *otlpReceiver) {
				s.Empty(o.taken())
			},
		},
		{
			name: "when the vault has no value of a header nothing is sent",
			spec: func(spec *config.AuditSink) {
				spec.Config["headers"] = map[string]any{"authorization": "secret://default/gone"}
			},
			wantErr: "read the header authorization: secret://default/gone",
			validate: func(o *otlpReceiver) {
				s.Empty(o.taken())
			},
		},
		{
			name: "when osapi does not trust the certificate of the receiver nothing is sent",
			spec: func(spec *config.AuditSink) {
				delete(spec.Config, "tls")
			},
			wantErr: "certificate",
			validate: func(o *otlpReceiver) {
				s.Empty(o.taken())
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			o := newOTLPReceiver(s.T(), tt.grpc, tt.fail)
			o.redirect = tt.redirect
			o.code = tt.code
			spec := o.spec("otel")
			if tt.spec != nil {
				tt.spec(&spec)
			}
			entries := tt.entries
			if entries == nil {
				entries = []string{
					`{"id":"a","action":"agent.admit","seq":1}`,
					`{"id":"b","seq":2}`,
				}
			}
			err := sinks.Send(
				context.Background(),
				spec,
				resolveOTLP,
				"controller-01",
				at,
				entries...)
			if tt.wantErr == "" {
				s.Require().NoError(err)
			} else {
				s.Require().Error(err)
				s.Contains(err.Error(), tt.wantErr)
				s.NotContains(err.Error(), "tenant")
				s.NotContains(err.Error(), otlpToken)
				s.Equal(tt.wantRefused, errors.Is(err, sink.ErrRefused))
			}
			if tt.wantCode != codes.OK {
				s.Equal(tt.wantCode, grpcstatus.Code(err))
			}
			if tt.validate != nil {
				tt.validate(o)
			}
		})
	}
}

// checkExport checks that o took one export with the token, the resource
// of the controller, and one record for each entry of the batch at at.
func (s *OTLPPublicTestSuite) checkExport(
	o *otlpReceiver,
	at time.Time,
) {
	exports := o.taken()
	s.Require().Len(exports, 1)
	s.Equal(otlpToken, exports[0].auth)
	rl := exports[0].req.GetResourceLogs()
	s.Require().Len(rl, 1)
	attrs := map[string]string{}
	for _, kv := range rl[0].GetResource().GetAttributes() {
		attrs[kv.GetKey()] = kv.GetValue().GetStringValue()
	}
	s.Equal(
		map[string]string{"service.name": "osapi-controller", "host.name": "controller-01"},
		attrs,
	)
	s.Require().Len(rl[0].GetScopeLogs(), 1)
	s.Equal("osapi.audit", rl[0].GetScopeLogs()[0].GetScope().GetName())
	records := rl[0].GetScopeLogs()[0].GetLogRecords()
	s.Require().Len(records, 2)
	s.Equal(`{"id":"a","action":"agent.admit","seq":1}`, records[0].GetBody().GetStringValue())
	s.Equal(uint64(at.UnixNano()), records[0].GetTimeUnixNano())
	s.NotZero(records[0].GetObservedTimeUnixNano())
	s.Equal("INFO", records[0].GetSeverityText())
	s.Equal(int32(9), int32(records[0].GetSeverityNumber()))
	s.Equal(`{"id":"b","seq":2}`, records[1].GetBody().GetStringValue())
}

func (s *OTLPPublicTestSuite) TestCheckOTLP() {
	tests := []struct {
		name string
		cfg  map[string]any
		want []string
	}{
		{
			name: "when the block is valid there is no problem",
			cfg: map[string]any{
				"url": "https://otel.example.com:4318/v1/logs", "protocol": "http",
				"headers": map[string]any{"authorization": otlpRef},
			},
		},
		{
			name: "when the URL is empty only the struct rule refuses it",
			cfg:  map[string]any{"protocol": "http"},
		},
		{
			name: "when the URL is plain HTTP it is refused",
			cfg:  map[string]any{"url": "http://otel.example.com:4318/v1/logs", "protocol": "http"},
			want: []string{"url is not an https:// URL: an OTLP sink sends the log only over TLS"},
		},
		{
			name: "when the URL has a user it is refused",
			cfg: map[string]any{
				"url":      "https://ops:pw@otel.example.com/v1/logs",
				"protocol": "http",
			},
			want: []string{"url has a user: give a token in headers, as a reference"},
		},
		{
			name: "when a gRPC URL has a path it is refused",
			cfg: map[string]any{
				"url":      "https://otel.example.com:4317/v1/logs",
				"protocol": "grpc",
			},
			want: []string{"url has a path: grpc takes the host and the port only"},
		},
		{
			name: "when a header is not a name and its value is a token each is refused",
			cfg: map[string]any{
				"url": "https://otel.example.com:4317", "protocol": "grpc",
				"headers": map[string]any{"x token": "hunter2"},
			},
			want: []string{
				`headers has "x token", which is not the name of a header`,
				"headers.x token is not a reference: give secret://<vault>/<key>, " +
					"so that the value is in a vault and not in the config file",
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			t, ok := sink.Lookup("otlp")
			s.Require().True(ok)
			cfg, err := t.Decode(tt.cfg)
			s.Require().NoError(err)
			var got []string
			for _, err := range t.Check(cfg) {
				got = append(got, err.Error())
			}
			s.Equal(tt.want, got)
		})
	}
}

func (s *OTLPPublicTestSuite) TestOpenOTLP() {
	tests := []struct {
		name     string
		cfg      map[string]any
		wantDest string
		wantErr  string
	}{
		{
			name: "when the protocol is http the destination is the URL with no query",
			cfg: map[string]any{
				"url":      "https://otel.example.com/v1/logs?tenant=a",
				"protocol": "http",
			},
			wantDest: "https://otel.example.com/v1/logs",
		},
		{
			name:     "when the protocol is grpc the destination is the host and the port",
			cfg:      map[string]any{"url": "https://otel.example.com:4317", "protocol": "grpc"},
			wantDest: "otel.example.com:4317",
		},
		{
			name: "when a header is not a reference the sink does not open, and the error does not show it",
			cfg: map[string]any{
				"url": "https://otel.example.com", "protocol": "http",
				"headers": map[string]any{"authorization": "hunter2"},
			},
			wantErr: "headers.authorization is not a reference",
		},
		{
			name: "when the CA file does not read the sink does not open",
			cfg: map[string]any{
				"url": "https://otel.example.com", "protocol": "http",
				"tls": map[string]any{"ca_file": "/no/such/ca.pem"},
			},
			wantErr: "read ca_file",
		},
		{
			name:    "when a URL does not parse the sink does not open",
			cfg:     map[string]any{"url": "https://otel.example.com:4317/%zz", "protocol": "grpc"},
			wantErr: "url:",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			t, ok := sink.Lookup("otlp")
			s.Require().True(ok)
			cfg, err := t.Decode(tt.cfg)
			s.Require().NoError(err)
			out, err := t.Open(cfg, sink.Env{})
			if tt.wantErr != "" {
				s.Require().Error(err)
				s.Contains(err.Error(), tt.wantErr)
				s.NotContains(err.Error(), "hunter2")

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantDest, out.Destination)
		})
	}
}
