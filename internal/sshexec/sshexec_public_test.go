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

package sshexec_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/osapi-io/osapi/internal/sshexec"
)

type SSHExecPublicTestSuite struct {
	suite.Suite

	addr       string
	key        []byte
	knownHosts string
	listener   net.Listener
	// ended gets one value for each connection to the server that ends.
	ended chan struct{}
	// rsaKey is the RSA key of the host.
	rsaKey ssh.PublicKey
	// client is the private key of the client, which the server accepts.
	client ed25519.PrivateKey
}

func TestSSHExecPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SSHExecPublicTestSuite))
}

// SetupTest starts an SSH server with an ED25519, an ECDSA and an RSA key,
// as a default sshd has, writes its ED25519 key to a known_hosts file, as
// ssh does, and makes a key of the client that it accepts.
func (s *SSHExecPublicTestSuite) SetupTest() {
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	s.Require().NoError(err)
	ecdsaPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	s.Require().NoError(err)
	ecdsaSigner, err := ssh.NewSignerFromKey(ecdsaPriv)
	s.Require().NoError(err)
	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	s.Require().NoError(err)
	rsaSigner, err := ssh.NewSignerFromKey(rsaPriv)
	s.Require().NoError(err)
	s.rsaKey = rsaSigner.PublicKey()
	_, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	s.client = clientPriv
	clientPub, err := ssh.NewPublicKey(clientPriv.Public())
	s.Require().NoError(err)
	block, err := ssh.MarshalPrivateKey(clientPriv, "")
	s.Require().NoError(err)
	s.key = pem.EncodeToMemory(block)

	s.listener, err = net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	s.addr = s.listener.Addr().String()
	s.knownHosts = filepath.Join(s.T().TempDir(), "known_hosts")
	line := knownhosts.Line([]string{knownhosts.Normalize(s.addr)}, hostSigner.PublicKey())
	s.Require().NoError(os.WriteFile(s.knownHosts, []byte(line+"\n"), 0o600))

	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if !bytes.Equal(key.Marshal(), clientPub.Marshal()) {
				return nil, errors.New("not the key of the client")
			}

			return nil, nil
		},
	}
	// A host of the tests stops at three failed keys, as a host with a low
	// MaxAuthTries does.
	cfg.MaxAuthTries = 3
	cfg.AddHostKey(hostSigner)
	cfg.AddHostKey(ecdsaSigner)
	cfg.AddHostKey(rsaSigner)
	s.ended = make(chan struct{}, 8)
	go serve(s.listener, cfg, s.ended)
}

// SetupSubTest gives each row a server of its own, because a row can close
// it.
func (s *SSHExecPublicTestSuite) SetupSubTest() {
	s.SetupTest()
}

func (s *SSHExecPublicTestSuite) TearDownSubTest() {
	s.TearDownTest()
}

// keyring is an SSH agent in this process with keys.
func (s *SSHExecPublicTestSuite) keyring(
	keys ...ed25519.PrivateKey,
) agent.Agent {
	ring := agent.NewKeyring()
	for _, k := range keys {
		s.Require().NoError(ring.Add(agent.AddedKey{PrivateKey: k}))
	}

	return ring
}

// lockedRing is an SSH agent with the key of the client, locked.
func (s *SSHExecPublicTestSuite) lockedRing() agent.Agent {
	ring := agent.NewKeyring()
	s.Require().NoError(ring.Add(agent.AddedKey{PrivateKey: s.client}))
	s.Require().NoError(ring.Lock([]byte("secret")))

	return ring
}

// deadAgent is the agent of a socket that nothing listens at.
func (s *SSHExecPublicTestSuite) deadAgent() agent.Agent {
	ag, closeAgent := sshexec.Agent(filepath.Join(s.T().TempDir(), "none"))
	s.Require().NoError(closeAgent())

	return ag
}

// locked is the key of the client with a passphrase.
func (s *SSHExecPublicTestSuite) locked() []byte {
	block, err := ssh.MarshalPrivateKeyWithPassphrase(s.client, "", []byte("secret"))
	s.Require().NoError(err)

	return pem.EncodeToMemory(block)
}

func (s *SSHExecPublicTestSuite) TestAgent() {
	tests := []struct {
		name         string
		socket       func() string
		validateFunc func(ag agent.Agent, closeAgent func() error)
	}{
		{
			name:   "when no socket is given, there is no agent",
			socket: func() string { return "" },
			validateFunc: func(ag agent.Agent, closeAgent func() error) {
				s.Nil(ag)
				s.NoError(closeAgent())
			},
		},
		{
			name: "when an agent listens at the socket, it gives its keys",
			socket: func() string {
				// A temp dir of the test is too long a path for a socket.
				dir, err := os.MkdirTemp("", "ag")
				s.Require().NoError(err)
				s.T().Cleanup(func() { _ = os.RemoveAll(dir) })
				socket := filepath.Join(dir, "s")
				l, err := net.Listen("unix", socket)
				s.Require().NoError(err)
				s.T().Cleanup(func() { _ = l.Close() })
				ring := s.keyring(s.client)
				go func() {
					for {
						conn, err := l.Accept()
						if err != nil {
							return
						}
						//nolint:errcheck // its error is the end of the connection of the client
						go func() { _ = agent.ServeAgent(ring, conn) }()
					}
				}()

				return socket
			},
			validateFunc: func(ag agent.Agent, closeAgent func() error) {
				keys, err := ag.Signers()
				s.Require().NoError(err)
				s.Len(keys, 1)
				s.NoError(closeAgent())
			},
		},
		{
			name:   "when nothing listens at the socket, the keys of the agent are the error",
			socket: func() string { return filepath.Join(s.T().TempDir(), "none") },
			validateFunc: func(ag agent.Agent, closeAgent func() error) {
				_, err := ag.Signers()
				s.ErrorContains(err, "connect to the SSH agent at ")
				s.NoError(closeAgent())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(sshexec.Agent(tc.socket()))
		})
	}
}

// localhost is the address of the server by a name that known_hosts does
// not have.
func (s *SSHExecPublicTestSuite) localhost() string {
	_, port, err := net.SplitHostPort(s.addr)
	s.Require().NoError(err)

	return net.JoinHostPort("localhost", port)
}

func (s *SSHExecPublicTestSuite) TearDownTest() {
	_ = s.listener.Close()
}

// serve answers each connection of l: an exec of cat copies its standard
// input to its output, fail writes to its standard error and exits 3, hang
// ends after a second, and the server refuses refuse. As a jump host, it
// connects a direct-tcpip channel to its address.
func serve(
	l net.Listener,
	cfg *ssh.ServerConfig,
	ended chan<- struct{},
) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
			if err != nil {
				return
			}
			go func() {
				//nolint:errcheck // each end of the connection counts, with an error or not
				_ = sc.Wait()
				ended <- struct{}{}
			}()
			go ssh.DiscardRequests(reqs)
			for ch := range chans {
				if ch.ChannelType() == "direct-tcpip" {
					go forward(ch)

					continue
				}
				c, requests, err := ch.Accept()
				if err != nil {
					continue
				}
				go func() {
					for req := range requests {
						cmd := string(req.Payload[4:])
						if req.Type != "exec" || cmd == "refuse" {
							//nolint:errcheck // a client that gets no reply has the error
							_ = req.Reply(false, nil)

							continue
						}
						//nolint:errcheck // see above
						_ = req.Reply(true, nil)
						var code uint32
						switch cmd {
						case "cat":
							//nolint:errcheck // the row checks the output that it gets
							_, _ = io.Copy(c, c)
						case "fail":
							//nolint:errcheck // see above
							_, _ = c.Stderr().Write([]byte("no such file"))
							code = 3
						case "hang":
							time.Sleep(time.Second)
						}
						//nolint:errcheck // a client that gets no exit status has the error
						_, _ = c.SendRequest("exit-status", false,
							ssh.Marshal(struct{ Status uint32 }{code}))
						_ = c.Close()
					}
				}()
			}
		}()
	}
}

// forward connects ch, a direct-tcpip channel, to the address that it
// names, and refuses it when nothing listens there.
func forward(
	ch ssh.NewChannel,
) {
	var to struct {
		Host     string
		Port     uint32
		FromHost string
		FromPort uint32
	}
	//nolint:errcheck // an address that does not parse is empty, and the dial of it fails
	_ = ssh.Unmarshal(ch.ExtraData(), &to)
	conn, err := net.Dial("tcp", net.JoinHostPort(to.Host, strconv.Itoa(int(to.Port))))
	if err != nil {
		//nolint:errcheck // a client that gets no refusal has the error
		_ = ch.Reject(ssh.ConnectionFailed, err.Error())

		return
	}
	c, reqs, err := ch.Accept()
	if err != nil {
		_ = conn.Close()

		return
	}
	go ssh.DiscardRequests(reqs)
	//nolint:errcheck // the copy ends when an end closes
	go func() { _, _ = io.Copy(c, conn); _ = c.Close() }()
	//nolint:errcheck // see above
	_, _ = io.Copy(conn, c)
	_ = conn.Close()
}

func (s *SSHExecPublicTestSuite) TestDial() {
	tests := []struct {
		name         string
		addr         func() string
		key          func() []byte
		knownHosts   func() string
		via          func() []sshexec.Hop
		agent        func() agent.Agent
		validateFunc func(c *sshexec.Client, err error)
	}{
		{
			name: "when known_hosts has the ED25519 key of a host with more keys, it connects",
			validateFunc: func(c *sshexec.Client, err error) {
				s.Require().NoError(err)
				s.NoError(c.Close())
			},
		},
		{
			name: "when known_hosts has the RSA key of the host, it connects with a SHA-2 signature",
			knownHosts: func() string {
				rsaOnly := filepath.Join(s.T().TempDir(), "rsa")
				line := knownhosts.Line([]string{knownhosts.Normalize(s.addr)}, s.rsaKey)
				s.Require().NoError(os.WriteFile(rsaOnly, []byte(line+"\n"), 0o600))

				return rsaOnly
			},
			validateFunc: func(c *sshexec.Client, err error) {
				s.Require().NoError(err)
				s.NoError(c.Close())
			},
		},
		{
			name: "when the key of the host is not in known_hosts, it is refused",
			knownHosts: func() string {
				empty := filepath.Join(s.T().TempDir(), "empty")
				s.Require().NoError(os.WriteFile(empty, nil, 0o600))

				return empty
			},
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(err, "knownhosts: key is unknown")
			},
		},
		{
			name:       "when known_hosts is not there, it is the error",
			knownHosts: func() string { return filepath.Join(s.T().TempDir(), "none") },
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(err, "read ")
			},
		},
		{
			name: "when the private key does not parse, it is the error",
			key:  func() []byte { return []byte("not a key") },
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(err, "read the private key")
			},
		},
		{
			name: "when no server listens, it is the error",
			addr: func() string {
				_ = s.listener.Close()

				return s.addr
			},
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(err, "connect to "+s.addr)
			},
		},
		{
			name: "when an address has no port, it takes the port of SSH",
			addr: func() string { return "127.0.0.1" },
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(err, "127.0.0.1:22")
			},
		},
		{
			name: "when the host is behind a jump host whose key is known, a command runs through it",
			via:  func() []sshexec.Hop { return []sshexec.Hop{{Address: s.addr, User: "bob", Key: s.key}} },
			validateFunc: func(c *sshexec.Client, err error) {
				s.Require().NoError(err)
				res, err := c.Run(s.T().Context(), "cat", []byte("through the hub"))
				s.Require().NoError(err)
				s.Equal("through the hub", string(res.Stdout))
				s.NoError(c.Close())
			},
		},
		{
			name: "when the host is behind a jump host, Close ends the connection to the jump host too",
			via:  func() []sshexec.Hop { return []sshexec.Hop{{Address: s.addr, User: "bob", Key: s.key}} },
			validateFunc: func(c *sshexec.Client, err error) {
				s.Require().NoError(err)
				s.Require().NoError(c.Close())
				// The connection to the host, and the one to the jump host.
				for range 2 {
					select {
					case <-s.ended:
					case <-time.After(5 * time.Second):
						s.Fail("a connection is open after Close")

						return
					}
				}
			},
		},
		{
			name: "when no key is given and the agent has the key, it connects with the agent",
			key:  func() []byte { return nil },
			agent: func() agent.Agent {
				return s.keyring(s.client)
			},
			validateFunc: func(c *sshexec.Client, err error) {
				s.Require().NoError(err)
				s.NoError(c.Close())
			},
		},
		{
			name:  "when no key is given and the agent does not have the key, the host refuses it",
			key:   func() []byte { return nil },
			agent: func() agent.Agent { return s.keyring() },
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(err, "unable to authenticate")
			},
		},
		{
			name: "when no key and no agent is given, it is the error",
			key:  func() []byte { return nil },
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(err, "no key for "+s.addr+": give a private key, or an SSH agent")
			},
		},
		{
			name: "when the key has a passphrase and no agent is given, it says to add it to an agent",
			key:  s.locked,
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(err, "the private key of "+s.addr+" has a passphrase: "+
					"add it to an SSH agent")
			},
		},
		{
			name: "when the key has a passphrase and the agent has the key, it connects with the agent",
			key:  s.locked,
			agent: func() agent.Agent {
				return s.keyring(s.client)
			},
			validateFunc: func(c *sshexec.Client, err error) {
				s.Require().NoError(err)
				s.NoError(c.Close())
			},
		},
		{
			name:  "when the agent cannot give its keys, it is the error",
			key:   func() []byte { return nil },
			agent: func() agent.Agent { return s.lockedRing() },
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(err, "read the keys of the SSH agent: agent: locked")
			},
		},
		{
			name:  "when the agent is locked and the key is given, the key connects",
			agent: func() agent.Agent { return s.lockedRing() },
			validateFunc: func(c *sshexec.Client, err error) {
				s.Require().NoError(err)
				s.NoError(c.Close())
			},
		},
		{
			name:  "when nothing listens at the socket of the agent and the key is given, the key connects",
			agent: s.deadAgent,
			validateFunc: func(c *sshexec.Client, err error) {
				s.Require().NoError(err)
				s.NoError(c.Close())
			},
		},
		{
			name:  "when nothing listens at the socket of the agent and no key is given, it is the error",
			key:   func() []byte { return nil },
			agent: s.deadAgent,
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(err, "connect to the SSH agent at ")
			},
		},
		{
			name: "when the agent has more wrong keys than the host tries, the key goes first and connects",
			agent: func() agent.Agent {
				// The server of x/crypto counts a refused key only after
				// MaxAuthTries of them, so the agent has more than two times
				// MaxAuthTries.
				wrong := make([]ed25519.PrivateKey, 0, 7)
				for range 7 {
					_, k, err := ed25519.GenerateKey(rand.Reader)
					s.Require().NoError(err)
					wrong = append(wrong, k)
				}

				return s.keyring(wrong...)
			},
			validateFunc: func(c *sshexec.Client, err error) {
				s.Require().NoError(err)
				s.NoError(c.Close())
			},
		},
		{
			name: "when the jump host has no key, the agent reaches it",
			via:  func() []sshexec.Hop { return []sshexec.Hop{{Address: s.addr, User: "bob"}} },
			agent: func() agent.Agent {
				return s.keyring(s.client)
			},
			validateFunc: func(c *sshexec.Client, err error) {
				s.Require().NoError(err)
				s.NoError(c.Close())
			},
		},
		{
			name: "when the key of the jump host is not in known_hosts, it is refused",
			via: func() []sshexec.Hop {
				return []sshexec.Hop{{Address: s.localhost(), User: "bob", Key: s.key}}
			},
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(
					err,
					"ssh to "+s.localhost()+": ssh: handshake failed: knownhosts: key is unknown",
				)
			},
		},
		{
			name: "when the key of the host behind the jump host is not in known_hosts, it is refused",
			addr: s.localhost,
			via:  func() []sshexec.Hop { return []sshexec.Hop{{Address: s.addr, User: "bob", Key: s.key}} },
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(
					err,
					"ssh to "+s.localhost()+": ssh: handshake failed: knownhosts: key is unknown",
				)
			},
		},
		{
			name: "when the jump host cannot reach the host, it is the error",
			addr: func() string {
				l, err := net.Listen("tcp", "127.0.0.1:0")
				s.Require().NoError(err)
				_ = l.Close()

				return l.Addr().String()
			},
			via: func() []sshexec.Hop { return []sshexec.Hop{{Address: s.addr, User: "bob", Key: s.key}} },
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(err, "through "+s.addr+": ssh: rejected: connect failed")
			},
		},
		{
			name: "when the private key of the jump host does not parse, it is the error",
			via: func() []sshexec.Hop {
				return []sshexec.Hop{{Address: s.addr, User: "bob", Key: []byte("not a key")}}
			},
			validateFunc: func(_ *sshexec.Client, err error) {
				s.ErrorContains(err, "read the private key of "+s.addr)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			addr, key, known := s.addr, s.key, s.knownHosts
			if tc.addr != nil {
				addr = tc.addr()
			}
			if tc.key != nil {
				key = tc.key()
			}
			if tc.knownHosts != nil {
				known = tc.knownHosts()
			}
			var via []sshexec.Hop
			if tc.via != nil {
				via = tc.via()
			}
			var ag agent.Agent
			if tc.agent != nil {
				ag = tc.agent()
			}
			tc.validateFunc(
				sshexec.Dial(s.T().Context(), addr, "alice", key, ag, known, time.Second, via...),
			)
		})
	}
}

func (s *SSHExecPublicTestSuite) TestRun() {
	tests := []struct {
		name         string
		cmd          string
		stdin        []byte
		ctx          func() context.Context
		closed       bool
		validateFunc func(res sshexec.Result, err error)
	}{
		{
			name:  "when a command reads its standard input, it gives its output",
			cmd:   "cat",
			stdin: []byte("tls://nats.example.com:4222"),
			validateFunc: func(res sshexec.Result, err error) {
				s.Require().NoError(err)
				s.Equal("tls://nats.example.com:4222", string(res.Stdout))
				s.Zero(res.Code)
			},
		},
		{
			name: "when a command exits with a code, the code is no error",
			cmd:  "fail",
			validateFunc: func(res sshexec.Result, err error) {
				s.Require().NoError(err)
				s.Equal(3, res.Code)
				s.Equal("no such file", string(res.Stderr))
			},
		},
		{
			name: "when the ctx ends first, it is the error",
			cmd:  "hang",
			ctx: func() context.Context {
				ctx, cancel := context.WithTimeout(s.T().Context(), 50*time.Millisecond)
				s.T().Cleanup(cancel)

				return ctx
			},
			validateFunc: func(_ sshexec.Result, err error) {
				s.ErrorIs(err, context.DeadlineExceeded)
			},
		},
		{
			name:   "when the connection is closed, no session opens",
			cmd:    "cat",
			closed: true,
			validateFunc: func(_ sshexec.Result, err error) {
				s.ErrorContains(err, "open a session")
			},
		},
		{
			name: "when the server refuses the command, it is the error",
			cmd:  "refuse",
			validateFunc: func(_ sshexec.Result, err error) {
				s.ErrorContains(err, `run "refuse"`)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c, err := sshexec.Dial(
				s.T().Context(),
				s.addr,
				"alice",
				s.key,
				nil,
				s.knownHosts,
				time.Second,
			)
			s.Require().NoError(err)
			defer c.Close()
			if tc.closed {
				_ = c.Close()
			}
			ctx := s.T().Context()
			if tc.ctx != nil {
				ctx = tc.ctx()
			}
			tc.validateFunc(c.Run(ctx, tc.cmd, tc.stdin))
		})
	}
}
