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

package validation

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-playground/validator/v10"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/sync/singleflight"

	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// AgentTarget holds the routing-relevant fields of an active agent.
type AgentTarget struct {
	MachineID string
	Hostname  string
	State     types.AgentState
	Labels    map[string]string
	// Verified reports whether the registration behind this target was signed
	// by the key stored for its machine ID. Only a verified target is
	// resolvable: an unverified registration is not an error, it simply does
	// not decide where work goes. True when the controller is not enforcing.
	Verified bool
	// Signed reports whether the key that the controller admitted for the
	// machine signed the registration. One that is signed and not verified has
	// a hostname that the controller did not take, so only its machine ID
	// names it.
	Signed bool
	// HeldBy is the machine ID of the different admitted machine that has
	// Hostname, or empty.
	HeldBy string
	// Platform is the platform of the host as gohai's family.Detect names
	// it, such as debian or darwin, or empty when it is not known.
	Platform string
}

// AgentLister returns active agents with their hostnames and labels.
type AgentLister func(ctx context.Context) ([]AgentTarget, error)

// tracerName names the spans of the target checks in a trace.
const tracerName = "osapi-validation"

// The spans of a registry read by the target checks, by what the read is
// for: a refresh when a rule validates a target, such as valid_target, and
// one when a hostname is resolved to the machine ID a subject routes to.
const (
	spanValidate = "validate.target"
	spanResolve  = "target.resolve"
)

// enforceVerified gates whether an unverified registration is allowed to
// decide where work goes.
//
// Enforcement is a property of the controller, not of each target, so it lives
// here once rather than as a flag every caller has to set correctly. Off leaves
// resolution exactly as it was before registrations were signed, which is what
// FR-009 requires of an upgrade: nothing starts refusing work at a moment the
// operator did not choose.
//
// Each request reads it, so it is atomic: a test or a reload that sets it
// while a request runs is not a data race.
var enforceVerified atomic.Bool

// SetEnforceVerifiedRegistrations turns registration verification on for target
// resolution. Called once at startup, when the controller has a key store to
// verify against.
func SetEnforceVerifiedRegistrations(
	enforce bool,
) {
	enforceVerified.Store(enforce)
}

// resolvable reports whether a target may be routed to.
func resolvable(
	a AgentTarget,
) bool {
	return a.Verified || !enforceVerified.Load()
}

// targets is the agent list of the cache, with each agent keyed by its
// hostname and by its machine ID, so a check of a hostname or a machine
// ID is a lookup by key, not a walk of each agent of the fleet.
type targets struct {
	list        []AgentTarget
	byHostname  map[string][]AgentTarget
	byMachineID map[string][]AgentTarget
}

// targetsOf is list with its keys.
func targetsOf(
	list []AgentTarget,
) *targets {
	t := &targets{
		list:        list,
		byHostname:  make(map[string][]AgentTarget, len(list)),
		byMachineID: make(map[string][]AgentTarget, len(list)),
	}
	for _, a := range list {
		t.byHostname[a.Hostname] = append(t.byHostname[a.Hostname], a)
		// The signature is enough for a machine ID, whatever the hostname is.
		// A hostname that the controller did not take is not the machine's, so
		// this entry has none: no token scope that names it covers the machine.
		if a.Signed && !a.Verified {
			a.Verified, a.Hostname = true, ""
		}
		t.byMachineID[a.MachineID] = append(t.byMachineID[a.MachineID], a)
	}

	return t
}

// labelSegmentRe matches a NATS subject-safe segment of a label key or value.
var labelSegmentRe = pattern.New(`^[a-zA-Z0-9_-]+$`)

// The cache of the agent list. cacheMu guards each of these and the lister,
// and is never held over a read of the registry: a read in progress does not
// stop a hit in the cache. A failed read is kept for failTTL, so a registry
// that is down costs one read in that time, not one for each request.
var (
	cacheMu      sync.Mutex
	agentLister  AgentLister
	cachedAgents *targets
	cacheExpiry  time.Time
	errCached    error
	errExpiry    time.Time
	cacheTTL     = 5 * time.Second
	failTTL      = time.Second
	// refresh makes the requests that find the cache expired at the same
	// time share one read of the registry.
	refresh      singleflight.Group
	registerOnce sync.Once
	// generation counts the calls of RegisterTargetValidator. A read that
	// a former lister started does not fill the cache of a new one, and a
	// request does not wait on it.
	generation uint64
)

// RegisterTargetValidator registers the valid_target custom validator and
// sets the AgentLister it uses. Call this at API server startup after the
// job client is created, or in test SetupSuite to inject a mock.
func RegisterTargetValidator(
	lister AgentLister,
) {
	registerOnce.Do(func() {
		// Cannot error: tag is non-empty and function is non-nil.
		_ = instance.RegisterValidationCtx("valid_target", validTarget)
	})
	// Reset cache so the new lister is used immediately.
	cacheMu.Lock()
	agentLister = lister
	generation++
	cachedAgents, cacheExpiry = nil, time.Time{}
	errExpiry = time.Time{}
	cacheMu.Unlock()
}

// AgentCache is the cache of the agent list of this process, for the
// agent-cache reconciler.
type AgentCache struct{}

// ForgetAgent drops the cached agent list when the list that the last read
// gave does not have the registration of machineID: one with hostname, or
// none when registered is false. A read of the registry that is in progress
// then fills no cache. A registration that only reports again drops
// nothing. It reports whether it dropped a live list: a list that no request
// read, or that a drop or the TTL ended, has nothing to drop.
func (AgentCache) ForgetAgent(
	machineID string,
	hostname string,
	registered bool,
) bool {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if cachedAgents == nil {
		return false
	}
	i := slices.IndexFunc(cachedAgents.list,
		func(a AgentTarget) bool { return a.MachineID == machineID })
	if (i >= 0) == registered && (i < 0 || cachedAgents.list[i].Hostname == hostname) {
		return false
	}
	generation++
	live := time.Now().Before(cacheExpiry)
	cacheExpiry = time.Time{}

	return live
}

// lister is the AgentLister that RegisterTargetValidator set, or nil.
func lister() AgentLister {
	cacheMu.Lock()
	defer cacheMu.Unlock()

	return agentLister
}

// getAgents returns the cached agent list, refreshing from NATS when
// the cache has expired.
func getAgents(
	ctx context.Context,
	purpose string,
	target string,
) (*targets, error) {
	agents, _, err := agentsFor(ctx, purpose, target, false)

	return agents, err
}

// agentsFor is the agent list, and whether it came from the cache. fresh
// reads the registry even when the cache has not expired.
func agentsFor(
	ctx context.Context,
	purpose string,
	target string,
	fresh bool,
) (*targets, bool, error) {
	cacheMu.Lock()
	now := time.Now()
	if !fresh && now.Before(cacheExpiry) {
		agents := cachedAgents
		cacheMu.Unlock()

		return agents, true, nil
	}
	if !fresh && now.Before(errExpiry) {
		err := errCached
		cacheMu.Unlock()

		return nil, false, err
	}
	list, gen := agentLister, generation
	cacheMu.Unlock()

	// The read is shared, so it does not end with the first request: each
	// request waits for it only as long as its own context lasts.
	ch := refresh.DoChan(strconv.FormatUint(gen, 10), func() (any, error) {
		return readAgents(context.WithoutCancel(ctx), list, gen, purpose, target)
	})
	select {
	case r := <-ch:
		agents, _ := r.Val.(*targets)

		return agents, false, r.Err
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
}

// readAgents reads the registry with list and keeps the result in the
// cache: the agents, or the failure for failTTL. A read of a former
// generation keeps nothing.
func readAgents(
	ctx context.Context,
	list AgentLister,
	gen uint64,
	purpose string,
	target string,
) (*targets, error) {
	// A refresh reads the registry, so it has a span that says why: the
	// agent.list under it would otherwise look like any other.
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, purpose,
		trace.WithAttributes(
			attribute.String("osapi.target", target),
		),
	)
	defer span.End()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	read, err := list(ctx)
	err = opspan.Status(span, err)
	agents := targetsOf(read)

	cacheMu.Lock()
	defer cacheMu.Unlock()
	if gen != generation {
		return agents, err
	}
	if err != nil {
		errCached = err
		errExpiry = time.Now().Add(failTTL)

		return nil, err
	}
	cachedAgents = agents
	cacheExpiry = time.Now().Add(cacheTTL)
	errExpiry = time.Time{}

	return agents, nil
}

// matchAgents reports whether match finds an agent for target. A miss in the
// cached list reads the registry again before it refuses: an agent that
// registered, or took a new hostname, after the cache was filled is found.
func matchAgents(
	ctx context.Context,
	target string,
	match func(*targets) bool,
) bool {
	agents, cached, err := agentsFor(ctx, spanValidate, target, false)
	if err != nil {
		return false
	}
	if match(agents) || !cached {
		return match(agents)
	}
	agents, _, err = agentsFor(ctx, spanValidate, target, true)

	return err == nil && match(agents)
}

// validTarget checks whether the target is a valid routing pattern
// (_any, _all), a label matching an active agent, or a direct hostname.
func validTarget(
	ctx context.Context,
	fl validator.FieldLevel,
) bool {
	target := fl.Field().String()

	if target == types.TargetAny || target == types.TargetAll {
		if allAgentsPending(ctx, target) {
			return false
		}
		if target == types.TargetAll {
			return true
		}

		return anyAgentRuns(ctx, fl)
	}

	if lister() == nil {
		return false
	}

	// Label target: validate format then check against active agents.
	if i := strings.IndexByte(target, ':'); i > 0 && i < len(target)-1 {
		key := target[:i]
		value := target[i+1:]
		if !LabelKey(key) || !LabelValue(value) {
			return false
		}
		return matchesLabel(ctx, key, value)
	}

	// Direct hostname target: check against active agents.
	return matchesHostname(ctx, target)
}

// MethodRuns is the method of the request type in, in words such as
// hostname · get, and whether it runs on a platform. runs is nil for a type
// that is not the request of a method of a behavior.
type MethodRuns func(in reflect.Type) (words string, runs func(platform string) bool)

// methodRuns is the MethodRuns that RegisterMethodRuns set.
var methodRuns atomic.Pointer[MethodRuns]

// RegisterMethodRuns sets the MethodRuns that valid_target asks for a job to
// _any. Package behavior gives it at its start; nil removes it.
func RegisterMethodRuns(
	fn MethodRuns,
) {
	if fn == nil {
		methodRuns.Store(nil)

		return
	}
	methodRuns.Store(&fn)
}

// spanAnyAgent is the span of the check that a ready agent runs a job of _any.
const spanAnyAgent = "validate.any_agent"

// anyAgentRuns reports whether a ready agent runs the method of the request of
// fl, a job to _any, in the span validate.any_agent. NATS gives a job of _any
// to the agents at random, and each one that cannot run it gives it back: a
// job that no ready agent runs uses up its deliveries, and the caller gets a
// timeout. A request that is not of a method of a behavior passes, and so does
// each request with no AgentLister, as in a local command. Agents that cannot
// be read are a refusal, so that no job of _any goes out unchecked.
func anyAgentRuns(
	ctx context.Context,
	fl validator.FieldLevel,
) bool {
	fn := methodRuns.Load()
	if fn == nil || lister() == nil {
		return true
	}
	words, runs := (*fn)(reflect.Indirect(fl.Top()).Type())
	if runs == nil {
		return true
	}

	return lookUp(ctx, fl, spanAnyAgent,
		func(ctx context.Context, _ string, _ validator.FieldLevel) (string, error) {
			agents, cached, err := agentsFor(ctx, spanValidate, types.TargetAny, false)
			// An agent that became ready after the cache was filled is found.
			if err == nil && cached && noAgentRuns(words, agents.list, runs) != "" {
				agents, _, err = agentsFor(ctx, spanValidate, types.TargetAny, true)
			}
			if err != nil {
				return "", err
			}

			return noAgentRuns(words, agents.list, runs), nil
		})
}

// noAgentRuns says why no agent of list runs the method words, with a count
// of the agents of each reason, or nothing when one runs it.
func noAgentRuns(
	words string,
	list []AgentTarget,
	runs func(platform string) bool,
) string {
	if len(list) == 0 {
		return "no ready agent runs " + words + ": the registry has no agent"
	}
	counts := map[string]int{}
	for _, a := range list {
		why := cannotRun(a, runs)
		if why == "" {
			return ""
		}
		counts[why]++
	}
	parts := make([]string, 0, len(counts))
	for _, why := range slices.Sorted(maps.Keys(counts)) {
		noun, verb := "agents", "are"
		if counts[why] == 1 {
			noun, verb = "agent", "is"
		}
		parts = append(parts, fmt.Sprintf("%d %s %s %s", counts[why], noun, verb, why))
	}

	return "no ready agent runs " + words + ": " + strings.Join(parts, "; ")
}

// cannotRun is why the agent a cannot run a method that runs on the
// platforms of runs, or nothing when it can: it is drained, cordoned or
// pending, or it is on a platform where the method does not run. An agent
// whose platform is not known can run it.
func cannotRun(
	a AgentTarget,
	runs func(platform string) bool,
) string {
	switch a.State {
	case types.AgentDraining, types.AgentCordoned, types.AgentPending:
		return strings.ToLower(string(a.State))
	}
	if a.Platform != "" && !runs(a.Platform) {
		return "on " + a.Platform + ", where the method does not run"
	}

	return ""
}

// LabelKey reports whether key can be the key of a label: one NATS
// subject-safe segment, such as group.
func LabelKey(
	key string,
) bool {
	return labelSegmentRe.MatchString(key)
}

// LabelValue reports whether value can be the value of a label: NATS
// subject-safe segments with a dot between them, such as web.dev.
func LabelValue(
	value string,
) bool {
	for _, seg := range strings.Split(value, ".") {
		if !labelSegmentRe.MatchString(seg) {
			return false
		}
	}
	return true
}

// matchesLabel checks whether any active agent has a label whose key
// matches and whose value is a prefix match (hierarchical). For example,
// target "group:web" matches an agent with label group=web.dev.us-east.
func matchesLabel(
	ctx context.Context,
	key, value string,
) bool {
	return matchAgents(ctx, key+":"+value, func(agents *targets) bool {
		for _, a := range agents.list {
			if !resolvable(a) {
				continue
			}

			if av, ok := a.Labels[key]; ok {
				if av == value || strings.HasPrefix(av, value+".") {
					return true
				}
			}
		}

		return false
	})
}

// allAgentsPending returns true when every registered agent is in Pending
// state. Used to fail fast on _any/_all targets instead of timing out.
// Returns false when no agents are registered or the lister is unavailable.
func allAgentsPending(
	ctx context.Context,
	target string,
) bool {
	if lister() == nil {
		return false
	}

	agents, err := getAgents(ctx, spanValidate, target)
	if err != nil || len(agents.list) == 0 {
		return false
	}

	for _, a := range agents.list {
		if a.State != types.AgentPending {
			return false
		}
	}

	return true
}

// matchesHostname checks whether any active agent has the given hostname
// or machine ID. Returns false for agents in Pending state (awaiting
// PKI enrollment).
func matchesHostname(
	ctx context.Context,
	target string,
) bool {
	return matchAgents(ctx, target, func(agents *targets) bool {
		// A pending agent exists but cannot be dispatched to yet.
		a, ok := claimant(agents, target)

		return ok && resolvable(a) && a.State != types.AgentPending
	})
}

// PendingTarget reports whether target names an agent, or a whole fleet, that
// is pending PKI enrollment, so an error message can say to accept it rather
// than only that the target was invalid.
//
// It derives the answer from the target it is given. The previous version
// recorded it in a package-level variable during validation and read it back
// when formatting the message, which two concurrent requests could overwrite.
// Then it told one operator to accept the other's agent.
func PendingTarget(
	ctx context.Context,
	target string,
) (string, bool) {
	if lister() == nil {
		return "", false
	}

	agents, err := getAgents(ctx, spanValidate, target)
	if err != nil || len(agents.list) == 0 {
		return "", false
	}

	if target == types.TargetAny || target == types.TargetAll {
		for _, a := range agents.list {
			if a.State != types.AgentPending {
				return "", false
			}
		}

		return types.TargetAll, true
	}

	if a, ok := claimant(agents, target); ok && a.State == types.AgentPending {
		return target, true
	}

	return "", false
}

// UnverifiedTarget reports whether target names an agent that is
// registered, and that the controller does not route to because its
// registration is not signed by its admitted key, or because a different
// admitted machine has its hostname (HeldBy), so an error message can say why
// the target is refused rather than that no such agent exists. It returns the
// agent.
func UnverifiedTarget(
	ctx context.Context,
	target string,
) (AgentTarget, bool) {
	if lister() == nil {
		return AgentTarget{}, false
	}
	agents, err := getAgents(ctx, spanValidate, target)
	if err != nil {
		return AgentTarget{}, false
	}
	if a, ok := claimant(agents, target); ok && !resolvable(a) {
		return a, true
	}

	return AgentTarget{}, false
}

// ResolveTarget resolves a target string to a machine ID for NATS subject
// routing. If the target matches a hostname, the corresponding machine ID
// is returned. If it matches a machine ID directly, it is returned as-is.
// Broadcast and label targets are returned unchanged.
func ResolveTarget(
	ctx context.Context,
	target string,
) string {
	if target == types.TargetAny || target == types.TargetAll {
		return target
	}

	if strings.ContainsRune(target, ':') {
		return target
	}

	agents, err := getAgents(ctx, spanResolve, target)
	if err != nil {
		return target
	}

	if a, ok := claimant(agents, target); ok && resolvable(a) {
		return a.MachineID
	}

	return target
}

// claimant is the agent that target names, a machine ID or a hostname,
// and whether one does. Each check of a target uses it, so they agree. More
// than one registration can claim a hostname. The order of the registry
// does not decide: a verified registration comes first, then one that is not
// pending, then the lowest machine ID. Returning whichever the registry
// happened to list first is what let a second machine take over a hostname
// it never enrolled under. A machine ID comes before a hostname, unless only
// the agent with the hostname can take work.
func claimant(
	agents *targets,
	target string,
) (AgentTarget, bool) {
	var best AgentTarget
	found := false
	for _, keyed := range []map[string][]AgentTarget{agents.byMachineID, agents.byHostname} {
		claims := keyed[target]
		if len(claims) == 0 {
			continue
		}
		first := claims[0]
		for _, a := range claims[1:] {
			if before(a, first) {
				first = a
			}
		}
		if !found || resolvable(first) && !resolvable(best) {
			best, found = first, true
		}
	}

	return best, found
}

// before is whether a claims a target ahead of b.
func before(
	a AgentTarget,
	b AgentTarget,
) bool {
	if resolvable(a) != resolvable(b) {
		return resolvable(a)
	}
	if pa, pb := a.State == types.AgentPending, b.State == types.AgentPending; pa != pb {
		return !pa
	}

	return a.MachineID < b.MachineID
}

// ScopeEntry reports whether s can be an entry of a token's target scope: a
// hostname, such as web-01, or a label, such as group:web. _all, _any and
// _local cannot: a scope names hosts, and those name each host.
func ScopeEntry(
	s string,
) bool {
	if i := strings.IndexByte(s, ':'); i >= 0 {
		return i > 0 && i < len(s)-1 && LabelKey(s[:i]) && LabelValue(s[i+1:])
	}

	return !strings.HasPrefix(s, "_") && len(s) <= 253 && dnsName(s)
}

// InScope reports whether a token whose target scope is scope may send work
// to target. An empty scope covers each target. A scoped token never covers
// _all or _any, because those reach hosts outside the scope.
//
// A label target, such as group:web.dev, is in the scope when a label of the
// scope is the same label or a prefix of it, as group:web is. A host target
// is in the scope when the scope names the host, or when the agent that the
// target resolves to has a label that a label of the scope covers.
func InScope(
	ctx context.Context,
	target string,
	scope []string,
) bool {
	if len(scope) == 0 {
		return true
	}

	if target == types.TargetAny || target == types.TargetAll {
		return false
	}

	if i := strings.IndexByte(target, ':'); i >= 0 {
		key, value := target[:i], target[i+1:]
		for _, s := range scope {
			if sk, sv, ok := strings.Cut(s, ":"); ok && sk == key && labelCovers(sv, value) {
				return true
			}
		}

		return false
	}

	if slices.Contains(scope, target) {
		return true
	}

	if lister() == nil {
		return false
	}

	agents, err := getAgents(ctx, spanResolve, target)
	if err != nil {
		return false
	}

	machineID := ResolveTarget(ctx, target)
	for _, a := range agents.byMachineID[machineID] {
		if !resolvable(a) {
			continue
		}
		if slices.Contains(scope, a.Hostname) {
			return true
		}
		for _, s := range scope {
			sk, sv, ok := strings.Cut(s, ":")
			if !ok {
				continue
			}
			if av, has := a.Labels[sk]; has && labelCovers(sv, av) {
				return true
			}
		}
	}

	return false
}

// labelCovers reports whether the label value scope covers value: the same
// value, or a value under it, as web covers web.dev.
func labelCovers(
	scope string,
	value string,
) bool {
	return value == scope || strings.HasPrefix(value, scope+".")
}
