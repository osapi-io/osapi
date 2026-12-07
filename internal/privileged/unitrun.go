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
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// UnitRun is the Runner of the broker on Linux. It runs the systemd-run
// command line of UnitArgv with run, and connects the streams of the
// transient unit to files in dir, the runtime directory of the broker:
// the unit reads its standard input from one, and writes its standard
// output and its standard error to two more. systemd opens each file
// itself.
//
// The broker does not pass its own streams with systemd-run --pipe.
// systemd 257, as on openSUSE, closes the connection when a service passes
// it a pipe, and SELinux on Fedora keeps systemd from using a descriptor
// of the broker. systemd-run then fails with "Connection reset by peer".
// The standard input is a file, not StandardInputData, because each user
// of the host can read the properties of a unit, and the input can hold a
// secret.
//
// The files are in /run, which is memory. While the unit runs, UnitRun
// checks the size of its output files on each tick of watchTicks, and
// stops the unit with stop when they hold more than MaxOutput bytes
// together. Then the output is Truncated. A stop that fails is the error
// of the run. A unit that ended is not stopped: run marks the end under
// the lock that the stop holds, so a tick after the end does not stop a
// unit that systemd removed, which would fail.
// UnitRun does not set LimitFSIZE=, which would limit each file that the
// program writes, such as a package of apt.
func UnitRun(
	dir string,
	run Runner,
	stop func(unit string) error,
) Runner {
	return func(
		ctx context.Context,
		argv []string,
		stdin string,
	) (Output, error) {
		unit := ""
		for _, a := range argv {
			if name, ok := strings.CutPrefix(a, "--unit="); ok {
				unit = name
			}
		}
		end := slices.Index(argv, "--")
		if unit == "" || end < 0 || dir == "" {
			return Output{}, errors.New("the broker runs only a transient unit, " +
				"in its runtime directory")
		}
		base := filepath.Join(dir, strings.TrimSuffix(unit, ".service"))
		in, out, errOut := base+".in", base+".out", base+".err"
		defer func() {
			for _, p := range []string{in, out, errOut} {
				_ = hostFS.Remove(p)
			}
		}()
		if err := hostFS.WriteFile(in, []byte(stdin), 0o600); err != nil {
			return Output{}, fmt.Errorf("the standard input of %s: %w", unit, err)
		}
		withFiles := slices.Concat(argv[:end], []string{
			"--property=StandardInput=file:" + in,
			"--property=StandardOutput=truncate:" + out,
			"--property=StandardError=truncate:" + errOut,
		}, argv[end:])
		done, watched := make(chan struct{}), make(chan struct{})
		var over atomic.Bool
		var stopErr error
		// ended is true when run returned. mu guards it, and the stop
		// holds mu, so the end waits for a stop that started.
		var mu sync.Mutex
		ended := false
		ticks, stopTicks := watchTicks()
		go func() {
			defer close(watched)
			defer stopTicks()
			for {
				select {
				case <-done:
					return
				case <-ticks:
					if fileSize(out)+fileSize(errOut) <= MaxOutput {
						continue
					}
					mu.Lock()
					defer mu.Unlock()
					if ended {
						return
					}
					over.Store(true)
					stopErr = stop(unit)

					return
				}
			}
		}()
		res, err := run(ctx, withFiles, "")
		mu.Lock()
		ended = true
		mu.Unlock()
		afterRun()
		close(done)
		<-watched
		if stopErr != nil {
			return res, fmt.Errorf("the output of %s passed %d bytes, and the broker "+
				"could not stop it: %w", unit, MaxOutput, stopErr)
		}
		if err != nil {
			return res, err
		}
		room := &budget{left: MaxOutput, over: over.Load()}
		stdout, outErr := readLimited(out, room)
		if errors.Is(outErr, fs.ErrNotExist) {
			// The unit did not start: systemd-run says why.
			return res, nil
		}
		stderr, errErr := readLimited(errOut, room)
		if err := errors.Join(outErr, ignoreMissing(errErr)); err != nil {
			return res, err
		}
		res.Stdout, res.Stderr = stdout, stderr+res.Stderr
		res.Truncated = res.Truncated || room.over

		return res, nil
	}
}

// watchTicks gives the ticks on which UnitRun checks the size of the
// output of a unit, every 100 ms, and the function that stops them. A
// test gives its own ticks.
var watchTicks = func() (<-chan time.Time, func()) {
	t := time.NewTicker(100 * time.Millisecond)

	return t.C, t.Stop
}

// afterRun runs when run returned and UnitRun marked the end, before it
// stops the watch. A test sends a tick there.
var afterRun = func() {}

// fileSize is the size of the file at path, or 0 when it is not there.
func fileSize(
	path string,
) int64 {
	info, err := hostFS.Stat(path)
	if err != nil {
		return 0
	}

	return info.Size()
}

// readLimited is what the file at path holds, as much as room has.
func readLimited(
	path string,
	room *budget,
) (string, error) {
	f, err := hostFS.Open(path)
	if err != nil {
		return "", err
	}
	l := &limited{room: room}
	_, err = io.Copy(l, io.LimitReader(f, MaxOutput+1))

	return l.String(), errors.Join(err, f.Close())
}

// ignoreMissing is err, or nil when the file was not there.
func ignoreMissing(
	err error,
) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	return err
}
