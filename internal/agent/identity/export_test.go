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

package identity

import (
	"runtime"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/job"
)

// SetGetAgentHostnameFn overrides the getAgentHostnameFn function for
// testing.
func SetGetAgentHostnameFn(
	fn func(string) (string, error),
) {
	getAgentHostnameFn = fn
}

// ResetGetAgentHostnameFn restores the default getAgentHostnameFn function.
func ResetGetAgentHostnameFn() {
	getAgentHostnameFn = job.GetAgentHostname
}

// SetGetMachineIDFn overrides the getMachineIDFn function for testing.
func SetGetMachineIDFn(
	fn func(avfs.VFS) (string, error),
) {
	getMachineIDFn = fn
}

// ResetGetMachineIDFn restores the default getMachineIDFn function.
func ResetGetMachineIDFn() {
	getMachineIDFn = defaultGetMachineID
}

// ExportDefaultGetMachineID exposes defaultGetMachineID for testing.
func ExportDefaultGetMachineID(
	fs avfs.VFS,
) (string, error) {
	return defaultGetMachineID(fs)
}

// SetOSPlatform overrides the osPlatform variable for testing.
func SetOSPlatform(
	platform string,
) {
	osPlatform = platform
}

// ResetOSPlatform restores the osPlatform variable to its default.
func ResetOSPlatform() {
	osPlatform = runtime.GOOS
}
