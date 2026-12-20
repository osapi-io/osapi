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

package agent

import (
	"context"
	"crypto/ed25519"
	"log/slog"
	"path/filepath"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/controllerkey"
	"github.com/osapi-io/osapi/internal/pki"
)

// EnrolledControllerNextKey is the file in agent.pki.key_dir of the key that
// the controller switches to, during a rotation of its key. The agent keeps
// it beside EnrolledControllerKey, so that it still has it after a restart.
const EnrolledControllerNextKey = "enrolled-controller.next.pub"

// controllerKeyMode is the mode of each file of a controller key that the
// agent keeps.
const controllerKeyMode = 0o640

// keyFollower is the follower of the controller's key of the agent, with
// its files in keyDir. The agent has no audit log, so each write of a key
// file has its span only.
func (a *Agent) keyFollower(
	keyDir string,
) controllerkey.Follower {
	return controllerkey.Follower{
		Log:         a.pkiLogger,
		FS:          a.appFs,
		Keys:        a.pkiManager,
		Record:      a.jobClient,
		CurrentFile: filepath.Join(keyDir, EnrolledControllerKey),
		NextFile:    filepath.Join(keyDir, EnrolledControllerNextKey),
		Mode:        controllerKeyMode,
		Pending:     audit.Pending{Log: a.pkiLogger},
	}
}

// loadNextControllerKey loads the next controller key that an earlier run
// saved, when there is one.
func (a *Agent) loadNextControllerKey(
	keyDir string,
) error {
	return a.keyFollower(keyDir).LoadNext()
}

// followControllerKey follows the rotation of the controller's key, from
// the record in the state bucket, at each heartbeat
// (controllerkey.Follower.Follow). The registration reports the next key,
// which the controller waits for.
func (a *Agent) followControllerKey(
	ctx context.Context,
) {
	if err := a.keyFollower(a.appConfig.Agent.PKI.KeyDir).Follow(ctx); err != nil {
		a.pkiLogger.Warn("failed to follow the controller's key", slog.String("error", err.Error()))
	}
}

// controllerKeys are the fingerprints of the controller keys that the agent
// has, as its registration reports them: the current one, and the next one
// during a rotation.
func (a *Agent) controllerKeys() (string, string) {
	if a.pkiManager == nil {
		return "", ""
	}
	current := a.pkiManager.ControllerPublicKey()
	if len(current) == 0 {
		return "", ""
	}
	next := ""
	if n := a.pkiManager.NextControllerPublicKey(); len(n) > 0 {
		next = pki.FingerprintOf(n)
	}

	return pki.FingerprintOf(current), next
}

// writeControllerKey writes key to path as a PEM public key.
func writeControllerKey(
	ctx context.Context,
	fsys avfs.VFS,
	path string,
	key ed25519.PublicKey,
) error {
	return controllerkey.Write(ctx, fsys, path, key, controllerKeyMode)
}
