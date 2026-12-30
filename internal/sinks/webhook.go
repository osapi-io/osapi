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

package sinks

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
	"github.com/osapi-io/osapi/pkg/sdk/extension/sink"
)

// SignatureHeader is the header of the signature of each batch that a
// webhook posts: sha256=<hex>, the HMAC-SHA256 of the body with the secret
// of the sink.
const SignatureHeader = "X-Osapi-Signature"

// answerLimit is the most bytes of an answer that a webhook reads, so that
// the connection can be used again.
const answerLimit = 64 << 10

// WebhookConfig is the config block of a webhook.
type WebhookConfig struct {
	// URL is the HTTPS URL that the webhook posts to.
	URL string `mapstructure:"url" validate:"required,http_url" doc:"The HTTPS URL that the webhook posts each batch to."`
	// Secret signs each batch. It is a reference, secret://<vault>/<key>,
	// and never the secret itself.
	Secret string `mapstructure:"secret" validate:"required" doc:"The reference, secret://<vault>/<key>, of the key of the HMAC-SHA256 signature of each batch, which the header X-Osapi-Signature carries."`
	// TLS is the TLS of the connection. A webhook always uses TLS.
	TLS config.ClientTLS `mapstructure:"tls" doc:"The TLS of the connection to the webhook, which always uses TLS."`
}

// Webhook posts each batch to an HTTPS URL, signed with a secret.
var Webhook = sink.Register(sink.Define(
	"webhook",
	"Posts each batch as one JSON document to an HTTPS URL, signed with HMAC-SHA256.",
	checkWebhook,
	openWebhook,
))

// checkWebhook is each problem of c: a URL that is not HTTPS or that has a
// user, and a secret that is not a reference. The struct rules refuse an
// empty URL and an empty secret.
func checkWebhook(
	c WebhookConfig,
) error {
	var errs []error
	u, err := url.Parse(c.URL)
	switch {
	case c.URL == "":
	case err != nil || u.Scheme != "https" || u.Host == "":
		errs = append(
			errs,
			errors.New("url is not an https:// URL: a webhook sends the log only over TLS"),
		)
	case u.User != nil:
		errs = append(errs, errors.New(
			"url has a user: a webhook signs each batch with its secret, and a URL keeps no secret",
		))
	}
	if c.Secret != "" && !vault.IsReference(c.Secret) {
		errs = append(errs, errors.New("secret is not a reference: give secret://<vault>/<key>, "+
			"so that the key of the signature is in a vault and not in the config file"))
	}

	return errors.Join(errs...)
}

// openWebhook is the sender of the webhook c, with the client of its TLS. A
// redirect would post the log and its signature to a different URL, so the
// client follows none.
func openWebhook(
	c WebhookConfig,
	env sink.Env,
) (sink.Sender, error) {
	// The error of a value that is not a reference would show the value,
	// which can be the secret itself.
	if !vault.IsReference(c.Secret) {
		return sink.Sender{}, errors.New("the secret is not a reference, secret://<vault>/<key>")
	}
	if _, err := vault.ParseReference(c.Secret); err != nil {
		return sink.Sender{}, err
	}
	tlsConfig, err := c.TLS.Config()
	if err != nil {
		return sink.Sender{}, err
	}
	transport, _ := http.DefaultTransport.(*http.Transport)
	transport = transport.Clone()
	transport.TLSClientConfig = tlsConfig
	w := &webhook{
		url: c.URL, destination: destination(c.URL), secret: c.Secret, env: env,
		client: &http.Client{
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}

	return sink.Sender{Destination: w.destination, Send: w.send}, nil
}

// webhook posts each batch to url, signed with the secret that the
// reference secret names.
type webhook struct {
	url string
	// destination is url with no query, which an error and the status
	// show.
	destination string
	secret      string
	env         sink.Env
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
	batch []sink.Entry,
) error {
	key, err := w.env.Secret(ctx, w.secret)
	if err != nil {
		return fmt.Errorf("read the secret of the webhook: %w", err)
	}
	b := body{Entries: make([]json.RawMessage, 0, len(batch))}
	for _, e := range batch {
		b.Entries = append(b.Entries, e.JSON)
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
