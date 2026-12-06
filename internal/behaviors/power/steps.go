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

package power

import (
	"context"
	"strconv"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// Name is the name of the behavior, which its privileged step names.
const Name = "power"

// MaxMessage is the longest message to the logged-in users, in bytes.
const MaxMessage = 255

// StepInput is the input of the shutdown step.
type StepInput struct {
	// Action is reboot or shutdown.
	Action string `json:"action"`
	// Minutes is the delay in whole minutes.
	Minutes int    `json:"minutes"`
	Message string `json:"message"`
}

// flags are the flags of shutdown for each action.
var flags = map[string]string{"reboot": "-r", "shutdown": "-h"}

// step is the privileged step shutdown: shutdown -r or -h, as root.
func step() *behavior.PrivilegedStep {
	return behavior.Privileged("shutdown", shutdownStep).
		Describe("Reboot or shut down the host with shutdown, after a delay in minutes").
		Arg("action", `reboot|shutdown`).
		Arg("minutes", `[0-9]{1,5}`).
		// After --, so shutdown never reads it as an option.
		Data("message", MaxMessage).
		Runs("shutdown")
}

// shutdownStep runs shutdown as root. -- ends the options, so a message
// that starts with - is the message.
func shutdownStep(
	ctx context.Context,
	h host.Host,
	in StepInput,
) (struct{}, error) {
	args := []string{flags[in.Action], "--", "+" + strconv.Itoa(in.Minutes)}
	if in.Message != "" {
		args = append(args, in.Message)
	}
	_, err := h.Exec.RunCmd(ctx, "shutdown", args)

	return struct{}{}, err
}
