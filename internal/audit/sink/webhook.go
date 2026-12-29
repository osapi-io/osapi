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

package sink

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/secret/vault"
)

// SignatureHeader is the header of the signature of each batch that a
// webhook posts: sha256=<hex>, the HMAC-SHA256 of the body with the secret
// of the sink.
const SignatureHeader = "X-Osapi-Signature"

// answerLimit is the most bytes of an answer that a webhook reads, so that
// the connection can be used again.
const answerLimit = 64 << 10

// webhook posts each batch to url, signed with the secret that ref names.
type webhook struct {
	url string
	// destination is url with no query, which an error and the status
	// show.
	destination string
	ref         vault.Reference
	resolve     config.Resolver
	client      *http.Client
}

// body is what a webhook posts: the entries of the batch, oldest first.
type body struct {
	Entries []json.RawMessage `json:"entries"`
}

// send posts batch as one JSON document, with its signature. The secret is
// read from its vault for each batch, so a new secret takes effect at the
// next batch. An answer other than 2xx is an error.
func (w *webhook) send(
	ctx context.Context,
	batch []item,
) error {
	key, err := w.resolve(ctx, w.ref)
	if err != nil {
		return fmt.Errorf("read the secret of the webhook: %w", err)
	}
	b := body{Entries: make([]json.RawMessage, 0, len(batch))}
	for _, it := range batch {
		b.Entries = append(b.Entries, it.data)
	}
	data, err := json.Marshal(b)
	if err != nil {
		return fmt.Errorf("encode the batch: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("post to %s: %w", w.destination, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(SignatureHeader, Sign(key, data))
	resp, err := w.client.Do(req)
	if err != nil {
		// The error of the client names the URL with its query.
		if ue := (*url.Error)(nil); errors.As(err, &ue) {
			err = ue.Err
		}

		return fmt.Errorf("post to %s: %w", w.destination, err)
	}
	defer func() { _ = resp.Body.Close() }()
	//nolint:errcheck // the answer is read only so that the connection is used again
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, answerLimit))
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("post to %s: the sink answered %s", w.destination, resp.Status)
	}

	return nil
}

// Sign is the value of SignatureHeader of data with key: sha256=, then the
// HMAC-SHA256 of data in hex. A receiver computes it again to check a
// batch.
func Sign(
	key []byte,
	data []byte,
) string {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)

	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// destination is the URL raw with no user and no query: what an error, a
// span and the status show of a webhook.
func destination(
	raw string,
) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}

	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
}
