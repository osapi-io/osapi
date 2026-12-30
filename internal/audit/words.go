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

package audit

import (
	"net/http"
	"strings"
	"unicode"
)

// verbs are the words of what an entry did, by the verb that ends the path
// of a POST, such as /api/reconciler/cluster/pause, or that ends its action,
// such as cert.create.
var verbs = map[string]string{
	"admit":     "Admitted",
	"apply":     "Applied",
	"approve":   "Approved",
	"confirm":   "Confirmed",
	"connect":   "Connected",
	"create":    "Made",
	"delete":    "Deleted",
	"deny":      "Denied",
	"disable":   "Disabled",
	"drain":     "Drained",
	"enable":    "Enabled",
	"forget":    "Forgot",
	"generate":  "Generated",
	"join":      "Joined",
	"load":      "Loaded",
	"pause":     "Paused",
	"reject":    "Rejected",
	"remove":    "Removed",
	"rename":    "Renamed",
	"renew":     "Renewed",
	"request":   "Requested",
	"rescue":    "Rescued",
	"reset":     "Reset",
	"resume":    "Resumed",
	"retry":     "Retried",
	"revoke":    "Revoked",
	"rollback":  "Rolled back",
	"rotate":    "Rotated",
	"run":       "Ran",
	"setup":     "Set up",
	"sign":      "Signed",
	"switch":    "Switched",
	"take":      "Took",
	"trust":     "Trusted",
	"undrain":   "Undrained",
	"uninstall": "Uninstalled",
	"update":    "Updated",
}

// routes are the words of a write whose path ends in a thing, not a verb,
// by its method and the start of its path.
var routes = []struct{ prefix, words string }{
	{"POST /api/audit/local", "Wrote the entry of a run of osapi cluster"},
	{"POST /api/pki/key", "Started the rotation of the key"},
	{"POST /api/pki/nats", "Started the rotation of the certificate"},
	{"POST /api/secret/", "Wrote a secret"},
	{"PUT /api/secret/", "Wrote a secret"},
}

// things are the words of the thing of an action or of a path, by its first
// part, such as cert of cert.create or admission of /api/admission/<id>.
var things = map[string]string{
	"admission":  "machine",
	"audit sink": "an audit sink",
	"cert":       "a certificate",
	"key":        "a key",
}

// Words is what e did, in plain words: from the method and the path of a
// request, such as Paused reconciler cluster for POST
// /api/reconciler/cluster/pause, and from the action of a change that did
// not go through the API, such as Made a certificate for cert.create.
func (e Entry) Words() string {
	if e.Path == "" {
		return actionWords(e.Action)
	}
	path, _, _ := strings.Cut(e.Path, "?")
	for _, r := range routes {
		if strings.HasPrefix(e.Method+" "+path, r.prefix) {
			return r.words
		}
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/"), "/"), "/")
	if t, ok := things[parts[0]]; ok {
		parts[0] = t
	}
	last := len(parts) - 1
	switch verb, ok := verbs[parts[last]]; {
	case e.Method == http.MethodDelete:
		return phrase("Deleted", parts)
	case ok && e.Method == http.MethodPost:
		return phrase(verb, parts[:last])
	case e.OperationID != "":
		return idWords(e.OperationID)
	case e.Method == http.MethodGet:
		return "Read"
	case e.Method == http.MethodPut || e.Method == http.MethodPatch:
		return "Updated"
	default:
		return "Changed"
	}
}

// phrase is verb, then the parts of a path, such as Paused reconciler
// cluster.
func phrase(
	verb string,
	parts []string,
) string {
	return strings.TrimSpace(verb + " " + strings.Join(parts, " "))
}

// actionWords is an action in words: its verb, then its thing, such as
// Rotated agent key for agent.key.rotate.
func actionWords(
	action string,
) string {
	parts := strings.Split(action, ".")
	verb, ok := verbs[parts[len(parts)-1]]
	if !ok {
		return capital(strings.NewReplacer(".", " ", "_", " ").Replace(action))
	}
	rest := strings.ReplaceAll(strings.Join(parts[:len(parts)-1], " "), "_", " ")
	if t, ok := things[rest]; ok {
		rest = t
	}

	return strings.TrimSpace(verb + " " + rest)
}

// idWords is an operation ID in words: Pause reconciler for
// PauseReconciler, List PKI certs for ListPKICerts.
func idWords(
	id string,
) string {
	var b strings.Builder
	r := []rune(id)
	for i, c := range r {
		// A capital starts a word after a lower case letter, or before
		// one after a capital, as the C of PKICerts.
		if i > 0 && unicode.IsUpper(c) && (unicode.IsLower(r[i-1]) ||
			i+1 < len(r) && unicode.IsLower(r[i+1]) && unicode.IsUpper(r[i-1])) {
			b.WriteByte(' ')
		}
		b.WriteRune(c)
	}
	words := strings.Fields(b.String())
	for i, w := range words[1:] {
		if strings.ToUpper(w) != w {
			words[i+1] = strings.ToLower(w)
		}
	}

	return strings.Join(words, " ")
}

// capital is s with its first letter in upper case.
func capital(
	s string,
) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])

	return string(r)
}

// The results of a request, from its HTTP status.
const (
	ResultOK       = "ok"
	ResultRefused  = "refused"
	ResultRejected = "rejected"
	ResultFailed   = "failed"
)

// Result is the result of the request of e in a word, from its HTTP status:
// refused for 401 and 403, rejected for another 4xx, failed for a 5xx, else
// ok. The audit list counts by it, and the timeline gives it as the reason.
func (e Entry) Result() string {
	switch code := e.ResponseCode; {
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return ResultRefused
	case code >= http.StatusInternalServerError:
		return ResultFailed
	case code >= http.StatusBadRequest:
		return ResultRejected
	default:
		return ResultOK
	}
}
