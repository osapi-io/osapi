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

package pkilist

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type SamplesTestSuite struct {
	suite.Suite
}

func TestSamplesTestSuite(t *testing.T) { suite.Run(t, new(SamplesTestSuite)) }

// TestSampleList checks that the list of the docs prints each algorithm as
// pki key and pki cert print it: FIPS 140-3 approves each of them.
func (s *SamplesTestSuite) TestSampleList() {
	tests := []struct {
		name      string
		algorithm string
		approved  bool
	}{
		{
			name:      "the hybrid signing key is approved",
			algorithm: "Ed25519 and ML-DSA-65",
			approved:  true,
		},
		{name: "the JetStream key is approved", algorithm: "AES-256-GCM", approved: true},
		{name: "the P-256 certificate is approved", algorithm: "ECDSA P-256", approved: true},
	}

	got := map[string]bool{}
	for _, it := range sampleList.Items {
		got[it.Algorithm] = it.Approved
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			approved, ok := got[tc.algorithm]
			s.Require().True(ok)
			s.Equal(tc.approved, approved)
		})
	}
}
