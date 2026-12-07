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

package certificate_test

import (
	"context"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/certificate"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
)

type ReaderPublicTestSuite struct {
	suite.Suite
}

// TestWrites: the reader changes nothing. This is the reader's own answer.
// A get of a CA that the host does not trust is an error.
func (s *ReaderPublicTestSuite) TestWrites() {
	p, err := certificate.NewReader(host.Host{FS: memfs.New()})
	s.Require().NoError(err)
	ctx := context.Background()
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a get of a certificate that is not there fails",
			validateFunc: func() {
				_, err = p.Get(ctx, "nothing")
				s.Error(err)
			},
		},
		{
			name: "a deploy and a remove are unsupported",
			validateFunc: func() {
				_, err = p.Deploy(ctx, "internal-ca", "internal-ca.pem", true)
				s.ErrorIs(err, behavior.ErrUnsupported)
				_, err = p.Remove(ctx, "internal-ca")
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestReadOnly: an agent with no file state store has no managedfile, and
// osapi does not support Alpine. On each, the writer is the reader, and its
// writes are unsupported.
func (s *ReaderPublicTestSuite) TestReadOnly() {
	for _, h := range []host.Host{
		{Platform: behavior.PlatformDebian},
		{Platform: "alpine", Required: map[string]any{"managedfile": managedfile.NewDebian(nil, nil, "", nil, "")}},
	} {
		p, err := certificate.NewWriter(h)
		s.Require().NoError(err)

		_, err = p.Remove(context.Background(), "internal-ca")
		s.ErrorIs(err, behavior.ErrUnsupported, h.Platform)
	}
}

func TestReaderPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ReaderPublicTestSuite))
}
