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

package natspin_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"log/slog"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/natspin"
	"github.com/osapi-io/osapi/internal/pki"
)

const (
	caFile     = "/pki/nats-ca.pem"
	serialFile = "/pki/nats-cert-serial"
)

type NatspinPublicTestSuite struct {
	suite.Suite
}

// certPEM is a certificate of the tests: a PEM block of der.
func certPEM(
	der string,
) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte(der)})
}

// failingOn is fs, whose call fn fails.
func failingOn(
	fs avfs.VFS,
	fn avfs.FnVFS,
) avfs.VFS {
	vfs := failfs.New(fs)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, _ *failfs.FailParam) error {
		if got == fn {
			return errors.New("injected")
		}

		return nil
	})

	return vfs
}

func (s *NatspinPublicTestSuite) TestTake() {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	_, other, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	verify := func(data []byte, sig []byte) bool { return ed25519.Verify(pub, data, sig) }
	current, next := certPEM("current"), certPEM("next")
	signed := func(rec pki.CertRecord, key ed25519.PrivateKey) pki.CertRecord {
		rec.Sign(key)

		return rec
	}

	tests := []struct {
		name string
		// have is the CA file, and serial the serial file, before the take.
		have   []byte
		serial string
		own    bool
		// fail is the call of the file system that fails.
		fail       avfs.FnVFS
		rec        pki.CertRecord
		want       string
		wantFile   []byte
		wantSerial string
	}{
		{
			name: "when a rotation starts, the file holds both certificates, and next is reported",
			have: current,
			rec: signed(pki.CertRecord{Serial: 1, Name: "nats", Current: current, Next: next},
				priv),
			want:       pki.CertFingerprint(next),
			wantFile:   append(append([]byte{}, current...), next...),
			wantSerial: "1",
		},
		{
			name:       "when the server switches, the file holds the new certificate alone",
			have:       append(append([]byte{}, current...), next...),
			rec:        signed(pki.CertRecord{Serial: 2, Name: "nats", Current: next}, priv),
			wantFile:   next,
			wantSerial: "2",
		},
		{
			name: "when a rotation starts again, the new next certificate replaces the old one",
			have: append(append([]byte{}, current...), certPEM("old next")...), serial: "1",
			rec: signed(pki.CertRecord{Serial: 2, Name: "nats", Current: current, Next: next},
				priv),
			want:       pki.CertFingerprint(next),
			wantFile:   append(append([]byte{}, current...), next...),
			wantSerial: "2",
		},
		{
			name: "when the record is the one taken last, the serial stays",
			have: current, serial: "5",
			rec:        signed(pki.CertRecord{Serial: 5, Name: "nats", Current: current}, priv),
			wantFile:   current,
			wantSerial: "5",
		},
		{
			name:     "when the record names no certificate that the file holds, nothing changes",
			have:     certPEM("old"),
			rec:      signed(pki.CertRecord{Serial: 3, Name: "nats", Current: current}, priv),
			wantFile: certPEM("old"),
		},
		{
			name: "when the record is older than the last one taken, nothing changes",
			have: append(append([]byte{}, current...), next...), serial: "4",
			rec:        signed(pki.CertRecord{Serial: 2, Name: "nats", Current: current}, priv),
			wantFile:   append(append([]byte{}, current...), next...),
			wantSerial: "4",
		},
		{
			name:     "when the serial file does not parse, no record is taken",
			have:     current,
			serial:   "many",
			rec:      signed(pki.CertRecord{Serial: 1, Name: "nats", Current: next}, priv),
			wantFile: current, wantSerial: "many",
		},
		{
			name:     "when a key that the client does not trust signed the record, nothing changes",
			have:     current,
			rec:      signed(pki.CertRecord{Serial: 1, Name: "nats", Current: next}, other),
			wantFile: current,
		},
		{
			name:       "when the file holds the certificates already, only the serial is kept",
			have:       current,
			rec:        signed(pki.CertRecord{Serial: 5, Name: "nats", Current: current}, priv),
			wantFile:   current,
			wantSerial: "5",
		},
		{
			name: "when the file is the server's own, only the serial is kept, and next reported",
			have: current, own: true,
			rec: signed(pki.CertRecord{Serial: 6, Name: "nats", Current: current, Next: next},
				priv),
			want:       pki.CertFingerprint(next),
			wantFile:   current,
			wantSerial: "6",
		},
		{
			name: "when the file does not write, it keeps what it trusts, and reports nothing",
			have: current, fail: avfs.FnRename,
			rec: signed(pki.CertRecord{Serial: 1, Name: "nats", Current: current, Next: next},
				priv),
			wantFile: current,
		},
		{
			name: "when the serial does not write, the file is still kept",
			have: current, fail: avfs.FnRename, own: true,
			rec:      signed(pki.CertRecord{Serial: 7, Name: "nats", Current: current}, priv),
			wantFile: current,
		},
		{
			name: "when the serial file does not read, no record is taken",
			have: current, fail: avfs.FnOpenFile,
			rec:      signed(pki.CertRecord{Serial: 1, Name: "nats", Current: next}, priv),
			wantFile: current,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := avfs.VFS(memfs.New())
			s.Require().NoError(fs.MkdirAll("/pki", 0o750))
			s.Require().NoError(avfs.WriteFile(fs, caFile, tc.have, 0o640))
			if tc.serial != "" {
				s.Require().NoError(avfs.WriteFile(fs, serialFile, []byte(tc.serial), 0o600))
			}
			pin := natspin.Pin{
				FS: fs, File: caFile, Own: tc.own, Serial: serialFile, Verify: verify,
				Log: slog.New(slog.DiscardHandler),
			}
			if tc.fail != 0 {
				pin.FS = failingOn(fs, tc.fail)
			}

			got := pin.Take(context.Background(), tc.rec)

			s.Equal(tc.want, got)
			have, _ := avfs.ReadFile(fs, caFile)
			s.True(bytes.Equal(tc.wantFile, have))
			serial, _ := avfs.ReadFile(fs, serialFile)
			s.Equal(tc.wantSerial, string(serial))
		})
	}
}

func TestNatspinPublicTestSuite(t *testing.T) {
	suite.Run(t, new(NatspinPublicTestSuite))
}
