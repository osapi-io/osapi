// Copyright (c) 2024 John Dewey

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

package config

import (
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Config represents the root structure of the YAML configuration file.
// This struct is used to unmarshal configuration data from Viper.
type Config struct {
	Controller Controller  `mapstructure:"controller"`
	Agent      AgentConfig `mapstructure:"agent,omitempty"`
	NATS       NATS        `mapstructure:"nats"`
	Signer     Signer      `mapstructure:"signer"`
	Telemetry  Telemetry   `mapstructure:"telemetry"`
	Crypto     Crypto      `mapstructure:"crypto"`
	// Debug enable or disable debug option set from CLI.
	Debug bool `mapstructure:"debug" doc:"Enable verbose logging."`
	// settings are the settings of each behavior and endpoint group, by the
	// key of its owner, as Read and Decode read them: the config, not the
	// keys of a section.
	settings map[string]any
}

// NotificationsConfig holds settings for the pluggable condition notification
// system. When Enabled is true, the conditions reconciler sends each
// ConditionEvent that it finds in the registry KV bucket through the
// configured Notifier.
type NotificationsConfig struct {
	// Enabled turns on the notifications of the conditions reconciler.
	Enabled bool `mapstructure:"enabled" doc:"Send the notifications of the conditions reconciler."`
	// Notifier selects the notification backend: "log" (default).
	Notifier string `mapstructure:"notifier" doc:"Notifier backend: 'log' (default)." validate:"omitempty,oneof=log"`
	// RenotifyInterval is how often to re-fire active conditions.
	// Uses Go duration format (e.g., "1m", "5m", "1h"). Zero disables.
	RenotifyInterval string `mapstructure:"renotify_interval" doc:"How often to re-fire active conditions (Go duration). Zero disables re-notification." validate:"omitempty,go_duration"`
}

// Signer is the signer of the controller: a process of its own that holds
// the controller key, the build key and the key of each vault of type nats,
// which the controller cannot read (ADR 0044). The controller asks it for
// each use of a key, on its socket.
type Signer struct {
	// Socket is the Unix socket of the signer.
	Socket string `mapstructure:"socket" doc:"The Unix socket where the signer answers the controller."`
	// KeyDir is the directory of the keys that the signer holds.
	KeyDir string `mapstructure:"key_dir" doc:"The directory of the controller key, the build key and the key of each vault of type nats. Only the signer and the admin read it."`
	// Peer is the user whose processes the signer answers.
	Peer string `mapstructure:"peer" doc:"The user whose processes the signer answers: the user of the controller. The signer refuses each other process."`
	// Timeout bounds one request of the controller to the signer.
	Timeout string `mapstructure:"timeout" doc:"How long the controller waits for one answer of the signer. Go duration format." validate:"omitempty,go_duration"`
}

// Crypto is the crypto of the keys that the process makes.
type Crypto struct {
	// Suite is the row of the suite table of each key that the process
	// makes: at its first start, and at each rotation.
	Suite string `mapstructure:"suite" doc:"The suite of each key that the process makes, at its first start and at each rotation: a row of the suite table. hybrid signs with Ed25519 and ML-DSA-65, and seals with HPKE MLKEM768-P256. A reader reads each suite of its table, so a new suite takes a rotation, not a new format." validate:"suite"`
}

// Telemetry configuration settings.
type Telemetry struct {
	Tracing TracingConfig `mapstructure:"tracing,omitempty"`
}

// MetricsServer configures the per-component metrics HTTP server.
type MetricsServer struct {
	// Enabled activates the metrics server.
	Enabled bool `mapstructure:"enabled" doc:"Enable the metrics endpoint."`
	// Host the metrics server binds to.
	Host string `mapstructure:"host" doc:"Host the metrics server binds to."`
	// Port the metrics server listens on.
	Port int `mapstructure:"port" doc:"Port the metrics server listens on." validate:"required_if=Enabled true,omitempty,min=1,max=65535"`
	// URL is where a person opens the metrics endpoint. Health shows it
	// beside the bind address; osapi never requests it.
	URL string `mapstructure:"url" doc:"Where a person opens the metrics endpoint, shown by health beside the bind address." validate:"omitempty,http_url" choice:"where a person reaches it; empty shows the bind address"`
	// TLS makes the metrics server serve HTTPS.
	TLS ServerTLS `mapstructure:"tls"`
}

// TracingConfig configuration settings for distributed tracing.
type TracingConfig struct {
	// Enabled enables or disables tracing.
	Enabled bool `mapstructure:"enabled" doc:"Enable distributed tracing."`
	// Exporter selects the trace exporter: "stdout" or "otlp".
	Exporter string `mapstructure:"exporter" doc:"Trace exporter: 'stdout' or 'otlp'." choice:"empty sends no trace" validate:"omitempty,oneof=stdout otlp"`
	// OTLPEndpoint is the gRPC endpoint for the OTLP exporter (e.g., "localhost:4317").
	OTLPEndpoint string `mapstructure:"otlp_endpoint" doc:"gRPC endpoint for the OTLP exporter, such as 'localhost:4317'." choice:"the collector of the operator; set with exporter otlp"`
	// URL is where a person views the traces, such as a Jaeger UI. Health
	// links to it, and the controller reads a trace from its query API for
	// osapi client telemetry trace get. osapi does not run the backend.
	URL string `mapstructure:"url" doc:"Where a person views the traces, such as a Jaeger UI. Health links to it, and the controller reads traces from its query API. osapi does not run the backend." validate:"omitempty,http_url" choice:"the tracing backend of the operator; empty reads no trace"`
	// TLS is how osapi checks the tracing backend: the OTLP exporter, and
	// the controller's reads of its query API at url.
	TLS ClientTLS `mapstructure:"tls"`
}

// NATSAuth holds client-side authentication settings for connecting to NATS.
type NATSAuth struct {
	// Type is the auth method: "none", "user_pass", "nkey", or "creds".
	Type string `mapstructure:"type" doc:"Authentication type: 'none', 'user_pass', 'nkey', or 'creds'." validate:"omitempty,oneof=none user_pass nkey creds"`
	// Username for user_pass auth.
	Username string `mapstructure:"username" doc:"Username for user_pass auth." choice:"set for the auth type that uses it"`
	// Password for user_pass auth.
	Password string `mapstructure:"password" doc:"Password for user_pass auth." mask:"password" noref:"a NATS password cannot come from a vault, because osapi needs it to connect to NATS before it can read a vault" choice:"set for the auth type that uses it"`
	// NKeyFile path to the NKey seed file for nkey auth.
	NKeyFile string `mapstructure:"nkey_file" doc:"Path to the NKey seed file for nkey auth." choice:"set for the auth type that uses it"`
	// CredsFile path to a NATS credentials file, a user JWT and its seed, for
	// creds auth against a server in operator (JWT) mode.
	CredsFile string `mapstructure:"creds_file" doc:"Path to a NATS credentials file (user JWT and seed) for creds auth." choice:"set for the auth type that uses it"`
}

// NATSServerAuth holds server-side authentication settings for the embedded NATS server.
type NATSServerAuth struct {
	// Type is the auth method: "none", "user_pass", "nkey", or "operator".
	Type string `mapstructure:"type" doc:"Auth method: 'none', 'user_pass', 'nkey' or 'operator'." validate:"omitempty,oneof=none user_pass nkey operator"`
	// ResolverFile is, for operator auth, the server's half of an operator:
	// its JWT, the system account and each account's JWT, as
	// `nsc generate config --mem-resolver` writes it.
	ResolverFile string `mapstructure:"resolver_file" doc:"For operator auth: the operator, system account and account JWTs, as nsc generate config --mem-resolver writes them." choice:"set for the auth type that uses it"`
	// NKeyFile is, for nkey auth, a seed whose public key is in NKeys: the
	// identity the server's own setup and heartbeat connect with.
	NKeyFile string `mapstructure:"nkey_file" doc:"For nkey auth: a seed among nkeys, which the server's own setup and heartbeat connect with." choice:"set for the auth type that uses it"`
	// CredsFile is, for operator auth, the credentials the server's own setup
	// and heartbeat connect with: a user in an account with JetStream.
	CredsFile string `mapstructure:"creds_file" doc:"For operator auth: a credentials file the server's own setup and heartbeat connect with." choice:"set for the auth type that uses it"`
	// Users allowed to connect (for user_pass auth).
	Users []NATSServerUser `mapstructure:"users" doc:"Users allowed to connect (for user_pass auth)." choice:"set for the auth type that uses it" validate:"dive"`
	// NKeys is a list of allowed public NKeys (for nkey auth).
	NKeys []string `mapstructure:"nkeys" doc:"Allowed public NKeys, for nkey auth." choice:"set for the auth type that uses it"`
	// NKeyRoles is the osapi role of each nkey of NKeys, by its public key.
	NKeyRoles map[string]string `mapstructure:"nkey_roles" doc:"The osapi role of each nkey, by its public key: controller, agent, setup or join. The nkey can then use only the subjects of that role. An nkey with no role can use each subject." choice:"empty: each nkey can use each subject" validate:"dive,oneof=controller agent setup join"`
}

// NATSServerUser represents an allowed username/password pair for the NATS server.
type NATSServerUser struct {
	// Username for the user.
	Username string `mapstructure:"username" validate:"required"`
	// Password for the user.
	Password string `mapstructure:"password" validate:"required" mask:"password" noref:"a NATS password cannot come from a vault, because osapi needs it to connect to NATS before it can read a vault"`
	// Role limits the user to the subjects of one osapi process.
	Role string `mapstructure:"role" validate:"omitempty,oneof=controller agent setup join" doc:"The osapi process that the user is: controller, agent, setup, or join, the bootstrap user of a join over NATS. The user can then use only the subjects of that process. Empty lets the user use each subject."`
}

// NATS configuration settings.
type NATS struct {
	// Replicas is the replicas of each stream and bucket whose own replicas
	// is not set.
	Replicas int        `mapstructure:"replicas"         validate:"omitempty,min=1,max=5" doc:"The replicas of each stream and bucket of osapi that sets none of its own: 1 for one server, 3 for a cluster of three. One server refuses more than 1."`
	Server   NATSServer `mapstructure:"server,omitempty"`
	// Resources are the limits of the unit of the NATS server.
	Resources  Resources      `mapstructure:"resources"`
	Stream     NATSStream     `mapstructure:"stream,omitempty"`
	KV         NATSKV         `mapstructure:"kv,omitempty"`
	DLQ        NATSDLQ        `mapstructure:"dlq,omitempty"`
	Audit      NATSAudit      `mapstructure:"audit,omitempty"`
	Registry   NATSRegistry   `mapstructure:"registry,omitempty"`
	Facts      NATSFacts      `mapstructure:"facts,omitempty"`
	State      NATSState      `mapstructure:"state,omitempty"`
	Objects    NATSObjects    `mapstructure:"objects,omitempty"`
	FileState  NATSFileState  `mapstructure:"file_state,omitempty"`
	Enrollment NATSEnrollment `mapstructure:"enrollment,omitempty"`
	Secrets    NATSSecrets    `mapstructure:"secrets,omitempty"`
	Reconcile  NATSReconcile  `mapstructure:"reconcile,omitempty"`
	Cluster    NATSCluster    `mapstructure:"cluster,omitempty"`
}

// NATSCluster configuration for the KV bucket of the Cluster spec, which
// osapi cluster apply writes and the Cluster reconciler reads. Only the
// controller role can write it, and the controller makes it. It keeps 10
// revisions of the spec.
type NATSCluster struct {
	// Bucket is the KV bucket name of the Cluster spec.
	Bucket   string `mapstructure:"bucket"   validate:"omitempty,nats_name"         doc:"KV bucket of the Cluster spec. Empty, the controller keeps no spec."`
	Storage  string `mapstructure:"storage"  validate:"omitempty,oneof=file memory" doc:"Storage backend: 'file' or 'memory'."`
	Replicas int    `mapstructure:"replicas" validate:"omitempty,min=1,max=5"       doc:"Number of KV replicas."                                              choice:"empty is nats.replicas"`
}

// NATSReconcile configuration for the KV bucket of the reconcilers: the
// lease, the status, the result of each key, and the pause of each
// reconciler. Only the controller role can write it, and the controller
// makes it. No TTL.
type NATSReconcile struct {
	// Bucket is the KV bucket name of the reconcilers.
	Bucket   string `mapstructure:"bucket"   validate:"omitempty,nats_name"         doc:"KV bucket of the reconcilers: each lease, status, result and pause."`
	Storage  string `mapstructure:"storage"  validate:"omitempty,oneof=file memory" doc:"Storage backend: 'file' or 'memory'."`
	Replicas int    `mapstructure:"replicas" validate:"omitempty,min=1,max=5"       doc:"Number of KV replicas."                                              choice:"empty is nats.replicas"`
}

// NATSSecrets configuration for the KV bucket of the nats vaults. Each value
// in it is encrypted, under <vault>.<key>.
type NATSSecrets struct {
	// Bucket is the KV bucket name for the values of the nats vaults.
	Bucket string `mapstructure:"bucket" validate:"omitempty,nats_name" doc:"KV bucket for the encrypted values of each nats vault."`
	// History is how many versions of each key the bucket keeps.
	History  int    `mapstructure:"history"  validate:"omitempty,min=1,max=64"      doc:"How many versions of each secret the bucket keeps, from 1 to 64."`
	Storage  string `mapstructure:"storage"  validate:"omitempty,oneof=file memory" doc:"Storage backend: 'file' or 'memory'."`
	Replicas int    `mapstructure:"replicas" validate:"omitempty,min=1,max=5"       doc:"Number of KV replicas."                                           choice:"empty is nats.replicas"`
}

// NATSEnrollment configuration for the PKI enrollment KV bucket.
// No TTL. Pending enrollment requests persist until accepted or rejected.
type NATSEnrollment struct {
	// Bucket is the KV bucket name for pending enrollment entries.
	Bucket   string `mapstructure:"bucket"   validate:"omitempty,nats_name"         doc:"KV bucket for pending enrollment entries."`
	Storage  string `mapstructure:"storage"  validate:"omitempty,oneof=file memory" doc:"Storage backend: 'file' or 'memory'."` // "file" or "memory"
	Replicas int    `mapstructure:"replicas" validate:"omitempty,min=1,max=5"       doc:"Number of replicas for the enrollment KV bucket." choice:"empty is nats.replicas"`
}

// NATSAudit configuration for the audit log stream.
type NATSAudit struct {
	// Stream is the JetStream stream name for audit log entries.
	Stream string `mapstructure:"stream" doc:"JetStream stream name for audit log entries." validate:"omitempty,nats_name"`
	// Subject is the base subject prefix for audit messages.
	Subject  string `mapstructure:"subject"   doc:"Base subject prefix for audit messages."`
	MaxAge   string `mapstructure:"max_age"   doc:"Maximum age of audit entries (Go duration). Default 30 days." validate:"omitempty,go_duration"` // e.g. "720h" (30 days)
	MaxBytes int64  `mapstructure:"max_bytes" doc:"Maximum total size of the audit stream in bytes."             validate:"min=-1"`
	Storage  string `mapstructure:"storage"   doc:"Storage backend: 'file' or 'memory'."                         validate:"omitempty,oneof=file memory"` // "file" or "memory"
	Replicas int    `mapstructure:"replicas"  doc:"Number of stream replicas."                                   validate:"omitempty,min=1,max=5"       choice:"empty is nats.replicas"`
}

// NATSRegistry configuration for the agent registry KV bucket.
type NATSRegistry struct {
	// Bucket is the KV bucket name for agent registration entries.
	Bucket   string `mapstructure:"bucket"   validate:"required,nats_name"          doc:"KV bucket for agent heartbeat registration."`
	TTL      string `mapstructure:"ttl"      validate:"omitempty,go_duration"       doc:"TTL for registry entries (Go duration). Agents refresh every 10s; the TTL acts as a liveness timeout."` // e.g. "30s"
	Storage  string `mapstructure:"storage"  validate:"omitempty,oneof=file memory" doc:"Storage backend: 'file' or 'memory'."`                                                                  // "file" or "memory"
	Replicas int    `mapstructure:"replicas" validate:"omitempty,min=1,max=5"       doc:"Number of KV replicas."                                                                                choice:"empty is nats.replicas"`
}

// NATSFacts configuration for the agent facts KV bucket.
type NATSFacts struct {
	// Bucket is the KV bucket name for agent facts entries.
	Bucket   string `mapstructure:"bucket"   validate:"omitempty,nats_name"         doc:"KV bucket for agent facts entries."`
	TTL      string `mapstructure:"ttl"      validate:"omitempty,go_duration"       doc:"TTL for facts entries (Go duration)."` // e.g. "1h"
	Storage  string `mapstructure:"storage"  validate:"omitempty,oneof=file memory" doc:"Storage backend: 'file' or 'memory'."` // "file" or "memory"
	Replicas int    `mapstructure:"replicas" validate:"omitempty,min=1,max=5"       doc:"Number of KV replicas."               choice:"empty is nats.replicas"`
}

// NATSState configuration for the agent state KV bucket (drain flags, timeline events).
type NATSState struct {
	// Bucket is the KV bucket name for persistent agent state.
	Bucket   string `mapstructure:"bucket"   validate:"omitempty,nats_name"         doc:"KV bucket for persistent agent state (drain flags, timeline events). No TTL, so operator actions persist until removed."`
	Storage  string `mapstructure:"storage"  validate:"omitempty,oneof=file memory" doc:"Storage backend: 'file' or 'memory'."` // "file" or "memory"
	Replicas int    `mapstructure:"replicas" validate:"omitempty,min=1,max=5"       doc:"Number of KV replicas."                                                                                                  choice:"empty is nats.replicas"`
}

// NATSObjects configuration for the NATS Object Store bucket.
type NATSObjects struct {
	// Bucket is the Object Store bucket name for file content.
	Bucket   string `mapstructure:"bucket"    validate:"omitempty,nats_name"         doc:"Object Store bucket for uploaded file content."`
	MaxBytes int64  `mapstructure:"max_bytes" validate:"min=-1"                      doc:"Maximum total size of the bucket in bytes."`
	Storage  string `mapstructure:"storage"   validate:"omitempty,oneof=file memory" doc:"Storage backend: 'file' or 'memory'."` // "file" or "memory"
	Replicas int    `mapstructure:"replicas"  validate:"omitempty,min=1,max=5"       doc:"Number of Object Store replicas."               choice:"empty is nats.replicas"`
}

// NATSFileState configuration for the file deployment state KV bucket.
// No TTL. Deployed file state persists until it is removed.
type NATSFileState struct {
	// Bucket is the KV bucket name for file deployment SHA tracking.
	Bucket   string `mapstructure:"bucket"   validate:"omitempty,nats_name"         doc:"KV bucket for file deploy state tracking. No TTL, so state persists until it is removed."`
	Storage  string `mapstructure:"storage"  validate:"omitempty,oneof=file memory" doc:"Storage backend: 'file' or 'memory'."` // "file" or "memory"
	Replicas int    `mapstructure:"replicas" validate:"omitempty,min=1,max=5"       doc:"Number of KV replicas."                                                                   choice:"empty is nats.replicas"`
}

// NATSServer configuration settings for the embedded NATS server.
type NATSServer struct {
	// Host the server will bind to.
	Host string `mapstructure:"host" doc:"Host the embedded NATS server binds to."`
	// Port the server will bind to.
	Port int `mapstructure:"port" doc:"Port the embedded NATS server listens on."`
	// Name is the name of the server, which each client reads as the
	// server that it is on. NATS refuses a name with a space.
	Name string `mapstructure:"name" doc:"The name of the embedded NATS server, which each client reads as the server that it is on. Empty is the host name. NATS refuses a name with a space." validate:"excludes= " choice:"a name for the server; empty is the host name"`
	// URL is where a person reaches the server, as nats:// or tls://. Health
	// shows it beside the bind address.
	URL string `mapstructure:"url" doc:"Where a person reaches the NATS server, as nats:// or tls://, shown by health beside the bind address." validate:"omitempty,url,startswith=nats://|startswith=tls://" choice:"where a person reaches it; empty shows the bind address"`
	// StoreDir the directory for JetStream file storage.
	StoreDir string `mapstructure:"store_dir" doc:"Directory for JetStream file storage."`
	// KeyDir is where the server keeps its self-signed certificates, of NATS
	// and of its metrics, when TLS is on with no cert_file.
	KeyDir string `mapstructure:"key_dir" doc:"Directory of the server's keys: nats-metrics.crt, tls/nats.crt, which it makes at its first start when its TLS is on with no cert_file, and the credentials of operator mode in nats-auth."`
	// JetStream holds the encryption of the JetStream store.
	JetStream NATSServerJetStream `mapstructure:"jetstream"`
	// Namespace is a prefix for all NATS subjects and infrastructure names.
	Namespace string `mapstructure:"namespace" doc:"Prefix for all NATS subjects and infrastructure names." validate:"omitempty,nats_name"`
	// Auth holds server-side authentication configuration.
	Auth    NATSServerAuth `mapstructure:"auth,omitempty"`
	Metrics MetricsServer  `mapstructure:"metrics"`
	// TLS makes the server serve TLS: each client then connects with tls://.
	TLS ServerTLS `mapstructure:"tls"`
	// Pprof serves the Go profiles of the NATS process on 127.0.0.1.
	Pprof NATSServerPprof `mapstructure:"pprof"`
	// MaxPending is the most bytes that the server keeps in memory for each
	// connection that reads too slowly.
	MaxPending int `mapstructure:"max_pending" validate:"min=0" doc:"The most bytes that the server keeps in memory for each connection that reads too slowly. A connection that is over it is a slow consumer, and the server closes it. The memory of NATS grows by this much for each slow connection. 0 is 64 MiB, as NATS sets it."`
	// Reconcilers holds the resync and the workers of each reconciler of
	// the NATS server whose definition sets none.
	Reconcilers Reconcilers `mapstructure:"reconcilers,omitempty"`
}

// NATSServerPprof is the listener of the Go profiles of the NATS process,
// net/http/pprof, on 127.0.0.1 only. A heap profile shows what holds the
// memory of the process.
type NATSServerPprof struct {
	// Enabled starts the listener.
	Enabled bool `mapstructure:"enabled" doc:"Serve the Go profiles of the NATS process, such as /debug/pprof/heap, on 127.0.0.1 at the port. Each user of the host can read them."`
	// Port is the port of the listener on 127.0.0.1.
	Port int `mapstructure:"port" doc:"Port of the pprof listener on 127.0.0.1." validate:"required_if=Enabled true,omitempty,min=1,max=65535"`
}

// NATSServerJetStream is the encryption of the JetStream store of the
// embedded server. With no KeyFile, the store is not encrypted.
type NATSServerJetStream struct {
	// KeyFile is the file of the key that encrypts the store.
	// MaxFileStore is the most bytes of the store in store_dir.
	MaxFileStore int    `mapstructure:"max_file_store" validate:"min=0"                  doc:"The most bytes of the JetStream store in store_dir, on the disk. JetStream refuses a stream or a bucket whose max_bytes the store has no room for. 0 is 75 percent of the free disk of store_dir at the start, as NATS sets it."                                                                                                                                           choice:"0 is 75 percent of the free disk of store_dir at the start"`
	KeyFile      string `mapstructure:"key_file"       validate:"omitempty,no_fips_only" doc:"File of the key that encrypts each stream and bucket in store_dir. Unset, the store is not encrypted. When the file does not exist, NATS makes the key at its first start, only while store_dir has no stream. The install makes the directory /var/lib/osapi/nats/pki/jetstream for it. FIPS 140-3 only mode refuses it: osapi seals each secret that it writes to NATS." choice:"empty leaves the store unencrypted; a file that does not exist gets a key that NATS makes at its first start"`
}

// NATSStream configuration for JetStream stream settings.
type NATSStream struct {
	// Name is the JetStream stream name.
	Name string `mapstructure:"name" validate:"required,nats_name" doc:"JetStream stream name for job notifications."`
	// Subjects is the subject filter for the stream.
	Subjects string `mapstructure:"subjects" validate:"required" doc:"Subject filter for the stream."`
	MaxMsgs  int64  `mapstructure:"max_msgs" validate:"min=-1"   doc:"Maximum number of messages retained." choice:"empty: no count limit, so a queued job stays until nats.kv.ttl"`
	// MaxConsumers is the most consumers of the stream: two for each agent,
	// and the two that each agent shares.
	MaxConsumers int    `mapstructure:"max_consumers" validate:"omitempty,min=1"             doc:"Most consumers of the stream: two for each agent, and the two that each agent shares for the jobs to any agent. Empty is the limit of the NATS server, 1000 consumers by default."`
	Storage      string `mapstructure:"storage"       validate:"omitempty,oneof=file memory" doc:"Storage backend: 'file' or 'memory'."` // "file" or "memory"
	Replicas     int    `mapstructure:"replicas"      validate:"omitempty,min=1,max=5"       doc:"Number of stream replicas (1 for single-node)."                                                                                                                                    choice:"empty is nats.replicas"`
	Discard      string `mapstructure:"discard"       validate:"omitempty,oneof=old new"     doc:"Discard policy when limits are reached: 'old' or 'new'. Empty is 'new'."` // "old" or "new"
}

// NATSKV configuration for KeyValue bucket settings.
type NATSKV struct {
	// Bucket is the KV bucket name for job definitions, status events and
	// agent results.
	Bucket   string `mapstructure:"bucket"    validate:"required,nats_name"          doc:"KV bucket for job definitions, status events and each agent's result."`
	TTL      string `mapstructure:"ttl"       validate:"omitempty,go_duration"       doc:"How long a job stays (Go duration), as nats setup sets it: its definition, status events and results in the bucket, and its message in the jobs stream, so that no agent gets a message whose job is gone. Empty keeps them until max_bytes and nats.stream.max_msgs."` // e.g. "24h"
	MaxBytes int64  `mapstructure:"max_bytes" validate:"min=-1"                      doc:"Maximum total size of the bucket in bytes."`
	Storage  string `mapstructure:"storage"   validate:"omitempty,oneof=file memory" doc:"Storage backend: 'file' or 'memory'."` // "file" or "memory"
	Replicas int    `mapstructure:"replicas"  validate:"omitempty,min=1,max=5"       doc:"Number of KV replicas."                                                                                                                                                                                                                                                choice:"empty is nats.replicas"`
}

// KVBucketInfo holds a KV bucket's human-readable name and its configured
// bucket name. It is returned by NATS.AllKVBuckets so callers can iterate
// all KV buckets without manually listing every sub-config field.
type KVBucketInfo struct {
	// Name is a human-readable label for the bucket (e.g. "job-queue").
	Name string
	// Key is the config key that sets the bucket (e.g. "nats.kv.bucket").
	Key string
	// Bucket is the bucket name from the config field.
	Bucket string
}

// ObjectStoreBucketInfo holds an Object Store bucket's human-readable name
// and its configured bucket name. It is returned by
// NATS.AllObjectStoreBuckets so callers can iterate all Object Store buckets
// without manually listing every sub-config field.
type ObjectStoreBucketInfo struct {
	// Name is a human-readable label for the bucket (e.g. "file-objects").
	Name string
	// Key is the config key that sets the bucket (e.g. "nats.objects.bucket").
	Key string
	// Bucket is the bucket name from the config field.
	Bucket string
}

// NATSDLQ configuration for Dead Letter Queue stream settings.
type NATSDLQ struct {
	MaxAge   string `mapstructure:"max_age"  validate:"omitempty,go_duration"       doc:"Maximum age of messages in the DLQ."` // e.g. "168h" (7 days), "24h"
	MaxMsgs  int64  `mapstructure:"max_msgs" validate:"min=-1"                      doc:"Maximum number of messages retained."`
	Storage  string `mapstructure:"storage"  validate:"omitempty,oneof=file memory" doc:"Storage backend: 'file' or 'memory'."` // "file" or "memory"
	Replicas int    `mapstructure:"replicas" validate:"omitempty,min=1,max=5"       doc:"Number of DLQ replicas."              choice:"empty is nats.replicas"`
}

// NATSConnection is a reusable NATS connection configuration block.
type NATSConnection struct {
	// URLs are the NATS servers: one, or each server of a cluster.
	URLs []string `mapstructure:"urls" doc:"The NATS servers to connect to, each nats://host:port or tls://host:port: one, or each server of a cluster. Each has the same scheme, tls:// goes with tls.enabled, and none has a user or a password: the credentials are in auth." validate:"min=1,dive,url,startswith=nats://|startswith=tls://"`
	// ClientName the NATS client name for identification.
	ClientName string `mapstructure:"client_name" doc:"Client name sent to NATS for identification."`
	// Namespace is a prefix for all NATS subjects used by this client.
	Namespace string `mapstructure:"namespace" doc:"Subject namespace prefix. Must match nats.server.namespace." validate:"omitempty,nats_name"`
	// Auth holds client-side authentication configuration.
	Auth NATSAuth `mapstructure:"auth,omitempty"`
	// TLS is how the connection checks a NATS server that serves TLS.
	TLS ClientTLS `mapstructure:"tls"`
}

// Controller holds the control plane configuration.
type Controller struct {
	Client        Client              `mapstructure:"client"`
	API           APIServer           `mapstructure:"api"`
	NATS          NATSConnection      `mapstructure:"nats"`
	Metrics       MetricsServer       `mapstructure:"metrics"`
	Notifications NotificationsConfig `mapstructure:"notifications,omitempty"`
	// UI holds settings for the embedded management UI.
	UI UIConfig `mapstructure:"ui,omitempty"`
	// PKI holds PKI enrollment and signing settings.
	PKI ControllerPKI `mapstructure:"pki,omitempty"`
	// Secrets holds the vaults that the controller resolves secrets from.
	Secrets ControllerSecrets `mapstructure:"secrets,omitempty"`
	// Join is the join of an agent over NATS.
	Join ControllerJoin `mapstructure:"join,omitempty"`
	// Extensions holds the rules of the approval of the extensions of a
	// build.
	Extensions ControllerExtensions `mapstructure:"extensions,omitempty"`
	// Reconcilers holds the resync and the workers of each reconciler of
	// the controller whose definition sets none.
	Reconcilers Reconcilers `mapstructure:"reconcilers,omitempty"`
	// Cluster holds the settings of the upgrade of a host of the Cluster
	// spec.
	Cluster ControllerCluster `mapstructure:"cluster,omitempty"`
	// Audit holds the sinks that the controller pushes the audit log to.
	Audit ControllerAudit `mapstructure:"audit,omitempty"`
	// Resources are the limits of the unit of the controller.
	Resources Resources `mapstructure:"resources"`
}

// Reconcilers holds the resync and the workers of each reconciler of a
// process whose definition sets none of its own. Resync or Workers of a
// definition replaces them for that reconciler.
type Reconcilers struct {
	// Resync puts each key that a reconciler saw in its queue again at this
	// interval, so that a missed event does not stay missed.
	Resync string `mapstructure:"resync" validate:"min_duration=1m" doc:"How often a reconciler whose definition sets no Resync puts each key that it saw in its queue again, so that a missed event does not stay missed, as a Go duration of one minute or more."`
	// Workers is how many keys a reconciler reconciles at the same time.
	Workers int `mapstructure:"workers" validate:"min=1" doc:"How many keys a reconciler whose definition sets no Workers reconciles at the same time."`
}

// ControllerCluster holds the settings of the upgrade of a host of the
// Cluster spec by the Cluster reconciler.
type ControllerCluster struct {
	// QuietTimeout is how long the reconciler waits for the jobs that run on
	// a host that it drained for its upgrade.
	QuietTimeout string `mapstructure:"quiet_timeout" validate:"positive_duration" doc:"How long the Cluster reconciler waits, as a Go duration, for the jobs that run on a host that it drained for its upgrade, before it sends the install update. The stop of the agent then waits for each job that still runs, up to agent.shutdown_timeout."`
}

// ControllerExtensions holds the rules of the approval of the extensions of
// a build.
type ControllerExtensions struct {
	// SeparateApprover refuses an approval by the person who asked for the
	// signature of the build. Off, for a fleet with one admin.
	SeparateApprover bool `mapstructure:"separate_approver" doc:"Refuse an approval of an extension by the subject that asked for the signature of the build, so that a second admin approves it. Off by default, because a fleet with one admin cannot then sign a build with an extension."`
}

// ControllerAudit holds the wait of a write for its audit entry, the sinks
// of the audit log and the settings of their delivery. Each sink has its own
// durable consumer of the audit stream, so a sink that is down or slow keeps
// its own position and never holds back the writer of the log.
type ControllerAudit struct {
	// StoreTimeout is the longest wait for the store to take one entry.
	StoreTimeout string `mapstructure:"store_timeout" validate:"positive_duration" doc:"The longest wait for the audit log to store one entry (Go duration). A request that changes something gets its answer after the log stores its entry. When the log does not store it in this time, the controller keeps the entry, tries it again after each store_timeout, and refuses each request that changes something with 503 until the log stores it."`
	// Sinks are the sinks, each with its name, type and destination.
	Sinks []AuditSink `mapstructure:"sinks" validate:"dive" doc:"The sinks that the controller pushes each audit entry to, each with name, type and the config block of its type." choice:"each sink that the controller pushes the log to; empty pushes none"`
	// Batch is the most entries in one delivery, and the most entries that
	// a sink has on its way at one time.
	Batch int `mapstructure:"batch" validate:"min=1,max=1000" doc:"The most audit entries in one delivery to a sink."`
	// Wait is how long one read of the consumer of a sink waits for an
	// entry.
	Wait string `mapstructure:"wait" validate:"go_duration" doc:"How long one read of the audit stream for a sink waits for a new entry (Go duration)."`
	// Timeout is the longest time of one delivery.
	Timeout string `mapstructure:"timeout" validate:"go_duration" doc:"The longest time of one delivery to a sink (Go duration). When a controller stops, a different controller continues the delivery after three times this."`
	// RetryMin and RetryMax are the first and the longest wait after a
	// delivery that failed. The wait doubles after each failure.
	RetryMin string `mapstructure:"retry_min" validate:"go_duration" doc:"The wait after the first delivery to a sink that failed (Go duration). It doubles after each failure."`
	RetryMax string `mapstructure:"retry_max" validate:"go_duration" doc:"The longest wait after a delivery to a sink that failed (Go duration)."`
	// Behind is the backlog of a sink at which the controller sets the
	// condition AuditSinkBehind.
	Behind int `mapstructure:"behind" validate:"min=1" doc:"The backlog of a sink, in entries, at which the controller sets the condition AuditSinkBehind."`
}

// AuditSink is one sink of controller.audit.sinks: its name, its type,
// where it starts, the actions that it gets, and the config block of its
// type.
type AuditSink struct {
	// Name names the sink, its consumer of the audit stream and its
	// reconciler.
	Name string `mapstructure:"name" validate:"required,max=53" doc:"The name of the sink: lower case letters, digits and hyphens, at most 53. It also names its consumer of the audit stream, sink-<name>, and its reconciler, audit-sink-<name>."`
	// Type is a registered sink type, such as webhook.
	Type string `mapstructure:"type" validate:"required" doc:"The type of the sink: webhook, syslog or otlp, or the type of an extension, such as acme.relay. osapi dsl sink list names each type of this build."`
	// Start is where a new sink starts in the audit stream.
	Start string `mapstructure:"start" validate:"required,oneof=new all" doc:"Where a new sink starts: new, the entries after the controller makes its consumer, or all, each entry that the audit stream still keeps. The consumer keeps its start, so a change of start changes only a new sink." choice:"no default: a sink is an item of a list"`
	// Actions are the prefixes of the actions that the sink gets.
	Actions []string `mapstructure:"actions" validate:"dive,required,max=128" doc:"The prefixes of the actions that the sink gets, such as agent. or PutNode. The action of an entry is its action, or the operation ID of a request through the API." choice:"empty gets each entry"`
	// Config is the config block of the type.
	Config map[string]any `mapstructure:"config" doc:"The settings of the type. The struct of the type gives its keys."`
}

// ControllerJoin is the join of an agent over NATS: where the agent reaches
// NATS, the bootstrap user that the join string carries, and the user that
// the join gives the agent. With the embedded server, the two users default
// to the users of nats.server.auth.users with the roles join and agent.
type ControllerJoin struct {
	// URLs are where an agent reaches NATS, in the join string.
	URLs []string `mapstructure:"urls" doc:"Where an agent reaches NATS, each nats://host:port or tls://host:port, which the join string carries: one, or each server of a cluster, with the same scheme. Empty is nats.server.url." validate:"omitempty,dive,url,startswith=nats://|startswith=tls://" choice:"where the agents reach NATS; empty is nats.server.url"`
	// User is the bootstrap user, which can only send the join request.
	User NATSUser `mapstructure:"user" doc:"The bootstrap NATS user that the join string carries: a user that can only send the join request. Empty is the user of nats.server.auth.users with the role join." choice:"the deployment's own user; empty takes the embedded server's"`
	// SigningKeyFile is, in operator mode, an account signing key seed, which
	// the controller mints the users of a join with.
	SigningKeyFile string `mapstructure:"signing_key_file" doc:"For a NATS server in operator mode: a file with a signing key seed (SA...) of osapi's account. The controller mints the join's bootstrap user, and each agent's own user, with it. Empty gives the static users." choice:"set for operator mode"`
	// AgentTTL is how long the JWT of an agent's NATS user lasts, in
	// operator mode. The agent renews it before then. A revocation stays
	// until the last JWT that it refuses expires, so the revocations in the
	// account do not grow for ever.
	AgentTTL string `mapstructure:"agent_ttl" doc:"For operator mode: how long the JWT of an agent's NATS user lasts, as a Go duration such as 720h. The agent renews it when a third is left, and the controller renews only an admitted machine: a revoked agent is cut from NATS when its JWT expires. A revocation of a NATS user stays until the last JWT that it refuses expires, in the account that NATS takes up to 1 MiB of. A host that is off for longer must join again." validate:"positive_duration" choice:"shorter: a revoked host goes sooner, a revocation goes sooner after the JWTs of the longer TTL expire, and a host that is off for the TTL must join again"`
	// JoinSigningKeyFile is the signing key of the join's bootstrap users,
	// when it is not SigningKeyFile.
	JoinSigningKeyFile string `mapstructure:"join_signing_key_file" doc:"For operator mode: a signing key seed (SA...) of osapi's account for the join's bootstrap users. Empty uses signing_key_file. With scoped, its template is the permissions of the join role." choice:"empty uses signing_key_file"`
	// ControllerKeySigningKeyFile is the signing key of the credential for
	// one use with which a controller on another host sends its key to
	// NATS.
	ControllerKeySigningKeyFile string `mapstructure:"controller_key_signing_key_file" doc:"For operator mode: a signing key seed (SA...) of osapi's account for the credential for one use with which a controller on a different host from NATS sends its key to NATS. Empty uses signing_key_file. With scoped, its template is the permissions of that credential." choice:"empty uses signing_key_file"`
	// Scoped is whether the signing keys are scoped: the template of each
	// sets the permissions, and the JWTs that they sign carry none.
	Scoped bool `mapstructure:"scoped" doc:"For operator mode: the signing keys are scoped, so the template of each key sets the permissions of the users that it signs: signing_key_file the agent role's, join_signing_key_file the join role's. osapi nats auth operator create makes them so." choice:"false: the JWTs carry the permissions of their role"`
	// Account is the public key of the account of SigningKeyFile.
	Account string `mapstructure:"account" doc:"For operator mode: the public key (A...) of osapi's account, which signing_key_file signs for." choice:"set for operator mode"`
	// Agent is the NATS user that the join gives the agent.
	Agent NATSUser `mapstructure:"agent" doc:"The NATS user that the join gives the agent. Empty is the user of nats.server.auth.users with the role agent." choice:"the deployment's own user; empty takes the embedded server's"`
	// Callout is osapi's auth callout service, for a NATS server whose
	// auth_callout block names osapi's issuer key.
	Callout JoinCallout `mapstructure:"callout"`
	// Revocation cuts the NATS user of a machine from the server at once
	// when an operator revokes, rejects or deletes the machine.
	Revocation JoinRevocation `mapstructure:"revocation"`
}

// JoinRevocation is what the controller needs, in operator mode, to add the
// NATS user of a machine that it removes to the revocations of osapi's
// account, and to send the account to the NATS server: the account's JWT,
// an operator signing key that signs it again, and a user of the system
// account that sends it.
type JoinRevocation struct {
	// AccountJWTFile is the JWT of osapi's account, which the controller
	// adds the revocations to.
	AccountJWTFile string `mapstructure:"account_jwt_file" doc:"For operator mode: a file with the JWT of osapi's account, as the NATS server has it. The controller adds the NATS user of each machine that it revokes, rejects or deletes to its revocations. Empty turns the revocation off: a removed agent is cut from NATS when its JWT expires." choice:"set for operator mode; osapi nats auth operator create writes account.jwt"`
	// OperatorSigningKeyFile is a signing key of the operator, which signs
	// the account with its revocations.
	OperatorSigningKeyFile string `mapstructure:"operator_signing_key_file" doc:"For operator mode: a file with a signing key seed (SO...) of the operator, which signs osapi's account again with its revocations." choice:"set with account_jwt_file"`
	// SystemCredsFile is a user of the system account, which sends the
	// account to the NATS server.
	SystemCredsFile string `mapstructure:"system_creds_file" doc:"For operator mode: the credentials of a user of the system account, which can send only the update of osapi's account to the NATS server." choice:"set with account_jwt_file"`
}

// JoinCallout is osapi's auth callout service: the NATS server sends it
// each connection that is not one of its auth_users, and the controller
// decides it, a join token or an admitted agent's key.
type JoinCallout struct {
	// IssuerKeyFile is the seed of the account key that the server's
	// auth_callout block names as its issuer.
	IssuerKeyFile string `mapstructure:"issuer_key_file" doc:"For a NATS server with auth callout: a file with the seed (SA...) of the account key that the server's auth_callout names as its issuer. The controller decides each connection of a join or an agent, and signs its user with it. Empty turns the callout off." choice:"set for auth callout"`
	// Account is the account that a join or an agent goes in.
	Account string `mapstructure:"account" doc:"For auth callout: the account that a join or an agent goes in, the account of osapi's streams, such as OSAPI." choice:"set for auth callout"`
	// Auth is how the controller connects as the user of the server's
	// auth_users that answers the server. Make it an nkey: a server with no
	// nkey user offers no nonce, and an agent signs the nonce with its key.
	Auth NATSAuth `mapstructure:"auth" doc:"For auth callout: how the controller connects as the user, among the server's auth_users, that answers the server's requests. Use type nkey: a NATS server offers each connection a nonce only when it has an nkey user, and an agent proves its key by signing it."`
}

// NATSUser is a NATS user and its password.
type NATSUser struct {
	Username string `mapstructure:"username" doc:"The username." choice:"the deployment's own user"`
	Password string `mapstructure:"password" doc:"The password." choice:"the deployment's own user" mask:"password" noref:"a NATS password cannot come from a vault, because osapi needs it to connect to NATS before it can read a vault"`
}

// JoinUsers are the bootstrap user and the agent user of the join over
// NATS: controller.join's, or else the users of the embedded server with
// the roles join and agent.
func (c Config) JoinUsers() (NATSUser, NATSUser) {
	join, agent := c.Controller.Join.User, c.Controller.Join.Agent
	for _, u := range c.NATS.Server.Auth.Users {
		switch {
		case u.Role == "join" && join.Username == "":
			join = NATSUser{Username: u.Username, Password: u.Password}
		case u.Role == "agent" && agent.Username == "":
			agent = NATSUser{Username: u.Username, Password: u.Password}
		}
	}

	return join, agent
}

// JoinURLs are where an agent reaches NATS in a join: controller.join.urls,
// or else nats.server.url, or none.
func (c Config) JoinURLs() []string {
	if len(c.Controller.Join.URLs) > 0 {
		return c.Controller.Join.URLs
	}
	if c.NATS.Server.URL != "" {
		return []string{c.NATS.Server.URL}
	}

	return nil
}

// ControllerSecrets holds the vaults of the controller.
type ControllerSecrets struct {
	// Vaults are the vaults, each with its name, type and targets.
	Vaults []vault.Spec `mapstructure:"vaults" validate:"dive" doc:"The vaults that a reference such as secret://default/registry-token names, each with name, type, targets and config. The signer holds the key of each vault of type nats."`
	// Timeout is the longest that the controller waits for each vault to
	// answer the read of its health, at each heartbeat.
	Timeout string `mapstructure:"timeout" validate:"positive_duration" doc:"The longest that the controller waits for a vault to answer the read of its health at each heartbeat, as a Go duration. A vault that does not answer in this time sets the condition VaultUnreachable of the controller."`
}

// UIConfig holds settings for the embedded management UI.
type UIConfig struct {
	// Enabled controls whether the embedded UI is served. Defaults to true.
	Enabled bool `mapstructure:"enabled" doc:"Serve the embedded UI."`
	// URL is where a person opens the UI. Health shows it beside the bind
	// address of the API, whose listener serves the UI.
	URL string `mapstructure:"url" doc:"Where a person opens the UI, shown by health beside the bind address." validate:"omitempty,http_url" choice:"where a person reaches it; empty shows the bind address"`
}

// APIServer holds the HTTP server config (port + security).
type APIServer struct {
	// Host the server binds to. Empty binds every interface. The UI uses the
	// same listener.
	Host string `mapstructure:"host" doc:"Host the REST API server, and the UI on its listener, binds to. Empty binds every interface." choice:"empty binds every interface"`
	// URL is where a person reaches the API. Health shows it beside the bind
	// address; osapi never requests it.
	URL string `mapstructure:"url" doc:"Where a person reaches the API, shown by health beside the bind address." validate:"omitempty,http_url" choice:"where a person reaches it; empty shows the bind address"`
	// Port the server will bind to.
	Port int `mapstructure:"port" doc:"Port the REST API server listens on." validate:"min=1,max=65535"`
	// Security contains security-related configuration for the server, such as CORS and tokens.
	Security ServerSecurity `mapstructure:"security"`
	// TLS makes the server serve HTTPS.
	TLS ServerTLS `mapstructure:"tls"`
	// JobTimeout is how long the controller waits for agent responses
	// before returning partial results. Uses Go duration format.
	JobTimeout string `mapstructure:"job_timeout" doc:"How long to wait for agent responses before returning partial results. Go duration format." validate:"positive_duration"`
	// MaxUpload is the most bytes of the body of an upload or an update of
	// a file of the Object Store, which the controller streams to the store.
	MaxUpload int64 `mapstructure:"max_upload" doc:"The most bytes of a file that an upload or an update of the Object Store takes. The controller streams the body, and refuses it at the first byte over the limit." validate:"min=1"`
}

// Client configuration settings.
type Client struct {
	// URL the client will connect to
	URL string `mapstructure:"url" doc:"Base URL the CLI client connects to."`
	// Timeout is the longest that one request of the CLI waits for its whole
	// answer. It is more than the longest call of the API, a command that
	// runs for its limit of 300 seconds, so it ends only a call to a
	// controller that does not answer.
	Timeout string `mapstructure:"timeout" validate:"positive_duration" doc:"The longest that one request of the CLI waits for its whole answer, as a Go duration. It is more than the longest call of the API, so it ends only a call to a controller that does not answer."`
	// Security contains security-related configuration for the client, such as access tokens.
	Security ClientSecurity `mapstructure:"security"`
	// TLS is what the client trusts on an https:// URL.
	TLS ClientTLS `mapstructure:"tls"`
}

// ClientTLS is how osapi checks a server that it connects to over TLS: the
// CLI to the controller, the OTLP exporter and the trace reader to the
// tracing backend, and the controller and each agent to NATS. ClientTLS.Config builds the TLS config of each.
type ClientTLS struct {
	// Enabled connects with TLS. A URL with https:// uses TLS without it.
	Enabled bool `mapstructure:"enabled" doc:"Connect with TLS. A URL that starts with https:// uses TLS without it."`
	// CAFile is a PEM certificate that osapi trusts, besides the system's
	// roots, such as a private CA or a self-signed certificate.
	CAFile string `mapstructure:"ca_file" doc:"A PEM certificate to trust besides the system's roots, such as a private CA or the self-signed api.crt in the controller.pki.key_dir of a controller." choice:"a certificate of the operator; empty trusts the system roots"`
	// Fingerprint pins the certificate of the server, in the place of the
	// roots, CAFile and the name.
	Fingerprint string `mapstructure:"fingerprint" doc:"The SHA-256 of the one certificate to trust, SHA256:<hex>, as osapi pki cert get gives it, in place of the roots, ca_file and the check of the name." validate:"omitempty,cert_fingerprint" choice:"the certificate of the server; empty checks it against the roots and ca_file"`
	// CertFile and KeyFile are the client certificate, for a server that
	// asks for one (mutual TLS).
	CertFile string `mapstructure:"cert_file" doc:"The PEM client certificate, for a server that asks for one (mutual TLS). Set it with key_file." validate:"required_with=KeyFile" choice:"a certificate of the operator; empty sends none"`
	// KeyFile is the PEM private key of CertFile.
	KeyFile string `mapstructure:"key_file" doc:"The PEM private key of cert_file." validate:"required_with=CertFile" choice:"a certificate of the operator; empty sends none"`
	// ServerName is the name to check the certificate against, when it is
	// not the host that osapi connects to.
	ServerName string `mapstructure:"server_name" doc:"The name to check the server's certificate against, when it is not the host of the address." choice:"empty checks the host of the address"`
	// InsecureSkipVerify accepts any certificate. osapi logs a warning at
	// each start that has it on.
	InsecureSkipVerify bool `mapstructure:"insecure_skip_verify" doc:"Accept any certificate of the server, so anyone in the path can read and change the traffic. For a test only: osapi logs a warning at each start that has it on."`
}

// CustomRole defines a named set of permissions that can be assigned to tokens.
type CustomRole struct {
	// Permissions granted to this role.
	Permissions []types.Permission `mapstructure:"permissions" validate:"dive,permission"`
}

// ServerTLS makes a server of osapi serve TLS: the API, each metrics
// server, and the NATS server. With no certificate set, the server makes a
// self-signed one in the key directory of its component at its first start,
// and uses it after that: controller.pki.key_dir for the API and the
// controller's metrics, agent.pki.key_dir for the agent's metrics, and
// nats.server.key_dir for NATS and its metrics.
type ServerTLS struct {
	// Enabled serves TLS on the server's port, in place of plain text.
	Enabled bool `mapstructure:"enabled" doc:"Serve TLS on the port (HTTPS for the API and metrics), in place of plain text. Without cert_file and key_file, the server makes a self-signed certificate in the key directory of its component: controller.pki.key_dir, agent.pki.key_dir or nats.server.key_dir. That directory must be one that the server's user can write."`
	// CertFile is the PEM certificate to serve, with its chain.
	CertFile string `mapstructure:"cert_file" doc:"The PEM certificate to serve, with its chain, such as one from tailscale cert or certbot. Set it with key_file, or neither for the self-signed certificate." validate:"required_with=KeyFile" choice:"a certificate of the operator; empty is a self-signed certificate in the key directory of the component"`
	// KeyFile is the PEM private key of CertFile.
	KeyFile string `mapstructure:"key_file" doc:"The PEM private key of cert_file." validate:"required_with=CertFile" choice:"a certificate of the operator; empty is a self-signed certificate in the key directory of the component"`
}

// ServerSecurity represents security-related settings for the server.
type ServerSecurity struct {
	// CORS Cross-Origin Resource Sharing (CORS) settings for the server.
	CORS CORS `mapstructure:"cors"`
	// SigningKeys are the keys that sign and verify tokens. The first key
	// signs a new token. Each key verifies a token whose kid is its ID.
	SigningKeys []SigningKey `mapstructure:"signing_keys" validate:"omitempty,unique=ID,dive" mask:"password" doc:"HS256 keys for JWTs, each an id and a key. Without one, the controller makes a key in controller.pki.key_dir at its first start, which controller token generate on its host also uses. The first key signs; each key verifies the tokens with its id as kid. The environment variable takes id=key pairs with commas between them. Each key has at least 32 characters, also a key that a reference names and the key in controller.pki.key_dir: the controller refuses to start with a shorter one. Generate a key with openssl rand -hex 32. A key can be a reference, secret://<vault>/<key>, which the controller resolves at startup." choice:"the controller makes one at its first start when there is none"`
	// Roles defines custom roles with fine-grained permissions.
	Roles map[types.Role]CustomRole `mapstructure:"roles" validate:"dive" doc:"Custom roles with fine-grained permissions." choice:"custom roles; the built-in roles need none"`
}

// SigningKey is one key of controller.api.security.signing_keys.
type SigningKey struct {
	// ID names the key in the kid header of each token that it signs.
	ID string `mapstructure:"id" validate:"required"`
	// Key is the HS256 key. Must be at least validation.MinSigningKeyLen
	// characters (see openssl rand -hex 32).
	Key string `mapstructure:"key" validate:"required,signing_key" mask:"password"`
}

// Keys are the signing keys as authtoken uses them, in the order of the
// config: the first signs.
func (s ServerSecurity) Keys() authtoken.Keys {
	keys := make(authtoken.Keys, 0, len(s.SigningKeys))
	for _, k := range s.SigningKeys {
		keys = append(keys, authtoken.Key{ID: k.ID, Secret: k.Key})
	}

	return keys
}

// ClientSecurity represents security-related settings for the client.
type ClientSecurity struct {
	// BearerToken is the JWT used for role-based access control.
	BearerToken string `mapstructure:"bearer_token" validate:"omitempty" mask:"password" doc:"JWT bearer token for client requests. Generate with osapi controller token generate. It can be a reference, secret://<vault>/<key>, which the command resolves from the vaults of its config." choice:"the token of the person or the program; osapi controller token generate makes one"`
}

// CORS represents the CORS (Cross-Origin Resource Sharing) settings.
type CORS struct {
	// List of origins allowed to access the server (e.g., "foo").
	AllowOrigins []string `mapstructure:"allow_origins,omitempty" doc:"Origins allowed to make cross-origin requests. An empty list disables CORS headers entirely." choice:"empty refuses cross-origin requests"`
}

// AgentConsumer configuration for the agent's JetStream consumer settings.
type AgentConsumer struct {
	// Name is the durable consumer name.
	Name string `mapstructure:"name" doc:"Durable consumer name." validate:"omitempty,nats_name"`
	// MaxDeliver is the maximum number of redelivery attempts before sending to DLQ.
	MaxDeliver int `mapstructure:"max_deliver" doc:"Maximum redelivery attempts before sending to DLQ."`
	// AckWait is the time to wait for an ACK before redelivering.
	AckWait string `mapstructure:"ack_wait" doc:"Time to wait for an ACK before redelivering." validate:"positive_duration"` // e.g. "30s", "1m"
	// MaxAckPending is the maximum outstanding unacknowledged messages.
	MaxAckPending int `mapstructure:"max_ack_pending" doc:"Maximum outstanding unacknowledged messages."`
	// MaxWaiting is the most pull requests that wait at one time on the
	// consumer of _any, which each agent shares.
	MaxWaiting int `mapstructure:"max_waiting" validate:"min=1" doc:"Most pull requests that wait at one time on the consumer that each agent shares for the jobs to any agent: one for each agent. NATS refuses a pull request past it. The consumer keeps the highest value of the agents: a higher value makes the consumer again, and a lower value does not change it."`
	// ReplayPolicy is "instant" or "original".
	ReplayPolicy string `mapstructure:"replay_policy" doc:"Replay policy: 'instant' or 'original'." validate:"omitempty,oneof=instant original"`
	// BackOff durations between redelivery attempts.
	BackOff []string `mapstructure:"back_off" doc:"Backoff durations between redelivery attempts." validate:"dive,go_duration"` // e.g. ["30s", "2m", "5m"]
	// InactiveThreshold is how long a consumer can be idle before NATS
	// removes it.
	InactiveThreshold string `mapstructure:"inactive_threshold" doc:"How long a job consumer can be idle before NATS removes it (Go duration). Empty keeps it." validate:"omitempty,go_duration"` // e.g. "24h"
}

// AgentPending configures the changes that can cut the agent off from osapi,
// such as a netplan change, which stay pending until the controller confirms
// them.
type AgentPending struct {
	// RescueAfter is how long a change stays pending before the rescue on
	// the host rolls it back.
	RescueAfter string `mapstructure:"rescue_after" doc:"How long a change that can cut the agent off, such as a netplan change, stays pending before the rescue on the host rolls it back, unless the controller confirms it. Go duration format." validate:"positive_duration"`
}

// AgentBroker configures the root broker of the agent. The broker reads no
// config, so the install writes these keys into its unit.
type AgentBroker struct {
	// Runtime bounds a privileged call or step whose definition sets no
	// MaxRuntime. The transient unit of the run stops after it.
	Runtime string `mapstructure:"runtime" validate:"positive_duration" doc:"The longest that a privileged call or step of a behavior runs when its definition sets no MaxRuntime, as a Go duration. The transient unit of the run stops after it. The broker reads no config, so the install writes it into the unit of the broker."`
	// Resources are the limits of the broker and of each call and step that
	// it runs, which the install writes on osapi-work.slice.
	Resources BrokerResources `mapstructure:"resources"`
}

// BrokerResources are the resource limits of the root broker. The broker
// reads no config, so the install of the agent writes them on
// osapi-work.slice, where the broker and each call and step that it runs
// are (ADR 0050).
type BrokerResources struct {
	// Systemd are the resource directives of systemd on osapi-work.slice.
	Systemd initsys.Directives `mapstructure:"systemd" validate:"no_problem" doc:"The resource directives of systemd that the install of the agent writes on osapi-work.slice, where the root broker and each call and step that it runs are, such as MemoryHigh: 1G. A directive that is not a resource directive, such as ExecStart, a value that is not of the type of its directive, and a value with a line break are refused. The refusal names each directive that the map takes." choice:"empty sets no limit on osapi-work.slice"`
}

// Resources are the resource limits of the unit of a component, which the
// install writes in the unit (ADR 0050).
type Resources struct {
	// Systemd are the resource directives of systemd in the unit.
	Systemd initsys.Directives `mapstructure:"systemd" validate:"no_problem" doc:"The resource directives of systemd that the install writes in the unit of the component, such as MemoryHigh: 512M or CPUWeight: 100. A directive that is not a resource directive, such as ExecStart, a value that is not of the type of its directive, and a value with a line break are refused. The refusal names each directive that the map takes." choice:"empty sets no limit in the unit"`
	// GOMEMLimitPercent is GOMEMLIMIT of the component, a percent of the
	// MemoryHigh of Systemd.
	// NearPercent is the percent of MemoryHigh or MemoryMax of the unit at
	// which the RSS of the process sets LimitsNear.
	NearPercent       int `mapstructure:"near_percent"       validate:"min=0,max=100" doc:"The percent of MemoryHigh or MemoryMax of the unit of the component, as systemd read it back, at which the resident memory (RSS) of its process sets the condition LimitsNear."                                                     choice:"0 turns the check off"`
	GOMEMLimitPercent int `mapstructure:"gomemlimit_percent" validate:"min=0,max=100" doc:"GOMEMLIMIT of the component, which the install sets in its unit when systemd sets MemoryHigh, as a percent of MemoryHigh. The garbage collector of Go then frees memory before the kernel slows the process. 0 sets no GOMEMLIMIT."`
}

// AgentExec configures the commands that osapi runs on a host.
type AgentExec struct {
	// Timeout bounds a command whose caller gave no deadline of its own.
	Timeout string `mapstructure:"timeout" validate:"positive_duration" doc:"The longest that a command runs when its caller gives no deadline of its own, as a Go duration: long enough for a package installation over a slow mirror, short enough that a command that waits on a prompt does not outlive the agent."`
}

// AgentFacts configuration for the agent's facts collection settings.
type AgentFacts struct {
	// Interval is how often the agent collects and publishes facts.
	Interval string `mapstructure:"interval" validate:"positive_duration" doc:"How often the agent collects and publishes facts."` // e.g. "5m", "1h"
	// Disabled are the gohai collectors that the agent does not run for its
	// facts: a built-in one, such as network, or a gohai extension of the
	// binary, such as acme.raid.
	Disabled []string `mapstructure:"disabled" doc:"The gohai collectors that the agent does not run for its facts, such as acme.raid: a built-in fact collector or a gohai extension of the binary." choice:"empty runs each collector of the facts"`
}

// AgentConditions holds threshold configuration for node conditions.
type AgentConditions struct {
	MemoryPressureThreshold int     `mapstructure:"memory_pressure_threshold" validate:"min=1,max=100" doc:"Memory pressure threshold (percent used)."`
	HighLoadMultiplier      float64 `mapstructure:"high_load_multiplier"      validate:"gt=0"          doc:"High load multiplier (load1 / cpu_count)."`
	DiskPressureThreshold   int     `mapstructure:"disk_pressure_threshold"   validate:"min=1,max=100" doc:"Disk pressure threshold (percent used)."`
	PressureThreshold       int     `mapstructure:"pressure_threshold"        validate:"min=0,max=100" doc:"The percent of the last 60 seconds in which a task of the host stalled on the CPU, the memory or the IO (PSI some avg60) at which the agent sets the condition LimitsNear." choice:"0 turns the check off"`
}

// ProcessConditions holds threshold configuration for process-level conditions.
type ProcessConditions struct {
	// MemoryPressureBytes is the RSS threshold in bytes (0 = disabled).
	MemoryPressureBytes int64 `mapstructure:"memory_pressure_bytes" doc:"Process RSS threshold in bytes (0 = disabled)." choice:"0 turns the condition off" validate:"min=0"`
	// HighCPUPercent is the CPU usage threshold as a percentage (0 = disabled).
	HighCPUPercent float64 `mapstructure:"high_cpu_percent" doc:"Process CPU threshold as percentage (0 = disabled)." choice:"0 turns the condition off" validate:"min=0"`
}

// AgentPKI holds PKI configuration for the agent.
type AgentPKI struct {
	// KeyDir is the directory for agent keypair storage.
	KeyDir string `mapstructure:"key_dir" doc:"Directory of the agent's key pair."`
	// JoinTimeout bounds the join over HTTPS. The agent then asks to be
	// admitted over NATS.
	JoinTimeout string `mapstructure:"join_timeout" validate:"positive_duration" doc:"The longest that the join of the agent over HTTPS waits for the controller, as a Go duration. After it, the agent asks to be admitted over NATS."`
}

// ControllerPKI holds PKI configuration for the controller.
type ControllerPKI struct {
	// KeyDir is the directory of the files that the controller makes. The
	// signer keeps the controller key.
	KeyDir string `mapstructure:"key_dir" doc:"Directory of the files that the controller makes: its self-signed certificates, its token signing key and its pending audit entries. The signer keeps the controller key."`
	// AutoAdmit admits each machine that asks to join, with no operator.
	AutoAdmit bool `mapstructure:"auto_admit" doc:"Admit each machine that asks to join, with no operator (dev/test only)."`
	// RotationGracePeriod is how long both old and new keys are accepted
	// during key rotation. Uses Go duration format.
	RotationGracePeriod string `mapstructure:"rotation_grace_period" doc:"Grace period during key rotation where both old and new keys are accepted. Go duration format." validate:"positive_duration"`
	// RetiredKeyLifetime is how long a controller key that a switch before
	// the last one replaced still verifies the jobs that it signed. Uses Go
	// duration format.
	RetiredKeyLifetime string `mapstructure:"retired_key_lifetime" doc:"How long after a rotation of the controller's key replaced it a retired key still verifies the jobs that it signed, such as 168h. After it, job list and job get show such a job as unreadable. Go duration format." validate:"positive_duration"`
	// DeleteAfter deletes an admitted machine that has not reported for
	// this long. Empty is never. Uses Go duration format.
	DeleteAfter string `mapstructure:"delete_after" doc:"Delete an admitted machine that has not reported for this long, such as 720h. Empty is never. Go duration format." validate:"omitempty,go_duration" choice:"empty keeps a machine that stops reporting"`
	// NameGracePeriod is how old the record of a name that no admitted
	// machine has is before the stale-machine reconciler frees it. Uses Go
	// duration format.
	NameGracePeriod string `mapstructure:"name_grace_period" validate:"positive_duration" doc:"How old the record of a name that no admitted machine has must be before the stale-machine reconciler frees it, as a Go duration. A join, an admit or a rename writes its admitted record in this time after it claims the name."`
}

// AgentConfig configuration settings.
type AgentConfig struct {
	// Join is the join string: nats:// or tls:// for a join over NATS, or
	// osapi://<host>:<port>?token=...&fp=SHA256:... for one over HTTPS,
	// that osapi controller join token create prints. An agent that is not
	// admitted joins with it at its first start.
	Join string `mapstructure:"join" mask:"password" doc:"The join string that osapi controller join token create prints. An agent that is not admitted joins with it at its first start and is admitted at once: over NATS for nats:// and tls://, which also gives the agent its NATS user, or over HTTPS for osapi://. Without it, the agent asks to be admitted over NATS." choice:"the join string of the operator; empty asks over NATS"`
	// NATS connection settings for the agent.
	NATS NATSConnection `mapstructure:"nats"`
	// Consumer settings for the agent's JetStream consumer.
	Consumer AgentConsumer `mapstructure:"consumer,omitempty"`
	// Facts settings for the agent's facts collection.
	Facts AgentFacts `mapstructure:"facts,omitempty"`
	// Pending settings for the changes that can cut the agent off.
	Pending AgentPending `mapstructure:"pending,omitempty"`
	// Exec settings for the commands that the agent runs.
	Exec AgentExec `mapstructure:"exec,omitempty"`
	// Broker settings for the root broker, which the install writes into
	// its unit.
	Broker AgentBroker `mapstructure:"broker,omitempty"`
	// Resources are the limits of the unit of the agent.
	Resources Resources `mapstructure:"resources"`
	// Hostname identifies this agent instance for routing.
	Hostname string `mapstructure:"hostname" doc:"Agent hostname for direct routing. Defaults to the system hostname when empty." choice:"empty is the host's own hostname"`
	// ShutdownTimeout is how long a stop of the agent waits for the jobs that
	// run before it leaves the registry. It is longer than the longest step.
	ShutdownTimeout string `mapstructure:"shutdown_timeout" validate:"positive_duration" doc:"How long a stop of the agent waits for the jobs that it runs, as a Go duration, before it leaves the registry. The agent takes no new job then. A job that still runs at the end is cut: the controller audits it as job.cut, and NATS gives its message to the next start. The default is longer than the longest privileged step, 30m, and the install gives the unit of the agent a stop time that is 1m longer."`
	// MaxJobs is the most jobs of each kind, reads or changes, that the
	// agent runs at the same time.
	MaxJobs int `mapstructure:"max_jobs" doc:"The most jobs of each kind, reads or changes, that the agent runs at the same time. Its own job consumer and the consumer of _any that each agent shares take their jobs of a kind from one limit." validate:"min=1"`
	// Labels are key-value pairs for label-based routing (e.g., role: web, env: prod).
	// Maximum 5 labels per agent. Each label creates multiple NATS consumers
	// for hierarchical prefix matching. A label of the join token wins for
	// each key that it sets. The controller counts only the labels of the
	// join token and of its config of the agent.
	Labels map[string]string `mapstructure:"labels" doc:"Key-value labels for label-based routing (max 5). Values can be hierarchical with dot separators. Each prefix of each label is a filter subject of the job consumer of the agent. A label of the join token wins for each key that it sets, and the controller's config of the agent wins over both. The controller counts only the labels of the join token and of its config of the agent, and shows each other label as reported. See Job System Architecture for details." validate:"max=5" choice:"the labels of the host, which the operator picks"`
	// Conditions holds threshold settings for node condition evaluation.
	Conditions AgentConditions `mapstructure:"conditions,omitempty"`
	// ProcessConditions holds threshold settings for process-level condition evaluation.
	ProcessConditions ProcessConditions `mapstructure:"process_conditions,omitempty"`
	// PKI holds PKI enrollment and signing settings.
	PKI     AgentPKI      `mapstructure:"pki,omitempty"`
	Metrics MetricsServer `mapstructure:"metrics"`
	// Reconcilers holds the resync and the workers of each reconciler of
	// the agent whose definition sets none.
	Reconcilers Reconcilers `mapstructure:"reconcilers,omitempty"`
}
