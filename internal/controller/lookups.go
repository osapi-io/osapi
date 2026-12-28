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

package controller

import (
	"cmp"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/osapi-io/gohai/pkg/gohai/family"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/behaviors/schedule"
	"github.com/osapi-io/osapi/internal/controller/api/apierr"
	fileEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/file"
	jobEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/job"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/job"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// readBuildInfo reads the build info of a Go binary. A test replaces it.
var readBuildInfo = buildinfo.Read

// maxCommand is the size of the longest line that systemd reads from a unit.
const maxCommand = 1 << 20

// lookups checks the input of a request against what the controller knows: the
// objects of the Object Store, the components and the agents of the registry,
// and the jobs.
type lookups struct {
	jobs   jobclient.JobClient
	nc     fileBuckets
	bucket string

	// mu guards builds. A read of an object holds it, so the controller has one
	// binary in its memory at a time.
	mu sync.Mutex
	// builds are the builds of the objects, by their digests: the Cluster
	// reconciler checks the same object for each host at each run.
	builds map[string]install.Build
}

// registerLookups lets the validation of an input look up what the controller
// knows. With no bucket of the objects, no rule of an object has a lookup, and
// the host refuses the object.
func registerLookups(
	log *slog.Logger,
	jobs jobclient.JobClient,
	nc fileBuckets,
	bucket string,
) {
	l := &lookups{jobs: jobs, nc: nc, bucket: bucket, builds: map[string]install.Build{}}
	registerLookup(log, validation.RuleIdleComponents, l.idleComponents)
	registerLookup(log, validation.RuleRetryJob, l.retryJob)
	registerLookup(log, validation.RuleHasExtension, l.hasExtension)
	if bucket != "" {
		registerLookup(log, validation.RuleInstallObject, l.installObject)
		registerLookup(log, validation.RuleScheduleCommand, l.scheduleCommand)
	}
}

// registerLookup sets the lookup of tag, with each error of it in log: the
// refusal does not have the cause.
func registerLookup(
	log *slog.Logger,
	tag string,
	lookup validation.Lookup,
) {
	validation.RegisterLookup(tag,
		func(ctx context.Context, target string, fl validator.FieldLevel) (string, error) {
			refusal, err := lookup(ctx, target, fl)
			if err != nil {
				log.ErrorContext(ctx, "a rule of an input was not checked",
					slog.String("rule", tag), slog.String("target", target),
					slog.String("error", err.Error()))
			}

			return refusal, err
		},
	)
}

// listExtensions are the extensions of the binary of this controller. A
// test replaces it.
var listExtensions = extensions.List

// extensionRefusal says why the extension name does not run in this
// controller: the entry of the deny list of jobs that disables it at the
// module version of this binary. The routes of the extension and its
// reconcilers ask it before each run.
func extensionRefusal(
	jobs interface {
		ExtensionDenials(ctx context.Context) ([]types.ExtensionDenial, error)
	},
) func(ctx context.Context, name string) (string, error) {
	return func(ctx context.Context, name string) (string, error) {
		denials, err := jobs.ExtensionDenials(ctx)
		if err != nil {
			return "", err
		}
		version := ""
		mine := listExtensions()
		if i := slices.IndexFunc(
			mine,
			func(e types.Extension) bool { return e.Name == name },
		); i >= 0 {
			version = mine[i].ModuleVersion
		}

		return extensions.Refusal(denials, name, version), nil
	}
}

// hasExtension says which hosts that target names do not have the extension
// that fl names, has_extension=<name>, at the module version of this
// controller. The controller sends the job of an extension only to an agent
// that has it at its own version, because its catalog and its routes are of
// that version. A drained or a cordoned host counts: it gets the job after
// its undrain.
func (l *lookups) hasExtension(
	ctx context.Context,
	target string,
	fl validator.FieldLevel,
) (string, error) {
	name := fl.Param()
	mine := listExtensions()
	i := slices.IndexFunc(mine, func(e types.Extension) bool { return e.Name == name })
	if i < 0 {
		return fmt.Sprintf("this controller does not have the extension %s", name), nil
	}
	version := mine[i].ModuleVersion
	hosts, err := hostsOf(ctx, l.jobs, target)
	if err != nil {
		return "", err
	}
	var lack []string
	for _, h := range hosts {
		j := slices.IndexFunc(h.Extensions, func(e types.Extension) bool { return e.Name == name })
		switch {
		case j < 0:
			lack = append(lack, h.Hostname+", which has none")
		case h.Extensions[j].ModuleVersion != version:
			lack = append(lack, h.Hostname+", which has "+h.Extensions[j].ModuleVersion)
		}
	}
	if len(lack) == 0 {
		return "", nil
	}

	return fmt.Sprintf("%s %s, the version of the controller, is not on %s: the controller "+
		"sends the job of an extension only to an agent that has it at its version; target "+
		"the agents that have it, as osapi client extension list shows them",
		name, version, strings.Join(lack, "; ")), nil
}

// installObject says why the hosts that target names cannot install the object
// of fl: it is not there, it is not osapi, or it is for another CPU. A host
// whose CPU is not known checks the binary itself.
func (l *lookups) installObject(
	ctx context.Context,
	target string,
	fl validator.FieldLevel,
) (string, error) {
	name := fl.Field().String()
	build, err := l.build(ctx, name)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return noObject(name), nil
	}
	if err != nil {
		return "", err
	}
	if why := build.Refusal(""); why != "" {
		return fmt.Sprintf("the object %s %s", name, why), nil
	}
	hosts, err := l.installHosts(ctx, target)
	if err != nil {
		return "", err
	}
	for _, h := range hosts {
		if why := build.Refusal(h.Architecture); why != "" {
			return fmt.Sprintf("the object %s %s, the platform of %s", name, why, h.Hostname), nil
		}
	}

	return "", nil
}

// idleComponents says which component of fl runs on a host that target names:
// NATS or a controller, which the request and its job need. The registry keeps
// the registration of a component only while the component runs.
func (l *lookups) idleComponents(
	ctx context.Context,
	target string,
	fl validator.FieldLevel,
) (string, error) {
	parts, _ := fl.Field().Interface().([]install.Part)
	if !slices.Contains(parts, install.NATS) && !slices.Contains(parts, install.Controller) {
		return "", nil
	}
	running, err := l.jobs.ListComponents(ctx)
	if err != nil {
		return "", err
	}
	hosts, err := l.installHosts(ctx, target)
	if err != nil {
		return "", err
	}
	for _, c := range running {
		if !slices.Contains(parts, install.Part(c.Type)) {
			continue
		}
		for _, h := range hosts {
			// A component whose machine ID does not read registers with none.
			if c.MachineID == h.MachineID || c.MachineID == "" && c.Hostname == h.Hostname {
				return fmt.Sprintf("%s runs on %s, and this request needs it: run "+
					"sudo osapi uninstall on that host", c.Type, h.Hostname), nil
			}
		}
	}

	return "", nil
}

// retryJob says why a retry cannot send its job again. On the ID, the job has
// no operation data. On the target, a rule of the job's method refuses its
// stored input for that target now, such as a hostname that a different
// admitted machine has. It passes what the handler answers first: a job that
// the token does not see, a target outside its scope, and an operation that
// the token cannot send.
func (l *lookups) retryJob(
	ctx context.Context,
	_ string,
	fl validator.FieldLevel,
) (string, error) {
	in, _ := reflect.Indirect(fl.Top()).Interface().(jobEndpoint.RetryInput)
	target := cmp.Or(in.Body.TargetHostname, job.AnyHost)
	// The rule uuid of the ID refuses an ID that is not a UUID.
	if uuid.Validate(in.ID) != nil || !authtoken.InScope(ctx, target) {
		return "", nil
	}
	qj, err := l.jobs.GetJobStatus(ctx, in.ID)
	if apierr.IsMissing(err) || err == nil && !authtoken.Sees(ctx, qj.Target) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if fl.StructFieldName() == "ID" {
		if qj.Operation == nil {
			return fmt.Sprintf("job %s has no operation data to run again", in.ID), nil
		}

		return "", nil
	}
	// The rule valid_target of the target comes next, and the job client
	// refuses a job whose secrets are sealed to its own ID.
	_, sealed := qj.Operation["sealed_keys"]
	m, err := jobEndpoint.Sendable(ctx, qj)
	if _, valid := validation.Var(ctx, target, "valid_target"); !valid || sealed || err != nil {
		return "", nil
	}
	//nolint:errcheck // the data is JSON that the job stored
	data, _ := json.Marshal(qj.Operation["data"])
	if err := m.Check(validation.WithTarget(ctx, target), data); err != nil {
		return fmt.Sprintf("job %s: %s", in.ID, err), nil
	}

	return "", nil
}

// installHosts are the hosts that target names and that install runs on: it has
// no provider for darwin, so such a host skips the step.
func (l *lookups) installHosts(
	ctx context.Context,
	target string,
) ([]job.AgentInfo, error) {
	hosts, err := hostsOf(ctx, l.jobs, target)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(hosts, func(h job.AgentInfo) bool {
		return h.OSInfo != nil && h.OSInfo.Family == family.Darwin
	}), nil
}

// scheduleCommand says why systemd cannot run the object of fl as the command
// of a schedule. The host checks a template, which it renders with its facts.
func (l *lookups) scheduleCommand(
	ctx context.Context,
	_ string,
	fl validator.FieldLevel,
) (string, error) {
	name := fl.Field().String()
	info, err := l.nc.ObjectInfo(ctx, l.bucket, name)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return noObject(name), nil
	}
	if err != nil {
		return "", fmt.Errorf("info of the object %s: %w", name, err)
	}
	contentType := types.ContentType(
		reflect.Indirect(fl.Parent()).FieldByName("ContentType").String())
	if contentType == "" {
		contentType = types.ContentType(info.Headers.Get(fileEndpoint.ContentTypeHeader))
	}
	if contentType == types.ContentTemplate {
		return "", nil
	}
	if info.Size > maxCommand {
		return fmt.Sprintf("the object %s has %d bytes, and a command has at most %d",
			name, info.Size, maxCommand), nil
	}
	data, err := l.nc.ObjectGetBytes(ctx, l.bucket, name)
	if err != nil {
		return "", fmt.Errorf("read the object %s: %w", name, err)
	}
	if err := schedule.CheckCommand(strings.TrimSpace(string(data))); err != nil {
		return fmt.Sprintf("the object %s: %s", name, err), nil
	}

	return "", nil
}

// noObject is the refusal of an object that the Object Store does not have.
func noObject(
	name string,
) string {
	return fmt.Sprintf("the object %s was not found: osapi client file upload stores one", name)
}

// build is the build of the object name. It reads the content one time for each
// digest.
func (l *lookups) build(
	ctx context.Context,
	name string,
) (install.Build, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	info, err := l.nc.ObjectInfo(ctx, l.bucket, name)
	if err != nil {
		return install.Build{}, fmt.Errorf("info of the object %s: %w", name, err)
	}
	if b, ok := l.builds[info.Digest]; ok {
		return b, nil
	}
	data, err := l.nc.ObjectGetBytes(ctx, l.bucket, name)
	if err != nil {
		return install.Build{}, fmt.Errorf("read the object %s: %w", name, err)
	}
	// An upload after the read of info is a new object, with its own digest.
	sum := sha256.New()
	sum.Write(data)
	b := install.BuildOf(readBuildInfo, data)
	l.builds[jetstream.GetObjectDigestValue(sum)] = b

	return b, nil
}
