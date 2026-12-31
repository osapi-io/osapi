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
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// errNoObjects is a deploy of an object on an agent with no object store.
var errNoObjects = fmt.Errorf("the agent has no object store: %w", behavior.ErrUnsupported)

// linux deploys objects through the object and managedfile behaviors.
// A template reads the agent's facts, from the host, with .Fact "<key>".
type linux struct {
	facts   func() *types.Facts
	objects object.Provider
	files   managedfile.Provider
	h       behavior.Host
}

// newLinux is the provider on each Linux host. It uses the
// providers of the behaviors it requires. It declines a host where
// managedfile has no provider, such as an agent with no file state: each
// method of file goes through managedfile. A host with no object store
// deploys only content that the input carries.
func newLinux(
	h behavior.Host,
) (Provider, error) {
	files := behavior.Require[managedfile.Provider](h, managedfile.Behavior)
	if files == nil {
		return nil, behavior.ErrUnsupported
	}

	return &linux{
		objects: behavior.Require[object.Provider](h, object.Behavior),
		files:   managedfile.Through(files, h, "file"),
		h:       h,
		facts:   h.Facts,
	}, nil
}

// maxTemplate is the longest template, in bytes: the limit of inline
// content, because the check of a template reads it whole.
const maxTemplate = 1 << 20

// ErrTemplateSize is the error of a template that is longer than
// maxTemplate.
var ErrTemplateSize = fmt.Errorf(
	"a template is at most %d bytes: %w",
	maxTemplate,
	behavior.ErrInvalid,
)

// Deploy streams the object, or takes the content of the input, renders it
// when it is a template, and writes it through managedfile, which records
// it. The content goes through a spool of managedfile: a file of more than
// managedfile.MaxContent bytes goes through a staged file and the copy
// step, so no hop holds it in memory. The staged file is removed when the
// write ends.
func (l *linux) Deploy(
	ctx context.Context,
	in UpdateInput,
) (UpdateResult, error) {
	// Content in the input reads no object, so a host with no object store,
	// such as one that osapi install sets up, deploys it.
	var src io.Reader = strings.NewReader(in.Content)
	var objectType types.ContentType
	size := int64(len(in.Content))
	if in.Content == "" {
		if l.objects == nil {
			return UpdateResult{}, errNoObjects
		}
		obj, err := behavior.Call(ctx, object.Behavior, object.Get, l.objects,
			object.GetInput{Name: in.ObjectName, Stream: true})
		if err != nil {
			return UpdateResult{}, err
		}
		// A close of an object that was only read has nothing to tell.
		defer func() { _ = obj.Close() }()
		src, size, objectType = obj, obj.Size, obj.ContentType
	}
	contentType := cmp.Or(in.ContentType, objectType, types.ContentRaw)

	spool := managedfile.NewSpool(l.h.FS, size, l.h.Time)
	// A staged file that stays is stale, and the next stage removes it.
	defer func() { _ = spool.Remove(ctx) }()
	objectSHA, err := l.fill(spool, src, contentType, in.Vars)
	if err = errors.Join(err, spool.Close()); err != nil {
		return UpdateResult{}, err
	}
	if in.Content != "" {
		objectSHA = ""
	}

	up := managedfile.UpdateInput{
		Path:         in.Path,
		Content:      spool.Content(),
		Mode:         in.Mode,
		Owner:        in.Owner,
		Group:        in.Group,
		Object:       in.ObjectName,
		ContentType:  contentType,
		ObjectSHA256: objectSHA,
	}
	if spool.Staged() != "" {
		up.Staged, up.Size, up.SHA256 = spool.Staged(), spool.Size(), spool.SHA256()
	}
	result, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, l.files, up)
	if err != nil {
		return UpdateResult{}, err
	}

	return UpdateResult{
		Path:    in.Path,
		SHA256:  spool.SHA256(),
		Changed: result.Changed,
	}, nil
}

// fill writes the content of src to spool: as it is, or rendered with vars
// when it is a template, which is at most maxTemplate bytes. It returns the SHA-256
// of src, the checksum of the object that the record keeps.
func (l *linux) fill(
	spool *managedfile.Spool,
	src io.Reader,
	contentType types.ContentType,
	vars map[string]string,
) (string, error) {
	if contentType != types.ContentTemplate {
		if _, err := io.Copy(spool, src); err != nil {
			return "", fmt.Errorf("read the content: %w", err)
		}

		return spool.SHA256(), nil
	}
	text, err := io.ReadAll(io.LimitReader(src, maxTemplate+1))
	if err != nil {
		return "", fmt.Errorf("read the template: %w", err)
	}
	if len(text) > maxTemplate {
		return "", ErrTemplateSize
	}
	if err := behavior.RenderTo(spool, string(text), behavior.TemplateData{
		Facts:    l.factsNow(),
		Vars:     vars,
		Hostname: l.h.Name(),
	}); err != nil {
		return "", err
	}

	return managedfile.Checksum(text), nil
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
func (l *linux) factsNow() *types.Facts {
	if l.facts == nil {
		return nil
	}

	return l.facts()
}
