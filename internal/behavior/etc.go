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

package behavior

import (
	"path"
	"slices"
	"strings"
)

// etcBase are the files of /etc that each program of a call reads: the
// users and the groups by name, the libraries, the time zone, the names of
// hosts, and the certificates of the CAs. None holds a secret.
var etcBase = []string{
	"/etc/alternatives",
	"/etc/ca-certificates",
	"/etc/crypto-policies",
	"/etc/default/locale",
	"/etc/gai.conf",
	"/etc/group",
	"/etc/host.conf",
	"/etc/hostname",
	"/etc/hosts",
	"/etc/ld.so.cache",
	"/etc/ld.so.conf",
	"/etc/ld.so.conf.d",
	"/etc/locale.conf",
	"/etc/localtime",
	"/etc/login.defs",
	"/etc/machine-id",
	"/etc/nsswitch.conf",
	"/etc/os-release",
	"/etc/passwd",
	"/etc/pki/ca-trust",
	"/etc/pki/tls/certs",
	"/etc/pki/trust",
	"/etc/protocols",
	"/etc/resolv.conf",
	"/etc/selinux",
	"/etc/services",
	"/etc/ssl/certs",
	"/etc/ssl/openssl.cnf",
	"/etc/timezone",
}

// programEtc are the config files in /etc that a program of a call reads,
// by the name of the program. None holds a secret.
var programEtc = map[string][]string{
	"ip":      {"/etc/iproute2"},
	"netplan": {"/etc/netplan", "/etc/systemd/network", "/etc/udev"},
}

// EtcBinds are the paths of /etc that the unit of the call c holds: ro, the
// files that its program reads and the paths that c declares with Reads,
// and rw, the directories of the paths that c declares with Writes. Open is
// true when c opens each file of /etc, as a call that reads /etc or writes
// a file in /etc itself does: the unit then binds nothing.
func EtcBinds(
	c *RootCall,
) (ro []string, rw []string, open bool) {
	if opensEtc(c) {
		return nil, nil, true
	}
	reads := slices.Clone(etcBase)
	reads = append(reads, programEtc[path.Base(c.Program)]...)
	for _, p := range c.ReadPaths {
		reads = append(reads, bindPath(p))
	}
	writes := make([]string, 0, len(c.WritePaths))
	for _, p := range c.WritePaths {
		writes = append(writes, writeDir(p))
	}

	return underEtc(reads), underEtc(writes), false
}

// EtcPaths are the paths of /etc that the unit of a call that is not
// RootEquivalent binds, for each call of behaviors on each of platforms,
// once each, sorted: the paths that the SELinux policy of osapi lets
// systemd mount.
func EtcPaths(
	behaviors []*Behavior,
	platforms ...PlatformName,
) []string {
	var out []string
	for _, b := range behaviors {
		for _, p := range platforms {
			for _, c := range b.RootCallsOn(p) {
				if c.RootEq {
					continue
				}
				ro, rw, _ := EtcBinds(c)
				for _, e := range append(ro, rw...) {
					if !slices.Contains(out, e) {
						out = append(out, e)
					}
				}
			}
		}
	}
	slices.Sort(out)

	return out
}

// opensEtc is whether c opens each file of /etc: it reads /etc or each
// path, or it writes a file in /etc itself, such as /etc/passwd, which a
// program writes by a rename in /etc.
func opensEtc(
	c *RootCall,
) bool {
	for _, d := range c.ReadPaths {
		//nolint:errcheck // a pattern that does not parse opens nothing: the unit keeps the allowlist of /etc
		if ok, _ := path.Match(d, "/etc"); ok || d == "*" {
			return true
		}
	}
	for _, d := range c.WritePaths {
		if w := writeDir(d); w == "/etc" || w == "/" {
			return true
		}
	}

	return false
}

// bindPath is the path that the unit binds for the declared path p: p, or
// the directory before its first glob character.
func bindPath(
	p string,
) string {
	if strings.ContainsAny(p, `*?[\`) {
		return writeDir(p)
	}

	return p
}

// underEtc are the paths of ps under /etc, each once, sorted.
func underEtc(
	ps []string,
) []string {
	var out []string
	for _, p := range ps {
		if strings.HasPrefix(p, "/etc/") && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)

	return out
}
