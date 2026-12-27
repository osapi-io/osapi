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

package natsfollow_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
	internalreconciler "github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/natsfollow"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

type NATSFollowPublicTestSuite struct {
	suite.Suite
}

// TestReconciler: a change of the record and a tick are the same key, so they
// never run at the same time.
func (s *NATSFollowPublicTestSuite) TestReconciler() {
	tests := []struct {
		name  string
		value []byte
	}{
		{name: "when the record changes, it is the key of a tick", value: []byte("{}")},
		{name: "when the record goes, it is the key of a tick"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			watch := internalreconciler.Lookup(natsfollow.Reconciler.Name()).Sources[0]

			s.Equal(internalreconciler.BucketState, watch.Bucket)
			s.Equal(pki.ControllerKeyStateKey, watch.Pattern)
			s.Equal([]string{reconciler.Tick}, watch.Keys(pki.ControllerKeyStateKey, tc.value))
		})
	}
}

func TestNATSFollowPublicTestSuite(t *testing.T) {
	suite.Run(t, new(NATSFollowPublicTestSuite))
}
