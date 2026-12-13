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

package certificate

import (
	"context"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
)

// Name is the name of the behavior, which its privileged steps name.
const Name = "certificate"

// anchors are the files of the CAs that osapi writes, in the local
// directory of each family.
var anchors = []string{
	"/usr/local/share/ca-certificates/osapi-*.crt",
	"/etc/pki/ca-trust/source/anchors/osapi-*.crt",
	"/etc/pki/trust/anchors/osapi-*.crt",
	"/etc/ca-certificates/trust-source/anchors/osapi-*.crt",
}

// UpdateStepInput is the input of the update step.
type UpdateStepInput struct {
	// Fresh rebuilds the store from nothing, with --fresh, which removes
	// the link of a CA that is gone. Only update-ca-certificates has it.
	Fresh bool `json:"fresh"`
}

// steps are the privileged steps of certificate: the managedfile steps for
// its CA files, and update, which rebuilds the trust store as root. Root
// writes each file that the program reads, so the agent never chooses a
// file that root reads. Each step is root equivalent: a CA in the trust
// store is trusted by each program of the host.
func steps() []behavior.Option {
	return append(managedfile.Steps(true, anchors...),
		behavior.Privileged("update", updateStep).
			Describe("Rebuild the trust store with update-ca-certificates or update-ca-trust. "+
				"A CA in the store is trusted by each program of the host, thus the step is root equivalent").
			Arg("fresh", `true|false`).
			// The trust store that each family's program writes.
			Writes("/etc/ssl/certs/*", "/etc/pki/ca-trust/extracted/*",
				"/var/lib/ca-certificates/*").
			Runs(updateCACertificates, updateCATrust).
			RootEquivalent())
}

// The programs that rebuild the trust store: update-ca-certificates of the
// Debian family and SUSE, and update-ca-trust of the others.
const (
	updateCACertificates = "update-ca-certificates"
	updateCATrust        = "update-ca-trust"
)

// updateStep runs the program of the family that rebuilds the trust store,
// as root: update-ca-certificates on the Debian family and SUSE, and
// update-ca-trust on the others.
func updateStep(
	ctx context.Context,
	h host.Host,
	in UpdateStepInput,
) (struct{}, error) {
	program, args := updateCATrust, []string(nil)
	switch h.Platform {
	case behavior.PlatformDebian, behavior.PlatformSUSE:
		program = updateCACertificates
		if in.Fresh {
			args = []string{"--fresh"}
		}
	}
	_, err := h.Exec.RunCmd(ctx, program, args)

	return struct{}{}, err
}
