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

package file

import (
	"context"
	"errors"
	"fmt"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	"github.com/osapi-io/osapi/internal/behaviors/object"
	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// errNoObjects is a deploy of an object on an agent with no object store.
var errNoObjects = fmt.Errorf("the agent has no object store: %w", behavior.ErrUnsupported)

// linux deploys objects through the object and managedfile building blocks.
// A template reads the agent's facts, from the host, with .Fact "<key>".
type linux struct {
	facts   func() *facts.Registration
	objects object.Provider
	files   managedfile.Provider
	h       host.Host
}

// newLinux is the provider on each Linux host. It uses the
// providers of the behaviors it requires. It declines a host where
// managedfile has no provider, such as an agent with no file state: each
// method of file goes through managedfile. A host with no object store
// deploys only content that the input carries.
func newLinux(
	h host.Host,
) (Provider, error) {
	files := host.Require[managedfile.Provider](h, managedfile.Behavior)
	if files == nil {
		return nil, behavior.ErrUnsupported
	}

	return &linux{
		objects: host.Require[object.Provider](h, object.Behavior),
		files:   managedfile.Through(files, h, "file"),
		h:       h,
		facts:   h.Facts,
	}, nil
}

// Deploy reads the object, or takes the content of the input, renders it
// when it is a template, and writes it through managedfile, which records it.
func (l *linux) Deploy(
	ctx context.Context,
	in UpdateInput,
) (UpdateResult, error) {
	// Content in the input reads no object, so a host with no object store,
	// such as one that osapi install sets up, deploys it.
	obj := object.Object{Content: in.Content}
	if in.Content == "" {
		if l.objects == nil {
			return UpdateResult{}, errNoObjects
		}
		var err error
		obj, err = behavior.Call(ctx, object.Behavior, object.Get, l.objects,
			object.GetInput{Name: in.ObjectName})
		if err != nil {
			return UpdateResult{}, err
		}
	}

	var err error
	contentType := in.ContentType
	if contentType == "" {
		contentType = obj.ContentType
	}
	if contentType == "" {
		contentType = types.ContentRaw
	}
	content := obj.Content
	if contentType == types.ContentTemplate {
		content, err = behavior.Render(content, behavior.TemplateData{
			Facts:    l.factsNow(),
			Vars:     in.Vars,
			Hostname: l.h.Name(),
		})
		if err != nil {
			return UpdateResult{}, err
		}
	}

	result, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, l.files,
		managedfile.UpdateInput{
			Path:         in.Path,
			Content:      content,
			Mode:         in.Mode,
			Owner:        in.Owner,
			Group:        in.Group,
			Object:       in.ObjectName,
			ContentType:  contentType,
			ObjectSHA256: obj.SHA256,
		})
	if err != nil {
		return UpdateResult{}, err
	}

	return UpdateResult{
		Path:    in.Path,
		SHA256:  managedfile.Checksum([]byte(content)),
		Changed: result.Changed,
	}, nil
}

// Undeploy removes the file through managedfile, which keeps its record.
func (l *linux) Undeploy(
	ctx context.Context,
	path string,
) (bool, error) {
	result, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Delete, l.files,
		managedfile.DeleteInput{Path: path})
	if err != nil {
		return false, err
	}

	return result.Changed, nil
}

// Status compares the file on the host with the record that managedfile
// keeps of what osapi wrote. It reads the file only at a path that osapi
// deployed: the sum step reads as root, and file get is a read that an
// operator can call, so the hash of a file that osapi did not deploy, such
// as /etc/shadow, never leaves the host. Nor does whether a path that osapi
// did not deploy is a directory. Of such a path, it reports only whether
// anything is at it, as the agent sees it: unmanaged or missing. A deployed
// path goes straight to the sum step, with the SHA-256 of the record, so a
// file that only root can reach is read. Of a path of behavior.RootOnlyReads,
// such as one in /etc/ssl/private, the step gives only whether the file
// matches the record, so a drifted file there has no SHA-256 in the status.
// A deployed path that is now a directory is refused: osapi deploys files. A file whose content, mode,
// owner or group is not what osapi gave it drifted, as the next update would
// change it.
func (l *linux) Status(
	ctx context.Context,
	path string,
) (Status, error) {
	st, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Status, l.files,
		managedfile.GetInput{Path: path})
	switch {
	case err != nil:
		return Status{}, err
	case !st.Deployed && st.State == managedfile.StateMissing:
		return Status{Path: path, State: Missing}, nil
	case !st.Deployed:
		return Status{Path: path, State: Unmanaged}, nil
	}
	record := st.Record

	now, err := l.read(ctx, path, record.SHA256)
	if err != nil {
		return Status{}, fmt.Errorf("read %s: %w", path, err)
	}
	switch {
	case now.Dir:
		// Only the host knows that the path is a directory now.
		return Status{}, fmt.Errorf("%s: a directory, not a file: %w", path, behavior.ErrInvalid)
	case record.PendingJob != "":
		// A change that waits for the controller's confirm is not a drift:
		// the file holds the pending version, or is gone for a removal.
		return Status{Path: path, State: Pending, SHA256: now.SHA256}, nil
	case !now.Exists:
		return Status{Path: path, State: Missing}, nil
	case !now.Matches:
		return Status{Path: path, State: Drifted, SHA256: now.SHA256}, nil
	}
	owned, err := l.owned(ctx, record, now)
	if err != nil {
		return Status{}, fmt.Errorf("read the owner of %s: %w", path, err)
	}
	// The content matches, so its SHA-256 is the one of the record.
	if !owned || (record.Mode != "" && now.Mode != record.Mode) {
		return Status{Path: path, State: Drifted, SHA256: record.SHA256}, nil
	}

	return Status{Path: path, State: InSync, SHA256: record.SHA256}, nil
}

// owned reports whether now has the owner and the group of record. An empty
// owner or group in the record is one that the write kept, which each file
// has. The names resolve as the write step resolves them. An owner or a
// group that the host no longer has is not the owner of the file.
func (l *linux) owned(
	ctx context.Context,
	record managedfile.Record,
	now SumResult,
) (bool, error) {
	if record.Owner == "" && record.Group == "" {
		return true, nil
	}
	uid, gid, err := managedfile.IDs(ctx, l.h, record.Owner, record.Group)
	if errors.Is(err, managedfile.ErrNoAccount) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	return (uid < 0 || uid == now.UID) && (gid < 0 || gid == now.GID), nil
}

// factsNow are the agent's facts now, or none when the host gives none.
func (l *linux) factsNow() *facts.Registration {
	if l.facts == nil {
		return nil
	}

	return l.facts()
}
