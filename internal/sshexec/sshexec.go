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

// Package sshexec runs a command on a host over SSH, with
// golang.org/x/crypto/ssh: osapi cluster apply puts osapi on a host that
// has no agent yet this way.
package sshexec

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// port is the port of SSH, for an address with none.
const port = "22"

// Dial connects to address, a host or host:port, as user with the private
// key key, a PEM, and with the keys of the SSH agent ag when it is not nil,
// through each jump host of via, the first one first. The key of each host,
// and of each jump host, must be in the known_hosts file knownHosts: a
// session carries a join string and an admin token, so a host that it
// cannot check is refused.
func Dial(
	ctx context.Context,
	address string,
	user string,
	key []byte,
	ag agent.Agent,
	knownHosts string,
	timeout time.Duration,
	via ...Hop,
) (*Client, error) {
	hostKeys, err := knownhosts.New(knownHosts)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", knownHosts, err)
	}
	var c *Client
	from := ""
	for _, h := range append(slices.Clone(via), Hop{Address: address, User: user, Key: key}) {
		next, err := hop(ctx, c, from, h, ag, hostKeys, timeout)
		if err != nil {
			if c != nil {
				_ = c.Close()
			}

			return nil, err
		}
		if c != nil {
			next.hops = append(c.hops, c.c)
		}
		c, from = next, h.Address
	}

	return c, nil
}

// hop connects to h, from this host when through is nil, or else through
// the connection through to the jump host from.
func hop(
	ctx context.Context,
	through *Client,
	from string,
	h Hop,
	ag agent.Agent,
	hostKeys ssh.HostKeyCallback,
	timeout time.Duration,
) (*Client, error) {
	signers, err := signersOf(ctx, h, ag)
	if err != nil {
		return nil, err
	}
	addr := h.Address
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, port)
	}
	var conn net.Conn
	if through == nil {
		dialer := net.Dialer{Timeout: timeout}
		conn, err = dialer.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("connect to %s: %w", addr, err)
		}
	} else {
		conn, err = through.c.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("connect to %s through %s: %w", addr, from, err)
		}
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, &ssh.ClientConfig{
		User:              h.User,
		Auth:              []ssh.AuthMethod{ssh.PublicKeysCallback(signers)},
		HostKeyCallback:   hostKeys,
		HostKeyAlgorithms: hostKeyAlgorithms(hostKeys, addr, conn.RemoteAddr()),
		Timeout:           timeout,
	})
	if err != nil {
		_ = conn.Close()

		return nil, fmt.Errorf("ssh to %s: %w", addr, err)
	}

	return &Client{c: ssh.NewClient(c, chans, reqs)}, nil
}

// signersOf gives the keys that the connection to h offers: the key of h
// first, and then each key of the SSH agent ag. The key of h goes first, so
// that a host does not stop at its MaxAuthTries on the keys of the SSH
// agent. A key with a passphrase is left to the SSH agent, which has it
// unlocked. An SSH agent that gives no keys, such as a locked one or one at
// a socket that nothing listens at, is logged, and the key of h alone
// connects: it fails only when nothing can sign.
func signersOf(
	ctx context.Context,
	h Hop,
	ag agent.Agent,
) (func() ([]ssh.Signer, error), error) {
	var own []ssh.Signer
	if len(h.Key) > 0 {
		signer, err := ssh.ParsePrivateKey(h.Key)
		var pass *ssh.PassphraseMissingError
		switch {
		case errors.As(err, &pass) && ag == nil:
			return nil, fmt.Errorf("the private key of %s has a passphrase: "+
				"add it to an SSH agent, and give the agent in SSH_AUTH_SOCK", h.Address)
		case errors.As(err, &pass):
		case err != nil:
			return nil, fmt.Errorf("read the private key of %s: %w", h.Address, err)
		default:
			own = append(own, signer)
		}
	}
	if len(own) == 0 && ag == nil {
		return nil, fmt.Errorf(
			"no key for %s: give a private key, or an SSH agent in SSH_AUTH_SOCK",
			h.Address,
		)
	}

	return func() ([]ssh.Signer, error) {
		if ag == nil {
			return own, nil
		}
		keys, err := ag.Signers()
		if err != nil && len(own) > 0 {
			slog.WarnContext(
				ctx,
				"the SSH agent gives no keys: the private key of the file connects",
				"host",
				h.Address,
				"error",
				err,
			)

			return own, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read the keys of the SSH agent: %w", err)
		}

		return append(slices.Clone(own), keys...), nil
	}, nil
}

// Agent is the SSH agent that listens at socket, the path that
// SSH_AUTH_SOCK names, and what ends the connection to it. It is nil for an
// empty socket. When nothing listens at the socket, such as the socket of a
// shell that ended, it is an SSH agent whose keys are that error, so that a
// private key still connects.
func Agent(
	socket string,
) (agent.Agent, func() error) {
	if socket == "" {
		return nil, func() error { return nil }
	}
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return noAgent{err: fmt.Errorf("connect to the SSH agent at %s: %w", socket, err)},
			func() error { return nil }
	}

	return agent.NewClient(conn), conn.Close
}

// noAgent is an SSH agent that gives no keys, only the error of why.
type noAgent struct {
	agent.Agent
	err error
}

// Signers is the error of the SSH agent.
func (a noAgent) Signers() ([]ssh.Signer, error) {
	return nil, a.err
}

// Run runs cmd in a new session of c, with stdin on its standard input
// when it is not nil, and gives its output and its exit code. A code that
// is not zero is not an error: the error is a command that did not run or
// did not end, such as a ctx that ended first.
func (c *Client) Run(
	ctx context.Context,
	cmd string,
	stdin []byte,
) (Result, error) {
	s, err := c.c.NewSession()
	if err != nil {
		return Result{}, fmt.Errorf("open a session: %w", err)
	}
	defer func() { _ = s.Close() }()
	var stdout, stderr bytes.Buffer
	s.Stdout, s.Stderr = &stdout, &stderr
	if stdin != nil {
		s.Stdin = bytes.NewReader(stdin)
	}
	done := make(chan error, 1)
	go func() { done <- s.Run(cmd) }()
	select {
	case <-ctx.Done():
		return Result{}, fmt.Errorf("run %q: %w", cmd, ctx.Err())
	case err = <-done:
	}
	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	var exit *ssh.ExitError
	if errors.As(err, &exit) {
		res.Code = exit.ExitStatus()

		return res, nil
	}
	if err != nil {
		return Result{}, fmt.Errorf("run %q: %w", cmd, err)
	}

	return res, nil
}

// Close ends the connection of c, and then the connection to each jump
// host that it went through, the last one first.
func (c *Client) Close() error {
	err := c.c.Close()
	for _, h := range slices.Backward(c.hops) {
		_ = h.Close()
	}

	return err
}

// probeKey is a key that no host has: known_hosts refuses it with the keys
// that it has for the host.
//
//nolint:errcheck // an ED25519 key of the right size always converts
var probeKey, _ = ssh.NewPublicKey(ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize)).Public())

// hostKeyAlgorithms are the algorithms of the keys that known_hosts has for
// the host at addr, so the host shows the key that known_hosts checks. A
// host has keys of more than one type, and x/crypto/ssh asks for ECDSA
// before ED25519, which ssh writes into known_hosts first. An RSA key is
// also signed with SHA-512 or SHA-256. None, for a host that known_hosts
// does not have, is the default of x/crypto/ssh, and the callback refuses
// the host.
func hostKeyAlgorithms(
	hostKeys ssh.HostKeyCallback,
	addr string,
	remote net.Addr,
) []string {
	// Each other error, such as a revoked key, leaves Want empty.
	keyErr := &knownhosts.KeyError{}
	errors.As(hostKeys(addr, remote, probeKey), &keyErr)
	var out []string
	for _, k := range keyErr.Want {
		if t := k.Key.Type(); t == ssh.KeyAlgoRSA {
			out = append(out, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, t)
		} else {
			out = append(out, t)
		}
	}

	return out
}
