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

package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/tlspolicy"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

// waitTries and waitEvery are how many times, and how often, a command
// asks again: for the certificate of the API and the answer of the
// controller, which each start after their install. Tests make them short.
var (
	waitTries = 60
	waitEvery = 2 * time.Second
)

// errPin is an answer of the controller with a certificate that is not
// the one that its host reports.
var errPin = errors.New("the certificate of the controller is not the one that its host reports")

// controllerClient is the client of the controller at url, with token.
// For an https URL, it trusts only the certificate whose fingerprint the
// host of the controller reports over SSH, which known_hosts checks: the
// controller's certificate can be self-signed. controller keeps it as its pin.
func controllerClient(
	ctx context.Context,
	d Deps,
	url string,
	token string,
	controller *host,
) (*client.Client, error) {
	t := http.DefaultTransport.(*http.Transport).Clone()
	if strings.HasPrefix(url, "https://") {
		out, err := waitRun(ctx, controller.sh, controller.address,
			controllerWords("pki", "cert", "get", "--name", "api", "--json"))
		if err != nil {
			return nil, err
		}
		var cert struct {
			Fingerprint string `json:"fingerprint"`
		}
		if err := json.Unmarshal(out, &cert); err != nil || cert.Fingerprint == "" {
			return nil, fmt.Errorf("on %s, the certificate of the API: %w",
				controller.address, errOutput)
		}
		controller.pin = cert.Fingerprint
		t.TLSClientConfig = tlspolicy.Pinned(cert.Fingerprint, errPin)
	}

	return d.Client(url, token, t), nil
}

// waitRun runs the words of a command on host through sh until it exits
// 0, at most waitTries times, and gives its standard output.
func waitRun(
	ctx context.Context,
	sh Shell,
	host string,
	words []string,
) ([]byte, error) {
	var out []byte
	err := wait(ctx, func() error {
		res, err := run(ctx, sh, host, words, nil)
		out = res.Stdout

		return err
	})

	return out, err
}

// stopError is an error that ends a wait at once.
type stopError struct{ error }

// answered is err as the end of a wait when the controller refused the
// request, with a status under 500 or a 507 of a store that has no room,
// or showed another certificate, and as a reason to wait when it did not
// answer, or answered another 5xx, as it does while NATS restarts.
func answered(
	err error,
) error {
	apiErr := new(client.APIError)
	if errors.Is(err, errPin) || errors.As(err, &apiErr) &&
		(apiErr.StatusCode < 500 || apiErr.StatusCode == http.StatusInsufficientStorage) {
		return stopError{err}
	}

	return err
}

// wait calls fn until it gives nil or a stopError, at most waitTries
// times, waitEvery apart, and gives its last error.
func wait(
	ctx context.Context,
	fn func() error,
) error {
	var err error
	for i := range waitTries {
		if i > 0 {
			select {
			case <-ctx.Done():
				return errors.Join(err, ctx.Err())
			case <-time.After(waitEvery):
			}
		}
		if err = fn(); err == nil {
			return nil
		}
		if stop := (stopError{}); errors.As(err, &stop) {
			return stop.error
		}
	}

	return err
}
