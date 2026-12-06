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
	"runtime"
	"time"

	"golang.org/x/sys/unix"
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

// SystemLink is a system link of the table of the walk.
type SystemLink = systemLink

// NewSystemLink is a system link at link, whose target is target.
func NewSystemLink(
	link string,
	target string,
) SystemLink {
	return systemLink{link: link, target: target}
}

// LinksFor is linksFor.
var LinksFor = linksFor

// LstatLink is the lstatLink of the host.
var LstatLink = lstatLink

// MaxRead is the most bytes of a file that a step reads.
const MaxRead = maxRead

// SetSystemLinks sets the system links of the walk and the lstat that
// checks them. ResetSystemLinks puts them back.
func SetSystemLinks(
	links []SystemLink,
	lstat func(string) (uint32, string, error),
) {
	systemLinks, lstatLink = links, lstat
}

// ResetSystemLinks puts back the system links of the host and its lstat.
func ResetSystemLinks() {
	systemLinks, lstatLink = linksFor(runtime.GOOS), LstatLink
}

// SetSysErrs makes the system calls that a real path cannot make fail: the
// open of /, fstat, readlinkat and ftruncate, each with its error when it
// is not nil. ResetSysErrs puts them back.
func SetSysErrs(
	root error,
	stat error,
	readlink error,
	truncate error,
) {
	if root != nil {
		openRoot = func() (int, error) { return -1, root }
	}
	if stat != nil {
		fstat = func(int, *unix.Stat_t) error { return stat }
	}
	if readlink != nil {
		readlinkat = func(int, string, []byte) (int, error) { return 0, readlink }
	}
	if truncate != nil {
		ftruncateFd = func(int, int64) error { return truncate }
	}
}

// The system calls of the host, which ResetSysErrs puts back.
var defaultOpenRoot, defaultFstat, defaultReadlinkat, defaultFtruncate = openRoot, fstat,
	readlinkat, ftruncateFd

// ResetSysErrs puts back the system calls of the host.
func ResetSysErrs() {
	openRoot, fstat, readlinkat, ftruncateFd = defaultOpenRoot, defaultFstat,
		defaultReadlinkat, defaultFtruncate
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

// SetSELinux points the check of SELinux at the file enforce and reads
// labels with get, and gives what puts them back.
func SetSELinux(
	enforce string,
	get func(path string, attr string, dest []byte) (int, error),
) func() {
	oldEnforce, oldGet := selinuxEnforce, getxattr
	selinuxEnforce, getxattr = enforce, get

	return func() { selinuxEnforce, getxattr = oldEnforce, oldGet }
}
