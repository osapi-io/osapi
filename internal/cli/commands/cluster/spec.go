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

package cluster

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// enabled is the behavior that each host enables, so the
// Cluster reconciler can upgrade and fix it through its agent.
const enabled = "install"

// writeSpec writes the Cluster spec of f to the controller with token,
// after the install of each host of hosts: it enables install on each host
// and reads the machine ID of its agent over SSH, uploads the binary of each
// platform of those hosts, which the install summed in st, to the object
// store, asks the controller to sign it, and writes the spec, with each host
// of f that leaves and the plan of the rollout of f. It gives the revision of
// the spec, and the hosts of the old spec that the new one does not have.
func writeSpec(
	ctx context.Context,
	d Deps,
	c *client.Client,
	f File,
	st *store,
	hosts []joined,
	m members,
) (int, []DroppedHost, error) {
	spec := clusterspec.Spec{
		URL: f.URL, Version: d.Version, Config: specConfig(f), AllowUnsigned: st.unsigned,
	}
	for _, h := range hosts {
		sh, err := specHost(ctx, h)
		if err != nil {
			return 0, nil, err
		}
		spec.Hosts = append(spec.Hosts, sh)
	}
	for _, h := range f.Hosts {
		if h.Remove {
			spec.Hosts = append(spec.Hosts, clusterspec.Host{
				Address: h.Address, MachineID: m.leaving[h.Address], Roles: specRoles(h.Roles),
				Labels: h.Labels, Remove: true, Config: h.Config,
			})
		}
	}
	for _, p := range slices.Sorted(maps.Keys(st.sums)) {
		b, err := upload(ctx, c, st, d.Version, p, st.sums[p])
		if err != nil {
			return 0, nil, err
		}
		if !st.unsigned {
			if _, err := st.sign(ctx, c, p); err != nil {
				return 0, nil, err
			}
		}
		spec.Binaries = append(spec.Binaries, b)
	}
	if err := pin(ctx, st, hosts); err != nil {
		return 0, nil, err
	}
	gone, err := dropped(ctx, c, m.old, spec)
	if err == nil {
		// The plan is fixed here: a host that joins later waits for the
		// next run.
		spec.Rollout, err = plan(f.Rollout, spec.Hosts)
	}
	if err != nil {
		return 0, nil, err
	}
	rev, err := putSpec(ctx, c, func(client.ClusterSpec) any { return spec })

	return rev, gone, err
}

// specConfig is the config of f, with its tracing in each component. Load
// refuses a key that is in both.
func specConfig(
	f File,
) clusterspec.Config {
	with := func(own map[string]any) map[string]any {
		keys := tracingKeys(f.Tracing)
		maps.Copy(keys, own)

		return keys
	}

	controller := with(f.Config.Controller)
	// Only the controller reads the traces.
	if f.Tracing != nil && f.Tracing.URL != "" {
		controller[tracingSection+"url"] = f.Tracing.URL
	}
	// The reconciler writes the TLS of the API from the spec, as the install
	// wrote it.
	if f.TLS.API.CertFile != "" {
		for k, v := range install.CredentialKeys(install.Controller, []string{install.ServerAPI}, false) {
			controller[k] = v
		}
	}

	return clusterspec.Config{
		NATS:       with(f.Config.NATS),
		Controller: controller,
		Agent:      with(f.Config.Agent),
	}
}

// tracingSection is the start of each key of the tracing of a component.
const tracingSection = "telemetry.tracing."

// tracingKeys are the keys of telemetry.tracing that the install of a
// component writes from t, none for nil. The Cluster reconciler writes the
// config of each component from the keys of the spec only, so a spec without
// them ends the traces at the first reconcile.
func tracingKeys(
	t *Tracing,
) map[string]any {
	if t == nil {
		return map[string]any{}
	}
	const at = tracingSection
	keys := map[string]any{
		at + "enabled": true, at + "exporter": "otlp", at + "otlp_endpoint": t.OTLPEndpoint,
	}
	if t.TLS != (TracingTLS{}) {
		keys[at+"tls.enabled"] = t.TLS.Enabled
	}
	if t.TLS.ServerName != "" {
		keys[at+"tls.server_name"] = t.TLS.ServerName
	}
	if t.TLS.CAFile != "" {
		keys[at+"tls.ca_file"] = t.TLS.CAFile
	}

	return keys
}

// specRoles are roles as the spec names them.
func specRoles(
	roles []Role,
) []clusterspec.HostRole {
	out := make([]clusterspec.HostRole, 0, len(roles))
	for _, r := range roles {
		out = append(out, clusterspec.HostRole(r))
	}

	return out
}

// specHost enables install on the host of h, and gives the host of the
// spec, with the machine ID of its agent.
func specHost(
	ctx context.Context,
	h joined,
) (clusterspec.Host, error) {
	agentCmd := func(words ...string) []string {
		return append([]string{sudoProgram, "-n", binary}, words...)
	}
	if _, err := run(ctx, h.sh, h.Address,
		agentCmd("agent", "privileged", "enable", "--name", enabled), nil); err != nil {
		return clusterspec.Host{}, err
	}
	// The agent makes its key at its first start, after the install.
	var key struct {
		MachineID string `json:"machine_id"`
	}
	out, err := waitRun(ctx, h.sh, h.Address,
		agentCmd("pki", "key", "get", "--name", "agent", "--json"))
	if err != nil {
		return clusterspec.Host{}, err
	}
	if err := json.Unmarshal(out, &key); err != nil || key.MachineID == "" {
		return clusterspec.Host{}, fmt.Errorf("on %s, the machine ID: %w", h.Address, errOutput)
	}

	return clusterspec.Host{
		Address:   h.Address,
		MachineID: key.MachineID,
		Roles:     specRoles(h.Roles),
		Labels:    h.Labels,
		Enabled:   enabledOf(h.Host),
		Config:    h.Config,
	}, nil
}

// enabledOf is the enabled list of h: install, then the privileged behaviors of
// its line.
func enabledOf(
	h Host,
) []string {
	return append([]string{enabled}, slices.DeleteFunc(slices.Clone(h.Privileged),
		func(name string) bool { return name == enabled })...)
}

// upload puts the binary of platform p, with the SHA-256 sum, in the
// object store as osapi-<version>-<os>-<arch>, when the store does not
// have it, and gives the binary of the spec. A stored binary of that name
// with other content, such as another build of a branch, is replaced. It
// waits for the controller, which starts after its install.
func upload(
	ctx context.Context,
	c *client.Client,
	st *store,
	version string,
	p string,
	sum string,
) (clusterspec.Binary, error) {
	name := objectName(version, p)
	err := wait(ctx, func() error {
		got, err := c.File.Get(ctx, name)
		notFound := new(client.NotFoundError)
		switch {
		case err == nil && got.Data.SHA256 == sum:
			return nil
		case err != nil && !errors.As(err, &notFound):
			return answered(err)
		}
		send := c.File.Upload
		if err == nil {
			send = c.File.Update
		}
		data, err := st.binary(ctx, p)
		if err != nil {
			return stopError{fmt.Errorf("the binary of %s: %w", p, err)}
		}
		_, err = send(ctx, name, types.ContentRaw, bytes.NewReader(data))

		return answered(err)
	})
	if err != nil {
		return clusterspec.Binary{}, fmt.Errorf("upload %s: %w", name, err)
	}

	return clusterspec.Binary{Platform: clusterspec.Platform(p), Object: name, SHA256: sum}, nil
}

// objectName is the name that upload gives the binary of platform p in the
// object store: osapi-<version>-<os>-<arch>.
func objectName(
	version string,
	p string,
) string {
	return "osapi-" + version + "-" + strings.ReplaceAll(p, "/", "-")
}

// uploaded is whether name is a name that upload gives a binary, of any
// version.
func uploaded(
	name string,
) bool {
	return slices.ContainsFunc(platforms, func(p string) bool {
		version, osapi := strings.CutPrefix(name, "osapi-")
		version, platform := strings.CutSuffix(version, "-"+strings.ReplaceAll(p, "/", "-"))

		return osapi && platform && version != ""
	})
}

// prune removes from the object store each binary with a name that upload
// gives, and that keep does not name: keep has the binaries of the Cluster
// spec that the run read, which the hosts move to, and those of the run. A
// file with another name stays, as a file that a person uploaded. It runs
// before the uploads, so that a full store has the room for them, and gives
// the names that it removed. A binary that is gone at its delete counts as
// removed. Each removal is a span cluster.binary.delete, and the route audits
// it.
func prune(
	ctx context.Context,
	c *client.Client,
	keep []string,
) ([]string, error) {
	var files []client.FileInfo
	err := wait(ctx, func() error {
		r, err := c.File.List(ctx)
		if err == nil {
			files = r.Data.Items
		}

		return answered(err)
	})
	if err != nil {
		return nil, fmt.Errorf("list the files of the object store: %w", err)
	}
	var removed []string
	for _, f := range files {
		if !uploaded(f.Name) || slices.Contains(keep, f.Name) {
			continue
		}
		if err := removeBinary(ctx, c, f.Name); err != nil {
			return removed, err
		}
		removed = append(removed, f.Name)
	}

	return removed, nil
}

// removeBinary deletes the binary name from the object store, in a span
// cluster.binary.delete.
func removeBinary(
	ctx context.Context,
	c *client.Client,
	name string,
) (err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.binary.delete",
		trace.WithAttributes(
			attribute.String("osapi.object", name),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	err = wait(ctx, func() error { return answered(c.File.Delete(ctx, name)) })
	// A 404 is a binary that another run removed after the list.
	if missing := new(client.NotFoundError); err != nil && !errors.As(err, &missing) {
		return fmt.Errorf("remove %s from the object store: %w", name, err)
	}

	return nil
}

// sign asks the controller of c to sign the binary of platform p, after sum
// of it, one time in the run: a binary of the release with its release, whose
// attestation the run checked, and a binary of this computer with each module
// that osapi xbuild built in and the declared powers of each extension, from
// its build information. The result of the platform gets the number of
// the build key. The request is a span cluster.sign, and the controller
// audits it.
func (s *store) sign(
	ctx context.Context,
	c *client.Client,
	p string,
) (_ types.BuildSignature, err error) {
	if sig, ok := s.signatures[p]; ok {
		return sig, nil
	}
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.sign",
		trace.WithAttributes(
			attribute.String("osapi.platform", p),
			attribute.String("osapi.sha256", s.sums[p]),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	in := client.BuildSignInput{SHA256: s.sums[p]}
	from := s.from[p]
	if from.Verified {
		in.Release = s.tag()
	} else {
		// sum read the binary of this computer.
		info, err := s.d.BuildInfo(bytes.NewReader(s.data[p]))
		if err != nil {
			return types.BuildSignature{}, fmt.Errorf("read the build information of the binary "+
				"of %s: %w", p, err)
		}
		in.Extensions = extensions.Built(info)
		if in.Parts, err = extensions.Parts(info); err != nil {
			return types.BuildSignature{}, fmt.Errorf("the binary of %s: %w", p, err)
		}
	}
	resp, err := c.Build.Sign(ctx, in)
	if err != nil {
		return types.BuildSignature{}, fmt.Errorf("sign the binary of %s: %w", p, err)
	}
	span.SetAttributes(attribute.Int("osapi.build.key", resp.Data.Key))
	s.signatures[p] = resp.Data
	from.Key = resp.Data.Key
	s.from[p] = from

	return resp.Data, nil
}

// sameSpec reports whether data, a spec as JSON, is the spec old, as the
// Cluster spec reads each: a field that it does not have, or that is empty, is
// not a difference. A side that does not decode is a difference.
func sameSpec(
	old client.ClusterSpec,
	data []byte,
) bool {
	// A decoded spec holds only strings, booleans, lists and maps, so it
	// always encodes.
	norm := func(raw []byte) ([]byte, error) {
		var s clusterspec.Spec
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		out, _ := json.Marshal(s)

		return out, nil
	}
	have, _ := json.Marshal(old)
	a, errHave := norm(have)
	b, errData := norm(data)

	return errHave == nil && errData == nil && bytes.Equal(a, b)
}

// readSpec is the Cluster spec of the controller, and its revision, 0 when
// it has none. It waits for the controller as the uploads do.
func readSpec(
	ctx context.Context,
	c *client.Client,
) (client.ClusterSpec, int, error) {
	var got client.ClusterDetail
	err := wait(ctx, func() error {
		r, err := c.Cluster.Get(ctx)
		if err == nil {
			got = r.Data
		}

		return answered(err)
	})
	if err != nil {
		return client.ClusterSpec{}, 0, fmt.Errorf("read the Cluster spec: %w", err)
	}

	return got.Spec, got.Revision, nil
}

// putSpec writes what change makes of the spec of the controller, on the
// revision that it read, in a cluster.spec.write span, and gives the new
// revision. The read and the write wait for the controller as the uploads
// do. When the spec changed after the read, it reads it again and writes one
// more time.
func putSpec(
	ctx context.Context,
	c *client.Client,
	change func(old client.ClusterSpec) any,
) (rev int, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.spec.write")
	defer span.End()
	defer func() {
		span.SetAttributes(attribute.Int("osapi.cluster.revision", rev))
		err = opspan.Status(span, err)
	}()
	for range 2 {
		old, read, err := readSpec(ctx, c)
		if err != nil {
			return 0, err
		}
		// A spec holds only strings, booleans, lists and maps, so it always
		// encodes.
		data, _ := json.Marshal(change(old))
		// A new revision of the same spec would run the reconciler on each
		// host again.
		if read > 0 && sameSpec(old, data) {
			span.SetAttributes(attribute.Bool("osapi.changed", false))

			return read, nil
		}
		err = wait(ctx, func() error {
			res, err := c.Cluster.Update(ctx, read, bytes.NewReader(data))
			if err == nil {
				rev = res.Data.Revision
			}

			return answered(err)
		})
		if conflict := new(client.ConflictError); errors.As(err, &conflict) {
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("write the Cluster spec: %w", err)
		}

		return rev, nil
	}

	return 0, errors.New(
		"write the Cluster spec: another writer changed it two times: run osapi cluster apply again",
	)
}
