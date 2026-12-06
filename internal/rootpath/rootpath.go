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
// root, on each platform. The root broker runs the program by this path,
// never by a name that a PATH resolves.
package rootpath

import "github.com/osapi-io/gohai/pkg/gohai/family"

// linux is the key of the path that each Linux family has, unless the
// family has its own.
const linux = "linux"

// paths are the absolute paths of each program: by family, with linux for
// each Linux family that has no entry of its own.
var paths = map[string]map[string]string{
	"chronyc":                {linux: "/usr/bin/chronyc"},
	"chown":                  {linux: "/usr/bin/chown", family.Darwin: "/usr/sbin/chown"},
	"chpasswd":               {linux: "/usr/sbin/chpasswd"},
	"docker":                 {linux: "/usr/bin/docker", family.Darwin: "/usr/local/bin/docker"},
	"gpasswd":                {linux: "/usr/bin/gpasswd"},
	"groupadd":               {linux: "/usr/sbin/groupadd"},
	"groupdel":               {linux: "/usr/sbin/groupdel"},
	"hostnamectl":            {linux: "/usr/bin/hostnamectl"},
	"ip":                     {linux: "/usr/sbin/ip"},
	"apt-get":                {linux: "/usr/bin/apt-get"},
	"kill":                   {linux: "/usr/bin/kill", family.Darwin: "/bin/kill"},
	"launchctl":              {family.Darwin: "/bin/launchctl"},
	"netplan":                {linux: "/usr/sbin/netplan"},
	"ping":                   {linux: "/usr/bin/ping"},
	"shutdown":               {linux: "/usr/sbin/shutdown", family.Darwin: "/sbin/shutdown"},
	"sysctl":                 {linux: "/usr/sbin/sysctl", family.Darwin: "/usr/sbin/sysctl"},
	"systemctl":              {linux: "/usr/bin/systemctl"},
	"timedatectl":            {linux: "/usr/bin/timedatectl"},
	"update-ca-certificates": {linux: "/usr/sbin/update-ca-certificates"},
	"update-ca-trust":        {linux: "/usr/bin/update-ca-trust"},
	"useradd":                {linux: "/usr/sbin/useradd"},
	"userdel":                {linux: "/usr/sbin/userdel"},
	"usermod":                {linux: "/usr/sbin/usermod"},
}

// Path is the absolute path of program on a host of the platform fam, a
// gohai family such as debian or darwin. It is false when osapi does not
// know the program on that platform.
func Path(
	fam string,
	program string,
) (string, bool) {
	byFamily, ok := paths[program]
	if !ok {
		return "", false
	}
	if p, ok := byFamily[fam]; ok {
		return p, true
	}
	if fam == family.Darwin {
		return "", false
	}
	p, ok := byFamily[linux]

	return p, ok
}

// Known reports whether osapi knows the path of program on some platform.
func Known(
	program string,
) bool {
	_, ok := paths[program]

	return ok
}
