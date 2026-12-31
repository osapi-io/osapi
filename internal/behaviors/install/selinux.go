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
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/securitypolicy"
)

// PolicyFile is the SELinux module of osapi that the install of the agent
// writes and loads, in the state directory of root.
var PolicyFile = filepath.Join(filepath.Dir(rescue.RescueDir), securitypolicy.Module+".cil")

// specsOf are the collectors of this binary. A test replaces it.
var specsOf = collectors.List

// render is the policy that fn writes from the behaviors and the
// collectors of this binary, and the files of the agent.
func render(
	fn func([]*behavior.Behavior, []collectors.Spec, securitypolicy.Agent) (string, error),
) (string, error) {
	specs, err := specsOf()
	if err != nil {
		return "", err
	}

	return fn(behavior.All(), specs, AgentFiles)
}

// policyText is the SELinux module of osapi. A test replaces it.
var policyText = func() (string, error) { return render(securitypolicy.SELinux) }

// semodule runs semodule with args. The install runs in its own process as
// root, never in the agent, so it runs semodule itself, not through the
// root broker.
func (l *linux) semodule(
	ctx context.Context,
	args ...string,
) error {
	if _, err := l.exec.RunCmd(ctx, "semodule", args); err != nil {
		return fmt.Errorf("semodule %s: %w", strings.Join(args, " "), err)
	}

	return nil
}

// stageDir is where the install puts the new module while semodule loads
// it. semodule names a module by its file, so the file there is osapi.cil
// too.
var stageDir = filepath.Join(filepath.Dir(PolicyFile), "selinux-load")

// selinux loads the SELinux module of osapi, when SELinux is enabled, so
// that systemd makes the units of the root broker. It loads the module
// when PolicyFile differs from it or the store does not have it. It writes
// PolicyFile only after semodule loaded the module, so a load that fails
// is tried again at the next install. The module is the state of root and
// is longer than the content of a step of managedfile, 48 KiB, so the
// install writes it itself, as it writes the staged copy.
func (r *run) selinux(
	ctx context.Context,
) error {
	if securitypolicy.Mode(ctx, r.l.fs) == securitypolicy.Absent {
		return nil
	}
	text, err := policyText()
	if err != nil {
		return err
	}
	loaded, err := securitypolicy.Loaded(ctx, r.l.fs)
	if err != nil {
		return err
	}
	cur, err := r.l.fs.ReadFile(PolicyFile)
	same := err == nil && bytes.Equal(cur, []byte(text))
	load := !same || !loaded
	if load {
		if err := r.l.load(ctx, []byte(text)); err != nil {
			return err
		}
	}
	if !same {
		if err := atomicfile.Write(ctx, r.l.fs, PolicyFile, []byte(text), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", PolicyFile, err)
		}
	}
	r.step(file.Behavior.Name(), methodUpdate, PolicyFile, !same)
	r.step("selinux", methodUpdate, securitypolicy.Module, load)

	return r.l.relabel(ctx)
}

// relabel gives each file of the trust that the host has the type of the
// module, with restorecon, at each install: the components make some of
// them after the first install. A file that a component makes later in a
// directory of the trust takes the type of the directory.
func (l *linux) relabel(
	ctx context.Context,
) error {
	var paths []string
	for _, p := range slices.Concat([]string{AgentFiles.Keys}, AgentFiles.Secrets,
		AgentFiles.Configs) {
		if _, err := l.fs.Stat(p); err == nil {
			paths = append(paths, p)
		}
	}
	// The module file is there: selinux writes it before.
	if _, err := l.exec.RunCmd(
		ctx,
		"restorecon",
		append([]string{"-R", "-F"}, paths...),
	); err != nil {
		return fmt.Errorf("restorecon %s: %w", strings.Join(paths, " "), err)
	}

	return nil
}

// relabelLoaded labels the files of the trust when the host has SELinux
// and the module of osapi: with no module, the files have no type of osapi.
func (r *run) relabelLoaded(
	ctx context.Context,
) error {
	if securitypolicy.Mode(ctx, r.l.fs) == securitypolicy.Absent {
		return nil
	}
	loaded, err := securitypolicy.Loaded(ctx, r.l.fs)
	if err != nil || !loaded {
		return err
	}

	return r.l.relabel(ctx)
}

// load writes the module text in stageDir, loads it with semodule -i, and
// removes stageDir.
func (l *linux) load(
	ctx context.Context,
	text []byte,
) error {
	if err := l.fs.MkdirAll(stageDir, 0o700); err != nil {
		return fmt.Errorf("make %s: %w", stageDir, err)
	}
	//nolint:errcheck // the next install stages again over what stays
	defer func() { _ = l.fs.RemoveAll(stageDir) }()
	staged := filepath.Join(stageDir, securitypolicy.Module+".cil")
	if err := l.fs.WriteFile(staged, text, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", staged, err)
	}

	return l.semodule(ctx, "-i", staged)
}

// policyItem is PolicyFile with the module text, as the install writes it.
func policyItem(
	text string,
) fileItem {
	return fileItem{
		path: PolicyFile, body: []byte(text), mode: "0644", owner: superuser, group: superuser,
	}
}

// planSELinux is the plan of the SELinux module: its file, and its load.
func (r *run) planSELinux(
	ctx context.Context,
) error {
	if securitypolicy.Mode(ctx, r.l.fs) == securitypolicy.Absent {
		return nil
	}
	text, err := policyText()
	if err != nil {
		return err
	}
	if err := r.planFile(ctx, policyItem(text)); err != nil {
		return err
	}
	loaded, err := securitypolicy.Loaded(ctx, r.l.fs)
	if err != nil {
		return err
	}
	data, err := r.l.fs.ReadFile(PolicyFile)
	r.step("selinux", methodUpdate, securitypolicy.Module,
		!loaded || err != nil || !bytes.Equal(data, []byte(text)))

	return nil
}

// unselinux removes the file of the SELinux module of osapi, and then the
// module, when SELinux is enabled. The removal of the module is the last
// thing that it does: the uninstall can run in the trust domain of the
// module.
func (r *run) unselinux(
	ctx context.Context,
) error {
	if securitypolicy.Mode(ctx, r.l.fs) == securitypolicy.Absent {
		return nil
	}
	loaded, err := securitypolicy.Loaded(ctx, r.l.fs)
	if err != nil {
		return err
	}
	err = atomicfile.Remove(ctx, r.l.fs, PolicyFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", PolicyFile, err)
	}
	r.step(file.Behavior.Name(), methodDelete, PolicyFile, err == nil)
	if loaded {
		if err := r.l.semodule(ctx, "-r", securitypolicy.Module); err != nil {
			return err
		}
	}
	r.step("selinux", methodDelete, securitypolicy.Module, loaded)

	return nil
}
