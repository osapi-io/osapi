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

// Package wiring holds the mistakes in how osapi's parts are put together:
// a group registered twice, a section with two owners, deps of the wrong
// type. A registry reports each one here and goes on, and the program
// stops with all of them when it starts, instead of a panic at the first.
package wiring

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
)

var (
	mu     sync.Mutex
	errs   []error
	checks []func() error
)

// Report records err, a mistake in how the code is put together.
func Report(
	err error,
) {
	mu.Lock()
	defer mu.Unlock()
	errs = append(errs, err)
}

// Check adds check, which Take runs: a mistake that only the whole build
// shows, after each package registered its parts, such as a name that a
// part refers to and that no package registers.
func Check(
	check func() error,
) {
	mu.Lock()
	defer mu.Unlock()
	checks = append(checks, check)
}

// Take returns each recorded mistake and each mistake of a check, joined,
// or nil when there is none, and clears the recorded ones.
func Take() error {
	mu.Lock()
	found := errs
	run := checks
	errs = nil
	mu.Unlock()
	for _, check := range run {
		found = append(found, check())
	}

	return errors.Join(found...)
}

// Caller is the package of the function that called the caller of Caller:
// the package that registers a part, such as
// github.com/osapi-io/osapi/internal/behaviors/sysctl. A registry keeps it
// with each name, so the error of a name that two packages register names
// the two.
func Caller() string {
	pc, _, _, _ := runtime.Caller(2)
	// A name is the path of the package, a dot, then the function, such as
	// .../behaviors/sysctl.init or .../endpoint_test.(*Suite).TestX.func1.
	name := runtime.FuncForPC(pc).Name()
	slash := strings.LastIndex(name, "/") + 1
	pkg, _, _ := strings.Cut(name[slash:], ".")

	return name[:slash] + pkg
}

// Duplicate reports kind name, which the package second registers when the
// package first registered it already. The first stays, and the start stops
// with the error.
func Duplicate(
	kind string,
	name string,
	first string,
	second string,
) {
	Report(fmt.Errorf(
		"%s %q is registered by %s and again by %s: rename one of them",
		kind,
		name,
		first,
		second,
	))
}
