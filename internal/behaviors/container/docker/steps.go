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

package docker

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/privileged"
)

// Name is the name of the behavior, which its privileged steps name.
const Name = "docker"

// The checks of the fields of the steps, as root. Each is the validator of
// the field of the method, with a length.
const (
	// stepName is a container name or ID, as container_id has it.
	stepName = `[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}`
	// stepImage is an image reference, as image_ref has it.
	stepImage = `[a-zA-Z0-9][a-zA-Z0-9._/:@-]{0,511}`
	// stepHostName is a hostname, as dns_name has it, or none.
	stepHostName = `(?:[a-zA-Z0-9][a-zA-Z0-9.-]{0,252})?`
	// stepDNS is an IPv4 or an IPv6 address.
	stepDNS = `[0-9a-fA-F.:]{2,45}`
	// stepPort is a published port, as port_mapping has it.
	stepPort = `[0-9]{1,5}:[0-9]{1,5}`
	// stepVolume is a bind mount, as volume_mapping has it.
	stepVolume = `/[^:\x00]*:/[^:\x00]*`
	// stepWorkingDir is an absolute directory, or none.
	stepWorkingDir = `(?:/[^\x00]*)?`
)

// The lengths of the data of the steps: a word of a command, and the env
// file.
const (
	maxWord = 64 * 1024
	maxEnv  = 256 * 1024
)

// CreateStepInput is the input of the create step: the arguments of docker
// create, and the env file, which goes on docker's standard input.
type CreateStepInput struct {
	Name     string   `json:"name"`
	Image    string   `json:"image"`
	HostName string   `json:"hostname"`
	DNS      []string `json:"dns"`
	Ports    []string `json:"ports"`
	Volumes  []string `json:"volumes"`
	Command  []string `json:"command"`
	Env      string   `json:"env"`
}

// CreateStepResult is the ID of the container that the create step made.
type CreateStepResult struct {
	ID string `json:"id"`
}

// ExecStepInput is the input of the exec step: the container, the command
// and its directory, and the env file, which goes on docker's standard
// input.
type ExecStepInput struct {
	Name       string   `json:"name"`
	WorkingDir string   `json:"working_dir"`
	Command    []string `json:"command"`
	Env        string   `json:"env"`
}

// ReadInput is the input of a read step, which has none.
type ReadInput struct{}

// ContainersResult is the output of the read step containers: each
// container as the reads show it, with the names of its environment
// variables and never their values, or that docker does not answer and
// why.
type ContainersResult struct {
	Answered   bool    `json:"answered"`
	Reason     string  `json:"reason"`
	Containers []Entry `json:"containers"`
}

// ExecStepResult is what the command wrote, and its exit code.
type ExecStepResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
}

// steps are the privileged steps of docker: create and exec, whose options
// and command no shape of docker's arguments holds. Each builds the
// arguments of docker from its typed input, as root.
func steps() []behavior.Option {
	return []behavior.Option{
		behavior.Privileged("containers", containersStep).
			Describe("Read the containers with docker ps and docker inspect").
			Runs("docker").
			Read(),
		behavior.Privileged("create", createStep).
			Describe("Create a container with docker create").
			Arg("name", stepName).
			Arg("image", stepImage).
			Arg("hostname", stepHostName).
			Arg("dns", stepDNS).
			Arg("ports", stepPort).
			Arg("volumes", stepVolume).
			Data("command", maxWord).
			Data("env", maxEnv).Secret().
			Runs("docker").
			// docker create pulls an image that the host does not have, and a
			// large image on a slow link takes more than 5 minutes.
			MaxRuntime(30 * time.Minute).
			RootEquivalent(),
		behavior.Privileged("exec", execStep).
			Describe("Run a command in a container with docker exec").
			Arg("name", stepName).
			Arg("working_dir", stepWorkingDir).
			Data("command", maxWord).
			Data("env", maxEnv).Secret().
			Runs("docker").
			RootEquivalent(),
	}
}

// containersStep reads the containers through gohai's docker collector, as
// root, which reaches docker's socket.
func containersStep(
	ctx context.Context,
	h host.Host,
	_ ReadInput,
) (ContainersResult, error) {
	info, err := collect(ctx, h.Sources())
	if info == nil {
		r := ContainersResult{}
		if err != nil {
			r.Reason = err.Error()
		}

		return r, nil
	}

	return ContainersResult{Answered: true, Containers: entries(info)}, nil
}

// createStep runs docker create, as root. The env file goes on docker's
// standard input, not in its arguments, which each user of the host can
// read. -- ends the options before the image.
func createStep(
	ctx context.Context,
	h host.Host,
	in CreateStepInput,
) (CreateStepResult, error) {
	args := []string{"create", "--name", in.Name}
	if in.HostName != "" {
		args = append(args, "--hostname", in.HostName)
	}
	for _, d := range in.DNS {
		args = append(args, "--dns", d)
	}
	for _, p := range in.Ports {
		args = append(args, "-p", p)
	}
	for _, v := range in.Volumes {
		args = append(args, "-v", v)
	}
	var out string
	var err error
	if in.Env != "" {
		args = append(append(args, "--env-file", "/dev/stdin", "--", in.Image), in.Command...)
		out, err = h.Exec.RunPrivilegedCmdWithStdin(ctx, "docker", args, in.Env)
	} else {
		args = append(append(args, "--", in.Image), in.Command...)
		out, err = h.Exec.RunCmd(ctx, "docker", args)
	}
	if err != nil {
		return CreateStepResult{}, fmt.Errorf("docker create %s: %w: %s",
			in.Name, err, strings.TrimSpace(out))
	}

	return CreateStepResult{ID: strings.TrimSpace(out)}, nil
}

// execStep runs docker exec, as root. A command that exits with a code
// other than 0 is an answer, not an error. Without -i, docker exec gives
// the container no standard input, so docker reads all of the env file.
// -- ends the options before the container.
func execStep(
	ctx context.Context,
	h host.Host,
	in ExecStepInput,
) (ExecStepResult, error) {
	args := []string{"exec"}
	if in.Env != "" {
		args = append(args, "--env-file", "/dev/stdin")
	}
	if in.WorkingDir != "" {
		args = append(args, "-w", in.WorkingDir)
	}
	args = append(append(args, "--", in.Name), in.Command...)
	if in.Env != "" {
		stdout, stderr, code, err := h.Exec.RunPrivilegedCmdFull(ctx, "docker", args, in.Env)
		if err != nil {
			return ExecStepResult{}, fmt.Errorf("docker exec %s: %w", in.Name, err)
		}

		return fit(ExecStepResult{Stdout: stdout, Stderr: stderr, ExitCode: code}), nil
	}
	r, err := h.Exec.RunCmdFull(ctx, "docker", args, "", 0)
	if err != nil {
		return ExecStepResult{}, fmt.Errorf("docker exec %s: %w", in.Name, err)
	}

	return fit(ExecStepResult{Stdout: r.Stdout, Stderr: r.Stderr, ExitCode: r.ExitCode}), nil
}

// maxResult is the most bytes of the JSON of the streams of the result of
// exec. The step writes its result as JSON on the standard output of its
// unit, and the broker keeps privileged.MaxOutput bytes of the standard
// output and the standard error of the unit together: past them it stops
// the unit, and the step fails. The rest is room for the names of the
// fields, the exit code and the line of each stream that fit cuts.
const maxResult = privileged.MaxOutput - 4<<10

// notKept is the last line of a stream that internal/exec cut, with the
// bytes that it did not keep.
var notKept = regexp.MustCompile(`\n\[(\d+) more bytes of output not kept\]\n$`)

// fit keeps the streams of r short enough that their JSON is at most
// maxResult bytes. A stream gets half of it, and the room that the other
// does not use. A stream that fit cuts ends with the line of internal/exec,
// which counts each byte that the command wrote and r does not keep.
func fit(
	r ExecStepResult,
) ExecStepResult {
	out, errs := jsonLen(r.Stdout), jsonLen(r.Stderr)
	half := maxResult / 2
	switch {
	case out+errs <= maxResult:
	case out <= half:
		r.Stderr = keep(r.Stderr, maxResult-out)
	case errs <= half:
		r.Stdout = keep(r.Stdout, maxResult-errs)
	default:
		r.Stdout, r.Stderr = keep(r.Stdout, half), keep(r.Stderr, half)
	}

	return r
}

// keep is the start of s whose JSON, with the line of the bytes not kept,
// is at most room bytes.
func keep(
	s string,
	room int,
) string {
	dropped := 0
	if m := notKept.FindStringSubmatchIndex(s); m != nil {
		dropped, _ = strconv.Atoi(s[m[2]:m[3]])
		s = s[:m[0]]
	}
	// The line, its JSON and the quotes of the string.
	room -= 64
	n, used := 0, 0
	for n < len(s) {
		r, size := utf8.DecodeRuneInString(s[n:])
		if used+escaped(r, size) > room {
			break
		}
		used += escaped(r, size)
		n += size
	}

	return fmt.Sprintf("%s\n[%d more bytes of output not kept]\n", s[:n], dropped+len(s)-n)
}

// jsonLen is the most bytes of the JSON of s, with its quotes.
func jsonLen(
	s string,
) int {
	n := 2
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		n += escaped(r, size)
		i += size
	}

	return n
}

// escaped is the most bytes of the JSON of the rune r, which is size bytes
// of a string: encoding/json writes a quote, a backslash and a line break
// as two bytes, and a control character, <, >, &, U+2028, U+2029 and each
// byte that is not UTF-8 as six.
func escaped(
	r rune,
	size int,
) int {
	switch {
	case r == utf8.RuneError && size == 1, r < 0x20 && r != '\n' && r != '\r' && r != '\t',
		r == '<', r == '>', r == '&', r == '\u2028', r == '\u2029':
		return 6
	case r == '"', r == '\\', r == '\n', r == '\r', r == '\t':
		return 2
	default:
		return size
	}
}
