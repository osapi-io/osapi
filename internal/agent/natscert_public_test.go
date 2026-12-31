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

package agent_test

import (
	"context"
	"encoding/pem"
	"errors"
	"path/filepath"

	"github.com/avfs/avfs"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	"github.com/osapi-io/osapi/internal/pki"
)

// certPEM is a PEM certificate block with der as its bytes.
func certPEM(
	der string,
) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte(der)})
}

// natsCAFile is the CA file of the agent's join in the tests' key directory.
var natsCAFile = filepath.Join(keyDir, "nats-join-ca.pem")

// natsSerialFile is the file of the serial of the last record that the agent
// took.
var natsSerialFile = filepath.Join(keyDir, "nats-cert-serial")

func (s *AgentPublicTestSuite) TestFollowNATSCert() {
	current, next := certPEM("current"), certPEM("next")
	signed := func(rec pki.CertRecord, priv pki.PrivateKey) pki.CertRecord {
		rec.Sign(priv)
		return rec
	}

	tests := []struct {
		name   string
		caFile string
		// pin is tls.fingerprint of the agent's own config.
		pin      string
		setup    func(a *agent.Agent, priv pki.PrivateKey)
		want     string
		wantFile []byte
		// wantMode is the mode of the file that the agent wrote.
		wantMode string
		// wantSerial is the serial that the agent keeps, when it is set.
		wantSerial string
		// wantErr is the error of the run, which the status of agent-follow has.
		wantErr string
	}{
		{
			name:   "a rotation that started: the agent trusts both certificates, and reports next",
			caFile: natsCAFile,
			setup: func(_ *agent.Agent, priv pki.PrivateKey) {
				s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile, current, 0o644))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(
						pki.CertRecord{Serial: 1, Name: "nats", Current: current, Next: next},
						priv,
					),
					true, nil)
			},
			want:       pki.CertFingerprint(next),
			wantFile:   append(append([]byte{}, current...), next...),
			wantMode:   "-rw-r-----",
			wantSerial: "1",
		},
		{
			name:   "the switch: the agent trusts the new certificate alone",
			caFile: natsCAFile,
			setup: func(_ *agent.Agent, priv pki.PrivateKey) {
				s.Require().
					NoError(avfs.WriteFile(s.appFs, natsCAFile, append(current, next...), 0o644))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(pki.CertRecord{Serial: 2, Name: "nats", Current: next}, priv), true, nil)
			},
			wantFile: next,
			wantMode: "-rw-r-----",
		},
		{
			name:   "a record that names no certificate that the agent trusts changes nothing",
			caFile: natsCAFile,
			setup: func(_ *agent.Agent, priv pki.PrivateKey) {
				s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile, certPEM("old"), 0o644))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(
						pki.CertRecord{Serial: 3, Name: "nats", Current: current},
						priv,
					), true, nil)
			},
			wantFile: certPEM("old"),
			wantErr:  "and the agent trusts neither: the agent keeps the certificate that it trusts",
		},
		{
			name:   "a file of the certificates that does not read changes nothing",
			caFile: natsCAFile,
			setup: func(_ *agent.Agent, priv pki.PrivateKey) {
				s.Require().NoError(s.appFs.RemoveAll(natsCAFile))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(
						pki.CertRecord{Serial: 3, Name: "nats", Current: current},
						priv,
					), true, nil)
			},
			wantErr: "read the NATS certificates that the agent trusts: the agent keeps them: ",
		},
		{
			name:   "a rotation that started again: the new next certificate replaces the old one",
			caFile: natsCAFile,
			setup: func(_ *agent.Agent, priv pki.PrivateKey) {
				s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile,
					append(append([]byte{}, current...), certPEM("old next")...), 0o640))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(
						pki.CertRecord{Serial: 2, Name: "nats", Current: current, Next: next},
						priv,
					),
					true, nil)
			},
			want:     pki.CertFingerprint(next),
			wantFile: append(append([]byte{}, current...), next...),
		},
		{
			name:   "a record of an earlier rotation, written again, changes nothing",
			caFile: natsCAFile,
			setup: func(_ *agent.Agent, priv pki.PrivateKey) {
				// The agent took serial 4, the start of a rotation to next.
				s.Require().
					NoError(avfs.WriteFile(s.appFs, natsCAFile, append(current, next...), 0o640))
				s.Require().NoError(avfs.WriteFile(s.appFs, natsSerialFile, []byte("4"), 0o600))
				// The done record of the rotation before it.
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(pki.CertRecord{Serial: 2, Name: "nats", Current: current}, priv),
					true, nil)
			},
			wantFile:   append(append([]byte{}, current...), next...),
			wantSerial: "4",
			wantErr:    "the NATS certificate record has the serial 2, older than 4",
		},
		{
			name:   "a serial file that does not parse takes no record",
			caFile: natsCAFile,
			setup: func(_ *agent.Agent, priv pki.PrivateKey) {
				s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile, current, 0o640))
				s.Require().NoError(avfs.WriteFile(s.appFs, natsSerialFile, []byte("x"), 0o600))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(
						pki.CertRecord{Serial: 1, Name: "nats", Current: current, Next: next},
						priv,
					),
					true, nil)
			},
			wantFile:   current,
			wantSerial: "x",
			wantErr:    "the serial of the last NATS certificate record does not read",
		},
		{
			name:   "a serial file that does not read takes no record",
			caFile: natsCAFile,
			setup: func(_ *agent.Agent, priv pki.PrivateKey) {
				s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile, current, 0o640))
				s.Require().NoError(s.appFs.MkdirAll(natsSerialFile, 0o700))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(
						pki.CertRecord{Serial: 1, Name: "nats", Current: current, Next: next},
						priv,
					),
					true, nil)
			},
			wantFile: current,
			wantErr:  "the serial of the last NATS certificate record does not read",
		},
		{
			name:   "an agent that trusts the server's own certificate does not report an earlier record",
			caFile: "/nats/tls/nats.crt",
			setup: func(_ *agent.Agent, priv pki.PrivateKey) {
				s.Require().NoError(avfs.WriteFile(s.appFs, natsSerialFile, []byte("4"), 0o600))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(
						pki.CertRecord{Serial: 3, Name: "nats", Current: current, Next: next},
						priv,
					),
					true, nil)
			},
			wantSerial: "4",
			wantErr:    "the NATS certificate record has the serial 3, older than 4",
		},
		{
			name:   "certificates that it trusts already change nothing",
			caFile: natsCAFile,
			setup: func(a *agent.Agent, priv pki.PrivateKey) {
				s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile, current, 0o644))
				agent.SetAppFs(a, failingOn(s.appFs, avfs.FnRename))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(
						pki.CertRecord{Serial: 1, Name: "nats", Current: current},
						priv,
					), true, nil)
			},
			wantFile: current,
			wantErr:  "keep the serial of the NATS certificate record",
		},
		{
			name:   "a file that does not write keeps what it trusts, and reports nothing",
			caFile: natsCAFile,
			setup: func(a *agent.Agent, priv pki.PrivateKey) {
				s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile, current, 0o644))
				agent.SetAppFs(a, failingOn(s.appFs, avfs.FnRename))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(
						pki.CertRecord{Serial: 1, Name: "nats", Current: current, Next: next},
						priv,
					),
					true, nil)
			},
			wantFile: current,
			wantErr:  "keep the NATS server's certificates",
		},
		{
			name:   "a record that no controller key signed changes nothing",
			caFile: natsCAFile,
			setup: func(_ *agent.Agent, _ pki.PrivateKey) {
				s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile, current, 0o644))
				_, other := s.controllerKeyPair()
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(
						pki.CertRecord{Serial: 1, Name: "nats", Current: next, Next: next},
						other,
					),
					true, nil)
			},
			wantFile: current,
			wantErr:  "is not signed by a controller key",
		},
		{
			name:   "no record changes nothing",
			caFile: natsCAFile,
			setup: func(_ *agent.Agent, _ pki.PrivateKey) {
				s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile, current, 0o644))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(pki.CertRecord{}, false, nil)
			},
			wantFile: current,
		},
		{
			name:   "a record that does not read changes nothing",
			caFile: natsCAFile,
			setup: func(_ *agent.Agent, _ pki.PrivateKey) {
				s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile, current, 0o644))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).
					Return(pki.CertRecord{}, false, errors.New("timeout"))
			},
			wantFile: current,
			wantErr:  "read the NATS certificate record: timeout",
		},
		{
			name:   "an agent that trusts the server's own certificate reports next, and writes nothing",
			caFile: "/nats/tls/nats.crt",
			setup: func(_ *agent.Agent, priv pki.PrivateKey) {
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(
						pki.CertRecord{Serial: 1, Name: "nats", Current: current, Next: next},
						priv,
					),
					true, nil)
			},
			want:       pki.CertFingerprint(next),
			wantSerial: "1",
		},
		{
			name:   "an agent that trusts the server's own certificate reports nothing after the switch",
			caFile: "/nats/tls/nats.crt",
			setup: func(_ *agent.Agent, priv pki.PrivateKey) {
				// It took the record before.
				s.Require().NoError(avfs.WriteFile(s.appFs, natsSerialFile, []byte("2"), 0o600))
				s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(
					signed(pki.CertRecord{Serial: 2, Name: "nats", Current: next}, priv), true, nil)
			},
		},
		{
			name:   "a CA file of the agent's own config is the operator's, and is not read",
			caFile: "/etc/ssl/private-ca.pem",
			setup:  func(*agent.Agent, pki.PrivateKey) {},
		},
		{
			name:   "a fingerprint of the agent's own config is the operator's: next is not reported",
			caFile: natsCAFile,
			pin:    pki.CertFingerprint(current),
			setup: func(_ *agent.Agent, _ pki.PrivateKey) {
				s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile, current, 0o640))
			},
			wantFile: current,
		},
		{
			name:   "a fingerprint and the server's own certificate: next is not reported",
			caFile: "/nats/tls/nats.crt",
			pin:    pki.CertFingerprint(current),
			setup:  func(*agent.Agent, pki.PrivateKey) {},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			cfg := s.appConfig
			cfg.Agent.PKI.KeyDir = keyDir
			cfg.Agent.NATS.TLS.CAFile, cfg.Agent.NATS.TLS.Fingerprint = tc.caFile, tc.pin
			cfg.NATS.Server.KeyDir = "/nats"
			s.appConfig = cfg
			a := s.buildAgent()
			m := pki.New(s.appFs, keyDir, "agent")
			pub, priv := s.controllerKeyPair()
			m.SetControllerPublicKey(pub)
			agent.SetAgentPKIManager(a, m)
			tc.setup(a, priv)
			got, err := agent.ExportFollowNATSCert(context.Background(), a)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
			} else {
				s.NoError(err)
			}
			s.Equal(tc.want, got)
			if tc.wantFile != nil {
				data, err := avfs.ReadFile(s.appFs, natsCAFile)
				s.Require().NoError(err)
				s.Equal(tc.wantFile, data)
			}
			if tc.wantSerial != "" {
				data, err := avfs.ReadFile(s.appFs, natsSerialFile)
				s.Require().NoError(err)
				s.Equal(tc.wantSerial, string(data))
			}
			if tc.wantMode != "" {
				info, err := s.appFs.Stat(natsCAFile)
				s.Require().NoError(err)
				s.Equal(tc.wantMode, info.Mode().Perm().String())
			}
		})
	}
}
