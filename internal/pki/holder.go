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

package pki

import "context"

// Holder keeps the private keys of a Manager in a different process: the
// signer of the controller (ADR 0044). The Manager keeps the public keys,
// and asks the Holder for each use of a private key and for each change of
// the key files. Each method names the keys by their prefix, such as
// controller or controller.next.
type Holder interface {
	// Load loads the keys of prefix, or makes them when create is true and
	// the host has none, and gives the public key.
	Load(ctx context.Context, prefix string, create bool) (PublicKey, error)
	// Sign signs data with the private key of prefix.
	Sign(ctx context.Context, prefix string, data []byte) ([]byte, error)
	// Promote moves the keys of from in place of the keys of prefix.
	Promote(ctx context.Context, prefix string, from string) error
	// KeepReplaced, Replaced and ForgetReplaced keep, read and remove the
	// public key that a Promote replaces.
	KeepReplaced(ctx context.Context, prefix string) error
	Replaced(ctx context.Context, prefix string) (PublicKey, error)
	ForgetReplaced(ctx context.Context, prefix string) error
	// Resume finishes a Promote that stopped between its renames, to the
	// public key want, and ResumeNext to the next public key on the host.
	Resume(ctx context.Context, prefix string, want PublicKey) (bool, error)
	ResumeNext(ctx context.Context, prefix string) (bool, error)
	// Drop removes the keys of prefix.
	Drop(ctx context.Context, prefix string) error
}

// WithHolder keeps the private keys of the Manager in h: the Manager reads
// and writes no key file.
func WithHolder(
	h Holder,
) Option {
	return func(m *Manager) {
		m.holder = h
	}
}

// SignContext signs data with the manager's private key: through its
// Holder, when a different process keeps the key.
func (m *Manager) SignContext(
	ctx context.Context,
	data []byte,
) ([]byte, error) {
	if m.holder != nil {
		return m.holder.Sign(ctx, m.keyPrefix, data)
	}

	return m.Sign(data), nil
}

// hold loads the public key of the keys that the Holder keeps.
func (m *Manager) hold(
	ctx context.Context,
	create bool,
) error {
	pub, err := m.holder.Load(ctx, m.keyPrefix, create)
	if err != nil {
		return err
	}
	m.set(pub, nil, nil, "")

	return nil
}
