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

package bus

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Role is an osapi process, as NATS sees it: what it publishes and what it
// subscribes to.
type Role string

// The roles of osapi on NATS.
const (
	// RoleController is the controller: it sends jobs, reads their answers,
	// keeps the admission records and the audit log.
	RoleController Role = "controller"
	// RoleAgent is an agent: it takes the jobs of its host, and writes their
	// answers, its registration, its facts and its state.
	RoleAgent Role = "agent"
	// RoleSetup makes and updates each stream and bucket: osapi nats setup,
	// and the embedded server, which also writes its own registration and
	// the audit entry of the JetStream key that it makes.
	RoleSetup Role = "setup"
	// RoleJoin is the bootstrap user of a join over NATS: it can send the
	// join request and get its reply, and nothing else. The join string
	// carries it.
	RoleJoin Role = "join"
)

// Roles are each role, in order.
var Roles = []Role{RoleController, RoleAgent, RoleSetup, RoleJoin}

// UserTemplate is the ID of a user in its permissions: its username, the
// public key of its nkey or of its JWT, or the ID of its join token. The
// NATS server puts the ID in place of it for a user of a scoped signing
// key, and ForUser does for each other user.
const UserTemplate = "{{subject()}}"

// MachineTemplate is the machine ID of an agent in the permissions of the
// agent role: the token of each key that the agent writes and of each job
// consumer that is its own. The NATS server puts the name of the JWT in
// place of it for a user of a scoped signing key, which osapi names by the
// machine ID. ForMachine does it for each other user of one agent. A user
// that the agents share has ForAnyMachine.
const MachineTemplate = "{{name()}}"

// ErrMachineID is a machine ID that a permission cannot name: it is empty,
// or has a character that is not a letter, a digit, a dash or an underscore.
var ErrMachineID = errors.New(
	"the machine ID is empty, or has a character that is not a letter, a digit, a dash or an underscore",
)

// notMachineID is each character that a machine ID in a permission cannot
// have: a dot, a wildcard or a space would name more than its own keys.
var notMachineID = pattern.New(`[^a-zA-Z0-9_-]`)

// CheckMachineID refuses a machine ID that is not one token of letters,
// digits, dashes and underscores, as the join request gives it. Such a
// machine ID cannot be a wildcard or more than one token in the permissions
// of its agent.
func CheckMachineID(
	id string,
) error {
	if id == "" || notMachineID.MatchString(id) {
		return fmt.Errorf("%w: %q", ErrMachineID, id)
	}

	return nil
}

// ForMachine is p for the agent with the machine ID id, with id in place of
// MachineTemplate. The caller checks id with CheckMachineID.
func (p Permissions) ForMachine(
	id string,
) Permissions {
	return p.fill(func(s string) string { return strings.ReplaceAll(s, MachineTemplate, id) })
}

// ForAnyMachine is p for a user that the agents share, such as a static user:
// each token that has MachineTemplate is *, which a shared user needs,
// because the server cannot tell one agent from another.
func (p Permissions) ForAnyMachine() Permissions {
	return p.fill(func(s string) string {
		tokens := strings.Split(s, ".")
		for i, t := range tokens {
			if strings.Contains(t, MachineTemplate) {
				tokens[i] = "*"
			}
		}

		return strings.Join(tokens, ".")
	})
}

// fill is p with f of each subject, each once, in order.
func (p Permissions) fill(
	f func(string) string,
) Permissions {
	each := func(subjects []string) []string {
		if len(subjects) == 0 {
			return subjects
		}
		seen := make(map[string]bool, len(subjects))
		out := make([]string, 0, len(subjects))
		for _, s := range subjects {
			if s = f(s); !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
		sort.Strings(out)

		return out
	}
	p.Publish, p.Subscribe = each(p.Publish), each(p.Subscribe)

	return p
}

// ownInbox are the roles whose users each subscribe only to their own
// inbox, Inbox(role) and the ID of the user.
var ownInbox = map[Role]bool{RoleAgent: true, RoleJoin: true}

// Inbox is the start of the inbox of each user of role, _INBOX_<role>_,
// for the roles of ownInbox. The inbox of a user adds its ID.
func Inbox(
	role Role,
) string {
	return "_INBOX_" + string(role) + "_"
}

// inboxOf is the subscribe permission of the inbox of a user of role.
func inboxOf(
	role Role,
) string {
	if ownInbox[role] {
		return Inbox(role) + UserTemplate + ".>"
	}

	return "_INBOX.>"
}

// ForUser is p for the user with the ID id, with id in place of
// UserTemplate.
func (p Permissions) ForUser(
	id string,
) Permissions {
	fill := func(subjects []string) []string {
		if len(subjects) == 0 {
			return subjects
		}
		out := make([]string, 0, len(subjects))
		for _, s := range subjects {
			out = append(out, strings.ReplaceAll(s, UserTemplate, id))
		}

		return out
	}
	p.Publish, p.Subscribe = fill(p.Publish), fill(p.Subscribe)

	return p
}

// Response is the response permission of a role that answers requests:
// one answer to each request, within a minute. natsjwt.Response is the same
// value for a user JWT.
var Response = natsserver.ResponsePermission{MaxMsgs: 1, Expires: time.Minute}

// Permissions are the subjects that a role may publish and subscribe to, as
// NATS user permissions take them.
type Permissions struct {
	Publish   []string `json:"publish"`
	Subscribe []string `json:"subscribe"`
	// Responses lets the role answer each request that it receives, once,
	// on the requester's reply subject, which it cannot otherwise publish
	// to: allow_responses in a server's config, --allow-pub-response in nsc.
	Responses bool `json:"responses"`
}

// RolePermissions are the permissions of role on a NATS server with the
// streams and buckets of cfg, under namespace: the least that the role needs.
// The names come from the same functions that make the streams and buckets,
// so a renamed bucket changes them too.
func RolePermissions(
	role Role,
	namespace string,
	cfg config.NATS,
) (Permissions, error) {
	n := names(namespace, cfg)
	p := perms{
		pub: map[string]bool{"$JS.API.INFO": true},
		sub: map[string]bool{inboxOf(role): true},
	}
	switch role {
	case RoleAgent:
		// The agent reads each of its buckets, and writes only the keys of
		// its own machine: its results, registration, facts, timeline and
		// files. Thus one agent cannot write the keys of another host.
		for _, b := range []string{n.jobs, n.registry, n.facts, n.state, n.fileState} {
			p.consume(kvStream(b))
		}
		m := MachineTemplate
		p.writeKeys(n.jobs, "status.*.*."+m+".*", "responses.*."+m+".*", "pending.*."+m,
			"cut.*."+m)
		p.writeKeys(n.registry, "agents."+m)
		p.writeKeys(n.facts, "facts."+m)
		p.writeKeys(n.state, "seen."+m, "timeline."+m+".>")
		p.writeKeys(n.fileState, m+".*")
		// It reads its drain flag, which only the controller writes.
		p.readKeys(n.reconcile, DrainPrefix+m)
		p.readObjects(n.objects)
		// The agent reads its signed config, the approval list of the
		// extensions, whose denied side it follows, and the build keys and
		// the signatures of the fleet from the reconcile bucket, and no other
		// key of it: a lease that it could read or write is the controller's.
		p.readKeys(n.reconcile, AgentConfigPrefix+">")
		p.readKeys(n.reconcile, ExtensionApprovalsKey)
		p.readKeys(n.reconcile, BuildKeysKey)
		p.readKeys(n.reconcile, BuildSignaturePrefix+">")
		// It uses its own job consumers, and the two that each agent shares
		// for the jobs to any agent, and no other consumer of the stream.
		p.consumeOwn(n.stream, AgentConsumers(m)...)
		p.pub[subject(namespace, pki.EnrollRequestSuffix)] = true
		p.pub[subject(namespace, pki.RenewRequestSuffix)] = true
		p.pub[subject(namespace, pki.RotateRequestSuffix)] = true
		p.sub[subject(namespace, pki.EnrollResponsePrefix)+".>"] = true
	case RoleController:
		// Only the controller reads and writes the reconcile bucket: an
		// agent that could write a lease could stop each reconciler.
		for _, b := range []string{n.jobs, n.registry, n.facts, n.state, n.fileState, n.enrollment, n.secrets, n.reconcile, n.cluster} {
			p.kv(b)
		}
		p.readObjects(n.objects)
		p.writeObjects(n.objects)
		p.consume(n.stream)
		p.consume(n.dlq)
		p.consume(n.audit)
		// The dead letter list reads each advisory of the DLQ by its
		// sequence, and the job message that the advisory names.
		for _, s := range []string{n.audit, n.dlq, n.stream} {
			p.add("$JS.API.STREAM.MSG.GET.", s, "")
		}
		for _, s := range []string{n.audit, kvStream(n.enrollment), kvStream(n.reconcile), kvStream(n.cluster), objStream(n.objects)} {
			p.admin(s)
		}
		p.add("$JS.API.STREAM.PURGE.", objStream(n.objects), "")
		// A full job bucket frees room by purging the oldest finished jobs.
		p.add("$JS.API.STREAM.PURGE.", kvStream(n.jobs), "")
		if cfg.Stream.Subjects != "" {
			p.pub[job.ApplyNamespaceToSubjects(namespace, cfg.Stream.Subjects)] = true
		}
		p.add("", n.auditSubject, ".>")
		p.pub[subject(namespace, pki.EnrollResponsePrefix)+".>"] = true
		p.sub[subject(namespace, pki.EnrollRequestSuffix)] = true
		p.sub[subject(namespace, pki.JoinRequestSuffix)] = true
		p.sub[subject(namespace, pki.RenewRequestSuffix)] = true
		p.sub[subject(namespace, pki.RotateRequestSuffix)] = true
		out := p.sorted()
		out.Responses = true

		return out, nil
	case RoleJoin:
		return Permissions{
			Publish:   []string{subject(namespace, pki.JoinRequestSuffix)},
			Subscribe: []string{inboxOf(role)},
		}, nil
	case RoleSetup:
		for _, s := range n.allStreams() {
			p.admin(s)
		}
		p.kv(n.registry)
		// The embedded server reads the records of the controller's key and
		// of the rotation of its certificate in the state bucket. It writes
		// only its offer of the next certificate there, and its timeline.
		p.consume(kvStream(n.state))
		p.add("$KV.", n.state, "."+pki.NATSCertOfferKey)
		// It writes the events of its own timeline there.
		p.add("$KV.", n.state, "."+job.ComponentEventPrefix+"nats.>")
		// The embedded server writes the audit entry of the JetStream key
		// that it makes at its first start, and of each key file that it
		// keeps.
		p.add("", n.auditSubject, ".>")
		// It takes the key that a controller on another host sends, and
		// answers it.
		p.sub[ControllerKeySubject(namespace)] = true
		out := p.sorted()
		out.Responses = true

		return out, nil
	default:
		return Permissions{}, fmt.Errorf("%w: %q", ErrRole, role)
	}

	return p.sorted(), nil
}

// ControllerKeyPermissions are the permissions of the credential for one
// use, of the user with public key user, with which a controller on a
// different host from NATS sends its key to NATS: the publish of the
// subject of the key, and the subscribe of the inbox of its own reply, and
// nothing else. The user's own inbox keeps it from the replies to other
// users of the account.
func ControllerKeyPermissions(
	namespace string,
	user string,
) Permissions {
	return Permissions{
		Publish:   []string{ControllerKeySubject(namespace)},
		Subscribe: []string{pki.ControllerKeyInbox(user) + ".>"},
	}
}

// ControllerKeySubject is the subject where a controller on a different
// host from NATS sends its key to NATS, under namespace.
func ControllerKeySubject(
	namespace string,
) string {
	return subject(namespace, pki.ControllerKeySuffix)
}

// ErrRole is a role that osapi does not have.
var ErrRole = errors.New("no such role")

// infra is the name of each stream and bucket of osapi under a namespace.
type infra struct {
	stream, dlq, audit, auditSubject                                                          string
	jobs, registry, facts, state, fileState, enrollment, secrets, reconcile, cluster, objects string
}

// names are the streams and buckets of cfg under namespace.
func names(
	namespace string,
	cfg config.NATS,
) infra {
	// A name that the config does not set is "": the role gets nothing on
	// a stream or a bucket that osapi does not make.
	named := func(raw, name string) string {
		if raw == "" {
			return ""
		}

		return name
	}
	stream := named(cfg.Stream.Name, job.ApplyNamespaceToInfraName(namespace, cfg.Stream.Name))

	return infra{
		stream: stream,
		dlq:    named(stream, stream+"-DLQ"),
		audit:  named(cfg.Audit.Stream, job.ApplyNamespaceToInfraName(namespace, cfg.Audit.Stream)),
		auditSubject: named(
			cfg.Audit.Subject,
			job.ApplyNamespaceToSubjects(namespace, cfg.Audit.Subject),
		),
		jobs: named(cfg.KV.Bucket, job.ApplyNamespaceToInfraName(namespace, cfg.KV.Bucket)),
		registry: named(
			cfg.Registry.Bucket,
			job.ApplyNamespaceToInfraName(namespace, cfg.Registry.Bucket),
		),
		facts: named(
			cfg.Facts.Bucket,
			job.ApplyNamespaceToInfraName(namespace, cfg.Facts.Bucket),
		),
		state:      named(cfg.State.Bucket, StateKV(namespace, cfg.State).Bucket),
		fileState:  named(cfg.FileState.Bucket, FileStateKV(namespace, cfg.FileState).Bucket),
		enrollment: named(cfg.Enrollment.Bucket, EnrollmentKV(namespace, cfg.Enrollment).Bucket),
		secrets:    named(cfg.Secrets.Bucket, SecretsKV(namespace, cfg.Secrets).Bucket),
		reconcile:  named(cfg.Reconcile.Bucket, ReconcileKV(namespace, cfg.Reconcile).Bucket),
		cluster:    named(cfg.Cluster.Bucket, ClusterKV(namespace, cfg.Cluster).Bucket),
		objects:    named(cfg.Objects.Bucket, ObjectStore(namespace, cfg.Objects).Bucket),
	}
}

// allStreams is each stream: the job, dead letter and audit streams, and the
// stream of each bucket and object store.
func (n infra) allStreams() []string {
	buckets := []string{
		n.jobs,
		n.registry,
		n.facts,
		n.state,
		n.fileState,
		n.enrollment,
		n.secrets,
		n.reconcile,
		n.cluster,
	}
	out := make([]string, 0, 4+len(buckets))
	out = append(out, n.stream, n.dlq, n.audit, objStream(n.objects))
	for _, b := range buckets {
		out = append(out, kvStream(b))
	}

	return out
}

// kvStream is the stream of a bucket, or "" for no bucket.
func kvStream(
	bucket string,
) string {
	if bucket == "" {
		return ""
	}

	return "KV_" + bucket
}

// objStream is the stream of an object store, or "" for none.
func objStream(
	bucket string,
) string {
	if bucket == "" {
		return ""
	}

	return "OBJ_" + bucket
}

// subject is suffix under namespace, as osapi names its subjects.
func subject(
	namespace string,
	suffix string,
) string {
	if namespace == "" {
		return suffix
	}

	return namespace + "." + suffix
}

// perms collects subjects, each once.
type perms struct {
	pub, sub map[string]bool
}

// add lets the role publish prefix+name+suffix, when name is not "".
func (p perms) add(
	prefix string,
	name string,
	suffix string,
) {
	if name != "" {
		p.pub[prefix+name+suffix] = true
	}
}

// consume lets the role read stream: its info, its consumers, their
// messages and acks, and a direct get.
func (p perms) consume(
	stream string,
) {
	if stream == "" {
		return
	}
	for _, s := range []string{
		"$JS.API.STREAM.INFO." + stream,
		"$JS.API.CONSUMER.*." + stream,
		"$JS.API.CONSUMER.*." + stream + ".>",
		"$JS.API.CONSUMER.DURABLE.CREATE." + stream + ".>",
		"$JS.FC." + stream + ".>",
		"$JS.API.CONSUMER.MSG.NEXT." + stream + ".>",
		"$JS.API.DIRECT.GET." + stream + ".>",
		"$JS.ACK." + stream + ".>",
	} {
		p.pub[s] = true
	}
}

// consumeOwn lets the role read stream through the consumers named
// consumers: make, read, update and delete each one, take its messages and
// ack them. It cannot list the consumers or use another one.
func (p perms) consumeOwn(
	stream string,
	consumers ...string,
) {
	if stream == "" {
		return
	}
	p.pub["$JS.API.STREAM.INFO."+stream] = true
	for _, c := range consumers {
		for _, s := range []string{
			"$JS.API.CONSUMER.CREATE." + stream + "." + c,
			"$JS.API.CONSUMER.CREATE." + stream + "." + c + ".>",
			"$JS.API.CONSUMER.DURABLE.CREATE." + stream + "." + c,
			"$JS.API.CONSUMER.INFO." + stream + "." + c,
			"$JS.API.CONSUMER.DELETE." + stream + "." + c,
			"$JS.API.CONSUMER.MSG.NEXT." + stream + "." + c,
			"$JS.ACK." + stream + "." + c + ".>",
		} {
			p.pub[s] = true
		}
	}
}

// AgentConsumers are the names of the job consumers of the agent with the
// machine ID machineID: its own for the reads and the changes, and the two
// that each agent shares for the jobs to any agent.
func AgentConsumers(
	machineID string,
) []string {
	out := make([]string, 0, 4)
	for _, kind := range []types.JobType{types.JobTypeQuery, types.JobTypeModify} {
		out = append(out, ConsumerName(kind, machineID), ConsumerName(kind, AnyConsumer))
	}

	return out
}

// ConsumerName is the name of the job consumer of kind for id: the machine
// ID of an agent, or AnyConsumer for the one that each agent shares. A name
// has no setting, so the agent role of NATS can name each one.
func ConsumerName(
	kind types.JobType,
	id string,
) string {
	return "jobs-agent_" + string(kind) + "_" + id
}

// AnyConsumer ends the name of the job consumer that each agent shares for
// the jobs to any agent.
const AnyConsumer = "any"

// writeKeys lets the role write only the keys of bucket that match keys.
func (p perms) writeKeys(
	bucket string,
	keys ...string,
) {
	if bucket == "" {
		return
	}
	for _, k := range keys {
		p.pub["$KV."+bucket+"."+k] = true
	}
}

// kv lets the role read and write bucket.
func (p perms) kv(
	bucket string,
) {
	if bucket == "" {
		return
	}
	p.consume(kvStream(bucket))
	p.pub["$KV."+bucket+".>"] = true
}

// AgentConfigPrefix is the start of the key of the signed config of each
// agent in the reconcile bucket, which only the controller writes when NATS
// has users or an operator, and AgentConfigVersionPrefix is the start of
// the key of the highest version that the controller wrote for it. The
// agent role reads only the first.
const (
	AgentConfigPrefix        = "agent-config."
	AgentConfigVersionPrefix = "agent-config-version."
)

// ExtensionApprovalsKey is the key of the approval list of the extensions in
// the reconcile bucket: each module that a signature of a build asked for,
// with its state, and each extension that a person disabled in the fleet.
// Its denied side is the deny list of the kill switch. Only the controller
// writes it, and the agent role reads it.
const ExtensionApprovalsKey = "extension-approvals"

// BuildKeysKey is the key of the build keys of the fleet in the reconcile
// bucket, and BuildSignaturePrefix is the start of the key of the signature
// of a build, before its SHA-256. Only the controller writes them, and the
// agent role reads them.
const (
	BuildKeysKey         = "build-keys"
	BuildSignaturePrefix = "build-signature."
)

// DrainPrefix is the start of the key of the drain flag of an agent in the
// reconcile bucket, before its machine ID. Only the controller writes it, and
// the agent reads its own.
const DrainPrefix = "drain."

// DeadLetterPrefix is the start of the key of the record of the job of a dead
// letter in the reconcile bucket, before the sequence of the dead letter in
// the dead letter stream. Only the controller reads and writes it.
const DeadLetterPrefix = "deadletters."

// RefusedPrefix is the start of the key of the marker of the first refused
// result of a machine in the reconcile bucket, before the machine ID and the
// fingerprint of its admitted key. JobStoreFullKey is the key of the marker
// that a write of a job makes when the job store is full, which the job-evict
// reconciler watches. Only the controller reads and writes them.
const (
	RefusedPrefix   = "refused."
	JobStoreFullKey = "job-store-full"
)

// readKeys lets the role read the keys of bucket under prefix, such as
// agent-config.>, by a direct get, and nothing else of it.
func (p perms) readKeys(
	bucket string,
	keys string,
) {
	if bucket == "" {
		return
	}
	p.pub["$JS.API.STREAM.INFO."+kvStream(bucket)] = true
	p.pub["$JS.API.DIRECT.GET."+kvStream(bucket)+".$KV."+bucket+"."+keys] = true
}

// readObjects lets the role read the object store bucket.
func (p perms) readObjects(
	bucket string,
) {
	p.consume(objStream(bucket))
}

// writeObjects lets the role write the object store bucket.
func (p perms) writeObjects(
	bucket string,
) {
	if bucket == "" {
		return
	}
	p.pub["$O."+bucket+".>"] = true
}

// admin lets the role make and update stream.
func (p perms) admin(
	stream string,
) {
	if stream == "" {
		return
	}
	for _, verb := range []string{"CREATE", "UPDATE", "INFO"} {
		p.pub["$JS.API.STREAM."+verb+"."+stream] = true
	}
}

// sorted is p as sorted lists.
func (p perms) sorted() Permissions {
	keys := func(m map[string]bool) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)

		return out
	}

	return Permissions{Publish: keys(p.pub), Subscribe: keys(p.sub)}
}

// ApplyRoles limits each user of opts that has a role in serverAuth to the
// permissions of the role, on the streams and buckets of cfg under
// namespace. A user with no role keeps each subject.
func ApplyRoles(
	opts *natsserver.Options,
	serverAuth config.NATSServerAuth,
	namespace string,
	cfg config.NATS,
) error {
	roles := map[string]string{}
	for _, u := range serverAuth.Users {
		if u.Role != "" {
			roles[u.Username] = u.Role
		}
	}
	for _, u := range opts.Users {
		role, ok := roles[u.Username]
		if !ok {
			continue
		}
		perms, err := serverPermissions(Role(role), namespace, cfg, u.Username)
		if err != nil {
			return fmt.Errorf("user %s: %w", u.Username, err)
		}
		u.Permissions = perms
	}
	for _, nk := range opts.Nkeys {
		role, ok := serverAuth.NKeyRoles[nk.Nkey]
		if !ok {
			continue
		}
		perms, err := serverPermissions(Role(role), namespace, cfg, nk.Nkey)
		if err != nil {
			return fmt.Errorf("nkey %s: %w", nk.Nkey, err)
		}
		nk.Permissions = perms
	}

	return nil
}

// serverPermissions are the permissions of role for the user with the ID
// id, as the embedded server takes them.
func serverPermissions(
	role Role,
	namespace string,
	cfg config.NATS,
	id string,
) (*natsserver.Permissions, error) {
	p, err := RolePermissions(role, namespace, cfg)
	if err != nil {
		return nil, err
	}
	// A user of the server's config is shared by each agent that has it.
	p = p.ForUser(id).ForAnyMachine()
	out := &natsserver.Permissions{
		Publish:   &natsserver.SubjectPermission{Allow: p.Publish},
		Subscribe: &natsserver.SubjectPermission{Allow: p.Subscribe},
	}
	if p.Responses {
		resp := Response
		out.Response = &resp
	}

	return out, nil
}
