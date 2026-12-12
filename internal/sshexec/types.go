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

package sshexec

import "golang.org/x/crypto/ssh"

// Client is a connection to one host over SSH.
type Client struct {
	c *ssh.Client
	// hops are the connections to the jump hosts that c goes through, the
	// first one first.
	hops []*ssh.Client
}

// Hop is a jump host that a connection goes through, as ProxyJump of
// OpenSSH: its address, a host or host:port, and the user and the private
// key, a PEM, of the connection to it. With no key, the connection uses only
// the keys of the SSH agent.
type Hop struct {
	Address string
	User    string
	Key     []byte
}

// Result is what a command gave: its standard output, its standard error
// and its exit code.
type Result struct {
	Stdout []byte
	Stderr []byte
	Code   int
}
