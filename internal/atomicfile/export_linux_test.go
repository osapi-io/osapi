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

package atomicfile

// SetLabelAttr sets the attribute that holds the label, so a test can use
// an attribute of the user namespace, which needs no SELinux.
func SetLabelAttr(
	name string,
) func() {
	old := labelAttr
	labelAttr = name

	return func() { labelAttr = old }
}

// SetXattr replaces the calls that read and write an extended attribute,
// so a test can make them fail.
func SetXattr(
	get func(int, string, []byte) (int, error),
	set func(int, string, []byte, int) error,
) func() {
	oldGet, oldSet := fgetxattr, fsetxattr
	if get != nil {
		fgetxattr = get
	}
	if set != nil {
		fsetxattr = set
	}

	return func() { fgetxattr, fsetxattr = oldGet, oldSet }
}
