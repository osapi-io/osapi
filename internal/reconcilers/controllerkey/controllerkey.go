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

// Package controllerkey is the controller-key reconciler. It switches the
// controller to its next key when a rotation is ready.
package controllerkey

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the controller-key reconciler's definition. osapi dsl
// reconciler spec get lists every option. It runs in each controller: the
// keys are files on the host of a controller, and in its memory. It does not
// pause, because a controller that starts then would not load its record.
var Reconciler = reconciler.Register(reconciler.Define(
	"controller-key",
	"Switches the controller to its next key when each agent that the rotation waits for has it, or the grace period ended.",
	Reconcile,
	reconciler.Kind("ControllerKey"),
	reconciler.Audits("key.rotate", "agent.config.sign"),
	reconciler.Every(10*time.Second),
	reconciler.Each(),
	reconciler.Deadline(10*time.Second),
	reconciler.NoPause(),
))

// New is the Deps of rotation, whose record is not loaded yet.
func New(
	rotation Stepper,
) Deps {
	return Deps{Rotation: rotation, loaded: new(bool)}
}
