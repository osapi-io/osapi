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
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/sinks"
)

// downSink is an address where nothing listens: a sink there cannot take an
// entry.
const downSink = "127.0.0.1:1"

// sinkActions is the file where the syslog receivers of the suite keep what
// each sink got: a JSON object of the name of each sink to the action of each
// entry, as the filter of a sink reads it. Each message writes it again.
var sinkActions = filepath.Join(os.TempDir(), "osapi-int-sink-actions.json")

// receivers are the syslog receivers of the suite by the name of their sink:
// the address of each, and the actions that each got.
var receivers = struct {
	sync.Mutex
	addr    map[string]string
	actions map[string][]string
}{addr: map[string]string{}, actions: map[string][]string{}}

// syslogReceiver is the address of a syslog server of the suite for the sink
// name, which takes each connection, reads each message that comes, and keeps
// the action of its entry in sinkActions. It starts once for each name, and
// writes sinkActions with no action for it, so the file of an earlier run is
// not read.
func syslogReceiver(
	name string,
) string {
	receivers.Lock()
	defer receivers.Unlock()
	if addr, ok := receivers.addr[name]; ok {
		return addr
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return downSink
	}
	receivers.actions[name] = []string{}
	if err := writeSinkActions(); err != nil {
		_ = l.Close()
		delete(receivers.actions, name)

		return downSink
	}
	receivers.addr[name] = l.Addr().String()
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				keepActions(conn, func(action string) {
					receivers.Lock()
					defer receivers.Unlock()
					receivers.actions[name] = append(receivers.actions[name], action)
					// A file that is not written fails the step that reads it.
					_ = writeSinkActions()
				})
			}()
		}
	}()

	return receivers.addr[name]
}

// keepActions reads each message of conn, which has its length before it
// (octet counting, RFC 6587) and the entry as JSON after " - audit - ", and
// gives keep the action of the entry: its action, or its operation ID, which
// the filter of a sink reads.
func keepActions(
	conn io.Reader,
	keep func(action string),
) {
	r := bufio.NewReader(conn)
	for {
		var n int
		if _, err := fmt.Fscan(r, &n); err != nil {
			return
		}
		// The space after the length, then the message.
		msg := make([]byte, n+1)
		if _, err := io.ReadFull(r, msg); err != nil {
			return
		}
		_, data, _ := strings.Cut(string(msg), " - audit - ")
		var e struct {
			Action      string `json:"action"`
			OperationID string `json:"operation_id"`
		}
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			// An entry that does not parse has no action: no filter takes it.
			keep("")

			continue
		}
		keep(cmp.Or(e.Action, e.OperationID))
	}
}

// writeSinkActions writes the actions of receivers to sinkActions. The caller
// holds the lock of receivers.
func writeSinkActions() error {
	data, err := json.Marshal(receivers.actions)
	if err != nil {
		return err
	}

	return os.WriteFile(sinkActions, data, 0o600)
}

// otlpReceiver is the URL of the logs of a fake OTLP receiver over TLS, which
// takes each export, and the file of its certificate, which the sink
// trusts. The receiver keeps nothing: the status of the sink tells the
// delivery.
var otlpReceiver = sync.OnceValues(func() (string, string) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
// sink, an OTLP sink and a webhook that take each entry, a syslog sink with a
// filter, and one that is down. The webhook reads its key from the vault,
// where the first step puts it: until then each delivery to it fails, and
// the sink tries again.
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
						"config": map[string]any{"address": syslogReceiver("int-syslog")},
					},
					map[string]any{
						"name": "int-down", "type": "syslog", "start": "all",
						"config": map[string]any{"address": downSink},
					},
					// The filter leaves out each entry of the start but the
					// make of the consumers, audit_sink.create. Its own
					// receiver keeps what it got.
					map[string]any{
						"name": "int-filter", "type": "syslog", "start": "all",
						"actions": []any{"audit_sink."},
						"config":  map[string]any{"address": syslogReceiver("int-filter")},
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
						// The step does not check the backlog of the filter. The
						// log gets entries while it polls: each poll writes one,
						// and the webhook writes one for each batch, because it
						// reads its key from the vault through the signer, which
						// writes signer.open for each read, and the webhook then
						// sends that entry in its next batch. An entry that the
						// filter leaves out waits in a pull for up to
						// controller.audit.wait, so its backlog is seldom 0. The
						// next step reads what the filter sent.
						{path: "items[name=int-filter].delivered_at", op: "nonempty"},
						{path: "total_items", op: "==", want: "5"},
					},
					wait:  time.Minute,
					pause: 2 * time.Second,
				},
				{
					name: "the sink with a filter sends only its actions, and the one with none the others",
					exec: []string{"sh", "-c", `cat "$1"`, "sh", sinkActions},
					checks: []check{
						{path: "int-filter[*]", op: "prefix", want: "audit_sink."},
						{path: "int-syslog[*]", op: "has", want: "signer.open"},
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

// TestKeepActions: keepActions reads what the syslog sink sends, and keeps
// the action that the filter of a sink reads.
func (s *ScenarioTestSuite) TestKeepActions() {
	tests := []struct {
		name    string
		entries []string
		want    []string
	}{
		{
			name:    "an entry with an action",
			entries: []string{`{"action":"audit_sink.create"}`},
			want:    []string{"audit_sink.create"},
		},
		{
			name:    "a summary with the separator and braces",
			entries: []string{`{"action":"signer.open","request_summary":"a - audit - {b}"}`},
			want:    []string{"signer.open"},
		},
		{
			name:    "an entry with an operation ID and no action",
			entries: []string{`{"operation_id":"PutNode"}`},
			want:    []string{"PutNode"},
		},
		{
			name:    "an entry with neither",
			entries: []string{`{"method":"GET"}`},
			want:    []string{""},
		},
		{
			name:    "an entry that does not parse",
			entries: []string{`not json`},
			want:    []string{""},
		},
		{
			name: "a batch of entries on one connection",
			entries: []string{
				`{"action":"audit_sink.create"}`,
				`{"action":"signer.open"}`,
				`{"operation_id":"PutNode"}`,
			},
			want: []string{"audit_sink.create", "signer.open", "PutNode"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			s.Require().NoError(err)
			defer func() { _ = l.Close() }()
			typ, ok := sink.Lookup(sinks.Syslog.Name())
			s.Require().True(ok)
			cfg, err := typ.Decode(map[string]any{"address": l.Addr().String()})
			s.Require().NoError(err)
			sender, err := typ.Open(cfg, sink.Env{Hostname: "controller.example.com"})
			s.Require().NoError(err)
			batch := make([]sink.Entry, 0, len(tc.entries))
			for _, e := range tc.entries {
				batch = append(batch, sink.Entry{Time: time.Now(), JSON: []byte(e)})
			}

			// The sender writes the batch and closes the connection, which
			// ends the read of keepActions.
			s.Require().NoError(sender.Send(context.Background(), batch))
			conn, err := l.Accept()
			s.Require().NoError(err)
			defer func() { _ = conn.Close() }()
			var got []string
			keepActions(conn, func(action string) { got = append(got, action) })

			s.Equal(tc.want, got)
		})
	}
}
