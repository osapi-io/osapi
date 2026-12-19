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

package config

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/pki"
)

// hostFS is the filesystem of the host, which the package reads and
// writes.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// selfSignedFor is how long a self-signed certificate is valid.
const selfSignedFor = 5 * 365 * 24 * time.Hour

// SelfSignedHostname and SelfSignedWrite are os.Hostname and an atomic
// write, for a test to replace. The write goes through a temporary file and
// a rename, so a crash leaves the old file or none, never a short one.
var (
	SelfSignedHostname = os.Hostname
	SelfSignedWrite    = writeAtomic
)

// generateKey, createCertificate and marshalPKCS8 make a self-signed
// certificate and its key, for a test to replace.
var (
	generateKey       = ecdsa.GenerateKey
	createCertificate = x509.CreateCertificate
	marshalPKCS8      = x509.MarshalPKCS8PrivateKey
)

// writeAtomic writes data to name through a temporary file and a rename.
func writeAtomic(
	name string,
	data []byte,
	perm os.FileMode,
) error {
	return atomicfile.Write(context.Background(), hostFS, name, data, perm)
}

// NATSKeyMode is the mode of the key of the NATS server's self-signed
// certificate. NATS makes and switches its own certificate, so only NATS
// reads its key.
const NATSKeyMode os.FileMode = 0o600

// keyMode is the mode of the key of the self-signed certificate name.
func keyMode(
	name string,
) os.FileMode {
	if name == "nats" {
		return NATSKeyMode
	}

	return 0o600
}

// SelfSignedFiles are the certificate and key files of the self-signed
// certificate name in dir, such as api.crt and api.key.
func SelfSignedFiles(
	dir string,
	name string,
) (string, string) {
	return filepath.Join(dir, name+".crt"), filepath.Join(dir, name+".key")
}

// WithSelfSigned is s with a certificate: its own cert_file, or, when TLS is
// on and it names none, the self-signed certificate name in dir, which it
// makes when it does not exist, for this host, localhost and the hosts of
// urls. A certificate that s names later replaces it with no other change.
func (s ServerTLS) WithSelfSigned(
	dir string,
	name string,
	urls ...string,
) (ServerTLS, error) {
	if !s.Enabled || s.CertFile != "" {
		return s, nil
	}
	certFile, keyFile := SelfSignedFiles(dir, name)
	if s.NeedsSelfSigned(dir, name, false) {
		if err := writeSelfSigned(certFile, keyFile, keyMode(name), urls); err != nil {
			return s, err
		}
	}
	s.CertFile, s.KeyFile = certFile, keyFile

	return s, nil
}

// NeedsSelfSigned reports whether WithSelfSigned, or WithCurrentSelfSigned
// when current, writes the self-signed certificate name in dir: TLS is on
// with no cert_file, and the pair does not load, such as a certificate that
// a crash cut short or a key that is gone, which could never serve. With
// current, a certificate that does not name this host's hostname now is
// written too. A caller audits the write with it.
func (s ServerTLS) NeedsSelfSigned(
	dir string,
	name string,
	current bool,
) bool {
	if !s.Enabled || s.CertFile != "" {
		return false
	}
	certFile, keyFile := SelfSignedFiles(dir, name)
	//nolint:errcheck // a host with no name has no name to check
	if host, _ := SelfSignedHostname(); current && host != "" && !certNames(certFile, host) {
		return true
	}
	_, err := tls.LoadX509KeyPair(certFile, keyFile)

	return err != nil
}

// WithCurrentSelfSigned is WithSelfSigned, except that a self-signed
// certificate that does not name this host's hostname now is made again: a
// renamed host, whose metrics certificate named its old name, gets one for
// its new name at its next start (osapi-io/osapi#1493). Only a certificate
// that nothing pins may change this way: not NATS's, which each join string
// pins, nor the API's, which clients on other hosts trust.
func (s ServerTLS) WithCurrentSelfSigned(
	dir string,
	name string,
) (ServerTLS, error) {
	if !s.Enabled || s.CertFile != "" {
		return s, nil
	}
	certFile, keyFile := SelfSignedFiles(dir, name)
	//nolint:errcheck // a host with no name has no name to check
	if host, _ := SelfSignedHostname(); host != "" && !certNames(certFile, host) {
		//nolint:errcheck // a file that is not there is gone already; the write makes it again
		_ = hostFS.Remove(certFile)
		//nolint:errcheck // a file that is not there is gone already; the write makes it again
		_ = hostFS.Remove(keyFile)
	}

	return s.WithSelfSigned(dir, name)
}

// certNames reports whether the certificate in file names host, or false
// when there is no certificate to read.
func certNames(
	file string,
	host string,
) bool {
	data, err := avfs.ReadFile(hostFS, file)
	if err != nil {
		return false
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return false
	}
	c, err := x509.ParseCertificate(block.Bytes)

	return err == nil && c.VerifyHostname(host) == nil
}

// newSelfSigned makes an ECDSA P-256 certificate for this host, localhost
// and the hosts of urls, and its key, in PEM. name names the certificate in
// an error.
func newSelfSigned(
	name string,
	urls []string,
) ([]byte, []byte, error) {
	key, err := generateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("make the key of %s: %w", name, err)
	}
	// A host with no name has the loopback names only.
	//nolint:errcheck // a host with no name has the loopback names only
	host, _ := SelfSignedHostname()
	tmpl := x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: host, Organization: []string{"osapi"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(selfSignedFor),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	names := []string{host}
	for _, u := range urls {
		if p, err := url.Parse(u); err == nil && p.Hostname() != "" {
			names = append(names, p.Hostname())
		}
	}
	for _, n := range names {
		if n == "" {
			continue
		}
		if ip := net.ParseIP(n); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, n)
		}
	}
	der, err := createCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("make %s: %w", name, err)
	}
	keyDER, err := marshalPKCS8(key)
	if err != nil {
		return nil, nil, fmt.Errorf("encode the key of %s: %w", name, err)
	}

	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), nil
}

// NewSelfSigned is a new self-signed certificate and its key, in PEM, as
// WithSelfSigned makes one with urls, such as the next certificate of a
// rotation, which the caller writes.
func NewSelfSigned(
	urls ...string,
) ([]byte, []byte, error) {
	return newSelfSigned("the self-signed certificate", urls)
}

// writeSelfSigned makes the certificate of newSelfSigned, and writes it to
// certFile and its key to keyFile, with mode.
func writeSelfSigned(
	certFile string,
	keyFile string,
	mode os.FileMode,
	urls []string,
) error {
	cert, key, err := newSelfSigned(certFile, urls)
	if err != nil {
		return err
	}
	if err := hostFS.MkdirAll(filepath.Dir(certFile), 0o700); err != nil {
		return fmt.Errorf("make the key directory: %w", err)
	}
	if err := SelfSignedWrite(keyFile, key, mode); err != nil {
		return fmt.Errorf("write the key of %s: %w", certFile, err)
	}
	if err := SelfSignedWrite(certFile, cert, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", certFile, err)
	}

	return nil
}

// CertSources are the certificates that the servers of c serve on this
// host: the API, the metrics of the controller, of NATS and of the agent,
// and the NATS server. Each is its cert_file, or the self-signed one in
// its component's key directory.
func CertSources(
	c Config,
) []pki.CertSource {
	ctl, n, a := c.Controller, c.NATS.Server, c.Agent

	return []pki.CertSource{
		certSource("api", "controller", ctl.API.TLS, ctl.PKI.KeyDir),
		certSource("controller-metrics", "controller", ctl.Metrics.TLS, ctl.PKI.KeyDir),
		certSource("nats", "nats", n.TLS, NATSTLSDir(n.KeyDir)),
		certSource("nats-metrics", "nats", n.Metrics.TLS, n.KeyDir),
		certSource("agent-metrics", "agent", a.Metrics.TLS, a.PKI.KeyDir),
	}
}

// CertSourcesOf are the CertSources of c that component serves, such as
// agent.
func CertSourcesOf(
	c Config,
	component ...string,
) []pki.CertSource {
	var out []pki.CertSource
	for _, s := range CertSources(c) {
		for _, want := range component {
			if s.Component == want {
				out = append(out, s)
			}
		}
	}

	return out
}

// certSource is the certificate that a server with t serves: its cert_file,
// or the self-signed name in keyDir.
func certSource(
	name string,
	component string,
	t ServerTLS,
	keyDir string,
) pki.CertSource {
	if t.CertFile != "" {
		return pki.CertSource{
			Name: name, Component: component, CertFile: t.CertFile, KeyFile: t.KeyFile,
		}
	}
	cert, key := SelfSignedFiles(keyDir, name)

	return pki.CertSource{
		Name: name, Component: component, CertFile: cert, KeyFile: key, SelfSigned: true,
	}
}
