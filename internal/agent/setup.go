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

package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"time"

	"github.com/avfs/avfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/family"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/container/docker"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/exec"
	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/telemetry/process"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ErrNotLinux is the error of Setup on a host that is not Linux: each
// provider reads and writes a Linux host, so the agent runs on Linux only.
var ErrNotLinux = errors.New("the agent runs on Linux only")

// detectFn and containerFn tell the platform of the host (injectable for
// testing).
var (
	detectFn    = family.Detect
	containerFn = func(ctx context.Context) bool { return inContainer(ctx, source.Sources{}) }
)

// inContainer reports whether the agent runs in a container, from gohai's
// virtualization collector: docker, podman, lxc, nspawn and the others of
// Ohai's cascade. A zero src is the real host.
func inContainer(
	ctx context.Context,
	src source.Sources,
) bool {
	facts, err := gohaiFacts(ctx, gohai.WithCollectors("virtualization"), gohai.WithSources(src))

	return err == nil && facts.Virtualization.InContainer()
}

// newGohaiFn is gohai.New, which a test replaces.
var newGohaiFn = gohai.New

// extensionKeysFn is facts.ExtensionKeys, which a test replaces.
var extensionKeysFn = facts.ExtensionKeys

// gohaiFacts collects the facts that opts select, until ctx ends. Then
// gohai returns the facts that it has.
func gohaiFacts(
	ctx context.Context,
	opts ...gohai.Option,
) (*gohai.Facts, error) {
	g, err := newGohaiFn(opts...)
	if err != nil {
		return nil, err
	}

	return g.Collect(ctx)
}

// Setup connects to NATS as cfg.Agent.NATS tells, and makes the provider of
// each operation for this host. The metrics of each call to NATS go to mp,
// which can be nil. It returns the agent and its connection. The
// caller closes the connection after the agent stops. On macOS it returns
// ErrNotLinux and connects to nothing.
func Setup(
	ctx context.Context,
	log *slog.Logger,
	fs avfs.VFS,
	cfg config.Config,
	mp *sdkmetric.MeterProvider,
) (*Agent, *client.Connection, error) {
	plat := detectFn()
	if plat == family.Darwin {
		return nil, nil, ErrNotLinux
	}
	// gohai refuses a gohai extension that breaks a rule of registration,
	// such as two with one name. Then each collection of the facts fails.
	if err := checkDisabled(cfg.Agent.Facts.Disabled); err != nil {
		return nil, nil, err
	}
	if _, err := newGohaiFn(
		gohai.WithCollectors(factNames(cfg.Agent.Facts.Disabled)...),
	); err != nil {
		return nil, nil, fmt.Errorf("the fact collectors of the agent: %w", err)
	}
	// The fact keys of the extensions: one with the name of a built-in key
	// would make two facts of one @fact. reference.
	if _, err := extensionKeysFn(); err != nil {
		return nil, nil, fmt.Errorf("the fact keys of the agent: %w", err)
	}
	cfg, err := joinNATS(ctx, log, fs, cfg)
	if err != nil {
		return nil, nil, err
	}
	namespace := cfg.Agent.NATS.Namespace
	timeout, terr := configDuration("controller.api.job_timeout", cfg.Controller.API.JobTimeout)
	execTimeout, eerr := configDuration("agent.exec.timeout", cfg.Agent.Exec.Timeout)
	delay, derr := configDuration("agent.pending.rescue_after", cfg.Agent.Pending.RescueAfter)
	if err := errors.Join(terr, eerr, derr); err != nil {
		return nil, nil, err
	}

	conn, err := client.Connect(
		ctx,
		log,
		cfg.Agent.NATS,
		bus.RoleAgent,
		cfg.NATS,
		timeout,
		validation.ResolveTarget,
		mp,
	)
	if err != nil {
		return nil, nil, err
	}

	execManager := exec.New(log, execTimeout)
	e := hostEnv{
		log:       log,
		fs:        fs,
		exec:      execManager,
		platform:  plat,
		container: containerFn(ctx),
		builds:    conn.Jobs,
	}
	e.fileStateBucket, e.objects = fileStores(conn.NATS, namespace, cfg.NATS)
	if e.fileStateBucket != "" {
		e.fileState = conn.NATS
	}

	hostProvider := e.host()
	diskProvider := e.disk()
	memoryProvider := e.memory()
	loadProvider := e.load()

	// A behavior's provider reads the agent's facts and its hostname now
	// through h.Facts and h.Hostname. The registry is made before the agent,
	// thus facts reads the agent when it is set below.
	facts := &agentFacts{}
	registry, providers := buildRegistry(e, facts)
	a := New(
		fs,
		cfg,
		log,
		conn.Jobs,
		job.ApplyNamespaceToInfraName(namespace, cfg.NATS.Stream.Name),
		hostProvider,
		diskProvider,
		memoryProvider,
		loadProvider,
		process.New(),
		registry,
		conn.RegistryBucket,
		conn.FactsBucket,
		execManager,
		conn.NATS,
	)
	facts.agent = a
	// The agent is in no group that reaches docker's socket, so it reads the
	// containers for an OOM kill as the docker behavior does: as root.
	a.containers, _ = providers.built[docker.Name].(docker.Provider)
	a.SetSubComponents(subComponents(cfg))
	// The agent starts and stops the units of the rescue, which run as root,
	// only through the broker, as calls of the behavior that made the change.
	// The confirm of a change that keeps a checkpoint of NetworkManager
	// destroys it with a step of the same broker.
	broker := privileged.NewClient(behavior.PlatformName(e.platform))
	a.SetPending(
		rescue.New(fs, nil).OnPlatform(e.platform).OnBroker(broker).OnRoot(broker),
		delay,
		e.fileState,
		e.fileStateBucket,
	)

	return a, conn, nil
}

// SubComponents returns the parts of the agent that its heartbeat and its
// metrics server report.
func (a *Agent) SubComponents() map[string]job.SubComponentInfo {
	return a.subComponents
}

// fileStores returns the file-state bucket and the objects that behaviors
// read, or neither if cfg names no Object Store or no file-state bucket: the
// agent runs without the file operations then. It does not ask NATS for them,
// because a NATS that restarts while the agent starts has them for the next job.
func fileStores(
	store ObjectReader,
	namespace string,
	cfg config.NATS,
) (string, host.Objects) {
	if cfg.Objects.Bucket == "" || cfg.FileState.Bucket == "" {
		return "", nil
	}

	return job.ApplyNamespaceToInfraName(namespace, cfg.FileState.Bucket),
		storeObjects{
			store:  store,
			bucket: job.ApplyNamespaceToInfraName(namespace, cfg.Objects.Bucket),
		}
}

// ObjectReader reads the objects of the Object Store bucket. A
// *natsclient.Client is one.
type ObjectReader interface {
	ObjectGetBytes(ctx context.Context, bucket string, name string) ([]byte, error)
	ObjectInfo(ctx context.Context, bucket string, name string) (*jetstream.ObjectInfo, error)
	// JetStream is the API of the connection, whose Object Store streams
	// an object, which the client does not wrap.
	JetStream() (jetstream.JetStream, error)
}

// storeObjects is the object store of the fleet as behaviors read it.
type storeObjects struct {
	store  ObjectReader
	bucket string
}

// Object is the content of the object name and its content type, from the
// Osapi-Content-Type header that the upload gave it: raw when it has none.
func (o storeObjects) Object(
	ctx context.Context,
	name string,
) ([]byte, types.ContentType, error) {
	content, err := o.store.ObjectGetBytes(ctx, o.bucket, name)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return nil, "", fmt.Errorf("object %q: %w", name, behavior.ErrNotFound)
	}
	if err != nil {
		return nil, "", fmt.Errorf("object %q: %w", name, err)
	}
	info, err := o.store.ObjectInfo(ctx, o.bucket, name)
	if err != nil {
		return nil, "", fmt.Errorf("info of object %q: %w", name, err)
	}

	return content, contentTypeOf(info), nil
}

// contentTypeOf is the content type of the object of info, from the
// Osapi-Content-Type header that the upload gave it: raw when it has none.
func contentTypeOf(
	info *jetstream.ObjectInfo,
) types.ContentType {
	if ct := info.Headers.Get("Osapi-Content-Type"); ct != "" {
		return types.ContentType(ct)
	}

	return types.ContentRaw
}

// Open streams the object name, through the object reader of nats.go,
// which fails at the end when the content does not have the digest of the
// object. The read is the span objectstore.read, which ends when the
// caller closes the reader.
func (o storeObjects) Open(
	ctx context.Context,
	name string,
) (io.ReadCloser, int64, types.ContentType, error) {
	ctx, span := otel.Tracer("osapi-agent").Start(ctx, "objectstore.read",
		trace.WithAttributes(attribute.String("osapi.object.bucket", o.bucket),
			attribute.String("osapi.object.name", name)))
	r, err := o.open(ctx, name)
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
		span.End()

		return nil, 0, "", err
	}
	info, err := r.Info()
	if err != nil {
		// The reader read nothing, and Open gives the error of the info.
		_ = r.Close()
		span.SetStatus(codes.Error, err.Error())
		span.End()

		return nil, 0, "", fmt.Errorf("info of object %q: %w", name, err)
	}
	span.SetAttributes(attribute.Int64("osapi.object.size", int64(info.Size)))

	return spanReader{ReadCloser: r, span: span}, int64(info.Size), contentTypeOf(info), nil
}

// open is the reader of the object name of the bucket.
func (o storeObjects) open(
	ctx context.Context,
	name string,
) (jetstream.ObjectResult, error) {
	js, err := o.store.JetStream()
	if err != nil {
		return nil, fmt.Errorf("object %q: %w", name, err)
	}
	store, err := js.ObjectStore(ctx, o.bucket)
	if err != nil {
		return nil, fmt.Errorf("object %q: %w", name, err)
	}
	r, err := store.Get(ctx, name)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return nil, fmt.Errorf("object %q: %w", name, behavior.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("object %q: %w", name, err)
	}

	return r, nil
}

// spanReader is a reader whose span records an error of a read, and ends
// at the close.
type spanReader struct {
	io.ReadCloser
	span trace.Span
}

// Read reads the object, and records an error but io.EOF on the span.
func (s spanReader) Read(
	p []byte,
) (int, error) {
	n, err := s.ReadCloser.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		s.span.SetStatus(codes.Error, err.Error())
	}

	return n, err
}

// Close closes the reader and ends the span.
func (s spanReader) Close() error {
	defer s.span.End()

	return s.ReadCloser.Close()
}

// subComponents returns the parts of the agent that its heartbeat reports.
func subComponents(
	cfg config.Config,
) map[string]job.SubComponentInfo {
	enabledOrDisabled := func(enabled bool) string {
		if enabled {
			return "ok"
		}

		return "disabled"
	}

	return map[string]job.SubComponentInfo{
		"agent.facts":     {Status: "ok"},
		"agent.heartbeat": {Status: "ok"},
		"agent.pki":       {Status: "ok"},
		"agent.metrics": {
			Status:  enabledOrDisabled(cfg.Agent.Metrics.Enabled),
			Address: cfg.Agent.Metrics.Address(),
			URL:     cfg.Agent.Metrics.URL,
		},
	}
}

// buildRegistry makes the processor of each job category, with the providers
// of e, and registers each one. It also gives the provider of each behavior.
func buildRegistry(
	e hostEnv,
	facts *agentFacts,
) (*ProviderRegistry, *BehaviorProviders) {
	r := NewProviderRegistry()

	r.Register("node", NewNodeProcessor(e.log))

	// Behaviors run beside the categories above.
	// Each builds its own provider for this platform from what it declares.
	h := newBehaviorHost(e, facts)
	behaviorProviders := BuildBehaviorProviders(h, e.log)
	r.Register(job.CategoryBehavior,
		NewBehaviorProcessor(behaviorProviders, e.log, facts.refused))
	r.RegisterTakes(job.CategoryBehavior, behaviorProviders.Takes)

	return r, behaviorProviders
}

// newBehaviorHost is the host that the provider of each behavior gets. A
// provider reads the agent's facts, its hostname now and its machine ID as
// h.Facts, h.Hostname and h.MachineID, so a rename reaches the next job, and
// the machine ID that Start reads reaches each job.
func newBehaviorHost(
	e hostEnv,
	facts *agentFacts,
) host.Host {
	h := host.Host{
		Platform:  behavior.PlatformName(e.platform),
		Container: e.container,
		Hostname:  facts.hostname,
		MachineID: facts.machineID,
		Logger:    e.log,
		FS:        e.fs,
		Exec:      e.exec,
		// A method that runs a caller's command, such as command exec or
		// docker exec, reads the enabled list of the broker at each call.
		CommandEnabled: func() bool {
			names, err := readEnabled()

			return err == nil && slices.Contains(names, "command")
		},
		FileState:       e.fileState,
		FileStateBucket: e.fileStateBucket,
		Objects:         e.objects,
		Builds:          e.builds,
		Facts:           facts.get,
		Now:             time.Now,
		ListenICMP:      host.ListenICMP,
	}
	// The root broker runs each declared call and each privileged step.
	broker := privileged.NewClient(h.Platform)
	h.Root, h.Escalator = broker, broker

	return h
}
