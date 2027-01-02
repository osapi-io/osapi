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

package natsserver

import "github.com/osapi-io/osapi/internal/config"

// storageFile is the storage of each stream and bucket of the defaults: on
// disk.
const storageFile = "file"

// Defaults are the defaults of the nats section of the config, which nats
// start owns: the embedded server, and the names, limits and storage of each
// stream and bucket that osapi makes. osapi config default get prints them.
var Defaults = config.NATS{
	// One replica, for the one embedded server. A cluster sets 3.
	Replicas: 1,
	// GOMEMLIMIT is 90 percent of MemoryHigh, until the lab measures it. The
	// map sets no limit until the lab measures the use of the component
	// (ADR 0050).
	Resources: config.Resources{GOMEMLimitPercent: 90, NearPercent: 90},
	Server: config.NATSServer{
		Host:      "localhost",
		Port:      4222,
		StoreDir:  "/var/lib/osapi/nats",
		KeyDir:    "/var/lib/osapi/nats/pki",
		Namespace: "osapi",
		// Operator mode, with the credentials that the server makes at its
		// first start (osapi-io/osapi#1413).
		Auth: config.NATSServerAuth{Type: "operator"},
		Metrics: config.MetricsServer{
			Enabled: true, Host: "0.0.0.0", Port: 9092, TLS: config.ServerTLS{Enabled: true},
		},
		// TLS on, with a self-signed certificate made at the first start
		// (osapi-io/osapi#1413).
		TLS: config.ServerTLS{Enabled: true},
		// No profiles, but on the port that a person sets enabled for.
		Pprof: config.NATSServerPprof{Port: 6060},
		// 64 MiB for each slow connection, as NATS has it, until the lab
		// measures it (ADR 0050).
		MaxPending:  67108864,
		Reconcilers: config.Reconcilers{Resync: "10m", Workers: 1},
	},
	Stream: config.NATSStream{
		// A message lives as long as its job: nats.kv.ttl. No count limit:
		// a job that waits for an offline host stays until its age. A limit
		// that a person sets fails the publish of a new job, and does not
		// drop a queued one.
		Name: "JOBS", Subjects: "jobs.>",
		// Two consumers for each agent of a fleet of 10000, with room.
		MaxConsumers: 25000, Storage: storageFile, Discard: "new",
	},
	KV: config.NATSKV{
		Bucket: "job-queue", TTL: "1h", MaxBytes: 536870912, Storage: storageFile,
	},
	DLQ: config.NATSDLQ{MaxAge: "168h", MaxMsgs: 1000, Storage: storageFile},
	Audit: config.NATSAudit{
		Stream: "AUDIT", Subject: "audit", MaxAge: "720h", MaxBytes: 52428800,
		Storage: storageFile,
	},
	Registry: config.NATSRegistry{
		Bucket:  "agent-registry",
		TTL:     "30s",
		Storage: storageFile,
	},
	Facts: config.NATSFacts{Bucket: "agent-facts", TTL: "5m", Storage: storageFile},
	State: config.NATSState{Bucket: "agent-state", Storage: storageFile},
	Objects: config.NATSObjects{
		Bucket: "file-objects",
		// 1 GiB. JetStream stores at most 75% of the free disk of store_dir, and
		// refuses a bucket that is larger: 10 GiB did not start on a host with
		// 13 GB free (osapi-io/osapi#1989).
		MaxBytes: 1073741824,
		Storage:  storageFile,
	},
	FileState:  config.NATSFileState{Bucket: "file-state", Storage: storageFile},
	Secrets:    config.NATSSecrets{Bucket: "secrets", History: 10, Storage: storageFile},
	Enrollment: config.NATSEnrollment{Bucket: "agent-enrollment", Storage: storageFile},
	Reconcile:  config.NATSReconcile{Bucket: "reconcile", Storage: storageFile},
	Cluster:    config.NATSCluster{Bucket: "cluster", Storage: storageFile},
}
