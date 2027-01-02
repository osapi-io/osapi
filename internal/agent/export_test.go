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
	"crypto/x509"
	"encoding/json"
	"log/slog"
	"os"
	osexec "os/exec"
	"os/user"
	"sync"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/cpu"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/hostname"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/initd"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/kernel"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/network"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/packagemgr"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/virtualization"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/behavior"
	behaviorHost "github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/container/docker"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/exec"
	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/provider"
	diskProv "github.com/osapi-io/osapi/internal/provider/node/disk"
	nodeHost "github.com/osapi-io/osapi/internal/provider/node/host"
	"github.com/osapi-io/osapi/internal/provider/node/load"
	memProv "github.com/osapi-io/osapi/internal/provider/node/memory"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/secret/seal"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ExportProcessJobOperation exposes the private processJobOperation method for testing.
func ExportProcessJobOperation(
	a *Agent,
	req job.Request,
) (json.RawMessage, error) {
	return a.processJobOperation(context.Background(), req)
}

// ExportHandleJobMessage exposes the private handleJobMessage method for testing.
func ExportHandleJobMessage(
	ctx context.Context,
	a *Agent,
	msg jetstream.Msg,
) error {
	return a.handleJobMessage(ctx, msg)
}

// ExportExtractChanged exposes the private extractChanged function for testing.
func ExportExtractChanged(
	data json.RawMessage,
) *bool {
	return extractChanged(data)
}

// ExportConsumeJobs exposes the private consumeJobs method for testing.
func ExportConsumeJobs(
	ctx context.Context,
	a *Agent,
	machineID string,
	kind types.JobType,
) {
	a.consumeJobs(ctx, machineID, kind)
}

// ErrGivenBack is errGivenBack, the error of a job of _any that the agent
// gives back.
var ErrGivenBack = errGivenBack

// ExportJobConsumers exposes the private jobConsumers method for testing.
func ExportJobConsumers(
	a *Agent,
	machineID string,
	kind types.JobType,
) []string {
	consumers := a.jobConsumers(machineID, kind)
	names := make([]string, 0, len(consumers))
	for _, c := range consumers {
		names = append(names, c.name)
	}

	return names
}

// ExportCreateConsumer exposes the private createConsumer method for testing.
func ExportCreateConsumer(
	ctx context.Context,
	a *Agent,
	streamName string,
	consumerName string,
	filterSubjects []string,
	maxWaiting int,
) error {
	return a.createConsumer(ctx, streamName, consumerSpec{
		name: consumerName, filters: filterSubjects, maxWaiting: maxWaiting,
	})
}

// ExportConsumerNamePrefix exposes the private consumerNamePrefix method for testing.
func ExportConsumerNamePrefix(
	a *Agent,
) string {
	return a.consumerNamePrefix()
}

// SetDrainStuckAfter sets how long a drain waits before it reports the
// DrainStuck condition.
func SetDrainStuckAfter(
	d time.Duration,
) {
	drainStuckAfter = d
}

// ResetDrainStuckAfter puts back what SetDrainStuckAfter replaced.
func ResetDrainStuckAfter() {
	drainStuckAfter = origDrainStuckAfter
}

// ExportDrainCondition exposes drainCondition for testing.
func ExportDrainCondition(
	a *Agent,
) job.Condition {
	return a.drainCondition()
}

// SetConsumerRetryInterval sets how long the agent waits before it tries
// again to create or bind a failed job consumer.
func SetConsumerRetryInterval(
	d time.Duration,
) {
	consumerRetryInterval = d
}

// ResetConsumerRetryInterval puts back what SetConsumerRetryInterval replaced.
func ResetConsumerRetryInterval() {
	consumerRetryInterval = origConsumerRetryInterval
}

// ExportConsumersCondition exposes consumersCondition for testing.
func ExportConsumersCondition(
	a *Agent,
) job.Condition {
	return a.consumersCondition()
}

// ExportWaitConsumers waits for each consumer goroutine of the agent.
func ExportWaitConsumers(
	a *Agent,
) {
	a.consumerWg.Wait()
}

// ExportWriteSeen exposes writeSeen for testing.
func ExportWriteSeen(
	ctx context.Context,
	a *Agent,
	machineID string,
) error {
	a.machineID = machineID

	return a.writeSeen(ctx)
}

// ExportStartConsumers exposes startConsumers, the start of the job
// consumers at startup, for testing.
func ExportStartConsumers(
	a *Agent,
) {
	a.startConsumers()
}

// ExportHandleDrainDetection exposes the private handleDrainDetection method for testing.
func ExportHandleDrainDetection(
	ctx context.Context,
	a *Agent,
	machineID string,
	hostname string,
) error {
	// finishDrain runs with the ctx of the agent.
	if a.ctx == nil {
		a.ctx = ctx
	}

	return a.handleDrainDetection(ctx, machineID, hostname)
}

// ExportWriteFacts exposes the private writeFacts method for testing.
func ExportWriteFacts(
	ctx context.Context,
	a *Agent,
	machineID string,
) error {
	a.machineID = machineID

	return a.writeFacts(ctx)
}

// ExportFactsInterval is the interval of the facts that the config gives now.
func ExportFactsInterval(
	a *Agent,
) (time.Duration, error) {
	return a.currentFactsInterval()
}

// ExportFactsRun is one run of agent-facts, with the interval until the next.
func ExportFactsRun(
	ctx context.Context,
	a *Agent,
) (time.Duration, error) {
	return a.collectFacts(ctx)
}

// ExportWriteRegistration exposes the private writeRegistration method for
// testing, after the read of the programs of the host, as a heartbeat does.
func ExportWriteRegistration(
	ctx context.Context,
	a *Agent,
	machineID string,
	hostname string,
) error {
	a.machineID = machineID
	a.setHostname(hostname)
	a.refreshPrograms()

	return a.writeRegistration(ctx)
}

// ExportDeregister exposes the private deregister method for testing.
func ExportDeregister(
	a *Agent,
	machineID string,
) {
	a.machineID = machineID
	a.deregister(context.Background())
}

// ExportHeartbeat is one run of agent-heartbeat.
func ExportHeartbeat(
	ctx context.Context,
	a *Agent,
) error {
	return a.heartbeat(ctx)
}

// ExportStartLoops starts the loops of a with ctx as the ctx of the agent.
func ExportStartLoops(
	ctx context.Context,
	a *Agent,
) error {
	a.ctx = ctx

	return a.startLoops(ctx)
}

// ExportStopLoops stops the loops of a, and waits for what its wait group
// counts. The ctx of the agent must have ended.
func ExportStopLoops(
	a *Agent,
) {
	a.loops.Stop(context.Background())
	a.wg.Wait()
}

// ExportLoops are the loops that a runs.
func ExportLoops(
	a *Agent,
) []job.Loop {
	return a.loops.Loops()
}

// ExportFollowConfig is one run of agent-config.
func ExportFollowConfig(
	ctx context.Context,
	a *Agent,
) error {
	a.ctx = ctx

	return a.followConfig(ctx)
}

// ExportFollow is one run of agent-follow, and the next NATS certificate that
// the registration reports after it.
func ExportFollow(
	ctx context.Context,
	a *Agent,
) (string, error) {
	err := a.follow(ctx)

	return *a.natsCertNext.Load(), err
}

// SetNewManagerFn replaces how the agent makes the manager of its loops.
func SetNewManagerFn(
	fn func(
		reconciler.Config,
		map[*reconciler.Definition]reconciler.Step,
	) (*reconciler.Manager, error),
) {
	newManagerFn = fn
}

// ResetNewManagerFn puts back how the agent makes that manager.
func ResetNewManagerFn() {
	newManagerFn = reconciler.NewSteps
}

// SetAgentMachineID sets the agent's machineID field for testing.
func SetAgentMachineID(
	a *Agent,
	machineID string,
) {
	a.machineID = machineID
}

// --- Package-level variable accessors for testing ---

// SetAgentConditionSources gives the agent the providers and the CPU
// count that the heartbeat reads for its conditions.
func SetAgentConditionSources(
	a *Agent,
	mem memProv.Provider,
	ld load.Provider,
	dk diskProv.Provider,
	cpus int,
) {
	a.memoryProvider = mem
	a.loadProvider = ld
	a.diskProvider = dk
	a.cpuCount.Store(int64(cpus))
}

// ResetAgentConditions forgets the conditions of the agent's last
// heartbeat. With known, the agent takes none as holding, so a condition
// that the next heartbeat finds true starts an event of the timeline.
// Without it, the next heartbeat is the baseline and starts none.
func ResetAgentConditions(
	a *Agent,
	known bool,
) {
	a.prevConditions = nil
	a.seen.conditions = nil
	if known {
		a.seen.conditions = map[string]bool{}
	}
}

// SetMarshalJSON overrides the marshalJSON function for testing.
func SetMarshalJSON(
	fn func(interface{}) ([]byte, error),
) {
	marshalJSON = fn
}

// ResetMarshalJSON restores the default marshalJSON function.
func ResetMarshalJSON() {
	marshalJSON = json.Marshal
}

// SetUnmarshalJSON overrides the unmarshalJSON function for testing.
func SetUnmarshalJSON(
	fn func([]byte, any) error,
) {
	unmarshalJSON = fn
}

// ResetUnmarshalJSON restores the default unmarshalJSON function.
func ResetUnmarshalJSON() {
	unmarshalJSON = json.Unmarshal
}

// SetInProgressInterval overrides the InProgress keepalive interval for
// testing. Zero restores deriving it from the consumer's AckWait.
func SetInProgressInterval(
	d time.Duration,
) {
	inProgressInterval = d
}

// ResetInProgressInterval restores deriving the InProgress keepalive
// interval from the consumer's AckWait.
func ResetInProgressInterval() {
	inProgressInterval = 0
}

// ExportStartInProgressKeepAlive exposes the private startInProgressKeepAlive
// method for testing.
func ExportStartInProgressKeepAlive(
	ctx context.Context,
	a *Agent,
	msg jetstream.Msg,
) func() {
	return a.startInProgressKeepAlive(ctx, msg)
}

// ExportKeepAlive runs the loop of the keepalive in the caller's goroutine.
func ExportKeepAlive(
	ctx context.Context,
	a *Agent,
	msg jetstream.Msg,
	interval time.Duration,
	stop <-chan struct{},
) {
	a.keepAlive(ctx, msg, interval, stop)
}

// SetGetAgentHostnameFn overrides the getAgentHostnameFn for testing.
func SetGetAgentHostnameFn(
	fn func(string) (string, error),
) {
	getAgentHostnameFn = fn
}

// ResetGetAgentHostnameFn restores the default getAgentHostnameFn.
func ResetGetAgentHostnameFn() {
	getAgentHostnameFn = job.GetAgentHostname
}

// ExportLoadAgentKeys exposes loadAgentKeys for testing.
func ExportLoadAgentKeys(
	ctx context.Context,
	log *slog.Logger,
	keys *pki.Manager,
	load func() error,
) error {
	return loadAgentKeys(ctx, log, keys, load)
}

// GetAgentHostname returns the agent's hostname field for testing.
func GetAgentHostname(
	a *Agent,
) string {
	return a.currentHostname()
}

// SetAgentLogger sets the logger of a, for a test that reads what it logs.
func SetAgentLogger(
	a *Agent,
	logger *slog.Logger,
) {
	a.logger = logger
}

// SetAgentHostname sets the agent's hostname field for testing.
func SetAgentHostname(
	a *Agent,
	hostname string,
) {
	a.setHostname(hostname)
}

// SetLookupGroupID overrides how preflight names a group.
func SetLookupGroupID(
	fn func(string) (*user.Group, error),
) {
	lookupGroupID = fn
}

// SetPreflightHost overrides the user and the enabled list that preflight
// reads.
func SetPreflightHost(
	current func() (*user.User, error),
	enabled func() ([]string, error),
) {
	currentUser, readEnabled = current, enabled
}

// SetFileLabel overrides how preflight reads the SELinux label of a file.
func SetFileLabel(
	fn func(string) (string, error),
) {
	fileLabel = fn
}

// SelinuxLabel is the reader of the SELinux label of a file.
var SelinuxLabel = selinuxLabel

// Xattr is the reader of an extended attribute of a file.
var Xattr = xattr

// ResetPreflight restores what preflight reads from the host.
func ResetPreflight() {
	lookupGroupID = user.LookupGroupId
	currentUser = user.Current
	fileLabel = selinuxLabel
	readEnabled = func() ([]string, error) {
		return privileged.ReadEnabled(privileged.EnabledPath)
	}
}

// --- Field accessors for Agent struct ---

// GetAgentAppConfig returns the agent's appConfig field for testing.
func GetAgentAppConfig(
	a *Agent,
) config.Config {
	return a.appConfig
}

// SetAgentAppConfig sets the agent's appConfig field for testing.
// Also re-registers the node processor so that label changes are picked up
// by subsequent ExportProcessNodeOperation calls.
func SetAgentAppConfig(
	a *Agent,
	cfg config.Config,
) {
	a.appConfig = cfg
	// Re-register the node processor with the updated config so that
	// label/config-dependent dispatch picks up the change.
	if a.registry != nil {
		a.registry.processors["node"] = NewNodeProcessor(a.logger)
	}
}

// SetAgentProcessorOnce makes the agent's next job of category return err,
// and puts back the category's processor after it.
func SetAgentProcessorOnce(
	a *Agent,
	category string,
	err error,
) {
	orig := a.registry.processors[category]
	a.registry.processors[category] = func(context.Context, job.Request) (json.RawMessage, error) {
		a.registry.processors[category] = orig

		return nil, err
	}
}

// ExportGetHostProvider returns the host provider from the registry for testing.
// Satisfies the TestProviderFactoryMethods suite.
func ExportGetHostProvider(
	a *Agent,
) nodeHost.Provider {
	return a.hostProvider
}

// ExportGetDiskProvider returns the disk provider from the registry for testing.
func ExportGetDiskProvider(
	a *Agent,
) diskProv.Provider {
	return a.diskProvider
}

// ExportGetMemProvider returns the mem provider from the registry for testing.
func ExportGetMemProvider(
	a *Agent,
) memProv.Provider {
	return a.memoryProvider
}

// ExportGetLoadProvider returns the load provider from the registry for testing.
func ExportGetLoadProvider(
	a *Agent,
) load.Provider {
	return a.loadProvider
}

// GetAgentCachedFacts returns the agent's cachedFacts field for testing.
func GetAgentCachedFacts(
	a *Agent,
) *types.Facts {
	return a.cachedFacts.Load()
}

// SetAgentCachedFacts sets the agent's cachedFacts field for testing.
func SetAgentCachedFacts(
	a *Agent,
	facts *types.Facts,
) {
	a.cachedFacts.Store(facts)
}

// ExportAgentFacts returns the facts that a behavior's host reads, for the
// agent a. A nil a is an agent that is not made yet.
func ExportAgentFacts(
	a *Agent,
) func() *types.Facts {
	return (&agentFacts{agent: a}).get
}

// ExportAgentHostname returns the hostname that a behavior's host reads,
// for the agent a. A nil a is an agent that is not made yet.
func ExportAgentHostname(
	a *Agent,
) func() string {
	return (&agentFacts{agent: a}).hostname
}

// ExportNewBehaviorHost is the host that the behaviors of the agent a get,
// on a host with no file state. A nil a is an agent that is not made yet.
func ExportNewBehaviorHost(
	a *Agent,
) behaviorHost.Host {
	e := hostEnv{log: slog.Default(), fs: memfs.New()}

	return newBehaviorHost(e, &agentFacts{agent: a})
}

// ExportAgentMachineID returns the machine ID that a behavior's host reads,
// for the agent a. A nil a is an agent that is not made yet.
func ExportAgentMachineID(
	a *Agent,
) func() string {
	return (&agentFacts{agent: a}).machineID
}

// GetAgentState returns the agent's state field for testing.
func GetAgentState(
	a *Agent,
) types.AgentState {
	return a.State()
}

// SetAgentState sets the agent's state field for testing.
func SetAgentState(
	a *Agent,
	state types.AgentState,
) {
	a.setState(state)
}

// SetAgentLifecycle sets the agent's ctx/cancel and consumerCtx/consumerCancel for testing.
func SetAgentLifecycle(
	ctx context.Context,
	consumerCtx context.Context,
	a *Agent,
	cancel context.CancelFunc,
	consumerCancel context.CancelFunc,
) {
	a.ctx = ctx
	a.cancel = cancel
	a.consumerCtx = consumerCtx
	a.consumerCancel = consumerCancel
}

// GetAgentWG returns the agent's wg field for testing (as a pointer to allow Wait).
func WaitAgentWG(
	a *Agent,
) {
	a.wg.Wait()
}

// SetGetIdentityFn overrides the getIdentityFn variable for testing.
func SetGetIdentityFn(
	fn func(avfs.VFS, string) (*identity.Identity, error),
) {
	getIdentityFn = fn
}

// ResetGetIdentityFn restores the default getIdentityFn variable.
func ResetGetIdentityFn() {
	getIdentityFn = identity.GetIdentity
}

// ExportHandlePKIEnrollment exposes the private handlePKIEnrollment method for testing.
func ExportHandlePKIEnrollment(
	ctx context.Context,
	a *Agent,
) error {
	return a.handlePKIEnrollment(ctx)
}

// GetAgentPKIManager returns the agent's pkiManager field for testing.
func GetAgentPKIManager(
	a *Agent,
) *pki.Manager {
	return a.pkiManager
}

// SetAgentPKIManager sets the agent's pkiManager field for testing.
func SetAgentPKIManager(
	a *Agent,
	m *pki.Manager,
) {
	a.pkiManager = m
}

// ExportPublishEnrollmentRequest exposes the private publishEnrollmentRequest method for testing.
func ExportPublishEnrollmentRequest(
	ctx context.Context,
	a *Agent,
) error {
	return a.publishEnrollmentRequest(ctx)
}

// ExportEnroll is one run of agent-enroll, which keeps answer.
func ExportEnroll(
	ctx context.Context,
	a *Agent,
	answer *reconciler.Subscription,
) error {
	return a.enroll(ctx, answer)
}

// SetMarshalJSONEnrollment overrides the marshalJSONEnrollment function for testing.
func SetMarshalJSONEnrollment(
	fn func(interface{}) ([]byte, error),
) {
	marshalJSONEnrollment = fn
}

// ResetMarshalJSONEnrollment restores the default marshalJSONEnrollment function.
func ResetMarshalJSONEnrollment() {
	marshalJSONEnrollment = json.Marshal
}

// ExportUnwrapJobEnvelope exposes the private unwrapJobEnvelope method for testing.
func ExportUnwrapJobEnvelope(
	a *Agent,
	data []byte,
) ([]byte, error) {
	return a.unwrapJobEnvelope(data)
}

// ExportServeEnrollment exposes the private serveEnrollment method for testing.
func ExportServeEnrollment(
	ctx context.Context,
	a *Agent,
) (*nats.Subscription, error) {
	return a.serveEnrollment(ctx)
}

// ExportHandleEnrollmentResponse exposes the private handleEnrollmentResponse method for testing.
func ExportHandleEnrollmentResponse(
	ctx context.Context,
	a *Agent,
	msg *nats.Msg,
) {
	a.handleEnrollmentResponse(ctx, msg)
}

// ExportClassifyProviderError exposes the classification that turns a provider's
// error into the code a response carries.
func ExportClassifyProviderError(
	err error,
) job.ErrorCode {
	return classifyProviderError(err)
}

// SetLookPath overrides how MissingPrograms finds a program.
func SetLookPath(
	fn func(string) (string, error),
) {
	lookPath = fn
}

// ResetLookPath restores the PATH lookup.
func ResetLookPath() {
	lookPath = osexec.LookPath
}

// ExportProviders makes each provider of a host with the given platform, and
// returns them by area.
func ExportProviders(
	log *slog.Logger,
	plat string,
	container bool,
	fileState provider.FileState,
) map[string]any {
	e := hostEnv{
		log:             log,
		fs:              memfs.New(),
		exec:            exec.New(log, 10*time.Minute),
		platform:        plat,
		container:       container,
		fileState:       fileState,
		fileStateBucket: "file-state",
	}

	return map[string]any{
		"host":   e.host(),
		"disk":   e.disk(),
		"memory": e.memory(),
		"load":   e.load(),
	}
}

// SetPlatformFns replaces the functions that tell the platform of the host.
func SetPlatformFns(
	detect func() string,
	container func() bool,
) {
	detectFn = detect
	containerFn = func(context.Context) bool { return container() }
}

// ExportInContainer tells whether the host of src is a container.
func ExportInContainer(
	ctx context.Context,
	src source.Sources,
) bool {
	return inContainer(ctx, src)
}

// ExportGohaiFacts collects the facts that opts select.
func ExportGohaiFacts(
	ctx context.Context,
	opts ...gohai.Option,
) (*gohai.Facts, error) {
	return gohaiFacts(ctx, opts...)
}

// SetCollectFactsFn replaces how the agent collects facts.
func SetCollectFactsFn(
	fn func(ctx context.Context) (*gohai.Facts, error),
) {
	collectFactsFn = func(ctx context.Context, _ []string) (*gohai.Facts, error) { return fn(ctx) }
}

// SetCollectFactsNamesFn replaces how the agent collects facts, with the
// names of the collectors that the agent gives.
func SetCollectFactsNamesFn(
	fn func(ctx context.Context, names []string) (*gohai.Facts, error),
) {
	collectFactsFn = fn
}

// ResetCollectFactsFn puts back the fake facts that agent tests collect,
// and a host with no units.
func ResetCollectFactsFn() {
	SetCollectFactsFn(FakeFacts)
	ResetCollectUnitsFn()
}

// defaultCollectUnitsFn is how the agent reads the units, kept before a
// test replaces it.
var defaultCollectUnitsFn = collectUnitsFn

// noUnits is a host with no units.
func noUnits(
	context.Context,
) (*gohai.Facts, error) {
	return &gohai.Facts{}, nil
}

// SetCollectUnitsFn replaces how the agent reads the units.
func SetCollectUnitsFn(
	fn func(ctx context.Context) (*gohai.Facts, error),
) {
	collectUnitsFn = fn
}

// ResetCollectUnitsFn puts back the host with no units that agent tests
// read: no agent test reads the units of the host it runs on.
func ResetCollectUnitsFn() {
	SetCollectUnitsFn(noUnits)
}

// ExportCollectUnits reads the units of this host with gohai.
func ExportCollectUnits(
	ctx context.Context,
) (*gohai.Facts, error) {
	return defaultCollectUnitsFn(ctx)
}

// SetContainers gives a the provider of docker that reads its containers.
func SetContainers(
	a *Agent,
	p docker.Provider,
) {
	a.containers = p
}

// ExportNoteWorkloads reads the workloads of a, and writes an event for
// each OOM kill since the last read.
func ExportNoteWorkloads(
	a *Agent,
) {
	a.noteWorkloads(context.Background())
}

// ExportCollectFacts collects the facts of this host with gohai, less the
// collectors of disabled.
func ExportCollectFacts(
	ctx context.Context,
	disabled []string,
) (*gohai.Facts, error) {
	return collectFacts(ctx, factNames(disabled))
}

// FakeFacts are the facts an agent test collects: a Linux host with eth0
// up, eth1 down and lo, a default route, and two IPv6 routes. No agent
// test reads the host it runs on.
func FakeFacts(context.Context) (*gohai.Facts, error) {
	return &gohai.Facts{
		Kernel:     &kernel.Info{Machine: "x86_64", Release: "5.15.0-91-generic"},
		Hostname:   &hostname.Info{FQDN: "default-hostname.local"},
		CPU:        &cpu.Info{Count: 4},
		Init:       &initd.Info{Name: "systemd"},
		PackageMgr: &packagemgr.Info{Name: "apt"},
		Virtualization: &virtualization.Info{
			Systems: map[string]string{"docker": "guest"},
		},
		Network: &network.Info{
			DefaultInterface: "eth0",
			Interfaces: []network.Interface{
				{Name: "lo", State: "up", Flags: []string{"up", "loopback"}},
				{
					Name: "eth0", State: "up", MAC: "02:42:ac:11:00:02", Flags: []string{"up"},
					Addresses: []network.Address{
						{Addr: "192.0.2.5", Family: "inet"},
						{Addr: "192.0.2.6", Family: "inet"},
						{Addr: "fe80::1", Family: "inet6"},
					},
				},
				{Name: "eth1", State: "down"},
				{
					Name: "wg0", State: "up",
					Addresses: []network.Address{{Addr: "2001:db8::2", Family: "inet6"}},
				},
				{
					Name: "eth2", State: "up",
					Addresses: []network.Address{{Addr: "198.51.100.2", Family: "inet"}},
				},
			},
			Routes: []network.Route{
				{
					Destination: "default",
					Family:      "inet",
					Gateway:     "192.0.2.1",
					Interface:   "eth0",
					Metric:      100,
				},
				{Destination: "192.0.2.0/24", Family: "inet", Interface: "eth0"},
				{Destination: "127", Family: "inet", Gateway: "127.0.0.1", Interface: "lo"},
				{Destination: "default", Family: "inet6", Gateway: "fe80::1", Interface: "eth0"},
			},
		},
	}, nil
}

func init() {
	ResetCollectFactsFn()
}

// defaultDetectFn and defaultContainerFn are the functions that setup.go
// gives detectFn and containerFn, kept before a test replaces them.
var (
	defaultDetectFn    = detectFn
	defaultContainerFn = containerFn
)

// ResetPlatformFns puts back the functions that tell the platform of the host.
func ResetPlatformFns() {
	detectFn = defaultDetectFn
	containerFn = defaultContainerFn
}

// ExportDefaultContainerFn calls the containerFn that setup.go gives.
func ExportDefaultContainerFn(
	ctx context.Context,
) bool {
	return defaultContainerFn(ctx)
}

// ExportIdentityAttrs gives a the hostname, machine ID and facts that it
// would resolve at startup, and returns the span attributes for its jobs.
func ExportIdentityAttrs(
	a *Agent,
	hostname string,
	machineID string,
	facts *types.Facts,
) []attribute.KeyValue {
	a.setHostname(hostname)
	a.machineID = machineID
	a.cachedFacts.Store(facts)

	return a.identityAttrs()
}

// ExportRecordOutcome exposes recordOutcome for testing.
func ExportRecordOutcome(
	span trace.Span,
	response job.Response,
	requestType types.JobType,
) {
	recordOutcome(span, response, requestType)
}

// SetProcessGroups overrides the groups of the agent for testing.
func SetProcessGroups(
	fn func() ([]int, error),
) {
	processGroups = fn
}

// ResetProcessGroups restores the groups of the agent.
func ResetProcessGroups() {
	processGroups = defaultProcessGroups
}

// ExportDefaultProcessGroups exposes defaultProcessGroups for testing.
var ExportDefaultProcessGroups = defaultProcessGroups

// SetGetgroups overrides os.Getgroups for testing.
func SetGetgroups(
	fn func() ([]int, error),
) {
	getgroups = fn
}

// ResetGetgroups restores os.Getgroups.
func ResetGetgroups() {
	getgroups = os.Getgroups
}

// ExportFileStores is the file-state bucket and the objects of cfg, over
// store.
func ExportFileStores(
	store ObjectReader,
	namespace string,
	cfg config.NATS,
) (string, behaviorHost.Objects) {
	return fileStores(store, namespace, cfg)
}

// ExportStoreObjects is the object store that behaviors read, over store.
func ExportStoreObjects(
	store ObjectReader,
	bucket string,
) behaviorHost.Objects {
	return storeObjects{store: store, bucket: bucket}
}

// SetRenameWait sets how long a hostname update waits for the agent to
// register.
func SetRenameWait(
	d time.Duration,
) {
	renameWait = d
}

// ResetRenameWait puts back what SetRenameWait replaced.
func ResetRenameWait() {
	renameWait = origRenameWait
}

// ExportNoteRename exposes the private noteRename for testing, and reports
// whether the heartbeat has a rename to read.
func ExportNoteRename(
	a *Agent,
	req job.Request,
) bool {
	a.noteRename(req)

	return len(a.renamed) == 1
}

// HoldConsumers gives a one running consumer, which a drain waits for
// until release is called.
func HoldConsumers(
	a *Agent,
) (release func()) {
	wg := &sync.WaitGroup{}
	wg.Add(1)
	a.lifecycleMu.Lock()
	a.consumerCancel = func() {}
	a.consumerSetWg = wg
	a.lifecycleMu.Unlock()

	var once sync.Once

	return func() { once.Do(wg.Done) }
}

// AnswerRename does what the heartbeat does with a rename: it takes the
// rename of a, and closes it once the agent registered.
func AnswerRename(
	a *Agent,
) {
	close(<-a.renamed)
}

// ExportJoinNATS calls joinNATS.
func ExportJoinNATS(
	ctx context.Context,
	log *slog.Logger,
	fs avfs.VFS,
	cfg config.Config,
) (config.Config, error) {
	return joinNATS(ctx, log, fs, cfg)
}

// SetJoinNATSFns swaps how a join over NATS finds the host's identity and
// sends its request.
func SetJoinNATSFns(
	id func(avfs.VFS, string) (*identity.Identity, error),
	req func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error),
) {
	if id != nil {
		getIdentity = id
	}
	if req != nil {
		natsRequest = req
	}
}

// The functions of a join and a renewal before a test swaps them.
var (
	origGetIdentity = getIdentity
	origNATSRequest = natsRequest
	origRenewNow    = renewNow
	origWriteCreds  = writeCreds
)

// ResetJoinNATSFns puts back how a join over NATS finds the host's identity
// and sends its request.
func ResetJoinNATSFns() {
	getIdentity, natsRequest = origGetIdentity, origNATSRequest
}

// ResetRenewFns puts back the time and the write of a renewal.
func ResetRenewFns() {
	renewNow, writeCreds = origRenewNow, origWriteCreds
}

// SetNewNATSUser swaps how the agent makes its NATS user nkey.
func SetNewNATSUser(
	fn func() ([]byte, string, error),
) {
	newNATSUser = fn
}

// ResetNewNATSUser puts back what SetNewNATSUser replaced.
func ResetNewNATSUser() {
	newNATSUser = origNewNATSUser
}

// ExportLifecycle calls lifecycle, as the agent with machineID and hostname.
func ExportLifecycle(
	a *Agent,
	machineID string,
	hostname string,
	event string,
	message string,
) {
	a.machineID = machineID
	a.setHostname(hostname)
	a.lifecycle(context.Background(), event, message)
}

// ExportVersionOrUnknown calls versionOrUnknown.
func ExportVersionOrUnknown(
	a *Agent,
) string {
	return a.versionOrUnknown()
}

// SetRenewFns swaps the time and the write of a renewal.
func SetRenewFns(
	now func() time.Time,
	write func(context.Context, avfs.VFS, string, []byte, os.FileMode) error,
) {
	if now != nil {
		renewNow = now
	}
	if write != nil {
		writeCreds = write
	}
}

// ExportRenewIfDue calls renewIfDue with the join that key_dir keeps, as
// the agent with machineID.
func ExportRenewIfDue(
	a *Agent,
	machineID string,
) error {
	a.machineID = machineID
	s, err := readJoin(a.appFs, a.appConfig.Agent.PKI.KeyDir)
	if err != nil {
		return err
	}

	return a.renewIfDue(context.Background(), s)
}

// ExportMaxJobs is the max jobs that the agent runs with now.
func ExportMaxJobs(
	a *Agent,
) int {
	return a.appConfig.Agent.MaxJobs
}

// ExportApplyConfig calls applyConfig as the agent with machineID, and
// returns its labels, the config version that it applied and its error.
func ExportApplyConfig(
	a *Agent,
	machineID string,
) (map[string]string, int, error) {
	a.machineID = machineID
	err := a.applyConfig(context.Background())

	return a.appConfig.Agent.Labels, a.configVersion, err
}

// ExportNoteRegistration calls noteRegistration on a with nc and the
// registry bucket, at config version.
func ExportNoteRegistration(
	a *Agent,
	nc NATSClient,
	bucket string,
	version int,
	reg job.AgentRegistration,
) {
	a.machineID = reg.MachineID
	a.natsClient = nc
	a.registryBucket = bucket
	reg.ConfigVersion = version
	a.noteRegistration(context.Background(), reg)
}

// ExportNoteFacts calls noteFacts on a with nc and the facts bucket.
func ExportNoteFacts(
	a *Agent,
	nc NATSClient,
	bucket string,
	machineID string,
	f types.Facts,
) {
	a.machineID = machineID
	a.natsClient = nc
	a.factsBucket = bucket
	a.noteFacts(context.Background(), machineID, f)
}

// ExportHandleJobMessageJSWith is ExportHandleJobMessageJS with ctx as the
// context of the consumer set.
func ExportHandleJobMessageJSWith(
	ctx context.Context,
	a *Agent,
	msg jetstream.Msg,
) error {
	return a.handleJobMessageJS(ctx, msg)
}

// SetJoinRoots sets the roots that a join checks the NATS server's chain
// against, in place of the system's.
func SetJoinRoots(
	roots *x509.CertPool,
) {
	joinRoots = roots
}

// ResetJoinRoots puts back what SetJoinRoots replaced.
func ResetJoinRoots() {
	joinRoots = origJoinRoots
}

// ExportBuiltProviders is every provider built, in the order of the registry.
func ExportBuiltProviders(
	bp *BehaviorProviders,
) []any {
	all := make([]any, 0, len(bp.built))
	for _, b := range behavior.All() {
		if p, ok := bp.built[b.Name]; ok {
			all = append(all, p)
		}
	}

	return all
}

// SetAppFs gives the agent the file system fs.
func SetAppFs(
	a *Agent,
	fs avfs.VFS,
) {
	a.appFs = fs
}

// ExportNATSDialOptions calls natsDialOptions with the name of a rotation.
func ExportNATSDialOptions(
	fs avfs.VFS,
	conn config.NATSConnection,
) (string, *natsclient.Options, error) {
	return natsDialOptions(fs, "osapi-agent-rotate", conn)
}

// ExportOpenJob calls openJob.
func ExportOpenJob(
	a *Agent,
	req job.Request,
) (*seal.Opener, error) {
	return a.openJob(req)
}

// ExportKeepAliveInterval exposes the private keepAliveInterval for testing.
func ExportKeepAliveInterval(
	c config.AgentConsumer,
) (time.Duration, error) {
	return keepAliveInterval(c)
}

// ExportFollowControllerKey exposes followControllerKey for testing.
func ExportFollowControllerKey(
	ctx context.Context,
	a *Agent,
) error {
	return a.followControllerKey(ctx)
}

// ExportLoadNextControllerKey exposes loadNextControllerKey for testing.
func ExportLoadNextControllerKey(
	a *Agent,
	keyDir string,
) error {
	return a.loadNextControllerKey(keyDir)
}

// ExportControllerKeys exposes controllerKeys for testing.
func ExportControllerKeys(
	a *Agent,
) (string, string) {
	return a.controllerKeys()
}

// ExportFollowNATSCert exposes followNATSCert for testing, and returns the
// next NATS certificate that the registration reports after it.
func ExportFollowNATSCert(
	ctx context.Context,
	a *Agent,
) (string, error) {
	return a.followNATSCert(ctx)
}

// SetFactsBucket sets the facts bucket of a for testing. An empty bucket is
// an agent that keeps its facts only in memory.
func SetFactsBucket(
	a *Agent,
	bucket string,
) {
	a.factsBucket = bucket
}

// ExportConsumerFailed records a failure of the consumer name of the set
// gen, as a consumer goroutine does.
func ExportConsumerFailed(
	a *Agent,
	name string,
	gen uint64,
	err error,
) {
	a.consumerFailed(name, gen, "failed", err)
}

// ExportConsumerRecovered clears the failure of the consumer name of the set
// gen, as a consumer goroutine does when it runs or stops.
func ExportConsumerRecovered(
	a *Agent,
	name string,
	gen uint64,
) {
	a.consumerRecovered(name, gen)
}

// origJobTimeout is the longest that a job runs, before a test swaps it.
var origJobTimeout = jobTimeout

// SetJobTimeoutFn swaps the longest that a job runs.
func SetJobTimeoutFn(
	d time.Duration,
) {
	jobTimeout = d
}

// ResetJobTimeoutFn puts back the longest that a job runs.
func ResetJobTimeoutFn() {
	jobTimeout = origJobTimeout
}

// ExportRedeliverLater exposes the private redeliverLater for testing.
func ExportRedeliverLater(
	ctx context.Context,
	a *Agent,
	msg jetstream.Msg,
	err error,
) error {
	return a.redeliverLater(ctx, msg, err)
}

// ExportJobDeadline exposes the private jobDeadline for testing.
func ExportJobDeadline(
	a *Agent,
) (time.Duration, error) {
	return a.jobDeadline()
}

// origProcessors are the processors that SetAgentProcessorFn swapped, by
// agent and category, for ResetAgentProcessorFn.
var origProcessors = map[*Agent]map[string]ProcessorFunc{}

// SetAgentProcessorFn makes fn the processor of the agent's category.
func SetAgentProcessorFn(
	a *Agent,
	category string,
	fn ProcessorFunc,
) {
	if origProcessors[a] == nil {
		origProcessors[a] = map[string]ProcessorFunc{}
	}
	if _, ok := origProcessors[a][category]; !ok {
		origProcessors[a][category] = a.registry.processors[category]
	}
	a.registry.processors[category] = fn
}

// ResetAgentProcessorFn puts back each processor of a that
// SetAgentProcessorFn swapped.
func ResetAgentProcessorFn(
	a *Agent,
) {
	for category, fn := range origProcessors[a] {
		a.registry.processors[category] = fn
	}
	delete(origProcessors, a)
}

// ExportReportPending exposes reportPending for testing.
func ExportReportPending(
	ctx context.Context,
	a *Agent,
) error {
	return a.reportPending(ctx)
}

// ExportFinishConfirm exposes finishConfirm for testing.
func ExportFinishConfirm(
	ctx context.Context,
	a *Agent,
	jobID string,
) error {
	return a.finishConfirm(ctx, jobID)
}

// ExportPendingJob exposes pendingJob for testing.
func ExportPendingJob(
	a *Agent,
	jobID string,
) *rescue.Job {
	return a.pendingJob(jobID, nil)
}

// ExportSettle exposes settle for testing.
func ExportSettle(
	ctx context.Context,
	a *Agent,
	files []rescue.File,
	job string,
) error {
	return a.settle(ctx, files, job, false)
}

// SetConsumerFirstWait sets how long Start waits for the first create of
// each job consumer.
func SetConsumerFirstWait(
	d time.Duration,
) {
	consumerFirstWait = d
}

// ResetConsumerFirstWait puts back what SetConsumerFirstWait replaced.
func ResetConsumerFirstWait() {
	consumerFirstWait = origConsumerFirstWait
}

// ExportReadJob is readJob, whether req is a read of a behavior.
func ExportReadJob(
	req job.Request,
) bool {
	return readJob(req)
}

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origDrainStuckAfter       = drainStuckAfter
	origConsumerRetryInterval = consumerRetryInterval
	origRenameWait            = renameWait
	origNewNATSUser           = newNATSUser
	origJoinRoots             = joinRoots
	origConsumerFirstWait     = consumerFirstWait
)

// SetNewGohaiFn replaces gohai.New, for a test of the gohai that it refuses.
func SetNewGohaiFn(
	fn func(opts ...gohai.Option) (*gohai.Gohai, error),
) {
	newGohaiFn = fn
}

// ResetNewGohaiFn puts gohai.New back.
func ResetNewGohaiFn() {
	newGohaiFn = gohai.New
}

// SetExtensionKeysErr makes facts.ExtensionKeys fail with err, for a test
// of the keys that it refuses.
func SetExtensionKeysErr(
	err error,
) {
	extensionKeysFn = func() ([]facts.ExtensionKey, error) { return nil, err }
}

// ResetExtensionKeysErr puts facts.ExtensionKeys back.
func ResetExtensionKeysErr() {
	extensionKeysFn = facts.ExtensionKeys
}

// ExportFactsCondition is the FactsIncomplete condition of a.
func ExportFactsCondition(
	a *Agent,
) job.Condition {
	return a.factsCondition()
}

// SetIncompleteFacts sets the reason of the FactsIncomplete condition of a,
// as a run of its facts does.
func SetIncompleteFacts(
	a *Agent,
	reason string,
) {
	a.incompleteFacts.Store(&reason)
}

// SetCachedCgroup sets the cgroup facts of the last facts of a.
func SetCachedCgroup(
	a *Agent,
	cg *job.Cgroup,
) {
	a.cachedCgroup.Store(cg)
}

// ExportRefused calls a.refused.
func ExportRefused(
	a *Agent,
	name string,
) string {
	return a.refused(name)
}

// ExportAgentRefused returns the refusal of the extensions that a
// behavior's processor reads, for the agent a. A nil a is an agent that is
// not made yet.
func ExportAgentRefused(
	a *Agent,
) func(name string) string {
	return (&agentFacts{agent: a}).refused
}

// SetDenied sets the deny list of the extensions that the agent read.
func SetDenied(
	a *Agent,
	list []types.ExtensionDenial,
) {
	a.denied.Store(&list)
}

// ExportEnabledFacts calls a.enabledFacts.
func ExportEnabledFacts(
	a *Agent,
) []string {
	return a.enabledFacts()
}

// ExportBinarySum calls binarySum with fs.
func ExportBinarySum(
	fs avfs.VFS,
) string {
	return binarySum(fs)
}

// SetExecutable replaces how the agent finds the path of its binary.
func SetExecutable(
	fn func() (string, error),
) {
	executable = fn
}

// ResetExecutable puts os.Executable back.
func ResetExecutable() {
	executable = os.Executable
}

// SetBinarySum sets the SHA-256 of the binary of the agent, which Start
// reads.
func SetBinarySum(
	a *Agent,
	sum string,
) {
	a.binarySum = sum
}

// ExportClaim records that a takes the job id, and tells whether a did not
// run it already.
func ExportClaim(
	a *Agent,
	id string,
) bool {
	return a.claim(id)
}

// ExportTrack records that a runs the job id of operation, a job of the
// system or not.
func ExportTrack(
	a *Agent,
	id string,
	operation string,
	system bool,
) {
	a.track(id, operation, system)
}

// SetAgentStarted marks a as started, so its stop leaves the registry.
func SetAgentStarted(
	a *Agent,
) {
	a.started = true
}

// ExportUntrack records that the job id ended.
func ExportUntrack(
	a *Agent,
	id string,
) {
	a.untrack(id)
}

// EndSignaled is whether the end of a job is signaled, and no wait took it.
func EndSignaled(
	a *Agent,
) bool {
	a.runningMu.Lock()
	defer a.runningMu.Unlock()

	return len(a.endedLocked()) > 0
}

// SetAgentCordoned marks a as cordoned for its upgrade, or not.
func SetAgentCordoned(
	a *Agent,
	cordoned bool,
) {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	a.cordoned = cordoned
}

// AgentCordoned is whether a is cordoned for its upgrade, and whether its
// consumers run.
func AgentCordoned(
	a *Agent,
) (cordoned bool, consuming bool) {
	a.lifecycleMu.RLock()
	defer a.lifecycleMu.RUnlock()

	return a.cordoned, a.consumerCancel != nil
}

// StopAgentContext cancels the context of a, as its stop does.
func StopAgentContext(
	a *Agent,
) {
	a.cancel()
}
