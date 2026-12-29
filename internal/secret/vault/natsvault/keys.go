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

package natsvault

import (
	"context"
	"fmt"
	"path/filepath"
)

// keyFilePrefix and keyFileSuffix are around the name of a vault in the
// name of its key file: vault-default.key.
const (
	keyFilePrefix = "vault-"
	keyFileSuffix = ".key"
)

// KeyFile is the file of the key of the vault name in dir, the key
// directory of the signer.
func KeyFile(
	dir string,
	name string,
) string {
	return filepath.Join(dir, keyFilePrefix+name+keyFileSuffix)
}

// Load is the keyring of the key file of the vault name.
func (k Keys) Load(
	name string,
) (Keyring, error) {
	file := KeyFile(k.Dir, name)
	data, err := k.FS.ReadFile(file)
	if err != nil {
		return Keyring{}, fmt.Errorf(
			"read the key of vault %q: %w: the signer makes it at the start of the controller",
			name, err,
		)
	}
	ring, err := ParseKeyring(data)
	if err != nil {
		return Keyring{}, fmt.Errorf("the vault key %s: %w", file, err)
	}

	return ring, nil
}

// Seal encrypts value under the current key of the vault name, with aad as
// its additional data, and gives the ID of the key.
func (k Keys) Seal(
	_ context.Context,
	name string,
	value []byte,
	aad []byte,
) (string, []byte, error) {
	ring, err := k.Load(name)
	if err != nil {
		return "", nil, err
	}
	id, data := ring.seal(value, string(aad))

	return id, data, nil
}

// Open decrypts data, which the key keyID of the vault name encrypted with
// aad as its additional data.
func (k Keys) Open(
	_ context.Context,
	name string,
	keyID string,
	data []byte,
	aad []byte,
) ([]byte, error) {
	ring, err := k.Load(name)
	if err != nil {
		return nil, err
	}

	return ring.open(keyID, data, string(aad))
}
