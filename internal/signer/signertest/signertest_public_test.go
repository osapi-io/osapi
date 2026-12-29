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

package signertest_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/signer"
	"github.com/osapi-io/osapi/internal/signer/signertest"
)

type SignertestPublicTestSuite struct {
	suite.Suite
}

func TestSignertestPublicTestSuite(t *testing.T) { suite.Run(t, new(SignertestPublicTestSuite)) }

func (s *SignertestPublicTestSuite) TestStart() {
	tests := []struct {
		name string
		key  string
	}{
		{name: "when a test asks the signer, it makes the key in the directory", key: "controller"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			dir := s.T().TempDir()
			c := &signer.Client{Socket: signertest.Start(s.T(), dir), Timeout: 5 * time.Second}

			pub, err := c.Load(context.Background(), tc.key, true)

			s.Require().NoError(err)
			s.NotEmpty(pub)
			s.FileExists(dir + "/" + tc.key + ".skey")
		})
	}
}

func (s *SignertestPublicTestSuite) TestSelf() {
	tests := []struct {
		name string
	}{
		{name: "when it reads the peer, it is the user of the test"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			uid, err := signertest.Self(nil)

			s.Require().NoError(err)
			s.Equal(uint32(os.Getuid()), uid)
		})
	}
}
