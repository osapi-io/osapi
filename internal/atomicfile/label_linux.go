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

import (
	"bytes"
	"errors"
	"os"

	"github.com/avfs/avfs"
	"golang.org/x/sys/unix"
)

// labelAttr is the extended attribute of the SELinux label of a file.
var labelAttr = "security.selinux"

// The calls that read and write an extended attribute of a descriptor.
var (
	fgetxattr = unix.Fgetxattr
	fsetxattr = unix.Fsetxattr
)

// labelOf is the SELinux label of f, or nil when f has none, when the
// filesystem has no labels, or when f is not a file of the host, such as a
// file of a memory filesystem.
func labelOf(
	f avfs.File,
) ([]byte, error) {
	of, ok := f.(*os.File)
	if !ok {
		return nil, nil
	}
	fd := int(of.Fd())
	size, err := fgetxattr(fd, labelAttr, nil)
	if errors.Is(err, unix.ENODATA) || errors.Is(err, unix.ENOTSUP) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	label := make([]byte, size)
	size, err = fgetxattr(fd, labelAttr, label)
	if err != nil {
		return nil, err
	}

	return label[:size], nil
}

// setLabel gives f the SELinux label, when there is one, f is a file of
// the host, and f has another. A new file has the default label of its
// directory, which is most often the label of the old file: then setLabel
// changes nothing, and SELinux checks no relabel.
func setLabel(
	f avfs.File,
	label []byte,
) error {
	of, ok := f.(*os.File)
	if !ok || label == nil {
		return nil
	}
	if have, err := labelOf(f); err == nil && bytes.Equal(have, label) {
		return nil
	}
	if err := fsetxattr(int(of.Fd()), labelAttr, label, 0); err != nil {
		return &os.PathError{Op: "set label", Path: of.Name(), Err: err}
	}

	return nil
}
