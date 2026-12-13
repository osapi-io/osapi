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

package securitypolicy

import (
	"context"
	"os/exec"
	"slices"

	"github.com/avfs/avfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/apparmor"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/selinux"
	"github.com/osapi-io/gohai/pkg/gohai/source"
)

// The modes of SELinux on a host.
const (
	// Absent is a host with no SELinux enabled, such as a Debian host.
	Absent = "absent"
	// Enforcing is a host where SELinux refuses what its policy denies.
	Enforcing = "enforcing"
	// Permissive is a host where SELinux only logs what its policy denies.
	Permissive = "permissive"
)

// noCommands runs no command. osapi reads the facts of SELinux and
// AppArmor from their files through gohai, and the output of sestatus adds
// nothing that it uses.
type noCommands struct{}

// Execute refuses each command as a command that the host does not have.
func (noCommands) Execute(
	context.Context,
	string,
	...string,
) ([]byte, error) {
	return nil, exec.ErrNotFound
}

// sources are the files of the host of fs, as gohai reads them.
func sources(
	fs avfs.VFS,
) source.Sources {
	return source.Sources{FS: fs, Exec: noCommands{}}
}

// readSELinux is the selinux fact of gohai for the host of fs. An error
// comes with the facts that gohai read before it.
func readSELinux(
	ctx context.Context,
	fs avfs.VFS,
) (*selinux.Info, error) {
	got, err := selinux.NewWith(sources(fs)).Collect(ctx, nil)
	info, _ := got.(*selinux.Info)
	if info == nil {
		info = &selinux.Info{}
	}

	return info, err
}

// Mode is the mode of SELinux on the host of fs, from the selinux fact of
// gohai. A host where gohai cannot read SELinux is Absent.
func Mode(
	ctx context.Context,
	fs avfs.VFS,
) string {
	//nolint:errcheck // a host that gohai cannot read is Absent
	info, _ := readSELinux(ctx, fs)
	switch {
	case info.Status != "enabled":
		return Absent
	case info.CurrentMode == Enforcing:
		return Enforcing
	default:
		return Permissive
	}
}

// Loaded is whether the store of the loaded policy of the host of fs has
// the module of osapi, from the modules of the selinux fact of gohai. Only
// root can read the store.
func Loaded(
	ctx context.Context,
	fs avfs.VFS,
) (bool, error) {
	info, err := readSELinux(ctx, fs)

	return slices.Contains(info.Modules, Module), err
}

// readAppArmor is the apparmor fact of gohai for the host of fs.
func readAppArmor(
	ctx context.Context,
	fs avfs.VFS,
) (*apparmor.Info, error) {
	got, err := apparmor.NewWith(sources(fs)).Collect(ctx, nil)
	info, _ := got.(*apparmor.Info)
	if info == nil {
		info = &apparmor.Info{}
	}

	return info, err
}

// AppArmorEnabled is whether AppArmor is enabled on the host of fs, from
// the apparmor fact of gohai. A host where gohai cannot read AppArmor does
// not have it enabled.
func AppArmorEnabled(
	ctx context.Context,
	fs avfs.VFS,
) bool {
	//nolint:errcheck // see above
	info, _ := readAppArmor(ctx, fs)

	return info.Status == "enabled"
}

// ProfileLoaded is whether the kernel of the host of fs has the AppArmor
// profile of the agent, from the profiles of the apparmor fact of gohai.
// Only root can read the profiles.
func ProfileLoaded(
	ctx context.Context,
	fs avfs.VFS,
) (bool, error) {
	info, err := readAppArmor(ctx, fs)

	return slices.ContainsFunc(info.Profiles, func(p apparmor.Profile) bool {
		return p.Name == Profile
	}), err
}
