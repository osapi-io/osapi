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

package install

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/behaviors/directory"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/natsauth"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// State is the state of a file of the trust on the host, as the step
// compare gives it. It holds no content and no digest of the file.
type State string

const (
	// Same is a file that the host has as the install would write it.
	Same State = "same"
	// Differs is a file that the host has, but not as the install would
	// write it.
	Differs State = "differs"
	// Absent is a file that the host does not have.
	Absent State = "absent"
)

// TrustFile is the state of one file of the trust.
type TrustFile struct {
	Path  string `json:"path"`
	State State  `json:"state"`
}

// Compared is the output of the step compare: the state of each file of
// the trust that the plan of its components needs.
type Compared struct {
	Files []TrustFile `json:"files"`
}

// pairs are the files of c as path=state, as the step plan takes them.
func (c Compared) pairs() []string {
	out := make([]string, 0, len(c.Files))
	for _, f := range c.Files {
		out = append(out, f.Path+"="+string(f.State))
	}

	return out
}

// CompareStepInput is the input of the step compare: the components of the
// plan.
type CompareStepInput struct {
	Components []string `json:"components"`
}

// inTrust is whether path is a secret of the trust, or is below one: the
// keys of each component, the credentials of NATS of the controller and the
// store of NATS. Of the steps, only compare, install and uninstall read
// them.
func inTrust(
	path string,
) bool {
	for _, p := range slices.Concat([]string{AgentFiles.Keys}, AgentFiles.Secrets) {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}

	return false
}

// compareStep gives the state of each file of the trust that the plan of
// in needs, as root.
func compareStep(
	ctx context.Context,
	h behavior.Host,
	in CompareStepInput,
) (Compared, error) {
	l, err := chain(h)
	if err != nil {
		return Compared{}, err
	}

	return l.Compare(ctx, GetInput{Components: components(in.Components)})
}

// Compare reads each file of the trust that the plan of in needs, and gives
// its state: each directory of the trust of the components, the directory of
// TLS of NATS, which the units of the controller start after, the copies of
// the credentials of NATS and of the key of the controller that the install
// of the controller writes, and account.jwt of NATS. It gives no content and
// no digest of a file, so the plan, which runs each program, reads none of
// them (ADR 0069).
func (l *linux) Compare(
	ctx context.Context,
	in GetInput,
) (Compared, error) {
	r := &run{l: l}
	out := Compared{Files: []TrustFile{}}
	add := func(path string, s State) {
		if !slices.ContainsFunc(out.Files, func(f TrustFile) bool { return f.Path == path }) {
			out.Files = append(out.Files, TrustFile{Path: path, State: s})
		}
	}
	for _, c := range []Part{NATS, Controller, Agent} {
		if !has(in.Components, c) {
			continue
		}
		var dirs []dir
		var files []fileItem
		switch c {
		case NATS:
			dirs = natsDirs()
			s, err := r.accountState()
			if err != nil {
				return Compared{}, err
			}
			add(filepath.Join(natsAuth, accountJWT), s)
		case Controller:
			dirs = controllerDirs()
			for _, d := range natsDirs() {
				if d.path == natsTLS {
					dirs = append(dirs, d)
				}
			}
			creds, err := r.credentialFiles(ctx, in.NATSAuth)
			if err != nil {
				return out, err
			}
			key, err := r.keyCopy(ctx)
			if err != nil {
				return out, err
			}
			files = append(creds, key...)
		case Agent:
			dirs = agentDirs()
		}
		for _, d := range dirs {
			if !inTrust(d.path) {
				continue
			}
			s, err := r.dirState(ctx, d)
			if err != nil {
				return out, err
			}
			add(d.path, s)
		}
		// Each copy is a file of the trust.
		for _, f := range files {
			s, err := r.fileState(ctx, f)
			if err != nil {
				return out, err
			}
			add(f.path, s)
		}
	}

	return out, nil
}

// accountState is the state of account.jwt of NATS: Same when its
// signature has the permissions of the binary that runs, so NATS does not
// sign it again.
func (r *run) accountState() (State, error) {
	if _, err := r.l.fs.Stat(filepath.Join(natsAuth, accountJWT)); err != nil {
		return Absent, nil
	}
	data, err := r.l.natsConfig()
	if err != nil {
		return Absent, err
	}
	c, err := config.Decode(data)
	if err != nil || !natsauth.Current(r.l.fs, natsAuth, c.NATS.Server.Namespace, c.NATS) {
		return Differs, nil
	}

	return Same, nil
}

// credentialFiles are the copies of the credentials of NATS that the
// install of the controller writes: the files of auth, those of a NATS on
// another host, or the files that NATS on this host made. A NATS that did
// not make them yet has none: Install copies them after NATS starts.
func (r *run) credentialFiles(
	ctx context.Context,
	auth secret.Value,
) ([]fileItem, error) {
	if !auth.IsZero() {
		files, err := remoteFiles(auth.Reveal())
		if err != nil {
			return nil, err
		}

		return remoteItems(files), nil
	}
	if _, err := r.l.fs.Stat(filepath.Join(natsAuth, controllerCreds)); err != nil {
		return nil, nil
	}
	u := initsys.ControllerUser
	out := make([]fileItem, 0, len(credentials))
	for _, name := range credentials {
		data, err := readFile(ctx, natsAuth, name)
		if err != nil {
			return nil, err
		}
		out = append(out, fileItem{
			path: filepath.Join(controllerAuth, name), body: data,
			mode: "0640", owner: u, group: Admin,
		})
	}

	return out, nil
}

// keyCopy is the copy of the public key of the controller for NATS, as
// controllerKey writes it. A controller that did not make its key yet has
// none: Install copies it after the controller starts.
func (r *run) keyCopy(
	ctx context.Context,
) ([]fileItem, error) {
	if _, err := r.l.fs.Stat(NATSKeyDir); err != nil {
		return nil, nil
	}
	if _, err := r.l.fs.Stat(filepath.Join(SignerDir, controllerPub)); err != nil {
		return nil, nil
	}
	data, err := readFile(ctx, SignerDir, controllerPub)
	if err != nil {
		return nil, err
	}
	u := initsys.NATSUser

	return []fileItem{{
		path: filepath.Join(NATSKeyDir, controllerPub), body: data,
		mode: "0644", owner: u, group: u,
	}}, nil
}

// dirState is the state of the directory d on the host. A plan takes the
// state of a directory of the trust from compare.
func (r *run) dirState(
	ctx context.Context,
	d dir,
) (State, error) {
	if r.compared != nil && inTrust(d.path) {
		return r.stateOf(d.path)
	}
	e, err := behavior.Call(ctx, directory.Behavior, directory.Get, r.l.dirs,
		directory.GetInput{Path: d.path})
	switch {
	case err != nil:
		return "", err
	case !e.Exists:
		return Absent, nil
	case e.Mode != d.mode || e.Owner != d.owner || e.Group != d.group:
		return Differs, nil
	}

	return Same, nil
}

// fileState is the state of the file of f on the host: a config is Same
// when the host has it, and another file when its content, its owner, its
// group and its mode are those of f, as Install sets them. A plan takes the
// state of a file of the trust from compare.
func (r *run) fileState(
	ctx context.Context,
	f fileItem,
) (State, error) {
	if r.compared != nil && inTrust(f.path) {
		return r.stateOf(f.path)
	}
	info, err := r.l.fs.Lstat(f.path)
	if err != nil {
		return Absent, nil
	}
	data, err := r.l.fs.ReadFile(f.path)
	if err != nil || (!f.config && !bytes.Equal(data, f.body)) {
		return Differs, nil
	}
	same, err := r.owned(ctx, f, info)
	if err != nil || !same {
		return Differs, err
	}

	return Same, nil
}

// stateOf is the state of the file of the trust at path, as compare gave it.
func (r *run) stateOf(
	path string,
) (State, error) {
	s, ok := r.compared[path]
	if !ok {
		return "", fmt.Errorf("the step %s gave no state of %s", stepCompare, path)
	}

	return s, nil
}

// states are the files of c by path, as the plan reads them.
func (c Compared) states() map[string]State {
	out := make(map[string]State, len(c.Files))
	for _, f := range c.Files {
		out[f.Path] = f.State
	}

	return out
}
