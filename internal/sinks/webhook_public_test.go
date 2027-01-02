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
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/sinks"
)

// hookKey is the secret of each webhook of the tests.
const hookKey = "f3a9c2e17b4d6085a1c3e5f7092b4d6e"

// hookRef is the reference of hookKey.
const hookRef = "secret://default/audit-hook"

// resolveHook gives hookKey for hookRef, and no other key.
func resolveHook(
	_ context.Context,
	ref vault.Reference,
) ([]byte, error) {
	if ref.Vault == "default" && ref.Key == "audit-hook" {
		return []byte(hookKey), nil
	}

	return nil, errors.New(ref.String() + ": the vault \"default\" has no key")
}

// hookRequest is one request that a hookServer took.
type hookRequest struct {
	at        time.Time
	signature string
	kind      string
	body      []byte
	// code is the status that the server answered.
	code int
}

// hookServer is a webhook receiver over TLS, with the CA file that trusts
// it. answer is the status of each request, by its number from 0.
type hookServer struct {
	*httptest.Server
	caFile string

	mu       sync.Mutex
	requests []hookRequest
	answer   func(n int) int
	// hold, when it is set, holds each request until it closes, and held
	// counts the requests that it holds.
	hold chan struct{}
	held int
}

// waiting is whether a request waits for hold.
func (h *hookServer) waiting() bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.held > 0
}

// newHookServer starts a hookServer that answers each request with answer,
// and stops it when the test ends.
func newHookServer(
	t *testing.T,
	answer func(n int) int,
) *hookServer {
	h := &hookServer{answer: answer}
	h.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if h.hold != nil {
			h.mu.Lock()
			h.held++
			h.mu.Unlock()
			select {
			case <-h.hold:
			case <-r.Context().Done():
			}
		}
		h.mu.Lock()
		code := h.answer(len(h.requests))
		h.requests = append(h.requests, hookRequest{
			at: time.Now(), signature: r.Header.Get(sinks.SignatureHeader),
			kind: r.Header.Get("Content-Type"), body: body, code: code,
		})
		h.mu.Unlock()
		if code >= 300 && code < 400 {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(code)
	}))
	t.Cleanup(h.Close)
	h.caFile = filepath.Join(t.TempDir(), "ca.pem")
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: h.Certificate().Raw})
	if err := os.WriteFile(h.caFile, data, 0o600); err != nil {
		t.Fatal(err)
	}

	return h
}

// ok answers each request with 200.
func ok(
	_ int,
) int {
	return http.StatusOK
}

// spec is a webhook sink of h, named name.
func (h *hookServer) spec(
	name string,
) config.AuditSink {
	return config.AuditSink{
		Name: name, Type: "webhook", Config: map[string]any{
			"url": h.URL + "/osapi?token=abc", "secret": hookRef,
			"tls": map[string]any{"ca_file": h.caFile},
		},
	}
}

// taken are the requests so far.
func (h *hookServer) taken() []hookRequest {
	h.mu.Lock()
	defer h.mu.Unlock()

	return append([]hookRequest(nil), h.requests...)
}

// seqs are the seq of each entry of each request that the server answered
// with 2xx, in the order that it got them.
func (h *hookServer) seqs() []uint64 {
	var out []uint64
	for _, r := range h.taken() {
		if r.code < 200 || r.code > 299 {
			continue
		}
		var b struct {
			Entries []struct {
				Seq uint64 `json:"seq"`
			} `json:"entries"`
		}
		if err := json.Unmarshal(r.body, &b); err != nil {
			continue
		}
		for _, e := range b.Entries {
			out = append(out, e.Seq)
		}
	}

	return out
}

type WebhookPublicTestSuite struct {
	suite.Suite
}

func TestWebhookPublicTestSuite(t *testing.T) {
	suite.Run(t, new(WebhookPublicTestSuite))
}

func (s *WebhookPublicTestSuite) TestSend() {
	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	// h0 is a URL with no server: a URL that does not parse posts nowhere.
	h0 := "https://127.0.0.1:1"
	tests := []struct {
		name string
		// answer is the status of each request of the server.
		answer func(n int) int
		// spec changes the sink of the server.
		spec func(spec *config.AuditSink)
		// entries are the entries of the batch, two of them when empty.
		entries []string
		wantErr string
		// wantRefused is an error that refuses the batch for good.
		wantRefused  bool
		validateFunc func(h *hookServer)
	}{
		{
			name:   "when the sink takes the batch it got the entries in one signed post",
			answer: ok,
			validateFunc: func(h *hookServer) {
				reqs := h.taken()
				s.Require().Len(reqs, 1)
				s.JSONEq(
					`{"entries":[{"id":"a","seq":1},{"id":"b","seq":2}]}`,
					string(reqs[0].body),
				)
				s.Equal("application/json", reqs[0].kind)
				s.Equal(sinks.Sign([]byte(hookKey), reqs[0].body), reqs[0].signature)
			},
		},
		{
			name:    "when the sink answers 503 the error has the status and no query",
			answer:  func(int) int { return http.StatusServiceUnavailable },
			wantErr: "the sink answered 503 Service Unavailable",
			validateFunc: func(h *hookServer) {
				s.Len(h.taken(), 1)
			},
		},
		{
			name:        "when the sink answers 400 the batch is refused for good",
			answer:      func(int) int { return http.StatusBadRequest },
			wantErr:     "the sink answered 400 Bad Request",
			wantRefused: true,
			validateFunc: func(h *hookServer) {
				s.Len(h.taken(), 1)
			},
		},
		{
			name:        "when the sink answers 413 the batch is refused for good",
			answer:      func(int) int { return http.StatusRequestEntityTooLarge },
			wantErr:     "the sink answered 413 Request Entity Too Large",
			wantRefused: true,
			validateFunc: func(h *hookServer) {
				s.Len(h.taken(), 1)
			},
		},
		{
			name:    "when the sink answers 429 the batch is tried again",
			answer:  func(int) int { return http.StatusTooManyRequests },
			wantErr: "the sink answered 429 Too Many Requests",
			validateFunc: func(h *hookServer) {
				s.Len(h.taken(), 1)
			},
		},
		{
			name:    "when the sink answers 408 the batch is tried again",
			answer:  func(int) int { return http.StatusRequestTimeout },
			wantErr: "the sink answered 408 Request Timeout",
			validateFunc: func(h *hookServer) {
				s.Len(h.taken(), 1)
			},
		},
		{
			name:    "when the sink answers with a redirect the post does not follow it",
			answer:  func(int) int { return http.StatusTemporaryRedirect },
			wantErr: "the sink answered 307 Temporary Redirect",
			validateFunc: func(h *hookServer) {
				s.Len(h.taken(), 1)
			},
		},
		{
			name:    "when the vault has no secret nothing is posted",
			answer:  ok,
			spec:    func(spec *config.AuditSink) { spec.Config["secret"] = "secret://default/gone" },
			wantErr: "read the secret of the webhook: secret://default/gone",
			validateFunc: func(h *hookServer) {
				s.Empty(h.taken())
			},
		},
		{
			name:    "when an entry is not JSON the batch is not posted",
			answer:  ok,
			entries: []string{"{"},
			wantErr: "encode the batch",
			validateFunc: func(h *hookServer) {
				s.Empty(h.taken())
			},
		},
		{
			name:    "when the URL does not parse nothing is posted",
			answer:  ok,
			spec:    func(spec *config.AuditSink) { spec.Config["url"] = h0 + "/%zz" },
			wantErr: "url is not an https:// URL",
			validateFunc: func(h *hookServer) {
				s.Empty(h.taken())
			},
		},
		{
			name:    "when osapi does not trust the certificate of the sink nothing is posted",
			answer:  ok,
			spec:    func(spec *config.AuditSink) { delete(spec.Config, "tls") },
			wantErr: "certificate",
			validateFunc: func(h *hookServer) {
				s.Empty(h.taken())
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			h := newHookServer(s.T(), tt.answer)
			spec := h.spec("siem")
			if tt.spec != nil {
				tt.spec(&spec)
			}
			entries := tt.entries
			if entries == nil {
				entries = []string{`{"id":"a","seq":1}`, `{"id":"b","seq":2}`}
			}
			err := sinks.Send(
				context.Background(),
				spec,
				resolveHook,
				"controller-01",
				at,
				entries...)
			if tt.wantErr == "" {
				s.NoError(err)
			} else {
				s.Require().Error(err)
				s.Contains(err.Error(), tt.wantErr)
				s.NotContains(err.Error(), "token=abc")
				s.Equal(tt.wantRefused, errors.Is(err, sink.ErrRefused))
			}
			tt.validateFunc(h)
		})
	}
}

func (s *WebhookPublicTestSuite) TestCheckWebhook() {
	tests := []struct {
		name string
		cfg  map[string]any
		want []string
	}{
		{
			name: "when the block is valid there is no problem",
			cfg:  map[string]any{"url": "https://siem.example.com/audit", "secret": hookRef},
		},
		{
			name: "when the URL is empty only the struct rule refuses it",
			cfg:  map[string]any{"secret": hookRef},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			t, ok := sink.Lookup("webhook")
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

func (s *WebhookPublicTestSuite) TestOpenWebhook() {
	tests := []struct {
		name    string
		cfg     map[string]any
		wantErr string
	}{
		{
			name:    "when the secret is not a reference the sink does not open, and the error does not show it",
			cfg:     map[string]any{"url": "https://siem.example.com", "secret": "hunter2"},
			wantErr: "the secret is not a reference, secret://<vault>/<key>",
		},
		{
			name:    "when the URL does not parse the sink opens, and each batch fails",
			cfg:     map[string]any{"url": "https://127.0.0.1:1/%zz", "secret": hookRef},
			wantErr: "post to :",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			t, ok := sink.Lookup("webhook")
			s.Require().True(ok)
			cfg, err := t.Decode(tt.cfg)
			s.Require().NoError(err)
			out, err := t.Open(cfg, sink.Env{Secret: func(context.Context, string) ([]byte, error) {
				return []byte(hookKey), nil
			}})
			if err == nil {
				err = out.Send(context.Background(), []sink.Entry{{JSON: []byte(`{}`)}})
			}
			s.Require().Error(err)
			s.Contains(err.Error(), tt.wantErr)
			s.NotContains(err.Error(), "hunter2")
		})
	}
}

func (s *WebhookPublicTestSuite) TestSign() {
	tests := []struct {
		name string
		key  string
		data string
		want string
	}{
		{
			name: "when the key and the data are the common example the HMAC is the known one",
			key:  "key",
			data: "The quick brown fox jumps over the lazy dog",
			want: "sha256=f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, sinks.Sign([]byte(tt.key), []byte(tt.data)))
		})
	}
}

func (s *WebhookPublicTestSuite) TestDestination() {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "when the URL has a user and a query the destination has neither",
			raw:  "https://ops:pw@siem.example.com:8443/osapi?token=abc",
			want: "https://siem.example.com:8443/osapi",
		},
		{
			name: "when the URL does not parse the destination is empty",
			raw:  "https://siem.example.com/%zz",
			want: "",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, sinks.Destination(tt.raw))
		})
	}
}
