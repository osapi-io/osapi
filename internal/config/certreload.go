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
	"bytes"
	"crypto/tls"
	"fmt"
	"sync"

	"github.com/avfs/avfs"
)

// certReloader serves the certificate of a server from its files, and reads
// them again at each handshake: a rotation renames a new certificate into
// place, and the server serves it at the next handshake, with no restart.
// A client whose ca_file is that certificate reads it at each handshake too,
// so a cache here would serve the old one to a client that trusts only the
// new one (osapi-io/osapi#2169). It compares the content of the
// files, not their times, so a copy that keeps the time, such as rsync -t
// or cp -p, is read too. A pair that does not load, such as a key that is
// written before its certificate, leaves the last one in place.
type certReloader struct {
	certFile string
	keyFile  string

	mu      sync.Mutex
	cert    *tls.Certificate
	certPEM []byte
	keyPEM  []byte
}

// newCertReloader loads the pair, which must load at the start.
func newCertReloader(
	certFile string,
	keyFile string,
) (*certReloader, error) {
	r := &certReloader{certFile: certFile, keyFile: keyFile}
	certPEM, keyPEM, err := r.read()
	if err != nil {
		return nil, fmt.Errorf("read the server certificate: %w", err)
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("load the server certificate: %w", err)
	}
	r.cert, r.certPEM, r.keyPEM = &cert, certPEM, keyPEM

	return r, nil
}

// read is the content of the two files.
func (r *certReloader) read() ([]byte, []byte, error) {
	certPEM, err := avfs.ReadFile(hostFS, r.certFile)
	if err != nil {
		return nil, nil, err
	}
	keyPEM, err := avfs.ReadFile(hostFS, r.keyFile)

	return certPEM, keyPEM, err
}

// certificate is the certificate to serve: the pair as it is now, when it
// changed and loads, else the last one.
func (r *certReloader) certificate(
	*tls.ClientHelloInfo,
) (*tls.Certificate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// A pair that does not read or load now keeps the last one.
	certPEM, keyPEM, err := r.read()
	if err != nil || bytes.Equal(certPEM, r.certPEM) && bytes.Equal(keyPEM, r.keyPEM) {
		return r.cert, nil
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return r.cert, nil
	}
	r.cert, r.certPEM, r.keyPEM = &cert, certPEM, keyPEM

	return r.cert, nil
}
