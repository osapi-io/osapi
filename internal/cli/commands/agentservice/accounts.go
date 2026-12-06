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

package agentservice

import (
	"context"
	"fmt"
	"strings"
)

// accounts makes the system group and user osapi, with no home and no
// shell, and the system group osapi-admin, when they are not there. A
// second run changes nothing.
func accounts(
	ctx context.Context,
	d Deps,
	p platform,
) error {
	steps := []struct {
		check []string
		make  []string
	}{
		{
			[]string{"getent", "group", p.user},
			[]string{"groupadd", "--system", p.user},
		},
		{
			[]string{"getent", "passwd", p.user},
			[]string{
				"useradd", "--system", "--gid", p.user, "--home-dir", "/var/lib/osapi/agent",
				"--no-create-home", "--shell", "/usr/sbin/nologin", p.user,
			},
		},
		{
			[]string{"getent", "group", p.admin},
			[]string{"groupadd", "--system", p.admin},
		},
	}
	for _, s := range steps {
		if d.Run(ctx, s.check[0], s.check[1:]...) == nil {
			continue
		}
		if err := d.Run(ctx, s.make[0], s.make[1:]...); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(s.make, " "), err)
		}
	}

	return nil
}
