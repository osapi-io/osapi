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

package bus

import (
	"fmt"

	"github.com/avfs/avfs"
	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/controller/jointoken"
)

// SetInbox gives opts, the connection of a user of role, the prefix of its
// own inbox, Inbox(role) and the ID of the user that its auth names, for
// the roles whose users subscribe only to their own inbox. The ID is the
// UserTemplate of the permissions of the user. It reads a key or a creds
// file of the auth through fs, or through the host's when fs is nil.
func SetInbox(
	fs avfs.VFS,
	opts *natsclient.Options,
	role Role,
) error {
	if !ownInbox[role] {
		return nil
	}
	if fs == nil {
		fs = hostFS
	}
	id, err := userID(fs, opts.Auth)
	if err != nil {
		return fmt.Errorf("the ID of the NATS user: %w", err)
	}
	opts.InboxPrefix = Inbox(role) + id

	return nil
}

// userID is the ID of the user of a: its username, the public key of its
// nkey or of its JWT, or the ID of a join token. With no auth, it is
// empty.
func userID(
	fs avfs.VFS,
	a natsclient.AuthOptions,
) (string, error) {
	switch a.AuthType {
	case natsclient.UserPassAuth:
		return a.Username, nil
	case natsclient.NKeyAuth:
		seed, err := avfs.ReadFile(fs, a.NKeyFile)
		if err != nil {
			return "", err
		}
		kp, err := nkeys.FromSeed(seed)
		if err != nil {
			return "", err
		}

		return kp.PublicKey()
	case natsclient.CredsAuth:
		creds := a.Creds
		if len(creds) == 0 {
			var err error
			if creds, err = avfs.ReadFile(fs, a.CredsFile); err != nil {
				return "", err
			}
		}
		// Creds with no decoration are the JWT itself, and DecodeUserClaims
		// refuses what is not a user JWT.
		token, err := jwt.ParseDecoratedJWT(creds)
		if err != nil {
			return "", fmt.Errorf("read the JWT of the creds: %w", err)
		}
		claims, err := jwt.DecodeUserClaims(token)
		if err != nil {
			return "", err
		}

		return claims.Subject, nil
	case natsclient.TokenAuth:
		id, _ := jointoken.ID(a.Token)

		return id, nil
	}

	return "", nil
}
