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

package job_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type RegistrationPublicTestSuite struct {
	suite.Suite

	pub  pki.PublicKey
	priv pki.PrivateKey
}

func (s *RegistrationPublicTestSuite) SetupTest() {
	pub, priv, err := pki.GenerateKey()
	s.Require().NoError(err)
	s.pub, s.priv = pub, priv
}

// signed returns reg with a valid signature over its canonical bytes.
func (s *RegistrationPublicTestSuite) signed(
	reg job.AgentRegistration,
) job.AgentRegistration {
	s.T().Helper()

	reg.Signature = pki.Sign(s.priv, job.RegistrationSigningBytes(&reg))

	return reg
}

func (s *RegistrationPublicTestSuite) base() job.AgentRegistration {
	return job.AgentRegistration{
		MachineID:   "machine-001",
		Hostname:    "web-01",
		Fingerprint: "SHA256:abc",
		State:       "Ready",
		Labels:      map[string]string{"group": "web", "env": "prod"},
	}
}

func (s *RegistrationPublicTestSuite) TestVerifyRegistration() {
	tests := []struct {
		name         string
		build        func() (job.AgentRegistration, pki.PublicKey)
		validateFunc func(bool)
	}{
		{
			name: "accepts a registration signed by the stored key",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				return s.signed(s.base()), s.pub
			},
			validateFunc: func(ok bool) { s.True(ok) },
		},
		{
			name: "rejects a signature from another key",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				other, _, err := pki.GenerateKey()
				s.Require().NoError(err)

				return s.signed(s.base()), other
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "rejects an unsigned registration",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				return s.base(), s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "rejects when no key is supplied",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				return s.signed(s.base()), nil
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "rejects a key of a suite that the table does not have",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				return s.signed(s.base()), pki.PublicKey("short")
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "accepts a registration with the controller keys, signed",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.base()
				reg.ControllerKey = "SHA256:current"
				reg.ControllerKeyNext = "SHA256:next"

				return s.signed(reg), s.pub
			},
			validateFunc: func(ok bool) { s.True(ok) },
		},
		{
			name: "rejects a next controller key that the agent did not sign",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.base()
				reg.ControllerKey = "SHA256:current"
				reg = s.signed(reg)
				reg.ControllerKeyNext = "SHA256:next"

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "accepts a registration with the next NATS certificate, signed",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.base()
				reg.NATSCertNext = "SHA256:nats-next"

				return s.signed(reg), s.pub
			},
			validateFunc: func(ok bool) { s.True(ok) },
		},
		{
			name: "rejects a next NATS certificate that the agent did not sign",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.signed(s.base())
				reg.NATSCertNext = "SHA256:nats-next"

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "accepts a registration with loops, after the JSON of the registry",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.base()
				reg.Loops = []job.Loop{
					{
						Name:    "agent-facts",
						LastRun: time.Now().UTC(),
						LastErr: "no\nbucket",
						Retries: 2,
					},
				}
				data, err := json.Marshal(s.signed(reg))
				s.Require().NoError(err)
				var read job.AgentRegistration
				s.Require().NoError(json.Unmarshal(data, &read))

				return read, s.pub
			},
			validateFunc: func(ok bool) { s.True(ok) },
		},
		{
			name: "rejects a loop whose error the agent did not sign",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.base()
				reg.Loops = []job.Loop{{Name: "agent-facts", LastErr: "no bucket", Retries: 2}}
				reg = s.signed(reg)
				reg.Loops[0].LastErr = ""

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "accepts a registration with extensions, after the JSON of the registry",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.base()
				reg.Extensions = []types.Extension{{
					Name: "acme.backup", Kind: types.ExtensionBehavior,
					Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0", Sum: "h1:a=",
				}}
				data, err := json.Marshal(s.signed(reg))
				s.Require().NoError(err)
				var read job.AgentRegistration
				s.Require().NoError(json.Unmarshal(data, &read))

				return read, s.pub
			},
			validateFunc: func(ok bool) { s.True(ok) },
		},
		{
			name: "rejects an extension at a version that the agent did not sign, a routing input",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.base()
				reg.Extensions = []types.Extension{{Name: "acme.backup", ModuleVersion: "v0.4.0"}}
				reg = s.signed(reg)
				reg.Extensions[0].ModuleVersion = "v0.5.0"

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "rejects an extension with a hash that the agent did not sign",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.base()
				reg.Extensions = []types.Extension{{Name: "acme.backup", Sum: "h1:a="}}
				reg = s.signed(reg)
				reg.Extensions[0].Sum = "h1:b="

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "accepts a registration with the SHA-256 of its binary",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.base()
				reg.BinarySHA256 = "9b74"

				return s.signed(reg), s.pub
			},
			validateFunc: func(ok bool) { s.True(ok) },
		},
		{
			name: "rejects a SHA-256 of the binary that the agent did not sign",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.base()
				reg.BinarySHA256 = "9b74"
				reg = s.signed(reg)
				reg.BinarySHA256 = "0000"

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "rejects an added extension",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.signed(s.base())
				reg.Extensions = []types.Extension{{Name: "acme.backup"}}

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "rejects a changed hostname",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.signed(s.base())
				reg.Hostname = "web-02"

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "rejects a changed machine ID",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.signed(s.base())
				reg.MachineID = "machine-evil"

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "rejects a state lifted out of Pending",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.base()
				reg.State = "Pending"
				reg = s.signed(reg)
				reg.State = "Ready"

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "rejects an altered label, which is a routing input",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.signed(s.base())
				reg.Labels = map[string]string{"group": "db", "env": "prod"}

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "rejects an added label",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.signed(s.base())
				reg.Labels["tier"] = "edge"

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "rejects a changed fingerprint",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.signed(s.base())
				reg.Fingerprint = "SHA256:someone-else"

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "ignores fields that only report, so a heartbeat stays valid",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				reg := s.signed(s.base())
				reg.Uptime = 1234
				reg.AgentVersion = "9.9.9"

				return reg, s.pub
			},
			validateFunc: func(ok bool) { s.True(ok) },
		},
		{
			name: "rejects a nil registration",
			build: func() (job.AgentRegistration, pki.PublicKey) {
				return job.AgentRegistration{}, s.pub
			},
			validateFunc: func(ok bool) { s.False(ok) },
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			reg, key := tt.build()

			tt.validateFunc(job.VerifyRegistration(&reg, key))
		})
	}
}

func (s *RegistrationPublicTestSuite) TestRegistrationSigningBytes() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			// Both sides depend on it.
			name: "the same labels give the same bytes, however the map is walked",
			validateFunc: func() {
				a := s.base()
				b := s.base()
				b.Labels = map[string]string{"env": "prod", "group": "web"}

				s.Equal(
					string(job.RegistrationSigningBytes(&a)),
					string(job.RegistrationSigningBytes(&b)),
				)
			},
		},
		{
			// The signature is beside the signed bytes, not in them, so that a
			// side can verify it.
			name: "the signature is not in the signed bytes",
			validateFunc: func() {
				reg := s.base()
				before := string(job.RegistrationSigningBytes(&reg))

				reg.Signature = []byte("anything at all")

				s.Equal(before, string(job.RegistrationSigningBytes(&reg)))
			},
		},
		{
			name: "when there is no registration, there are no bytes, and it does not verify",
			validateFunc: func() {
				s.Nil(job.RegistrationSigningBytes(nil))
				s.False(job.VerifyRegistration(nil, s.pub))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestRegistrationPublicTestSuite(t *testing.T) {
	t.Parallel()
	suite.Run(t, new(RegistrationPublicTestSuite))
}
