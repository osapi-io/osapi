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

package installcmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ErrNotRoot is the error of a run as a user that is not root: the install
// writes /etc and systemd.
var ErrNotRoot = errors.New("run osapi install and osapi uninstall as root")

// ErrUnsigned is a binary that would replace the osapi of this host, which is
// not a release whose attestation verifies, and has no signature of the
// fleet beside it.
var ErrUnsigned = errors.New("this binary would replace the osapi of the host, and it has " +
	"no signature of the fleet and is not a release: sign it with osapi xbuild --sign, or " +
	"give --allow-unsigned for a development build")

// controllerKeys are the files of the controller keys that the host trusts:
// the key of the controller that admitted its agent, as the agent keeps it,
// and the key of the controller of the host, which its signer keeps.
var controllerKeys = []string{
	install.AgentKeyDir + "/enrolled-controller.pub",
	install.SignerDir + "/controller.pub",
}

// adminToken is the command that makes the first admin token, with the
// config of the controller that the install wrote.
const adminToken = "sudo osapi controller token generate -f " + install.ControllerConfig +
	" --subject admin --roles admin"

// auditCopy is the action of the entry of a new copy of the files that the
// controller takes from the host of NATS.
const auditCopy = "natsauth.copy"

// auditLimits is the action of the entry of the resource limits that the
// install wrote in the units and read back after the restart.
const auditLimits = "install.limits"

// auditMigrate is the action of the entry of each migration that the
// install ran.
const auditMigrate = string(types.LocalActionInstallMigrate)

// auditUnsigned is the action of the entry of a change of the setting of
// root that lets the step install take a development build.
const auditUnsigned = "install.unsigned"

// auditUninstall is the action of the entry of an uninstall, which it
// writes before it stops a unit.
const auditUninstall = "osapi.uninstall"

// everything is each component, in the order that the install makes them.
var everything = []install.Part{install.NATS, install.Controller, install.Agent}

// Install puts the components on this host as services, or with dry_run
// prints what it would change.
func Install(
	ctx context.Context,
	d Deps,
	in InstallInput,
) (InstallOutput, error) {
	p, bin, err := prepare(d)
	if err != nil {
		return InstallOutput{}, err
	}
	components := everything
	switch {
	case in.Agent:
		components = []install.Part{install.Agent}
	case in.NATS:
		components = []install.Part{install.NATS}
	case in.Controller:
		components = []install.Part{install.Controller, install.Agent}
	}
	if in.DryRun {
		r, err := behavior.Call(ctx, install.Behavior, install.Get, p,
			install.GetInput{
				Components: components, Privileged: in.Privileged,
				Restart: in.Restart, URL: in.URL, NATSAuth: in.NATSAuth,
				Credentials: in.TLSCredentials,
			})

		return output(r, nil), err
	}

	if !in.AllowUnsigned {
		if err := checkBinary(ctx, d, bin, components); err != nil {
			return InstallOutput{}, err
		}
	}

	agent := install.UpdateInput{
		Components: []install.Part{install.Agent}, Binary: bin,
		Join: in.Join, Privileged: in.Privileged, Labels: in.Labels,
		Tracing: in.Tracing, TracingTLS: in.TracingTLS,
		TracingServerName: in.TracingServerName, TracingCAFile: in.TracingCAFile,
		Restart: in.Restart,
	}
	if in.Agent {
		r, err := behavior.Call(ctx, install.Behavior, install.Update, p, agent)
		recordLimits(ctx, d, r)
		recordMigrations(ctx, d, r)
		if err == nil {
			err = allowUnsigned(ctx, d, in.AllowUnsigned)
		}

		return output(r, nil), err
	}
	servers, err := behavior.Call(ctx, install.Behavior, install.Update, p, install.UpdateInput{
		Components: slices.DeleteFunc(slices.Clone(components), func(c install.Part) bool {
			return c == install.Agent
		}),
		Binary: bin, Restart: in.Restart, URL: in.URL, NATSURL: in.NATSURL, NATSAuth: in.NATSAuth,
		Credentials: in.TLSCredentials, Tracing: in.Tracing, TracingTLS: in.TracingTLS,
		TracingServerName: in.TracingServerName, TracingCAFile: in.TracingCAFile,
	})
	// Also after an error: the files are on the host.
	if copied := fingerprints(servers.Steps); copied != "" {
		audit.RecordLocal(ctx, d.Audit, auditCopy, in.NATSURL, copied)
	}
	recordLimits(ctx, d, servers)
	recordMigrations(ctx, d, servers)
	if err != nil || in.NATS {
		return output(servers, nil), err
	}
	// The agent of this host joins its controller. A host that has the
	// config of the agent keeps it, and its keys.
	if !d.Exists(install.AgentConfig) {
		join, err := d.Join(ctx)
		if err != nil {
			return output(servers, nil), fmt.Errorf("make the join token of the agent: %w", err)
		}
		agent.Join = secret.Value(join)
	}
	r, err := behavior.Call(ctx, install.Behavior, install.Update, p, agent)
	recordLimits(ctx, d, r)
	recordMigrations(ctx, d, r)
	if err == nil {
		err = allowUnsigned(ctx, d, in.AllowUnsigned)
	}
	if err != nil {
		return output(servers, &r), err
	}
	out := output(servers, &r)
	out.UI, out.Next = d.UI(), adminToken

	return out, nil
}

// allowUnsigned writes install.UnsignedSetting as root when allow is true,
// and removes it when allow is false. The step install of the agent then
// takes the binary of an upgrade with no signature only on a host where a
// person gave --allow-unsigned to the last install.
func allowUnsigned(
	ctx context.Context,
	d Deps,
	allow bool,
) error {
	if d.Exists(install.UnsignedSetting) == allow {
		return nil
	}
	summary := "removed"
	var err error
	if allow {
		summary = "allowed"
		err = atomicfile.Write(ctx, d.FS, install.UnsignedSetting, nil, 0o644)
	} else {
		err = atomicfile.Remove(ctx, d.FS, install.UnsignedSetting)
	}
	if err != nil {
		return fmt.Errorf("change %s: %w", install.UnsignedSetting, err)
	}
	audit.RecordLocal(ctx, d.Audit, auditUnsigned, install.UnsignedSetting, summary)

	return nil
}

// checkBinary is nil when bin, this binary, may be the osapi of components
// on this host. A host with no osapi of components takes it, as a first
// install trusts the binary that the person gives it. A host that has an
// install of this binary takes it. A different binary needs the signature of
// the fleet beside it as <bin>.sig, which a controller key of the host
// endorsed, or the attestation of a release.
func checkBinary(
	ctx context.Context,
	d Deps,
	bin string,
	components []install.Part,
) error {
	data, err := d.ReadFile(bin)
	if err != nil {
		return fmt.Errorf("read this binary: %w", err)
	}
	sum := sha256.Sum256(data)
	have := hex.EncodeToString(sum[:])
	// A host with no sums has no install, which takes the binary.
	last, err := d.ReadFile(install.BinarySum)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read %s: %w", install.BinarySum, err)
	}
	sums := install.Sums(last)
	if !slices.ContainsFunc(components, func(c install.Part) bool {
		s, ok := sums[c]

		return ok && s != have
	}) {
		return nil
	}
	// A binary with no build information has no extension.
	info, err := d.BuildInfo(bytes.NewReader(data))
	if err != nil {
		info = nil
	}
	signed := fleetSigned(d, bin, have, extensions.Built(info))
	if signed == nil {
		return nil
	}
	release := d.Release(ctx, data)
	if release == nil {
		return nil
	}

	return fmt.Errorf("%w: %w; %w", ErrUnsigned, signed, release)
}

// fleetSigned is nil when <bin>.sig is a signature of the fleet of the
// binary with the SHA-256 sum and modules, and a controller key of the host
// endorsed its build key. The file has the build key, so the host needs no
// request.
func fleetSigned(
	d Deps,
	bin string,
	sum string,
	modules []types.BuildModule,
) error {
	data, err := d.ReadFile(bin + ".sig")
	if err != nil {
		return fmt.Errorf("no signature: %w", err)
	}
	var s types.BuildSignature
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("%s.sig is not a signature: %w", bin, err)
	}
	var by []pki.PublicKey
	for _, path := range controllerKeys {
		if pem, err := d.ReadFile(path); err == nil {
			if pub, err := pki.ParsePublicKeyPEM(pem); err == nil {
				by = append(by, pub)
			}
		}
	}
	if !buildkey.Endorsed(s, by...) {
		return fmt.Errorf("no controller key of this host endorsed build key %d", s.Key)
	}

	return buildkey.Check(s, []types.BuildKey{{Number: s.Key, PublicKey: s.PublicKey}}, sum,
		modules)
}

// fingerprints are the files of a secret that steps changed, each with the
// fingerprint of its content.
func fingerprints(
	steps []install.Step,
) string {
	var out []string
	for _, s := range steps {
		if s.Changed && s.Fingerprint != "" {
			out = append(out, filepath.Base(s.Item)+"="+s.Fingerprint)
		}
	}

	return strings.Join(out, " ")
}

// Uninstall stops each component on this host and removes it, and with
// purge its configs and its state.
func Uninstall(
	ctx context.Context,
	d Deps,
	in UninstallInput,
) (UninstallOutput, error) {
	p, _, err := prepare(d)
	if err != nil {
		return UninstallOutput{}, err
	}
	// The entry goes before the uninstall stops the controller and NATS,
	// which keep the audit log.
	host, err := d.Hostname()
	if err != nil {
		return UninstallOutput{}, fmt.Errorf("read the hostname: %w", err)
	}
	summary := fmt.Sprintf("purge=%t", in.Purge)
	audit.RecordLocal(ctx, d.Audit, auditUninstall, host, summary)
	r, err := behavior.Call(ctx, install.Behavior, install.Delete, p,
		install.DeleteInput{Components: everything, Purge: in.Purge})
	if err != nil {
		// A removal that fails can leave the controller up for its result.
		audit.RecordLocalFailure(ctx, d.Audit, auditUninstall, host, summary, err)
	}

	return UninstallOutput{Changed: r.Changed, Steps: r.Steps}, err
}

// prepare is the provider and the path of this binary, for a run as root.
func prepare(
	d Deps,
) (install.Provider, string, error) {
	if d.EUID() != 0 {
		return nil, "", ErrNotRoot
	}
	p, err := d.Provider()
	if err != nil {
		return nil, "", err
	}
	bin, err := d.Binary()
	if err != nil {
		return nil, "", fmt.Errorf("find this binary: %w", err)
	}

	return p, bin, nil
}

// output is the output of a and then b.
func output(
	a install.Result,
	b *install.Result,
) InstallOutput {
	out := InstallOutput{
		Changed: a.Changed, Steps: a.Steps, Restarted: a.Restarted, Limits: a.Limits,
		Migrations: a.Migrations,
	}
	if b != nil {
		out.Changed = out.Changed || b.Changed
		out.Steps = append(out.Steps, b.Steps...)
		out.Restarted = append(out.Restarted, b.Restarted...)
		out.Limits = append(out.Limits, b.Limits...)
		out.Migrations = append(out.Migrations, b.Migrations...)
	}
	if out.Migrations == nil {
		out.Migrations = []install.Migration{}
	}
	if out.Restarted == nil {
		out.Restarted = []string{}
	}
	if out.Limits == nil {
		out.Limits = []install.Limit{}
	}

	return out
}

// recordLimits writes the audit entry of the resource limits of r, as the
// install wrote them and read them back: each unit is the target, and each
// directive has its value as set, as read, and why it differs. A run that
// wrote no limit writes no entry. A limit holds no secret.
func recordLimits(
	ctx context.Context,
	d Deps,
	r install.Result,
) {
	if len(r.Limits) == 0 {
		return
	}
	var units, parts []string
	for _, l := range r.Limits {
		if !slices.Contains(units, l.Unit) {
			units = append(units, l.Unit)
		}
		part := fmt.Sprintf("%s %s=%s read=%s", l.Unit, l.Directive, l.Set, l.Read)
		if l.Differs != "" {
			part += " differs=" + l.Differs
		}
		parts = append(parts, part)
	}
	audit.RecordLocal(
		ctx,
		d.Audit,
		auditLimits,
		strings.Join(units, ","),
		strings.Join(parts, "; "),
	)
}
