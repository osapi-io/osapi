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
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// Name is the name of the behavior, which its read step names.
const Name = "image"

// ReadInput is the input of the read step, which has none.
type ReadInput struct{}

// ImagesResult is the output of the read step images: each image as list
// shows it, or that docker does not answer and why.
type ImagesResult struct {
	Answered bool    `json:"answered"`
	Reason   string  `json:"reason"`
	Images   []Entry `json:"images"`
}

// stepImage is an image reference as the steps check it as root: the
// characters of image_ref. A step Arg also refuses a value that starts
// with - or holds .., so an image is never an option or a parent path.
const stepImage = `[a-zA-Z0-9][a-zA-Z0-9_.:@/-]{0,511}`

// RefInput is the input of the inspect, pull and remove steps.
type RefInput struct {
	Image string `json:"image"`
	// Force is remove's -f, which removes an image that a container uses.
	Force bool `json:"force"`
}

// InspectResult is the output of the read step inspect: the ID and the
// size of the image, or an empty ID when the host does not have it.
type InspectResult struct {
	ID   string `json:"id"`
	Size int64  `json:"size"`
}

// StepResult is the output of the pull and remove steps.
type StepResult struct{}

// steps are the privileged steps of image. docker reaches root on the
// host, and the agent is in no group that reaches docker's socket, so each
// docker command runs as root in a step. images and inspect are read
// steps; pull and remove change the host and are root equivalent.
func steps() []behavior.Option {
	return []behavior.Option{
		behavior.Privileged("images", imagesStep).
			Describe("Read the images with docker images").
			Runs("docker").
			Read(),
		behavior.Privileged("inspect", inspectStep).
			Describe("Read the ID and the size of one image with docker image inspect").
			Arg("image", stepImage).
			Arg("force", `false`).
			Runs("docker").
			Read(),
		behavior.Privileged("pull", pullStep).
			Describe("Pull an image with docker pull").
			Arg("image", stepImage).
			Arg("force", `false`).
			Runs("docker").
			// A large image on a slow link takes more than 5 minutes.
			MaxRuntime(30 * time.Minute).
			WritesNothing().
			RootEquivalent(),
		behavior.Privileged("remove", removeStep).
			Describe("Remove an image with docker rmi, with -f when force is set").
			Arg("image", stepImage).
			Arg("force", `true|false`).
			Runs("docker").
			WritesNothing().
			RootEquivalent(),
	}
}

// inspectStep reads the ID and the size of the image, as root. An image
// that the host does not have is an empty ID; another failure of docker,
// such as a daemon that does not answer, is an error.
func inspectStep(
	ctx context.Context,
	h behavior.Host,
	in RefInput,
) (InspectResult, error) {
	out, err := h.Exec.RunCmd(ctx, "docker",
		[]string{"image", "inspect", "--format", "{{.Id}} {{.Size}}", "--", in.Image})
	if err != nil {
		if strings.Contains(strings.ToLower(out+err.Error()), "no such image") {
			return InspectResult{}, nil
		}

		return InspectResult{}, fmt.Errorf("docker image inspect %s: %w: %s",
			in.Image, err, strings.TrimSpace(out))
	}
	id, size, _ := strings.Cut(strings.TrimSpace(out), " ")
	// An answer with no size, as of a host with no image, gives 0.
	var n int64
	if size != "" {
		if n, err = strconv.ParseInt(size, 10, 64); err != nil {
			return InspectResult{}, fmt.Errorf(
				"docker image inspect %s: the size: %w",
				in.Image,
				err,
			)
		}
	}

	return InspectResult{ID: id, Size: n}, nil
}

// pullStep pulls the image, as root.
func pullStep(
	ctx context.Context,
	h behavior.Host,
	in RefInput,
) (StepResult, error) {
	if out, err := h.Exec.RunCmd(ctx, "docker", []string{"pull", "--", in.Image}); err != nil {
		return StepResult{}, fmt.Errorf("docker pull %s: %w: %s",
			in.Image, err, strings.TrimSpace(out))
	}

	return StepResult{}, nil
}

// removeStep removes the image, as root, with -f when in.Force is set.
func removeStep(
	ctx context.Context,
	h behavior.Host,
	in RefInput,
) (StepResult, error) {
	args := []string{"rmi"}
	if in.Force {
		args = append(args, "-f")
	}
	if out, err := h.Exec.RunCmd(ctx, "docker", append(args, "--", in.Image)); err != nil {
		return StepResult{}, fmt.Errorf("docker rmi %s: %w: %s",
			in.Image, err, strings.TrimSpace(out))
	}

	return StepResult{}, nil
}

// imagesStep reads the images through gohai's docker collector, as root.
func imagesStep(
	ctx context.Context,
	h behavior.Host,
	_ ReadInput,
) (ImagesResult, error) {
	info, err := collect(ctx, h.Sources())
	if info == nil {
		r := ImagesResult{}
		if err != nil {
			r.Reason = err.Error()
		}

		return r, nil
	}

	return ImagesResult{Answered: true, Images: entries(info)}, nil
}
