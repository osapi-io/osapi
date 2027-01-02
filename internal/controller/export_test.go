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
	"context"
	"debug/buildinfo"
	"io"
	"log/slog"
	"os"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/avfs/avfs"
	"github.com/labstack/echo/v5"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/controller/api"
	endpointserver "github.com/osapi-io/osapi/internal/controller/endpoint/server"
	buildEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/build"
	clusterEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/cluster"
	fileEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/file"
	healthEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/health"
	pkiEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/pki"
	secretEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/secret"
	"github.com/osapi-io/osapi/internal/controller/endpoints/telemetry"
	"github.com/osapi-io/osapi/internal/controller/health"
	"github.com/osapi-io/osapi/internal/controller/notify"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/job"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/natscallout"
	"github.com/osapi-io/osapi/internal/natsrevoke"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/signer"
	"github.com/osapi-io/osapi/internal/sinks"
	"github.com/osapi-io/osapi/internal/templates"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ExportNewMetricsProvider calls newMetricsProvider.
func ExportNewMetricsProvider(
	nc natsStatus,
	streamName string,
	kvBuckets []string,
	objBuckets []string,
	jc jobclient.JobClient,
	registryBucket string,
	host string,
	admissions admissionLister,
) *health.ClosureMetricsProvider {
	return newMetricsProvider(
		nc, streamName, kvBuckets, objBuckets, jc, registryBucket, host, admissions)
}

// ExportNewHealthChecker calls newHealthChecker.
func ExportNewHealthChecker(
	nc natsStatus,
	jobsBucket string,
) *health.NATSChecker {
	return newHealthChecker(nc, jobsBucket)
}

// ExportConfiguredKVBuckets calls configuredKVBuckets.
func ExportConfiguredKVBuckets(
	namespace string,
	cfg config.NATS,
) []string {
	return configuredKVBuckets(namespace, cfg)
}

// ExportConfiguredObjectBuckets calls configuredObjectBuckets.
func ExportConfiguredObjectBuckets(
	namespace string,
	cfg config.NATS,
) []string {
	return configuredObjectBuckets(namespace, cfg)
}

// ExportNewAuditStore calls newAuditStore.
func ExportNewAuditStore(
	ctx context.Context,
	log *slog.Logger,
	nc auditStreams,
	namespace string,
	cfg config.NATSAudit,
) (*audit.StreamStore, error) {
	return newAuditStore(ctx, log, nc, namespace, cfg)
}

// ExportNewSinks calls newSinks with no NATS, no resolver and no meter.
func ExportNewSinks(
	cfg config.Config,
	store *audit.StreamStore,
) (*sinks.Runner, error) {
	return newSinks(slog.Default(), nil, "ns", "state", cfg, store, nil, "controller-01", nil)
}

// ExportSinkStatus calls sinkStatus, and tells whether its answer is nil.
func ExportSinkStatus(
	sinks *sinks.Runner,
) bool {
	return sinkStatus(sinks) == nil
}

// ExportAuditConditions calls auditConditions with server, when it is not
// nil, and sinks.
func ExportAuditConditions(
	server *api.Server,
	sinks *sinks.Runner,
) func(ctx context.Context) []job.Condition {
	var p atomic.Pointer[api.Server]
	if server != nil {
		p.Store(server)
	}

	return auditConditions(&p, sinks)
}

// ExportOpenFileBuckets calls openFileBuckets.
func ExportOpenFileBuckets(
	ctx context.Context,
	log *slog.Logger,
	nc fileBuckets,
	namespace string,
	cfg config.NATS,
) (string, string) {
	return openFileBuckets(ctx, log, nc, namespace, cfg)
}

// ExportFileDeps calls fileDeps.
func ExportFileDeps(
	nc fileBuckets,
	objBucket string,
	stateBucket string,
	agents fileEndpoint.Agents,
	maxUpload int64,
) fileEndpoint.Deps {
	return fileDeps(nc, objBucket, stateBucket, agents, maxUpload)
}

// ExportSecretDeps calls secretDeps with the vaults.
func ExportSecretDeps(
	vaults *vault.Set,
) secretEndpoint.Deps {
	return secretDeps(handlerDeps{vaults: vaults})
}

// ExportHostnames calls hostnames with the admission watcher admissions and
// the job client jobs.
func ExportHostnames(
	admissions *admission.Watcher,
	jobs jobclient.JobClient,
) func(ctx context.Context) map[string]string {
	return hostnames(handlerDeps{admission: admissions, jobs: jobs})
}

// ExportPKIDeps calls pkiDeps with cfg and the job client jobs.
func ExportPKIDeps(
	cfg config.Config,
	jobs jobclient.JobClient,
) pkiEndpoint.Deps {
	return pkiDeps(handlerDeps{cfg: cfg, jobs: jobs})
}

// ExportExpiring calls expiring with the pki deps of cfg and the job client
// jobs.
func ExportExpiring(
	cfg config.Config,
	jobs jobclient.JobClient,
) func(context.Context) ([]healthEndpoint.Cert, error) {
	return expiring(pkiDeps(handlerDeps{cfg: cfg, jobs: jobs}))
}

// ExportMakeVaultKeys calls makeVaultKeys with the signer of the socket.
func ExportMakeVaultKeys(
	ctx context.Context,
	log *slog.Logger,
	socket string,
	specs []vault.Spec,
) error {
	return makeVaultKeys(ctx, log, &signer.Client{Socket: socket, Timeout: time.Minute}, specs)
}

// ExportHandlers calls handlers with the parts that a test sets.
func ExportHandlers(
	log *slog.Logger,
	cfg config.Config,
	auditStore audit.Store,
	nats fileBuckets,
	objBucket string,
) []func(e *echo.Echo) {
	return handlers(handlerDeps{
		log:        log,
		cfg:        cfg,
		auditStore: auditStore,
		nats:       nats,
		objBucket:  objBucket,
	})
}

// ExportSecretsDeps calls secretsDeps with vaults.
func ExportSecretsDeps(
	vaults *vault.Set,
) endpointserver.Secrets {
	return secretsDeps(handlerDeps{vaults: vaults})
}

// ExportConvertSubComponents calls convertSubComponents.
func ExportConvertSubComponents(
	src map[string]job.SubComponentInfo,
) map[string]health.SubComponentInfo {
	return convertSubComponents(src)
}

// ExportSubComponents is subComponents with the state of loops.
func ExportSubComponents(
	cfg config.Config,
	loops ...job.Loop,
) map[string]job.SubComponentInfo {
	return withLoops(subComponents(cfg), loops)
}

// ExportNotifier calls notifier.
func ExportNotifier(
	log *slog.Logger,
	cfg config.NotificationsConfig,
) (notify.Notifier, time.Duration) {
	return notifier(log, cfg)
}

// SetHostnameFn replaces the function that returns the name of the host.
func SetHostnameFn(
	fn func() (string, error),
) {
	hostnameFn = fn
}

// ResetHostnameFn puts back the function that returns the name of the host.
func ResetHostnameFn() {
	hostnameFn = os.Hostname
}

// SetIdentityFn replaces how the controller reads the machine ID of its host.
func SetIdentityFn(
	fn func(avfs.VFS, string) (*identity.Identity, error),
) {
	identityFn = fn
}

// ResetIdentityFn puts back how the controller reads that machine ID.
func ResetIdentityFn() {
	identityFn = identity.GetIdentity
}

// ExportProvided is the deps that the controller gives its reconcilers.
type ExportProvided = provided

// SetProvideFn replaces how the controller gives each reconciler its
// deps.
func SetProvideFn(
	fn func(provided) error,
) {
	provideFn = fn
}

// ExportProvide is provide.
func ExportProvide(
	d provided,
) error {
	return provide(d)
}

// ExportKeepCallout is keepCallout.
func ExportKeepCallout(
	ctx context.Context,
	svc natscallout.Service,
) *reconciler.Subscription {
	return keepCallout(ctx, slog.New(slog.DiscardHandler), config.Config{}, svc)
}

// SetNewManagerFn replaces how the controller makes the reconciler
// manager.
func SetNewManagerFn(
	fn func(reconciler.Config) (*reconciler.Manager, error),
) {
	newManagerFn = fn
}

// SetMeterProviderFn replaces the meter provider of the instruments of the
// controller.
func SetMeterProviderFn(
	fn func(*sdkmetric.MeterProvider) metric.MeterProvider,
) {
	meterProviderFn = fn
}

// origMeterProviderFn is the meter provider that ResetMeterProviderFn
// puts back.
var origMeterProviderFn = meterProviderFn

// ResetMeterProviderFn puts back the meter provider of the config.
func ResetMeterProviderFn() {
	meterProviderFn = origMeterProviderFn
}

// ResetReconcilerFns puts back the real Provide and New.
func ResetReconcilerFns() {
	provideFn = provide
	newManagerFn = reconciler.New
}

// SetExecutableFn replaces the function that returns the path of this binary.
func SetExecutableFn(
	fn func() (string, error),
) {
	executableFn = fn
}

// ResetExecutableFn puts back the function that returns the path of this
// binary.
func ResetExecutableFn() {
	executableFn = os.Executable
}

// ExportClusterDeps calls clusterDeps with store.
func ExportClusterDeps(
	log *slog.Logger,
	store *clusterspec.Store,
) clusterEndpoint.Deps {
	return clusterDeps(handlerDeps{log: log, cluster: store})
}

// ExportExtensionDeps calls extensionDeps with jobs, with
// controller.extensions.separate_approver set to separate.
func ExportExtensionDeps(
	jobs jobclient.JobClient,
	separate bool,
) {
	d := handlerDeps{log: slog.New(slog.DiscardHandler), jobs: jobs}
	d.cfg.Controller.Extensions.SeparateApprover = separate
	extensionDeps(d)
}

// ExportBinarySHA256 is binarySHA256.
func ExportBinarySHA256() string {
	return binarySHA256()
}

// ExportRunningBuild is runningBuild.
func ExportRunningBuild(
	log *slog.Logger,
) cluster.Build {
	return runningBuild(log)
}

// ExportRegisterTargetValidator calls registerTargetValidator.
func ExportRegisterTargetValidator(
	jobs jobclient.JobClient,
) {
	registerTargetValidator(jobs)
}

// ExportRegisterLookups calls registerLookups.
func ExportRegisterLookups(
	log *slog.Logger,
	jobs jobclient.JobClient,
	nc fileBuckets,
	bucket string,
) {
	registerLookups(log, jobs, nc, bucket)
}

// SetReadBuildInfo sets the reader of the build info of a binary.
func SetReadBuildInfo(
	fn func(r io.ReaderAt) (*debug.BuildInfo, error),
) {
	readBuildInfo = fn
}

// ResetReadBuildInfo puts back what SetReadBuildInfo replaced.
func ResetReadBuildInfo() {
	readBuildInfo = buildinfo.Read
}

// ExportRegisterHostnameValidator calls registerHostnameValidator.
func ExportRegisterHostnameValidator(
	log *slog.Logger,
	jobs jobclient.JobClient,
	keys jobclient.AgentKeyStore,
) {
	registerHostnameValidator(log, jobs, keys)
}

// ExportTraceReader calls traceReader.
func ExportTraceReader(
	log *slog.Logger,
	cfg config.TracingConfig,
) telemetry.TraceReader {
	return traceReader(log, cfg)
}

// ExportTLSOptions calls tlsOptions, with the journal of cfg.
func ExportTLSOptions(
	cfg config.Config,
) ([]api.Option, error) {
	return tlsOptions(context.Background(), Pending(cfg, slog.New(slog.DiscardHandler)), cfg)
}

// SetSeedTemplates swaps the template seeder.
func SetSeedTemplates(
	fn func(context.Context, *slog.Logger, templates.TemplateStore, string) error,
) {
	seedTemplates = fn
}

// ResetSeedTemplates puts back what SetSeedTemplates replaced.
func ResetSeedTemplates() {
	seedTemplates = origSeedTemplates
}

// ExportParseDurations calls parseDurations, and gives the agent TTL and the
// resync that it parsed.
func ExportParseDurations(
	cfg config.Config,
) (time.Duration, time.Duration, error) {
	d, err := parseDurations(cfg)

	return d.agentTTL, d.resync, err
}

// ExportJoinAgentUser calls joinAgentUser, which records each expiry in
// the bucket enrollment of kv.
func ExportJoinAgentUser(
	cfg config.Config,
	namespace string,
	kv natsrevoke.KV,
) (admission.AgentUser, admission.Mint, error) {
	d, err := parseDurations(cfg)
	if err != nil {
		return nil, nil, err
	}

	return joinAgentUser(cfg, d, namespace, kv, "enrollment")
}

// ExportCalloutService calls calloutService, with no watcher decisions.
func ExportCalloutService(
	cfg config.Config,
) error {
	d, err := parseDurations(cfg)
	if err != nil {
		return err
	}
	_, err = calloutService(cfg, d, "osapi", nil, nil, slog.Default())

	return err
}

// ExportCalloutConnect calls calloutConnect.
func ExportCalloutConnect(
	cfg config.Config,
) error {
	c, err := calloutConnect(context.Background(), slog.Default(), cfg)
	if err == nil {
		c.NC.Close()
	}

	return err
}

// SetCalloutConnect swaps the connection of the auth callout.
func SetCalloutConnect(
	fn func(context.Context, *slog.Logger, config.Config) (*natsclient.Client, error),
) {
	calloutConnect = fn
}

// ResetCalloutConnect puts back what SetCalloutConnect replaced.
func ResetCalloutConnect() {
	calloutConnect = origCalloutConnect
}

// ExportRevocationConnect calls revocationConnect.
func ExportRevocationConnect(
	cfg config.Config,
) error {
	c, err := revocationConnect(context.Background(), slog.Default(), cfg)
	if err == nil {
		c.NC.Close()
	}

	return err
}

// SetRevocationConnect swaps the connection of the NATS user revocation.
func SetRevocationConnect(
	fn func(context.Context, *slog.Logger, config.Config) (*natsclient.Client, error),
) {
	revocationConnect = fn
}

// ResetRevocationConnect puts back what SetRevocationConnect replaced.
func ResetRevocationConnect() {
	revocationConnect = origRevocationConnect
}

// ExportRecordPrivilegedRoles exposes recordPrivilegedRoles for testing.
func ExportRecordPrivilegedRoles(
	ctx context.Context,
	log *slog.Logger,
	store audit.Writer,
	roles map[types.Role]config.CustomRole,
) {
	recordPrivilegedRoles(ctx, log, store, roles)
}

// ExportStoreWarning calls storeWarning.
func ExportStoreWarning(
	used uint64,
	maxBytes int64,
) error {
	return storeWarning(used, maxBytes)
}

// ExportRegisterJobStoreMetrics calls registerJobStoreMetrics.
func ExportRegisterJobStoreMetrics(
	meter metric.Meter,
	nc natsStatus,
	jobsBucket string,
) error {
	return registerJobStoreMetrics(meter, nc, jobsBucket)
}

// ExportRegisterRolloutMetrics calls registerRolloutMetrics.
func ExportRegisterRolloutMetrics(
	meter metric.Meter,
	r health.Rollout,
) error {
	return registerRolloutMetrics(meter, r)
}

// ExportServedNATSCert is servedNATSCert.
func ExportServedNATSCert(
	cfg config.Config,
) func(context.Context) ([]byte, error) {
	return servedNATSCert(cfg)
}

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origSeedTemplates     = seedTemplates
	origCalloutConnect    = calloutConnect
	origRevocationConnect = revocationConnect
)

// SetListExtensions replaces the extensions of the binary of the
// controller.
func SetListExtensions(
	items []types.Extension,
) {
	listExtensions = func() []types.Extension { return items }
}

// ResetListExtensions puts extensions.List back.
func ResetListExtensions() {
	listExtensions = extensions.List
}

// ExportExtensionRefusal calls extensionRefusal.
func ExportExtensionRefusal(
	jobs jobclient.JobClient,
) func(ctx context.Context, name string) (string, error) {
	return extensionRefusal(jobs)
}

// ExportStartBuildKey calls startBuildKey with the signer of cfg, which
// writes the audit entry of each request to auditLog.
func ExportStartBuildKey(
	ctx context.Context,
	cfg config.Config,
	jobs jobclient.JobClient,
	hostname string,
	auditLog audit.Writer,
) (*buildkey.Key, error) {
	log := slog.New(slog.DiscardHandler)

	d, err := parseDurations(cfg)
	if err != nil {
		return nil, err
	}

	return startBuildKey(ctx, log, cfg, jobs, hostname, newSigner(log, cfg, d, auditLog))
}

// ExportBuildDeps calls buildDeps with the job client jobs, the build key
// key and the controller key controllerKey.
func ExportBuildDeps(
	jobs jobclient.JobClient,
	key buildEndpoint.Key,
	controllerKey buildEndpoint.Signer,
) buildEndpoint.Deps {
	return buildDeps(handlerDeps{jobs: jobs, buildKey: key, controllerKey: controllerKey})
}

// ExportVaultConditions calls vaultConditions, with the durations of cfg.
func ExportVaultConditions(
	set *vault.Set,
	cfg config.Config,
) (func(ctx context.Context) []job.Condition, error) {
	d, err := parseDurations(cfg)
	if err != nil {
		return nil, err
	}

	return vaultConditions(set, d), nil
}

// ExportAllConditions calls allConditions.
func ExportAllConditions(
	from ...func(ctx context.Context) []job.Condition,
) func(ctx context.Context) []job.Condition {
	return allConditions(from...)
}

// ExportRevocationConditions calls revocationConditions.
func ExportRevocationConditions(
	revoker *natsrevoke.Revoker,
) func(ctx context.Context) []job.Condition {
	return revocationConditions(revoker)
}
