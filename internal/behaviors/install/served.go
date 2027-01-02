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

package install

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"github.com/osapi-io/osapi/internal/atomicfile"
	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ErrUnsigned is the binary of an upgrade that no build key of the fleet
// signed, with no allow_unsigned. The agent puts no such binary on the host.
var ErrUnsigned = fmt.Errorf("%w: the binary of the upgrade has no valid signature of the "+
	"fleet: sign it with osapi xbuild --sign or osapi cluster apply, or give allow_unsigned "+
	"for a development build", behavior.ErrInvalid)

// ErrUntrusted is the binary of an upgrade that the step install does not put
// in place, as root: the build key of BinarySignature did not sign it, and
// no UnsignedSetting allows a binary with no signature.
var ErrUntrusted = fmt.Errorf("%w: root takes the binary of an upgrade only with a "+
	"signature of the build key of "+BinarySignature+", which osapi cluster apply writes "+
	"on each host, or with "+UnsignedSetting+" for a development build", behavior.ErrInvalid)

// ErrOlderJob is a job that the agent gets after it ran a newer install with
// Managed. Each job has the Cluster spec of its time, so an older install would
// put back an older binary and an older config, and an older delete would take
// osapi off a host that the spec names again.
var ErrOlderJob = errors.New("the host ran a newer install of the Cluster spec, so this " +
	"job changes nothing")

// served is the provider of install on a Linux host. Each method runs the
// chain of the install as root, in its privileged step: through the root
// broker on a host with an agent, or in this process for osapi install,
// whose host runs each step in it.
type served struct {
	h behavior.Host
}

// newLinux is the provider on a Linux host.
func newLinux(
	h behavior.Host,
) (Provider, error) {
	return served{h: h}, nil
}

// Install runs the chain of in in the step install, or in this process for an
// input of osapi install that no step takes: the files of a NATS on another
// host, and the credentials of the TLS of the units. With an object that the
// host does not have as its binary, it first checks that a build key of the
// fleet signed the object, unless in allows a binary with no signature. It
// writes the object at Staged, for the step to check and copy as root, and
// removes it after the step. On a host
// with a root broker, the agent runs the install, so the step restarts the
// agent later. A job with Managed that is older than the last one that ran is
// ErrOlderJob.
func (p served) Install(
	ctx context.Context,
	in UpdateInput,
) (Result, error) {
	// No step takes these, and only osapi install, which is root, sets them.
	// Through the step, the credentials of --tls-credentials would not reach
	// the TLS keys of a config that the host has.
	if in.NATSURL != "" || !in.NATSAuth.IsZero() || len(in.Credentials) > 0 {
		l, err := p.direct(stepInstall)
		if err != nil {
			return Result{}, err
		}

		return l.Install(ctx, in)
	}
	if in.Managed {
		if err := p.claim(ctx); err != nil {
			return Result{}, err
		}
	}
	si := stepInputOf(in)
	switch {
	case in.Object == "":
	case p.installed(in):
		// With no SHA-256, the step copies no binary.
		si.SHA256 = ""
	default:
		sig, err := p.stage(ctx, in)
		if err != nil {
			return Result{}, err
		}
		si.Signature = sig
		defer func() { _ = atomicfile.Remove(ctx, p.h.FS, Staged) }()
	}
	si.Later = p.h.Root != nil
	r, err := behavior.Escalate[Result](ctx, p.h, name, stepInstall, si)
	if err != nil || !r.Replaced {
		return r, err
	}
	// The broker of the old build put the binary in place: the broker of the
	// new build, which the next connection starts, runs the install with the
	// migrations of its build.
	si.SHA256 = ""
	next, err := behavior.Escalate[Result](ctx, p.h, name, stepInstall, si)
	next.Steps = append(r.Steps, next.Steps...)
	next.Changed = true

	return next, err
}

// direct is the chain in this process, on the filesystem that the step s of
// install gets: it writes only the paths of s, and only it sets an owner.
func (p served) direct(
	s string,
) (*linux, error) {
	h := p.h
	h.FS = privileged.Guard(
		h.FS,
		internalbehavior.Lookup(Behavior.Name()).PrivilegedStep(s).AllWrites(),
	)

	return chain(h)
}

// claim records the job of ctx at SpecJob as the newest one of the Cluster
// spec, or is ErrOlderJob when a newer one is there.
func (p served) claim(
	ctx context.Context,
) error {
	if err := p.inOrder(ctx); err != nil {
		return err
	}
	created := behavior.JobCreated(ctx)
	if created.IsZero() {
		return nil
	}

	return p.write(ctx, SpecJob, []byte(created.Format(time.RFC3339)))
}

// inOrder is ErrOlderJob when the host ran an install of the Cluster spec that
// is newer than the job of ctx. NATS delivers a job that the agent could not
// read again after minutes, and a newer job can run before that. A recorded
// time that is not past is of a controller with a wrong clock, and refuses no
// job. A run with no job, such as osapi install or osapi uninstall, has no
// order.
func (p served) inOrder(
	ctx context.Context,
) error {
	created := behavior.JobCreated(ctx)
	if created.IsZero() {
		return nil
	}
	data, err := p.h.FS.ReadFile(SpecJob)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read %s: %w", SpecJob, err)
	}
	newest, err := time.Parse(time.RFC3339, string(data))
	if err == nil && created.Before(newest) && newest.Before(p.h.Time()) {
		return ErrOlderJob
	}

	return nil
}

// installed is whether the host has the binary of in already. A binary that
// cannot be read is not the one of in: the step checks the object.
func (p served) installed(
	in UpdateInput,
) bool {
	f, err := p.h.FS.Open(in.Binary)
	if err != nil {
		return false
	}
	sum := sha256.New()
	_, err = io.Copy(sum, f)

	return errors.Join(err, f.Close()) == nil && hex.EncodeToString(sum.Sum(nil)) == in.SHA256
}

// stage writes the object of in at Staged, as the agent, when a build key of
// the fleet signed it or in allows a binary with no signature. It is the
// signature as JSON, for the step to check as root, or "" for a binary with
// no signature. The binary does not go in the input of the step, which
// holds a few KiB.
func (p served) stage(
	ctx context.Context,
	in UpdateInput,
) (string, error) {
	if p.h.Objects == nil {
		return "", fmt.Errorf("the object %s: this host has no object store", in.Object)
	}
	content, _, err := p.h.Objects.Object(ctx, in.Object)
	if err != nil {
		return "", err
	}
	var sig []byte
	if !in.AllowUnsigned {
		s, err := p.signed(ctx, in.SHA256, content)
		if err != nil {
			return "", fmt.Errorf("%w: %w", ErrUnsigned, err)
		}
		// A signature has no value that JSON cannot hold.
		sig, _ = json.Marshal(s)
	}

	return string(sig), p.write(ctx, Staged, content)
}

// signed is the signature of the fleet of content when a build key of the
// fleet that is not revoked signed it, with the SHA-256 sum and each module
// that osapi xbuild built in, which the agent reads from the build
// information of content. The controller writes the keys and the
// signatures, and the agent reads them. The step checks the signature again
// against the build key of BinarySignature, and that the bytes that it copies
// have sum.
func (p served) signed(
	ctx context.Context,
	sum string,
	content []byte,
) (types.BuildSignature, error) {
	if p.h.Builds == nil {
		return types.BuildSignature{}, errors.New(
			"this host has no store of the signatures of the fleet")
	}
	sig, err := p.h.Builds.BuildSignature(ctx, sum)
	if err != nil {
		return types.BuildSignature{}, err
	}
	keys, err := p.h.Builds.BuildKeys(ctx)
	if err != nil {
		return types.BuildSignature{}, err
	}
	info, err := p.h.ReadBuildInfo(bytes.NewReader(content))
	if err != nil {
		return types.BuildSignature{}, fmt.Errorf("read the build information: %w", err)
	}

	return sig, buildkey.Check(sig, keys, sum, extensions.Built(info))
}

// write writes content at path, a file in AgentDir, as the agent.
func (p served) write(
	ctx context.Context,
	path string,
	content []byte,
) error {
	if err := p.h.FS.MkdirAll(AgentDir, 0o711); err != nil {
		return err
	}

	return atomicfile.Write(ctx, p.h.FS, path, content, 0o600)
}

// Plan runs the plan of in in the read step plan, after the read step
// compare, or in this process as Install does.
func (p served) Plan(
	ctx context.Context,
	in GetInput,
) (Result, error) {
	// As for Install: through the step, the credentials would not reach the
	// plan of the TLS keys of a config that the host has.
	if !in.NATSAuth.IsZero() || len(in.Credentials) > 0 {
		l, err := p.direct(stepPlan)
		if err != nil {
			return Result{}, err
		}

		return l.Plan(ctx, in)
	}

	// The step plan runs each program, so the step compare reads the files
	// of the trust for it, and gives only their states (ADR 0069).
	compared, err := behavior.Escalate[Compared](ctx, p.h, name, stepCompare,
		CompareStepInput{Components: names(in.Components)})
	if err != nil {
		return Result{}, err
	}

	return behavior.Escalate[Result](ctx, p.h, name, stepPlan, PlanStepInput{
		Components: names(in.Components), Privileged: in.Privileged,
		Restart: in.Restart, URL: in.URL, Trust: compared.pairs(),
	})
}

// Uninstall runs the removal of in in the step uninstall. On a host with a
// root broker, the agent runs it, so the step removes the agent later. A job
// that is older than the last install with Managed is ErrOlderJob.
func (p served) Uninstall(
	ctx context.Context,
	in DeleteInput,
) (Result, error) {
	if err := p.inOrder(ctx); err != nil {
		return Result{}, err
	}

	return behavior.Escalate[Result](ctx, p.h, name, stepUninstall, UninstallStepInput{
		Components: names(in.Components), Purge: in.Purge, Later: p.h.Root != nil,
	})
}
