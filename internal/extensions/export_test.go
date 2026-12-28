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

package extensions

import (
	"runtime/debug"
	"time"
)

// SetBuildInfo replaces the build information of the binary.
func SetBuildInfo(
	info *debug.BuildInfo,
) {
	readBuildInfo = func() (*debug.BuildInfo, bool) { return info, info != nil }
}

// ResetBuildInfo puts debug.ReadBuildInfo back.
func ResetBuildInfo() {
	readBuildInfo = debug.ReadBuildInfo
}

// SetSumDB replaces the URL of the checksum database, and empties the
// cache.
func SetSumDB(
	url string,
) {
	sumDB = url
	cache = map[string]cached{}
}

// ResetSumDB puts the URL of the public log back, and empties the cache.
func ResetSumDB() {
	SetSumDB("https://sum.golang.org")
}

// SetNow replaces the clock of the cache.
func SetNow(
	t time.Time,
) {
	now = func() time.Time { return t }
}

// ResetNow puts time.Now back.
func ResetNow() {
	now = time.Now
}
