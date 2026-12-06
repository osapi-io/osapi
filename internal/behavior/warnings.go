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
	"errors"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/collector"
)

// Warnings are the parts of err, a read that gohai made in part: each
// error that errors.Join joined, as text, or none for a nil err. A read
// that has a fact and an error returns the fact with these, in a field
// warnings, and fails only when it has no fact.
func Warnings(
	err error,
) []string {
	if err == nil {
		return nil
	}
	var out []string
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		for _, e := range j.Unwrap() {
			out = append(out, Warnings(e)...)
		}

		return out
	}
	for _, line := range strings.Split(err.Error(), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}

	return out
}

// partial is the error of a read in part: the provider has its fact, and
// err is what failed.
type partial struct {
	err error
}

// Error is the text of what failed.
func (p partial) Error() string {
	return p.err.Error()
}

// Unwrap is what failed.
func (p partial) Unwrap() error {
	return p.err
}

// Partial marks err as the error of a read in part: a provider returns
// its fact with it, and the method returns the fact with Split's
// warnings. A nil err is nil.
func Partial(
	err error,
) error {
	if err == nil {
		return nil
	}

	return partial{err: err}
}

// Split is the warnings of a read in part, and nil, when err is one that
// Partial marked; else no warnings and err.
func Split(
	err error,
) ([]string, error) {
	var p partial
	if errors.As(err, &p) {
		return Warnings(p.err), nil
	}

	return nil, err
}

// PrivilegeWarning is the warning of a read that ran a gohai collector as
// a user that is not root, as the agent does: what such a run lacks, from
// the Privilege that the collector declares. A collector that reads
// nothing that only root can read gives none.
func PrivilegeWarning(
	p collector.Privilege,
) []string {
	if p.None || p.Without == "" {
		return nil
	}

	return []string{"the agent does not run as root, so " + p.Without}
}
