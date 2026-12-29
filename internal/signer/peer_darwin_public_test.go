//go:build darwin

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

package signer_test

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/signer"
)

type PeerDarwinPublicTestSuite struct {
	suite.Suite
}

func TestPeerDarwinPublicTestSuite(t *testing.T) { suite.Run(t, new(PeerDarwinPublicTestSuite)) }

func (s *PeerDarwinPublicTestSuite) TestPeerUID() {
	tests := []struct {
		name         string
		conn         func() net.Conn
		validateFunc func(uid uint32, err error)
	}{
		{
			name: "when the peer connects to the socket, it is the user ID of the peer",
			conn: func() net.Conn {
				ln, err := net.Listen("unix", filepath.Join(s.short(), "s.sock"))
				s.Require().NoError(err)
				s.T().Cleanup(func() { s.Require().NoError(ln.Close()) })
				client, err := net.Dial("unix", ln.Addr().String())
				s.Require().NoError(err)
				s.T().Cleanup(func() { s.Require().NoError(client.Close()) })
				conn, err := ln.Accept()
				s.Require().NoError(err)
				s.T().Cleanup(func() { s.Require().NoError(conn.Close()) })

				return conn
			},
			validateFunc: func(uid uint32, err error) {
				s.Require().NoError(err)
				s.Equal(uint32(os.Getuid()), uid)
			},
		},
		{
			name: "when the connection is not of a Unix socket, it is the error",
			conn: func() net.Conn {
				a, b := net.Pipe()
				s.T().Cleanup(func() { s.Require().NoError(b.Close()) })

				return a
			},
			validateFunc: func(_ uint32, err error) {
				s.ErrorContains(err, "is not a connection of a Unix socket")
			},
		},
		{
			name: "when the connection has no socket, it is the error",
			conn: func() net.Conn { return (*net.UnixConn)(nil) },
			validateFunc: func(_ uint32, err error) {
				s.ErrorContains(err, "is not a connection of a Unix socket")
			},
		},
		{
			name: "when the connection is closed, it is the error",
			conn: func() net.Conn {
				a, b, err := pair(s.short())
				s.Require().NoError(err)
				s.Require().NoError(a.Close())
				s.T().Cleanup(func() { s.Require().NoError(b.Close()) })

				return a
			},
			validateFunc: func(_ uint32, err error) {
				s.Error(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(signer.PeerUID(tc.conn()))
		})
	}
}

// short is a short directory for a socket: a socket path has at most 104
// bytes, and the directory of a test is longer.
func (s *PeerDarwinPublicTestSuite) short() string {
	dir, err := os.MkdirTemp("", "sg")
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.Require().NoError(os.RemoveAll(dir)) })

	return dir
}

// pair is the two ends of a connection of a Unix socket in dir.
func pair(
	dir string,
) (net.Conn, net.Conn, error) {
	ln, err := net.Listen("unix", filepath.Join(dir, "p.sock"))
	if err != nil {
		return nil, nil, err
	}
	//nolint:errcheck // the pair has its connection: the listener goes
	defer func() { _ = ln.Close() }()
	client, err := net.Dial("unix", ln.Addr().String())
	if err != nil {
		return nil, nil, err
	}
	conn, err := ln.Accept()

	return conn, client, err
}
