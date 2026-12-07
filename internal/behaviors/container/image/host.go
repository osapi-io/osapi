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

package image

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	gohaidocker "github.com/osapi-io/gohai/pkg/gohai/collectors/docker"
	"github.com/osapi-io/gohai/pkg/gohai/source"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// cli reads the images through gohai's docker collector, and changes them
// with the docker CLI, the same on each platform.
type cli struct {
	h   host.Host
	src source.Sources
}

// newCLI is the provider on each platform.
func newCLI(
	h host.Host,
) (Provider, error) {
	return &cli{h: h, src: h.Sources()}, nil
}

// List reads the images. The agent is in no group that reaches docker's
// socket, so it reads them as root through the read step images. A host
// with no escalator, such as osapi agent start as a person's user, reads them
// through gohai itself. A host whose docker does not answer is skipped.
func (c *cli) List(
	ctx context.Context,
) ([]Entry, error) {
	var list []Entry
	if c.h.Escalator == nil {
		info, err := collect(ctx, c.src)
		if info == nil {
			return nil, notAnswering(err)
		}
		list = entries(info)
	} else {
		r, err := host.Escalate[ImagesResult](ctx, c.h, Name, "images", ReadInput{})
		if err != nil {
			return nil, err
		}
		if !r.Answered {
			return nil, notAnswering(reason(r.Reason))
		}
		list = r.Images
	}
	slices.SortFunc(list, func(a, b Entry) int {
		return strings.Compare(a.Repository+":"+a.Tag, b.Repository+":"+b.Tag)
	})

	return list, nil
}

// collect is what gohai reads of docker on src. A fact that gohai reads in
// part, with an error, is kept; nil is a docker that does not answer, with
// its error.
func collect(
	ctx context.Context,
	src source.Sources,
) (*gohaidocker.Info, error) {
	out, err := gohaidocker.NewWith(src).Collect(ctx, nil)
	info, _ := out.(*gohaidocker.Info)

	return info, err
}

// entries are the images of info, as list shows them.
func entries(
	info *gohaidocker.Info,
) []Entry {
	list := make([]Entry, 0, len(info.Images))
	for _, i := range info.Images {
		list = append(list, Entry{ID: i.ID, Repository: i.Repository, Tag: i.Tag, Size: i.Size})
	}

	return list
}

// notAnswering is the error of a docker that does not answer: skipped.
func notAnswering(
	err error,
) error {
	return fmt.Errorf("docker does not answer on this host: %w",
		errors.Join(behavior.ErrUnsupported, err))
}

// reason is the error that the read step gave as text, or nil for none.
func reason(
	text string,
) error {
	if text == "" {
		return nil
	}

	return errors.New(text)
}

// inspect is the ID and the size of image on the host, which root reads in
// the read step inspect; an empty ID when the host does not have it.
func (c *cli) inspect(
	ctx context.Context,
	image string,
) (string, int64, error) {
	r, err := host.Escalate[InspectResult](ctx, c.h, Name, "inspect", RefInput{Image: image})

	return r.ID, r.Size, err
}

// Pull pulls the image as root, in the step pull, and reports whether the
// host got a new one.
func (c *cli) Pull(
	ctx context.Context,
	image string,
) (PullResult, error) {
	before, _, err := c.inspect(ctx, image)
	if err != nil {
		return PullResult{}, err
	}
	if _, err := host.Escalate[StepResult](ctx, c.h, Name, "pull",
		RefInput{Image: image}); err != nil {
		return PullResult{}, err
	}
	id, size, err := c.inspect(ctx, image)
	if err != nil {
		return PullResult{}, err
	}

	return PullResult{Image: image, ImageID: id, Size: size, Changed: id != before}, nil
}

// Delete removes the image as root, in the step remove. One that the host
// does not have does not change it.
func (c *cli) Delete(
	ctx context.Context,
	image string,
	force bool,
) (bool, error) {
	id, _, err := c.inspect(ctx, image)
	if err != nil {
		return false, err
	}
	if id == "" {
		return false, nil
	}
	if _, err := host.Escalate[StepResult](ctx, c.h, Name, "remove",
		RefInput{Image: image, Force: force}); err != nil {
		return false, err
	}

	return true, nil
}
