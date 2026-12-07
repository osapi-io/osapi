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
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/behavior"
	behaviorHost "github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/exec"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/provider"
	diskProv "github.com/osapi-io/osapi/internal/provider/node/disk"
	nodeHost "github.com/osapi-io/osapi/internal/provider/node/host"
	"github.com/osapi-io/osapi/internal/provider/node/load"
	memProv "github.com/osapi-io/osapi/internal/provider/node/memory"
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

// ExportWriteStatusEvent exposes the private writeStatusEvent method for testing.
func ExportWriteStatusEvent(
	ctx context.Context,
	a *Agent,
	jobID string,
	event types.AgentJobStatus,
	data map[string]interface{},
) error {
	return a.writeStatusEvent(ctx, jobID, event, data)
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
	filterSubject string,
) error {
	return a.createConsumer(ctx, streamName, consumerName, filterSubject)
}

// ExportConsumerNamePrefix exposes the private consumerNamePrefix method for testing.
func ExportConsumerNamePrefix(
	a *Agent,
) string {
	return a.consumerNamePrefix()
}

// ExportHandleJobMessageJS exposes the private handleJobMessageJS method for testing.
func ExportHandleJobMessageJS(
	a *Agent,
	msg jetstream.Msg,
) error {
	return a.handleJobMessageJS(context.Background(), msg)
}

// SetDrainStuckAfter sets how long a drain waits before it reports the
// DrainStuck condition, and returns a func that restores it.
func SetDrainStuckAfter(
	d time.Duration,
) func() {
	prev := drainStuckAfter
	drainStuckAfter = d

	return func() { drainStuckAfter = prev }
}

// ExportDrainCondition exposes drainCondition for testing.
func ExportDrainCondition(
	a *Agent,
) job.Condition {
	return a.drainCondition()
}

// SetConsumerRetryInterval sets how long the agent waits before it tries
// again to create or bind a failed job consumer, and returns a func that
// restores it.
func SetConsumerRetryInterval(
	d time.Duration,
) func() {
	prev := consumerRetryInterval
	consumerRetryInterval = d

	return func() { consumerRetryInterval = prev }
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
) {
	a.writeSeen(ctx, machineID)
}

// ExportStartConsumers exposes startConsumers, the start of the job
// consumers at startup, for testing.
func ExportStartConsumers(
	a *Agent,
) {
	a.startConsumers()
}

// ExportCheckDrainFlag exposes the private checkDrainFlag method for testing.
func ExportCheckDrainFlag(
	ctx context.Context,
	a *Agent,
	machineID string,
) (bool, error) {
	return a.checkDrainFlag(ctx, machineID)
}

// ExportHandleDrainDetection exposes the private handleDrainDetection method for testing.
func ExportHandleDrainDetection(
	ctx context.Context,
	a *Agent,
	machineID string,
	hostname string,
) {
	a.handleDrainDetection(ctx, machineID, hostname)
}

// ExportWriteFacts exposes the private writeFacts method for testing.
func ExportWriteFacts(
	ctx context.Context,
	a *Agent,
	machineID string,
) {
	a.writeFacts(ctx, machineID)
}

// ExportStartFacts exposes the private startFacts method for testing.
func ExportStartFacts(
	ctx context.Context,
	a *Agent,
	machineID string,
) {
	a.startFacts(ctx, machineID)
}

// ExportFactsKey exposes the private factsKey function for testing.
func ExportFactsKey(
	machineID string,
) string {
	return factsKey(machineID)
}

// ExportWriteRegistration exposes the private writeRegistration method for testing.
func ExportWriteRegistration(
	ctx context.Context,
	a *Agent,
	machineID string,
	hostname string,
) {
	a.writeRegistration(ctx, machineID, hostname)
}

// ExportDeregister exposes the private deregister method for testing.
func ExportDeregister(
	a *Agent,
	machineID string,
) {
	a.deregister(context.Background(), machineID)
}

// ExportStartHeartbeat exposes the private startHeartbeat method for testing.
func ExportStartHeartbeat(
	ctx context.Context,
	a *Agent,
	machineID string,
	hostname string,
) {
	a.startHeartbeat(ctx, machineID, hostname)
}

// ExportRegistryKey exposes the private registryKey function for testing.
func ExportRegistryKey(
	machineID string,
) string {
	return registryKey(machineID)
}

// SetAgentMachineID sets the agent's machineID field for testing.
func SetAgentMachineID(
	a *Agent,
	machineID string,
) {
	a.machineID = machineID
}

// ExportFindPrevCondition exposes the private findPrevCondition function for testing.
func ExportFindPrevCondition(
	condType types.ConditionType,
	prev []job.Condition,
) *job.Condition {
	return findPrevCondition(condType, prev)
}

// ExportTransitionTime exposes the private transitionTime function for testing.
func ExportTransitionTime(
	condType types.ConditionType,
	newStatus bool,
	prev []job.Condition,
) time.Time {
	return transitionTime(condType, newStatus, prev)
}

// ExportEvaluateMemoryPressure exposes the private evaluateMemoryPressure function for testing.
func ExportEvaluateMemoryPressure(
	stats *memProv.Result,
	threshold int,
	prev []job.Condition,
) job.Condition {
	return evaluateMemoryPressure(stats, threshold, prev)
}

// ExportEvaluateHighLoad exposes the private evaluateHighLoad function for testing.
func ExportEvaluateHighLoad(
	loadAvg *load.Result,
	cpuCount int,
	multiplier float64,
	prev []job.Condition,
) job.Condition {
	return evaluateHighLoad(loadAvg, cpuCount, multiplier, prev)
}

// ExportEvaluateDiskPressure exposes the private evaluateDiskPressure function for testing.
func ExportEvaluateDiskPressure(
	disks []diskProv.Result,
	threshold int,
	prev []job.Condition,
) job.Condition {
	return evaluateDiskPressure(disks, threshold, prev)
}

// --- Package-level variable accessors for testing ---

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
	fn func([]byte, interface{}) error,
) {
	unmarshalJSON = fn
}

// ResetUnmarshalJSON restores the default unmarshalJSON function.
func ResetUnmarshalJSON() {
	unmarshalJSON = json.Unmarshal
}

// SetDefaultFactsInterval overrides the defaultFactsInterval for testing.
func SetDefaultFactsInterval(
	d time.Duration,
) {
	defaultFactsInterval = d
}

// ResetDefaultFactsInterval restores the default defaultFactsInterval.
func ResetDefaultFactsInterval() {
	defaultFactsInterval = 60 * time.Second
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

// SetHeartbeatInterval overrides the heartbeatInterval for testing.
func SetHeartbeatInterval(
	d time.Duration,
) {
	heartbeatInterval = d
}

// ResetHeartbeatInterval restores the default heartbeatInterval.
func ResetHeartbeatInterval() {
	heartbeatInterval = 10 * time.Second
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

// SetPreflightHost overrides the status file of the process, the user and
// the enabled list that preflight reads.
func SetPreflightHost(
	status string,
	current func() (*user.User, error),
	enabled func() ([]string, error),
) {
	procSelfStatus, currentUser, readEnabled = status, current, enabled
}

// ResetPreflight restores what preflight reads from the host.
func ResetPreflight() {
	lookupGroupID = user.LookupGroupId
	procSelfStatus = "/proc/self/status"
	currentUser = user.Current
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
) *job.FactsRegistration {
	return a.cachedFacts.Load()
}

// SetAgentCachedFacts sets the agent's cachedFacts field for testing.
func SetAgentCachedFacts(
	a *Agent,
	facts *job.FactsRegistration,
) {
	a.cachedFacts.Store(facts)
}

// ExportAgentFacts returns the facts that a behavior's host reads, for the
// agent a. A nil a is an agent that is not made yet.
func ExportAgentFacts(
	a *Agent,
) func() map[string]any {
	return (&agentFacts{agent: a}).get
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

// ExportRetryEnrollmentIfPending exposes the republish a pending agent performs
// on each heartbeat.
func ExportRetryEnrollmentIfPending(
	ctx context.Context,
	a *Agent,
) {
	a.retryEnrollmentIfPending(ctx)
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

// ExportStartEnrollmentListener exposes the private startEnrollmentListener method for testing.
func ExportStartEnrollmentListener(
	ctx context.Context,
	a *Agent,
) {
	a.startEnrollmentListener(ctx)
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
		exec:            exec.New(log),
		platform:        plat,
		container:       container,
		hostname:        "test-host",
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
	collectFactsFn = fn
}

// ResetCollectFactsFn puts back the fake facts that agent tests collect.
func ResetCollectFactsFn() {
	collectFactsFn = FakeFacts
}

// ExportCollectFacts collects the facts of this host with gohai.
func ExportCollectFacts(
	ctx context.Context,
) (*gohai.Facts, error) {
	return collectFacts(ctx)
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
						{Addr: "10.0.0.5", Family: "inet"},
						{Addr: "10.0.0.6", Family: "inet"},
						{Addr: "fe80::1", Family: "inet6"},
					},
				},
				{Name: "eth1", State: "down"},
				{
					Name: "wg0", State: "up",
					Addresses: []network.Address{{Addr: "fd00::2", Family: "inet6"}},
				},
				{
					Name: "eth2", State: "up",
					Addresses: []network.Address{{Addr: "192.168.1.2", Family: "inet"}},
				},
			},
			Routes: []network.Route{
				{
					Destination: "default",
					Family:      "inet",
					Gateway:     "10.0.0.1",
					Interface:   "eth0",
					Metric:      100,
				},
				{Destination: "10.0.0.0/24", Family: "inet", Interface: "eth0"},
				{Destination: "127", Family: "inet", Gateway: "127.0.0.1", Interface: "lo"},
				{Destination: "default", Family: "inet6", Gateway: "fe80::1", Interface: "eth0"},
			},
		},
	}, nil
}

func init() {
	collectFactsFn = FakeFacts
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
	facts *job.FactsRegistration,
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

// ExportStoreObjects is the object store that behaviors read, over store.
func ExportStoreObjects(
	store ObjectReader,
	bucket string,
) behaviorHost.Objects {
	return storeObjects{store: store, bucket: bucket}
}

// SignalRenamed tells the heartbeat of a that a hostname update completed.
func SignalRenamed(
	a *Agent,
) {
	a.renamed <- make(chan struct{})
}

// SetRenameWait sets how long a hostname update waits for the agent to
// register, and returns a func that puts it back.
func SetRenameWait(
	d time.Duration,
) func() {
	old := renameWait
	renameWait = d

	return func() { renameWait = old }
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

// ExportVerifyPin calls verifyPin.
func ExportVerifyPin(
	fingerprint string,
	certs []*x509.Certificate,
) error {
	return verifyPin(fingerprint, certs)
}

// AnswerRename does what the heartbeat does with a rename: it takes the
// rename of a, and closes it once the agent registered.
func AnswerRename(
	a *Agent,
) {
	close(<-a.renamed)
}

// NoteRename calls the private noteRename.
func NoteRename(
	a *Agent,
	req job.Request,
) {
	a.noteRename(req)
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
// sends its request, and returns a func that puts them back.
func SetJoinNATSFns(
	id func(avfs.VFS, string) (*identity.Identity, error),
	req func(context.Context, string, []nats.Option, string, []byte) ([]byte, error),
) func() {
	oldID, oldReq := getIdentity, natsRequest
	if id != nil {
		getIdentity = id
	}
	if req != nil {
		natsRequest = req
	}

	return func() { getIdentity, natsRequest = oldID, oldReq }
}

// The functions of a join and a renewal before a test swaps them.
var (
	origGetIdentity = getIdentity
	origNATSRequest = natsRequest
	origRenewNow    = renewNow
	origRenewCheck  = renewCheck
	origWriteCreds  = writeCreds
)

// ResetJoinNATSFns puts back how a join over NATS finds the host's identity
// and sends its request.
func ResetJoinNATSFns() {
	getIdentity, natsRequest = origGetIdentity, origNATSRequest
}

// ResetRenewFns puts back the time, the check interval and the write of a
// renewal.
func ResetRenewFns() {
	renewNow, renewCheck, writeCreds = origRenewNow, origRenewCheck, origWriteCreds
}

// SetNewNATSUser swaps how the agent makes its NATS user nkey, and returns a
// func that puts it back.
func SetNewNATSUser(
	fn func() ([]byte, string, error),
) func() {
	old := newNATSUser
	newNATSUser = fn

	return func() { newNATSUser = old }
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

// SetRenewFns swaps the time, the check interval and the write of a
// renewal, and returns a func that puts them back.
func SetRenewFns(
	now func() time.Time,
	check time.Duration,
	write func(context.Context, avfs.VFS, string, []byte, os.FileMode) error,
) func() {
	oldNow, oldCheck, oldWrite := renewNow, renewCheck, writeCreds
	if now != nil {
		renewNow = now
	}
	if check > 0 {
		renewCheck = check
	}
	if write != nil {
		writeCreds = write
	}

	return func() { renewNow, renewCheck, writeCreds = oldNow, oldCheck, oldWrite }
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

// ExportStartRenewal calls startRenewal, and waits for it to stop after
// ctx ends.
func ExportStartRenewal(
	ctx context.Context,
	a *Agent,
) {
	a.startRenewal(ctx)
	<-ctx.Done()
	a.wg.Wait()
}

// ExportMaxJobs is the max jobs that the agent runs with now.
func ExportMaxJobs(
	a *Agent,
) int {
	return a.appConfig.Agent.MaxJobs
}

// ExportApplyConfig calls applyConfig as the agent with machineID, and
// returns its labels and the config version that it applied.
func ExportApplyConfig(
	a *Agent,
	machineID string,
) (map[string]string, int) {
	a.machineID = machineID
	a.applyConfig(context.Background())

	return a.appConfig.Agent.Labels, a.configVersion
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
	a.configVersion = version
	a.noteRegistration(context.Background(), reg)
}

// ExportNoteFacts calls noteFacts on a with nc and the facts bucket.
func ExportNoteFacts(
	a *Agent,
	nc NATSClient,
	bucket string,
	machineID string,
	f job.FactsRegistration,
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
// against, in place of the system's, and returns a func that puts them back.
func SetJoinRoots(
	roots *x509.CertPool,
) func() {
	old := joinRoots
	joinRoots = roots

	return func() { joinRoots = old }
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

// TakeFactsReset is the interval that the facts loop has not read yet, and
// whether there is one.
func TakeFactsReset(
	a *Agent,
) (time.Duration, bool) {
	select {
	case d := <-a.factsReset:
		return d, true
	default:
		return 0, false
	}
}

// SendFactsReset gives the facts loop the interval d, as applyConfig does.
func SendFactsReset(
	a *Agent,
	d time.Duration,
) {
	a.factsReset <- d
}

// ExportNATSDialOptions calls natsDialOptions with the name of a rotation.
func ExportNATSDialOptions(
	conn config.NATSConnection,
) (string, []nats.Option, error) {
	return natsDialOptions("osapi-agent-rotate", conn)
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
) time.Duration {
	return keepAliveInterval(c)
}

// ExportFollowControllerKey exposes followControllerKey for testing.
func ExportFollowControllerKey(
	ctx context.Context,
	a *Agent,
) {
	a.followControllerKey(ctx)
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
) string {
	a.followNATSCert(ctx)

	return a.natsCertNext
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
) {
	a.reportPending(ctx)
}

// ExportFinishConfirm exposes finishConfirm for testing.
func ExportFinishConfirm(
	ctx context.Context,
	a *Agent,
	jobID string,
) error {
	return a.finishConfirm(ctx, jobID)
}

// ExportStartPendingReporter exposes startPendingReporter for testing, and
// gives what waits for it to stop.
func ExportStartPendingReporter(
	ctx context.Context,
	a *Agent,
) func() {
	a.startPendingReporter(ctx)

	return a.wg.Wait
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

// SetPendingReportInterval sets how often the reporter runs, for testing.
func SetPendingReportInterval(
	d time.Duration,
) {
	pendingReportInterval = d
}

// ResetPendingReportInterval puts back the interval of the reporter.
func ResetPendingReportInterval() {
	pendingReportInterval = 5 * time.Second
}

// SetConsumerFirstWait sets how long Start waits for the first create of
// each job consumer, and returns a func that restores it.
func SetConsumerFirstWait(
	d time.Duration,
) func() {
	prev := consumerFirstWait
	consumerFirstWait = d

	return func() { consumerFirstWait = prev }
}
