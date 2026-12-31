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
	"strings"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/internal/securitypolicy"
)

// ProfileFile is the AppArmor profile of the agent that the install of the
// agent writes and loads. apparmor_parser loads each profile of
// /etc/apparmor.d again at boot.
var ProfileFile = "/etc/apparmor.d/" + securitypolicy.Profile

// profileText is the AppArmor profile of the agent. A test replaces it.
var profileText = func() (string, error) { return render(securitypolicy.AppArmor) }

// parser runs apparmor_parser with args. The install runs in its own
// process as root, never in the agent, so it runs apparmor_parser itself.
func (l *linux) parser(
	ctx context.Context,
	args ...string,
) error {
	if _, err := l.exec.RunCmd(ctx, "apparmor_parser", args); err != nil {
		return fmt.Errorf("apparmor_parser %s: %w", strings.Join(args, " "), err)
	}

	return nil
}

// profileItem is ProfileFile with the profile text, as the install writes
// it.
func profileItem(
	text string,
) fileItem {
	return fileItem{
		path: ProfileFile, body: []byte(text), mode: "0644", owner: superuser, group: superuser,
	}
}

// apparmor writes the AppArmor profile of the agent and loads it, when
// AppArmor is enabled, before the unit of the agent starts in it. It loads
// the profile when ProfileFile differs from it or the kernel does not have
// it. The profile, with the profile of each call and step, is longer than
// the content of a step of managedfile, 48 KiB, so the install writes it
// itself, as it writes the SELinux module.
func (r *run) apparmor(
	ctx context.Context,
) error {
	if !securitypolicy.AppArmorEnabled(ctx, r.l.fs) {
		return nil
	}
	text, err := profileText()
	if err != nil {
		return err
	}
	loaded, err := securitypolicy.ProfileLoaded(ctx, r.l.fs)
	if err != nil {
		return err
	}
	cur, err := r.l.fs.ReadFile(ProfileFile)
	same := err == nil && bytes.Equal(cur, []byte(text))
	load := !same || !loaded
	if !same {
		if err := atomicfile.Write(ctx, r.l.fs, ProfileFile, []byte(text), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", ProfileFile, err)
		}
	}
	r.step(file.Behavior.Name(), methodUpdate, ProfileFile, !same)
	if load {
		if err := r.l.parser(ctx, "-r", ProfileFile); err != nil {
			return err
		}
	}
	r.step("apparmor", methodUpdate, securitypolicy.Profile, load)

	return nil
}

// planAppArmor is the plan of the AppArmor profile: its file, and its load.
func (r *run) planAppArmor(
	ctx context.Context,
) error {
	if !securitypolicy.AppArmorEnabled(ctx, r.l.fs) {
		return nil
	}
	text, err := profileText()
	if err != nil {
		return err
	}
	if err := r.planFile(ctx, profileItem(text)); err != nil {
		return err
	}
	loaded, err := securitypolicy.ProfileLoaded(ctx, r.l.fs)
	if err != nil {
		return err
	}
	data, err := r.l.fs.ReadFile(ProfileFile)
	r.step("apparmor", methodUpdate, securitypolicy.Profile,
		!loaded || err != nil || !bytes.Equal(data, []byte(text)))

	return nil
}

// unapparmor unloads the AppArmor profile of the agent and removes its
// file, when AppArmor is enabled.
func (r *run) unapparmor(
	ctx context.Context,
) error {
	if !securitypolicy.AppArmorEnabled(ctx, r.l.fs) {
		return nil
	}
	loaded, err := securitypolicy.ProfileLoaded(ctx, r.l.fs)
	if err != nil {
		return err
	}
	if loaded {
		if err := r.l.parser(ctx, "-R", ProfileFile); err != nil {
			return err
		}
	}
	r.step("apparmor", methodDelete, securitypolicy.Profile, loaded)

	return r.removeFile(ctx, ProfileFile)
}
