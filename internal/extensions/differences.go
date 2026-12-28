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

package extensions

import (
	"slices"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The words of the extension of an agent that only one side has.
const (
	OnlyAgent      = "only on this agent"
	OnlyController = "only on the controller"
)

// Differences is the extensions of an agent, each with how it differs
// from the extensions of the controller, then each extension of the
// controller that the agent does not have. The controller is the reference,
// because it serves the catalog and sends the jobs of an extension. An
// extension that the two have at one module version does not differ. One
// that only the agent has is OnlyAgent, and one at another version names
// the version of the controller. One that only the controller has is
// OnlyController, with its kind and its module, and no version: the agent
// has none.
func Differences(
	agent []types.Extension,
	controller []types.Extension,
) []types.Extension {
	out := slices.Clone(agent)
	for i := range out {
		j := slices.IndexFunc(controller, func(c types.Extension) bool {
			return c.Name == out[i].Name
		})
		switch {
		case j < 0:
			out[i].Differs = OnlyAgent
		case controller[j].ModuleVersion != out[i].ModuleVersion:
			out[i].Differs = "the controller has " + controller[j].ModuleVersion
		}
	}
	for _, c := range controller {
		if !slices.ContainsFunc(agent, func(a types.Extension) bool { return a.Name == c.Name }) {
			out = append(out, types.Extension{
				Name: c.Name, Kind: c.Kind, Module: c.Module, Differs: OnlyController,
			})
		}
	}

	return out
}
