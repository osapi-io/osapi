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

// Package rootpath is the absolute path of each program that osapi runs as
// root. The root broker runs the program by this path, never by a name that
// a PATH resolves.
package rootpath

// paths are the absolute paths of each program.
var paths = map[string]string{
	"chronyc":                "/usr/bin/chronyc",
	"chown":                  "/usr/bin/chown",
	"chpasswd":               "/usr/sbin/chpasswd",
	"dnf":                    "/usr/bin/dnf",
	"docker":                 "/usr/bin/docker",
	"gpasswd":                "/usr/bin/gpasswd",
	"groupadd":               "/usr/sbin/groupadd",
	"groupdel":               "/usr/sbin/groupdel",
	"hostnamectl":            "/usr/bin/hostnamectl",
	"ip":                     "/usr/sbin/ip",
	"apt-get":                "/usr/bin/apt-get",
	"kill":                   "/usr/bin/kill",
	"netplan":                "/usr/sbin/netplan",
	"nmcli":                  "/usr/bin/nmcli",
	"shutdown":               "/usr/sbin/shutdown",
	"sysctl":                 "/usr/sbin/sysctl",
	"systemctl":              "/usr/bin/systemctl",
	"timedatectl":            "/usr/bin/timedatectl",
	"update-ca-certificates": "/usr/sbin/update-ca-certificates",
	"update-ca-trust":        "/usr/bin/update-ca-trust",
	"useradd":                "/usr/sbin/useradd",
	"userdel":                "/usr/sbin/userdel",
	"usermod":                "/usr/sbin/usermod",
	"zypper":                 "/usr/bin/zypper",
}

// Path is the absolute path of program. It is false when osapi does not
// know the program.
func Path(
	program string,
) (string, bool) {
	p, ok := paths[program]

	return p, ok
}

// Known reports whether osapi knows the path of program on some platform.
func Known(
	program string,
) bool {
	_, ok := paths[program]

	return ok
}
