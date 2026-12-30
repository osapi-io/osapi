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

package natsvault_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
)

type TypePublicTestSuite struct {
	suite.Suite

	ctx context.Context
}

func (s *TypePublicTestSuite) SetupTest() {
	s.ctx = vault.WithActor(context.Background(), "ops@example.com")
}

func (s *TypePublicTestSuite) TestType() {
	tests := []struct {
		name     string
		spec     vault.Spec
		noSealer bool
		// noStore opens the type with an Env that has no store of osapi.
		noStore bool
		wantErr string
	}{
		{
			name: "when the vault is of type nats, it opens it with the sealer",
			spec: vault.Spec{Name: "default", Type: "nats"},
		},
		{
			name:     "when the controller gives no sealer, it refuses the vault",
			spec:     vault.Spec{Name: "default", Type: "nats"},
			noSealer: true,
			wantErr:  `vault "default": a nats vault needs the signer, which holds its key`,
		},
		{
			name:    "when the Env has no store of osapi, it refuses the vault",
			noStore: true,
			wantErr: "a nats vault needs the store of osapi",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.noStore {
				s.EqualError(natsvault.ExportOpenWithNoStore(s.ctx), tc.wantErr)

				return
			}
			env := vault.Env{NATS: startNATS(s.T()), Bucket: testBucket}
			if !tc.noSealer {
				_, env.Sealer = keyFile(s.T())
			}
			set, err := vault.Open(s.ctx, env, []vault.Spec{tc.spec})
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			_, ok := set.Get("default")
			s.True(ok)
			s.Equal(natsvault.TypeName, natsvault.Type.Name())
			t, ok := vault.Lookup(natsvault.TypeName)
			s.True(ok)
			s.Equal("Config", t.Config.Name())
		})
	}
}

func TestTypePublicTestSuite(t *testing.T) {
	suite.Run(t, new(TypePublicTestSuite))
}
