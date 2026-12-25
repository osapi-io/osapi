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

package cryptoreport_test

import (
	"crypto/tls"
	"runtime"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/tlspolicy"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ReportPublicTestSuite struct {
	suite.Suite
}

func (s *ReportPublicTestSuite) TearDownTest() {
	cryptoreport.ResetMode()
}

// approvedTLS sets only approved suites and groups, with no TLS 1.3 guard.
var approvedTLS = &tls.Config{
	MinVersion:       tls.VersionTLS13,
	CipherSuites:     []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256},
	CurvePreferences: []tls.CurveID{tls.CurveP256},
}

func (s *ReportPublicTestSuite) TestNew() {
	tests := []struct {
		name         string
		mode         types.FIPSMode
		godebug      string
		listeners    []cryptoreport.TLS
		uses         []cryptoreport.Algorithm
		validateFunc func(r cryptoreport.Report)
	}{
		{
			name:    "when the mode is off, the mode is a gap that says why",
			mode:    types.FIPSOff,
			godebug: "fips140=off",
			uses:    []cryptoreport.Algorithm{cryptoreport.Seal},
			validateFunc: func(r cryptoreport.Report) {
				s.Equal(types.FIPSOff, r.Mode)
				s.Equal(runtime.Version(), r.Go)
				s.Equal([]string{"FIPS 140-3 mode is off: GODEBUG=fips140=off of the " +
					"process turns it off; remove it"}, r.Gaps)
				s.True(r.Enforceable)
			},
		},
		{
			name: "when the mode is on and each use is approved, there is no gap",
			mode: types.FIPSOn,
			uses: []cryptoreport.Algorithm{cryptoreport.Seal, cryptoreport.Vault},
			validateFunc: func(r cryptoreport.Report) {
				s.Empty(r.Gaps)
				s.Len(r.Algorithms, 2)
			},
		},
		{
			name: "when a use fails in only mode, the process is not enforceable",
			mode: types.FIPSOn,
			uses: []cryptoreport.Algorithm{cryptoreport.Seal, cryptoreport.Store},
			validateFunc: func(r cryptoreport.Report) {
				s.Empty(r.Gaps, "an approved algorithm is no gap")
				s.False(r.Enforceable)
			},
		},
		{
			name: "when a use is not approved, it is a gap",
			mode: types.FIPSOnly,
			uses: []cryptoreport.Algorithm{{Name: "old", Algorithm: "MD5"}},
			validateFunc: func(r cryptoreport.Report) {
				s.Equal(types.FIPSOnly, r.Mode)
				s.Equal([]string{"old: MD5 is not an approved algorithm"}, r.Gaps)
			},
		},
		{
			name:      "when a listener serves no TLS, it has only its name",
			mode:      types.FIPSOn,
			listeners: []cryptoreport.TLS{{Name: "metrics"}},
			validateFunc: func(r cryptoreport.Report) {
				s.Equal([]cryptoreport.Listener{{Name: "metrics"}}, r.Listeners)
				s.Empty(r.Gaps)
			},
		},
		{
			name: "when a listener sets nothing outside FIPS mode, it is a gap",
			mode: types.FIPSOff,
			listeners: []cryptoreport.TLS{{Name: "api", Config: &tls.Config{
				MinVersion: tls.VersionTLS12,
			}}},
			validateFunc: func(r cryptoreport.Report) {
				l := r.Listeners[0]
				s.True(l.TLS)
				s.Equal("TLS 1.2", l.MinVersion)
				s.Equal([]string{"crypto/tls default"}, l.Groups)
				s.NotEmpty(l.Suites)
				s.False(l.Approved)
				s.Contains(r.Gaps,
					"api: crypto/tls may negotiate a suite or group that is not approved")
			},
		},
		{
			name:      "when a listener sets nothing in FIPS mode, crypto/tls restricts it",
			mode:      types.FIPSOn,
			listeners: []cryptoreport.TLS{{Name: "nats", Config: &tls.Config{}}},
			validateFunc: func(r cryptoreport.Report) {
				s.Equal("TLS 1.2", r.Listeners[0].MinVersion, "crypto/tls's lowest")
				s.True(r.Listeners[0].Approved)
				s.Empty(r.Gaps)
			},
		},
		{
			name:      "when a listener has tlspolicy's server config, it is approved",
			mode:      types.FIPSOff,
			listeners: []cryptoreport.TLS{{Name: "api", Config: tlspolicy.Server()}},
			validateFunc: func(r cryptoreport.Report) {
				l := r.Listeners[0]
				s.Equal("TLS 1.2", l.MinVersion)
				s.Equal([]string{
					"TLS_AES_128_GCM_SHA256",
					"TLS_AES_256_GCM_SHA384",
					"TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256",
					"TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384",
					"TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256",
					"TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384",
				}, l.Suites)
				s.Equal(
					[]string{"SecP256r1MLKEM768", "CurveP256", "CurveP384", "CurveP521"},
					l.Groups,
				)
				s.True(l.Approved)
				s.Len(r.Gaps, 1, "only the mode")
			},
		},
		{
			name:      "when a listener sets approved suites and groups with no TLS 1.3 guard, ChaCha20 is a gap",
			mode:      types.FIPSOff,
			listeners: []cryptoreport.TLS{{Name: "api", Config: approvedTLS}},
			validateFunc: func(r cryptoreport.Report) {
				l := r.Listeners[0]
				s.Equal("TLS 1.3", l.MinVersion)
				s.Contains(l.Suites, "TLS_CHACHA20_POLY1305_SHA256")
				s.False(l.Approved)
				s.Len(r.Gaps, 2)
			},
		},
		{
			name: "when a listener sets a group that is not approved, it is a gap",
			mode: types.FIPSOff,
			listeners: []cryptoreport.TLS{{Name: "api", Config: &tls.Config{
				CipherSuites:     approvedTLS.CipherSuites,
				CurvePreferences: []tls.CurveID{tls.X25519},
			}}},
			validateFunc: func(r cryptoreport.Report) {
				s.False(r.Listeners[0].Approved)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.T().Setenv("GODEBUG", tc.godebug)
			cryptoreport.SetMode(tc.mode)
			tc.validateFunc(cryptoreport.New(tc.listeners, tc.uses))
		})
	}
}

func (s *ReportPublicTestSuite) TestOffGap() {
	tests := []struct {
		name         string
		env          string
		validateFunc func(gap string)
	}{
		{
			name: "when GODEBUG turns the mode off, the gap says so",
			env:  "http2client=0,fips140=off",
			validateFunc: func(gap string) {
				s.Equal("FIPS 140-3 mode is off: GODEBUG=fips140=off of the process turns "+
					"it off; remove it", gap)
			},
		},
		{
			name: "when GODEBUG does not set the mode, the build is the reason",
			env:  "http2client=0",
			validateFunc: func(gap string) {
				s.Equal("FIPS 140-3 mode is off: the build does not start in it, so it is "+
					"not built with the GOFIPS140 of .mise.toml; build it with that "+
					"GOFIPS140, or set GODEBUG=fips140=on", gap)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(cryptoreport.OffGap(tc.env))
		})
	}
}

func (s *ReportPublicTestSuite) TestCertificates() {
	yes, no := true, false
	tests := []struct {
		name  string
		certs []pki.Cert
		want  []cryptoreport.Algorithm
	}{
		{
			name: "when a certificate is approved",
			certs: []pki.Cert{
				{
					Name:      "api",
					State:     pki.CertOK,
					Key:       "ECDSA P-256",
					Signature: "ECDSA-SHA256",
					FIPS:      &yes,
				},
			},
			want: []cryptoreport.Algorithm{{
				Name: "certificate api", Algorithm: "ECDSA P-256, ECDSA-SHA256",
				Standard: "FIPS 186-5", Approved: true, OnlyMode: true,
				Verdict: cryptoreport.VerdictApproved,
			}},
		},
		{
			name: "when a certificate is not approved",
			certs: []pki.Cert{{
				Name: "old", State: pki.CertOK, Key: "RSA 1024", Signature: "SHA1-RSA", FIPS: &no,
			}},
			want: []cryptoreport.Algorithm{{
				Name: "certificate old", Algorithm: "RSA 1024, SHA1-RSA",
				Reason:  "the key or the signature algorithm is not approved",
				Verdict: cryptoreport.VerdictNotApproved,
			}},
		},
		{
			name:  "when a certificate is not made, it is not a use",
			certs: []pki.Cert{{Name: "nats", State: pki.CertNotMade}},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, cryptoreport.Certificates(tc.certs))
		})
	}
}

func (s *ReportPublicTestSuite) TestVerdict() {
	open := cryptoreport.Listener{Name: "api", TLS: true}
	pinned := cryptoreport.Listener{Name: "api", TLS: true, Approved: true}
	md5 := cryptoreport.Algorithm{Name: "ssh", Algorithm: "MD5"}
	tests := []struct {
		name   string
		report cryptoreport.Report
		want   string
	}{
		{
			name: "when the mode is off and the rest is approved, it is the mode",
			report: cryptoreport.Report{
				Mode:      types.FIPSOff,
				Listeners: []cryptoreport.Listener{pinned},
			},
			want: "off",
		},
		{
			name: "when a listener is not approved, it says so",
			report: cryptoreport.Report{
				Mode:      types.FIPSOff,
				Listeners: []cryptoreport.Listener{open},
			},
			want: "off · 1 TLS listener not approved",
		},
		{
			name: "when a listener serves no TLS, it is not counted",
			report: cryptoreport.Report{
				Mode:      types.FIPSOff,
				Listeners: []cryptoreport.Listener{{Name: "metrics"}},
			},
			want: "off",
		},
		{
			name:   "when the mode is on with nothing not approved, it is approved",
			report: cryptoreport.Report{Mode: types.FIPSOn},
			want:   "on · approved",
		},
		{
			name: "when listeners and an algorithm are not approved, it counts each kind",
			report: cryptoreport.Report{
				Mode:       types.FIPSOnly,
				Listeners:  []cryptoreport.Listener{open, open},
				Algorithms: []cryptoreport.Algorithm{md5},
			},
			want: "only · 2 TLS listeners and 1 algorithm not approved",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.report.Verdict())
		})
	}
}

func (s *ReportPublicTestSuite) TestApproved() {
	open := cryptoreport.Listener{Name: "api", TLS: true}
	md5 := cryptoreport.Algorithm{Name: "ssh", Algorithm: "MD5"}
	tests := []struct {
		name   string
		report cryptoreport.Report
		want   bool
	}{
		{
			name:   "when the mode is off, it is not approved",
			report: cryptoreport.Report{Mode: types.FIPSOff},
		},
		{
			name:   "when the mode is on with nothing not approved, it is approved",
			report: cryptoreport.Report{Mode: types.FIPSOn},
			want:   true,
		},
		{
			name:   "when the mode is only with nothing not approved, it is approved",
			report: cryptoreport.Report{Mode: types.FIPSOnly},
			want:   true,
		},
		{
			name: "when a listener is not approved, it is not approved",
			report: cryptoreport.Report{
				Mode:      types.FIPSOn,
				Listeners: []cryptoreport.Listener{open},
			},
		},
		{
			name: "when an algorithm is not approved, it is not approved",
			report: cryptoreport.Report{
				Mode:       types.FIPSOn,
				Algorithms: []cryptoreport.Algorithm{md5},
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.report.Approved())
		})
	}
}

func (s *ReportPublicTestSuite) TestReasons() {
	tests := []struct {
		name         string
		report       cryptoreport.Report
		validateFunc func(reasons []string)
	}{
		{
			name: "when an approved algorithm fails in only mode, it follows the gaps, with its issue",
			report: cryptoreport.Report{
				Gaps: []string{
					"FIPS 140-3 mode is off: GODEBUG=fips140=off of the process turns it off; remove it",
				},
				Algorithms: []cryptoreport.Algorithm{cryptoreport.Seal, cryptoreport.Store},
			},
			validateFunc: func(reasons []string) {
				s.Equal([]string{
					"FIPS 140-3 mode is off: GODEBUG=fips140=off of the process turns it off; remove it",
					"FIPS 140-3 only mode refuses JetStream store: " +
						cryptoreport.Store.Reason,
				}, reasons)
			},
		},
		{
			name:   "when there is no gap and each algorithm works in only mode, there is no reason",
			report: cryptoreport.Report{Algorithms: []cryptoreport.Algorithm{cryptoreport.Seal}},
			validateFunc: func(reasons []string) {
				s.Nil(reasons)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(tc.report.Reasons())
		})
	}
}

func TestReportPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReportPublicTestSuite))
}
