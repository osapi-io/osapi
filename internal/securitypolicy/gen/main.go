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

// Command gen writes the SELinux module of osapi and the AppArmor profile
// of the agent, from the behaviors and the collectors, to the files that
// --selinux and --apparmor name.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/avfs/avfs/vfs/osfs"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/securitypolicy"
)

func main() {
	selinux := flag.String("selinux", "", "the file of the SELinux module")
	apparmor := flag.String("apparmor", "", "the file of the AppArmor profile")
	flag.Parse()
	if err := write(*selinux, *apparmor); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// write writes the module to selinux and the profile to apparmor.
func write(
	selinux string,
	apparmor string,
) error {
	specs, err := collectors.List()
	if err != nil {
		return fmt.Errorf("list the collectors: %w", err)
	}
	module, err := securitypolicy.SELinux(behavior.All(), specs, install.AgentFiles)
	if err != nil {
		return fmt.Errorf("make the SELinux module: %w", err)
	}
	profile, err := securitypolicy.AppArmor(behavior.All(), specs, install.AgentFiles)
	if err != nil {
		return fmt.Errorf("make the AppArmor profile: %w", err)
	}
	vfs := osfs.NewWithNoIdm()
	if err := atomicfile.Write(
		context.Background(),
		vfs,
		selinux,
		[]byte(module),
		0o644,
	); err != nil {
		return fmt.Errorf("write %s: %w", selinux, err)
	}
	if err := atomicfile.Write(
		context.Background(),
		vfs,
		apparmor,
		[]byte(profile),
		0o644,
	); err != nil {
		return fmt.Errorf("write %s: %w", apparmor, err)
	}

	return nil
}
