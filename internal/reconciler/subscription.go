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

package reconciler

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/nats-io/nats.go"
)

// ErrStopped is a subscription that ended while its process runs.
var ErrStopped = errors.New("the subscription stopped")

// Subscription keeps the subscription of a request handler. NATS gives each
// request to the handler at once: only the subscription is a state, which the
// reconciler of the handler keeps.
type Subscription struct {
	// subscribe subscribes the handler. The subscription outlives a
	// reconcile, so its base is the ctx of the process, not the ctx of the
	// reconcile, which bounds only a dial.
	subscribe func(ctx context.Context) (*nats.Subscription, error)
	// refusal is why NATS refused the last subscribe to a subject, or nil.
	refusal func(subject string) error

	mu  sync.Mutex
	sub *nats.Subscription
}

// Keep is the Subscription that subscribe makes, with refusal, which tells why
// NATS refused a subject: the Refusal of the *natsclient.Client that subscribe
// uses.
func Keep(
	subscribe func(ctx context.Context) (*nats.Subscription, error),
	refusal func(subject string) error,
) *Subscription {
	return &Subscription{subscribe: subscribe, refusal: refusal}
}

// Check subscribes when there is no subscription, when it stopped, and when
// NATS refused its subject. NATS refuses a subject after the subscribe
// returned, and the subscription then still looks valid. A subscription that
// stopped or that NATS refused is the error, also when the next subscribe
// works: the status shows it until a Check finds the subscription as it
// must be.
func (s *Subscription) Check(
	ctx context.Context,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var why error
	switch {
	case s.sub == nil:
	case !s.sub.IsValid():
		why = fmt.Errorf("%w: %s", ErrStopped, s.sub.Subject)
	default:
		if why = s.refusal(s.sub.Subject); why == nil {
			return nil
		}
		// The server has no interest to remove: only the client drops it.
		//nolint:errcheck // a subscription that the client dropped already is gone
		_ = s.sub.Unsubscribe()
	}
	sub, err := s.subscribe(ctx)
	s.sub = sub

	return errors.Join(why, err)
}

// Stop ends the subscription, when there is one. The next Check subscribes
// again.
func (s *Subscription) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sub == nil {
		return
	}
	//nolint:errcheck // a subscription that stopped already is gone
	_ = s.sub.Unsubscribe()
	s.sub = nil
}
