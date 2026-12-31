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
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/osapi-io/osapi/internal/sinks"
)

// downSink is an address where nothing listens: a sink there cannot take an
// entry.
const downSink = "127.0.0.1:1"

// syslogReceiver is the address of a syslog server of the suite, which takes
// each connection and reads each message that comes. It starts once.
var syslogReceiver = sync.OnceValue(func() string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return downSink
	}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				//nolint:errcheck // the receiver keeps nothing: the sink's status tells the delivery
				_, _ = io.Copy(io.Discard, conn)
			}()
		}
	}()

	return l.Addr().String()
})

// otlpReceiver is the URL of the logs of a fake OTLP receiver over TLS, which
// takes each export, and the file of its certificate, which the sink
// trusts. The receiver keeps nothing: the status of the sink tells the
// delivery.
var otlpReceiver = sync.OnceValues(func() (string, string) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		//nolint:errcheck // the receiver keeps nothing
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	ca := filepath.Join(os.TempDir(), "osapi-int-otlp-ca.pem")
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(ca, data, 0o600); err != nil {
		return "https://" + downSink + "/v1/logs", ""
	}

	return srv.URL + "/v1/logs", ca
})

// webhookKey is the key of the signature of the webhook sink of the suite,
// which the scenario of the sinks stores in the vault of its fixture.
const webhookKey = "the key of the webhook of the suite"

// webhookReceiver is the URL of a webhook of the suite over TLS, and the file
// of its certificate, which the sink trusts. It answers 200 to a batch with
// the signature of webhookKey, and 401 to each other, so the status of the
// sink tells that it signed each batch with the key of its vault.
var webhookReceiver = sync.OnceValues(func() (string, string) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil ||
			r.Header.Get(sinks.SignatureHeader) != sinks.Sign([]byte(webhookKey), body) {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	ca := filepath.Join(os.TempDir(), "osapi-int-webhook-ca.pem")
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(ca, data, 0o600); err != nil {
		return "https://" + downSink + "/batch", ""
	}

	return srv.URL + "/batch", ca
})

// auditWriteScenarios hold a write to its entry: the answer of a write comes
// after the audit log stored its entry, so a read of the log right after it
// has the entry, and the controller has no AuditBehind.
func auditWriteScenarios() []scenario {
	return []scenario{
		{
			name:              "a write gets its answer after the audit log stored its entry",
			fixture:           true,
			fixtureController: map[string]any{"audit": map[string]any{"store_timeout": "2s"}},
			steps: []step{
				{
					name: "pause a reconciler",
					on:   onFixture,
					cli: []string{
						"client", "reconciler", "pause", "--name", "dead-letters", "--json",
					},
				},
				{
					name: "the log has the entry of the pause at once",
					on:   onFixture,
					cli: []string{
						"client", "audit", "list", "--writes", "--limit", "1", "--json",
					},
					checks: []check{
						{
							path: "items[0].path",
							op:   "==",
							want: "/api/reconciler/dead-letters/pause",
						},
						{path: "items[0].result", op: "==", want: "ok"},
					},
				},
				{
					name: "resume the reconciler",
					on:   onFixture,
					cli: []string{
						"client", "reconciler", "resume", "--name", "dead-letters", "--json",
					},
				},
				{
					name: "the controller has no AuditBehind",
					on:   onFixture,
					cli:  []string{"client", "health", "status", "--json"},
					checks: []check{
						{
							path: "registry[type=controller].conditions[*]",
							op:   "lacks",
							want: "AuditBehind",
						},
					},
				},
			},
		},
	}
}

// auditSinkScenarios push the audit log of a fixture to its sinks: a syslog
// sink, an OTLP sink and a webhook that take each entry, and one that is
// down. The webhook reads its key from the vault, where the first step puts
// it: until then each delivery to it fails, and the sink tries again.
func auditSinkScenarios() []scenario {
	return []scenario{
		{
			name:             "the controller pushes its audit log to its sinks",
			fixture:          true,
			fixtureAutoAdmit: true,
			// Each entry that the start writes is one to send.
			fixtureController: map[string]any{"audit": map[string]any{
				"behind": 1,
				// The webhook tries again soon after its key is in the vault.
				"retry_max": "5s",
				"sinks": []any{
					map[string]any{
						"name":   "int-syslog",
						"type":   "syslog",
						"start":  "all",
						"config": map[string]any{"address": syslogReceiver()},
					},
					map[string]any{
						"name": "int-down", "type": "syslog", "start": "all",
						"config": map[string]any{"address": downSink},
					},
					// The filter leaves out each entry of the start but the
					// make of the consumers, audit_sink.create.
					map[string]any{
						"name": "int-filter", "type": "syslog", "start": "all",
						"actions": []any{"audit_sink."},
						"config":  map[string]any{"address": syslogReceiver()},
					},
					func() map[string]any {
						url, ca := otlpReceiver()
						return map[string]any{
							"name":  "int-otlp",
							"type":  "otlp",
							"start": "new",
							"config": map[string]any{
								"url": url, "protocol": "http",
								"tls": map[string]any{"ca_file": ca},
							},
						}
					}(),
					func() map[string]any {
						url, ca := webhookReceiver()
						return map[string]any{
							"name":  "int-webhook",
							"type":  "webhook",
							"start": "all",
							"config": map[string]any{
								"url": url, "secret": "secret://default/int-webhook",
								"tls": map[string]any{"ca_file": ca},
							},
						}
					}(),
				},
			}},
			steps: []step{
				{
					name:  "put the key of the webhook in the vault",
					on:    onFixture,
					stdin: webhookKey,
					cli: []string{
						"client", "secret", "create", "--vault", "default", "--key", "int-webhook",
						"--value", "-",
					},
				},
				{
					name: "the sink that takes the log has a position, and the one that is down an error",
					on:   onFixture,
					cli:  []string{"client", "audit", "sink", "list", "--json"},
					checks: []check{
						{path: "items[name=int-syslog].type", op: "==", want: "syslog"},
						{path: "items[name=int-syslog].delivered_at", op: "nonempty"},
						{path: "items[name=int-syslog].position", op: "!=", want: "0"},
						{
							path: "items[name=int-down].error",
							op:   "contains",
							want: "connect to " + downSink,
						},
						{path: "items[name=int-down].error_at", op: "nonempty"},
						{path: "items[name=int-down].backlog", op: "!=", want: "0"},
						{path: "items[name=int-otlp].type", op: "==", want: "otlp"},
						{path: "items[name=int-otlp].delivered_at", op: "nonempty"},
						{path: "items[name=int-otlp].position", op: "!=", want: "0"},
						{path: "items[name=int-webhook].type", op: "==", want: "webhook"},
						{path: "items[name=int-webhook].delivered_at", op: "nonempty"},
						{path: "items[name=int-webhook].position", op: "!=", want: "0"},
						{
							path: "items[name=int-down].reconciler",
							op:   "==",
							want: "audit-sink-int-down",
						},
						// Each read of the list writes an entry that the filter
						// leaves out, so the backlog of the filter is not 0 while
						// the step polls. Its position moves past them.
						{path: "items[name=int-filter].delivered_at", op: "nonempty"},
						{path: "items[name=int-filter].position", op: "!=", want: "0"},
						{path: "total_items", op: "==", want: "5"},
					},
					wait:  time.Minute,
					pause: 2 * time.Second,
				},
				{
					name: "the reconciler of the sink that is down has the error of its delivery",
					on:   onFixture,
					cli: []string{
						"client",
						"reconciler",
						"get",
						"--name",
						"audit-sink-int-down",
						"--json",
					},
					checks: []check{
						{path: "name", op: "==", want: "audit-sink-int-down"},
						{path: "kind", op: "==", want: "AuditSink"},
						{path: "last_error", op: "contains", want: "connect to " + downSink},
					},
					wait:  time.Minute,
					pause: 2 * time.Second,
				},
				{
					name: "the reconcilers list each sink",
					on:   onFixture,
					cli:  []string{"client", "reconciler", "list", "--json"},
					checks: []check{
						{
							path: "items[name=audit-sink-int-syslog].kind",
							op:   "==",
							want: "AuditSink",
						},
						{path: "items[name=audit-sink-int-otlp].kind", op: "==", want: "AuditSink"},
						{
							path: "items[name=audit-sink-int-webhook].kind",
							op:   "==",
							want: "AuditSink",
						},
					},
				},
				{
					name: "health status has the condition of the sink that is down",
					on:   onFixture,
					cli:  []string{"client", "health", "status", "--json"},
					checks: []check{
						{
							path: "registry[type=controller].conditions[*]",
							op:   "has",
							want: "AuditSinkBehind",
						},
						// The reason names the sink, and the default vault
						// answers.
						{
							path: "registry[type=controller].reasons",
							op:   "contains",
							want: "int-down",
						},
						{
							path: "registry[type=controller].conditions[*]",
							op:   "lacks",
							want: "VaultUnreachable",
						},
					},
					wait:  time.Minute,
					pause: 2 * time.Second,
				},
			},
		},
	}
}
