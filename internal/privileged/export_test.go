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

package privileged

import (
	"io"
	"io/fs"
	"time"

	"github.com/avfs/avfs"
	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/agent/identity"
)

// SetJournal sets the socket of the journal, the opener of the system log
// and the writer of the last resort, and returns a function that puts them
// back.
func SetJournal(
	socket string,
	open func() (io.WriteCloser, error),
	w io.Writer,
) func() {
	oldSocket, oldOpen, oldW := journalSocket, newSyslog, stderr
	journalSocket, newSyslog, stderr = socket, open, w

	return func() { journalSocket, newSyslog, stderr = oldSocket, oldOpen, oldW }
}

// SetGetIdentityFn sets the read of the identity of this host that
// LocalHost does.
func SetGetIdentityFn(
	fn func(avfs.VFS, string) (*identity.Identity, error),
) {
	getIdentity = fn
}

// ResetGetIdentityFn puts back the read of the identity of this host.
func ResetGetIdentityFn() {
	getIdentity = identity.GetIdentity
}

// DefaultSyslog is the opener of the system log that Record uses by
// default.
var DefaultSyslog = newSyslog

// SetStat sets the stat of ReadEnabled, and returns a function that puts
// it back.
func SetStat(
	fn func(string) (fs.FileInfo, error),
) func() {
	old := stat
	stat = fn

	return func() { stat = old }
}

// MaxRead is the most bytes of a file that a step reads.
const MaxRead = maxRead

// SetSysErrs makes the system calls that a real path cannot make fail: the
// open of /, fstat and ftruncate, each with its error when it
// is not nil. ResetSysErrs puts them back.
func SetSysErrs(
	root error,
	stat error,
	truncate error,
) {
	if root != nil {
		openRoot = func() (int, error) { return -1, root }
	}
	if stat != nil {
		fstat = func(int, *unix.Stat_t) error { return stat }
	}
	if truncate != nil {
		ftruncateFd = func(int, int64) error { return truncate }
	}
}

// The system calls of the host, which ResetSysErrs puts back.
var defaultOpenRoot, defaultFstat, defaultFtruncate = openRoot, fstat, ftruncateFd

// ResetSysErrs puts back the system calls of the host.
func ResetSysErrs() {
	openRoot, fstat, ftruncateFd = defaultOpenRoot, defaultFstat, defaultFtruncate
}

// NlinkOf is nlinkOf.
var NlinkOf = nlinkOf

// WatchTicks and AfterRun are the ticks and the hook of UnitRun outside a
// test.
var WatchTicks, AfterRun = watchTicks, afterRun

// SetWatch gives UnitRun the ticks of its watch, and runs after when run
// returned and UnitRun marked the end. It returns a function that puts
// both back.
func SetWatch(
	ticks <-chan time.Time,
	after func(),
) func() {
	oldTicks, oldAfter := watchTicks, afterRun
	watchTicks = func() (<-chan time.Time, func()) { return ticks, func() {} }
	afterRun = after

	return func() { watchTicks, afterRun = oldTicks, oldAfter }
}

// SetSELinux points the check of SELinux at the host host and reads
// labels with get, and gives what puts them back.
func SetSELinux(
	host avfs.VFS,
	get func(path string, attr string, dest []byte) (int, error),
) func() {
	oldHost, oldGet := hostFS, getxattr
	hostFS, getxattr = host, get

	return func() { hostFS, getxattr = oldHost, oldGet }
}

// BrokerSpans is brokerSpans, for the tests of its times.
var BrokerSpans = brokerSpans

func SetPollTicksFn(
	fn func() (<-chan time.Time, func()),
) {
	pollTicks = fn
}

var defaultPollTicks = pollTicks

func ResetPollTicksFn() {
	pollTicks = defaultPollTicks
}

func SetSystemdSocket(
	path string,
) {
	SystemdSocket = path
}

var defaultSystemdSocket = SystemdSocket

func ResetSystemdSocket() {
	SystemdSocket = defaultSystemdSocket
}

func ExecStart(
	argv ...string,
) []execCommand {
	return []execCommand{{Path: argv[0], Argv: argv}}
}

func Families(
	allow bool,
	names ...string,
) families {
	if names == nil {
		names = []string{}
	}

	return families{Allow: allow, Families: names}
}

func Tmpfs(
	pairs ...string,
) []tmpfsMount {
	var out []tmpfsMount
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, tmpfsMount{Path: pairs[i], Options: pairs[i+1]})
	}

	return out
}

func Bind(
	src string,
	dst string,
	ignore bool,
	flags uint64,
) pathMount {
	return pathMount{Source: src, Destination: dst, IgnoreMissing: ignore, Flags: flags}
}

func Binds(
	m ...pathMount,
) []pathMount {
	return m
}

type BusProperty = busProperty

func NewBusProperty(
	name string,
	value any,
) busProperty {
	return busProperty{Name: name, Value: dbus.MakeVariant(value)}
}
