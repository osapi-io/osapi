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

package rescue

import (
	"time"

	"golang.org/x/sys/unix"
)

// SetAbortTiming sets how often the unit looks for an abort and how long
// Abort waits.
func SetAbortTiming(
	poll time.Duration,
	wait time.Duration,
) {
	abortPoll, abortWait = poll, wait
}

// ResetAbortTiming puts back what SetAbortTiming replaced.
func ResetAbortTiming() {
	abortPoll, abortWait = origAbortPoll, origAbortWait
}

// SetStepHook sets a function that runs before the read of a snapshot opens
// each component, and a test uses it to swap a link in between steps.
func (s *Store) SetStepHook(
	f func(string),
) {
	s.onStep = f
}

// OwnerOK is ownerOK, for a test.
var OwnerOK = ownerOK

// SetOwnerCheck replaces the owner check of the read of a snapshot.
func (s *Store) SetOwnerCheck(
	f func(uid, rootUID uint32) bool,
) {
	s.owner = f
}

// KeepBefore is the copy that the rescue unit of job keeps before the change
// of behavior, as RescueWhenDue makes it before it tells systemd it runs.
func (s *Store) KeepBefore(
	behavior string,
	job string,
) error {
	r, _ := s.rescuer(behavior)
	// A test that keeps the copy with no snapshot gets a change of no file.
	c, _ := s.Get(job)
	c.JobID = job

	return s.keepBefore(r, c)
}

// SetRescueRoot puts the directory of the rescue in dir, for a test on a
// real filesystem.
func (s *Store) SetRescueRoot(
	dir string,
) {
	s.rescueRoot = dir
}

// SetRootCheck replaces the check that root alone can change the path of
// the directory of the rescue, for a test on a real filesystem.
func (s *Store) SetRootCheck(
	f func(dir string) error,
) {
	s.rootCheck = f
}

// SetDial replaces the connection to NetworkManager for testing.
func (s *Store) SetDial(
	fn func() (Checkpoints, func() error, error),
) {
	s.dial = fn
}

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origAbortPoll = abortPoll
	origAbortWait = abortWait
)

// SetFstat replaces the stat of an open descriptor.
func SetFstat(
	f func(fd int, st *unix.Stat_t) error,
) {
	fstat = f
}

// ResetFstat puts the stat of an open descriptor back.
func ResetFstat() {
	fstat = unix.Fstat
}
