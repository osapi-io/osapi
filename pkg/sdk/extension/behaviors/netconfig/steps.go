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

package netconfig

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// ReadInput is the input of the read step: one of osapi's netplan files or
// keyfiles.
type ReadInput struct {
	Path string `json:"path"`
}

// ReadResult is the output of the read step. osapi keeps its netplan files
// and keyfiles 0600 and root's, so the agent reads them through it.
type ReadResult struct {
	// Exists is false when the host has no such file.
	Exists bool `json:"exists"`
	// Content is the file, as osapi wrote it.
	Content []byte `json:"content"`
	// Mode is the permission bits of the file.
	Mode uint32 `json:"mode"`
}

// readPattern is a file of osapi in /etc/netplan, or a keyfile of osapi of
// NetworkManager. The step checks it with own as well.
const readPattern = `/etc/netplan/osapi-[A-Za-z0-9._-]{1,200}\.yaml|` +
	`/etc/NetworkManager/system-connections/osapi-[A-Za-z0-9._-]{1,200}\.nmconnection`

// readStep is the read step of osapi's netplan files and keyfiles.
func readStep() behavior.Option {
	return behavior.Privileged("read", ReadStep).
		Describe("Read a netplan file or a keyfile that osapi wrote").
		Arg("path", readPattern).
		// The files are 0600 and root's.
		Needs("CAP_DAC_READ_SEARCH").
		Read()
}

// ReadStep reads one of osapi's netplan files or keyfiles as root. It refuses a path
// that is not a regular file, such as a link, as the filesystem of the step
// does.
func ReadStep(
	_ context.Context,
	h behavior.Host,
	in ReadInput,
) (ReadResult, error) {
	if err := own(in.Path); err != nil {
		return ReadResult{}, err
	}
	info, err := h.FS.Lstat(in.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return ReadResult{}, nil
	}
	if err != nil {
		return ReadResult{}, err
	}
	if !info.Mode().IsRegular() {
		return ReadResult{}, fmt.Errorf("%s: not a regular file", in.Path)
	}
	content, err := h.FS.ReadFile(in.Path)
	if err != nil {
		return ReadResult{}, err
	}

	return ReadResult{Exists: true, Content: content, Mode: uint32(info.Mode().Perm())}, nil
}

// jobPattern is the ID of a job, a lowercase UUID.
const jobPattern = `[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`

// checkpointStep is the step that destroys the checkpoint of NetworkManager
// of a confirmed change. The rescue unit made it as root, so root destroys
// it, and reads it from the directory of the rescue, not from the agent.
func checkpointStep() behavior.Option {
	return behavior.Privileged(rescue.CheckpointStep, destroyCheckpoint).
		Describe("Destroy the checkpoint of NetworkManager of a confirmed change").
		Arg("job", jobPattern).
		Bus("org.freedesktop.NetworkManager").
		WritesNothing()
}

// destroyCheckpoint destroys the checkpoint of the change of in.Job, as root.
func destroyCheckpoint(
	ctx context.Context,
	h behavior.Host,
	in rescue.CheckpointInput,
) (rescue.CheckpointResult, error) {
	destroyed, err := rescue.New(h.FS, nil).DestroyCheckpoint(ctx, in.Job)

	return rescue.CheckpointResult{Destroyed: destroyed}, err
}

// ReadFile is the content and the mode of path, one of osapi's netplan
// files or keyfiles: through the read step when the host has a root broker, else from
// the filesystem of h. A file that is not there is fs.ErrNotExist.
func ReadFile(
	ctx context.Context,
	h behavior.Host,
	path string,
) ([]byte, fs.FileMode, error) {
	if h.Escalator == nil {
		data, err := h.FS.ReadFile(path)
		if err != nil {
			return nil, 0, err
		}
		info, err := h.FS.Stat(path)
		if err != nil {
			return nil, 0, err
		}

		return data, info.Mode().Perm(), nil
	}
	res, err := behavior.Escalate[ReadResult](
		ctx,
		h,
		Behavior.Name(),
		"read",
		ReadInput{Path: path},
	)
	if err != nil {
		return nil, 0, err
	}
	if !res.Exists {
		return nil, 0, &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
	}

	return res.Content, fs.FileMode(res.Mode), nil
}
