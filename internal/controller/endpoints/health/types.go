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

package health

import (
	"time"

	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// LivenessInput is the input of the liveness probe, which has none.
type LivenessInput struct{}

// ReadyInput is the input of the readiness probe, which has none.
type ReadyInput struct{}

// StatusInput is the input of status: the type of component to show.
type StatusInput struct {
	Component types.ComponentType `json:"component,omitempty" in:"query" validate:"omitempty,enum" doc:"Show only the components of this type: controller, nats or agent. The other parts of the status stay."`
}

// TimelineInput is a page of the timeline of the controllers and the NATS
// servers: the events older than the cursor after, newest first, with the
// filters.
type TimelineInput struct {
	Component types.ComponentType `json:"component,omitempty" in:"query" validate:"omitempty,enum"          doc:"Only the events of this type of component: controller or nats. An agent writes its timeline to its own record, which osapi client agent get shows."`
	Host      string              `json:"host,omitempty"      in:"query" validate:"omitempty,min=1,max=255" doc:"Only the events of the component on this host."`
	After     string              `json:"after,omitempty"     in:"query" validate:"omitempty,max=19"        doc:"The next of the page before: the page has the events older than it. Empty for the first page."                                                      pattern:"^[0-9]*$"`
	Limit     int                 `json:"limit,omitempty"     in:"query" validate:"min=1,max=500"           doc:"The most events of the page."                                                                                                                                          default:"100"`
}

// TimelineResponse is a page of the timeline of the controllers and the NATS
// servers.
type TimelineResponse struct {
	_     struct{}         `title:"Events" schema:"ComponentTimeline"`
	Items []ComponentEvent `                                          json:"items"          doc:"The events of the page, newest first."               empty:"No component wrote an event yet."`
	Next  string           `                                          json:"next,omitempty" doc:"The after of the next page. Empty on the last page."`
}

// ComponentEvent is one event of the timeline of a controller or of a NATS
// server.
type ComponentEvent struct {
	_         struct{}  `schema:"ComponentEvent"`
	Time      time.Time `                        json:"time"              doc:"When it happened."                                                                                                                         render:"age"`
	Component string    `                        json:"component"         doc:"controller or nats."                                                                                                                                    example:"controller"`
	Host      string    `                        json:"host"              doc:"The host of the component."                                                                                                                             example:"osapi-01"`
	Event     string    `                        json:"event"             doc:"What happened: started, stopped, health_changed, lease_taken, lease_lost or cert_rotated."                                                              example:"started"`
	Message   string    `                        json:"message,omitempty" doc:"What the event tells: the version, the reconciler of a lease, the old and the new status of a part, or the fingerprints of a certificate."                                   none:"none"`
}

// Response is the liveness probe's answer.
type Response struct {
	_ struct{} `schema:"HealthResponse"`

	Status string `json:"status" doc:"Health status." example:"ok" render:"status"`
}

// ReadyResponse is the readiness probe's answer.
type ReadyResponse struct {
	Status string `json:"status"          doc:"Readiness status."             example:"ready" render:"status"`
	Error  string `json:"error,omitempty" doc:"Error message when not ready."`
}

// StatusResponse is the health of each component, with the metrics of the
// system.
type StatusResponse struct {
	_            struct{}             `title:"Controller"`
	Status       string               `                   json:"status"                  doc:"Overall health status."                                                                                                                                                                                                                                                                                                              example:"ok"    render:"status"`
	Version      string               `                   json:"version"                 doc:"Application version."                                                                                                                                                                                                                                                                                                                example:"0.1.0"`
	Uptime       string               `                   json:"uptime"                  doc:"Time since server started."                                                                                                                                                                                                                                                                                                          example:"2h30m"`
	Checks       []Check              `                   json:"checks"                  doc:"What the controller that answered checked for this answer: its connection to NATS and to the KV store, whether the job store is near its limit, and the state of all the reconcilers, up to 15 seconds old."`
	Attention    []Attention          `                   json:"attention,omitempty"     doc:"Each thing that needs a person, the worst first: a check that is not ok, a component that is not Ready or has a condition, a sub-component that is not ok, and a certificate that expires in 30 days or less or that expired, for a token with pki:read. A scoped token gets the components and the certificates of its hosts only."                                 empty:"Nothing needs attention."`
	Registry     []ComponentEntry     `                   json:"registry,omitempty"      doc:"All registered components with health details, each with its sub-components."                                                                                                                                                                                                                                                                                                                         label:"Components"`
	Jobs         *JobStats            `                   json:"jobs,omitempty"`
	Streams      []StreamInfo         `                   json:"streams,omitempty"       doc:"JetStream stream statistics."`
	KVBuckets    []KVBucketInfo       `                   json:"kv_buckets,omitempty"    doc:"KV bucket statistics."                                                                                                                                                                                                                                                                                                                                                                                label:"KV buckets"`
	ObjectStores []ObjectStoreInfo    `                   json:"object_stores,omitempty" doc:"Object Store statistics."`
	Consumers    int                  `                   json:"consumers"               doc:"Total number of JetStream consumers: the sum of the consumers of each stream."                                                                                                                                                                                                                                                                       render:"-"`
	NATS         *natsconn.Connection `                   json:"nats,omitempty"          doc:"The NATS server that the controller that answered is on, as it reads it at the request."                                                                                                                                                                                                                                                                                                              label:"NATS"`
	Agents       *AgentStats          `                   json:"agents,omitempty"`
	FIPS         *FIPSStats           `                   json:"fips,omitempty"          doc:"How many of the processes of the registry are approved in FIPS 140-3 mode. Absent when no process reports a mode."                                                                                                                                                                                                                                                                                    label:"FIPS"`
	Certificates *CertStats           `                   json:"certificates,omitempty"  doc:"How the certificates are, for a token with pki:read. pki cert list has each one."`
}

// Attention is one thing that needs a person: what is wrong, where, and
// how bad.
type Attention struct {
	_        struct{} `title:"Needs attention"`
	Tone     string   `                        json:"tone"               doc:"How bad it is: err, it went wrong, or warn, it needs attention."                                                                         example:"warn"               render:"status"`
	Kind     string   `                        json:"kind"               doc:"What it is: check, a check of the controller that answered; cert, a certificate; or the type of a component: controller, nats or agent." example:"agent"`
	Hostname string   `                        json:"hostname,omitempty" doc:"The host of the component or of the certificate. Absent for a check."                                                                    example:"web-01"`
	Name     string   `                        json:"name,omitempty"     doc:"The name of the check, of the sub-component or of the certificate. Absent for the component itself."                                     example:"api"`
	Text     string   `                        json:"text"               doc:"What is wrong, in words."                                                                                                                example:"web-01 is Draining"`
}

// Check is one check that the controller made for its answer, such as its
// connection to NATS.
type Check struct {
	Name   string `json:"name"            doc:"What was checked, such as nats."                                                                                                                                                                example:"nats"`
	Status string `json:"status"          doc:"ok, or error. The check reconcilers is paused when a person paused one and none has an error. The check rollout is waiting while a gate of the rollout of the Cluster spec waits for an admin." example:"ok"   render:"status"`
	Error  string `json:"error,omitempty" doc:"Why the check is not ok. Absent when it is ok. For reconcilers, the counts and the names, such as 1 has an error: cluster. For rollout, the revision, the gate and the failures."`
}

// StreamInfo is one JetStream stream.
type StreamInfo struct {
	Name      string `json:"name"      doc:"Stream name."                       example:"JOBS"`
	Messages  int    `json:"messages"  doc:"Number of messages in the stream."  example:"42"`
	Bytes     int    `json:"bytes"     doc:"Total bytes in the stream."         example:"1024" render:"bytes"`
	Consumers int    `json:"consumers" doc:"Number of consumers on the stream." example:"1"`
}

// KVBucketInfo is one KV bucket.
type KVBucketInfo struct {
	Name  string `json:"name"  doc:"KV bucket name."               example:"job-queue"`
	Keys  int    `json:"keys"  doc:"Number of keys in the bucket." example:"10"`
	Bytes int    `json:"bytes" doc:"Total bytes in the bucket."    example:"2048"      render:"bytes"`
	// MaxBytes is the limit of the bucket, so a reader sees how full it is.
	MaxBytes int `json:"max_bytes" doc:"The bucket's limit in bytes. -1 or 0 is no limit." example:"536870912" render:"bytes"`
}

// ObjectStoreInfo is one Object Store bucket.
type ObjectStoreInfo struct {
	Name string `json:"name" doc:"Object Store bucket name." example:"file-objects"`
	Size int    `json:"size" doc:"Total bytes in the store." example:"5242880"      render:"bytes"`
}

// JobStats is the count of the jobs in each state.
type JobStats struct {
	Total      int `json:"total"      doc:"Total number of jobs."                                         example:"100"`
	Submitted  int `json:"submitted"  doc:"Number of jobs that no agent has taken."                       example:"5"`
	Processing int `json:"processing" doc:"Number of jobs currently processing."                          example:"2"`
	Completed  int `json:"completed"  doc:"Number of completed jobs."                                     example:"90"`
	Failed     int `json:"failed"     doc:"Number of failed jobs."                                        example:"3"`
	NotFound   int `json:"not_found"  doc:"Number of reads that found no item: an answer, not a failure." example:"1"`
	DLQ        int `json:"dlq"        doc:"Number of jobs in the dead letter queue."                      example:"0"`
}

// AgentStats is the count of the agents, with each one.
type AgentStats struct {
	Total    int           `json:"total"              doc:"Total number of registered agents."                                                                                                                                     example:"5"`
	Ready    int           `json:"ready"              doc:"Number of agents with Ready status."                                                                                                                                    example:"5"`
	Admitted int           `json:"admitted,omitempty" doc:"Number of machines whose admission record is admitted: the count that the fleet must have. A machine that stopped reporting stays in it until delete_after deletes it." example:"6"`
	Tone     string        `json:"tone"               doc:"How the agents are: the worst tone of an agent that needs attention, else warn when fewer agents are Ready than admitted, else ok."                                     example:"ok" render:"status"`
	Agents   []AgentDetail `json:"agents,omitempty"   doc:"Per-agent registration details."                                                                                                                                                     render:"-"`
}

// FIPSStats is how many of the processes of the registry are approved in
// FIPS 140-3 mode, as fips_approved of each says.
type FIPSStats struct {
	Approved int    `json:"approved" doc:"The number of the processes that are approved in FIPS 140-3 mode: fips_approved of each is true."                        example:"2"`
	Total    int    `json:"total"    doc:"The number of the processes that report a FIPS 140-3 mode. A host that asks to join is not one."                         example:"3"`
	Tone     string `json:"tone"     doc:"ok when each process is approved in FIPS 140-3 mode, else warn: a process that is not approved needs a look, not a fix." example:"warn" render:"status"`
}

// CertStats is how the certificates are.
type CertStats struct {
	Tone string `json:"tone" doc:"err when a certificate expires in 30 days or less, or expired; warn when the certificates could not be read; else ok." example:"ok" render:"status"`
}

// AgentDetail is one registered agent.
type AgentDetail struct {
	Hostname   string `json:"hostname"         doc:"Agent hostname."                         example:"web-01"`
	Labels     string `json:"labels,omitempty" doc:"Formatted label string."                 example:"group=web.prod"`
	Registered string `json:"registered"       doc:"Time since last heartbeat registration." example:"15s ago"`
}

// ComponentEntry is one registered component, with its health.
type ComponentEntry struct {
	Type         string                `json:"type,omitempty"          doc:"Component type (agent, controller, nats), or the name of a sub-component, such as api."                                                                                                                                                                                                          example:"agent"`
	Hostname     string                `json:"hostname,omitempty"      doc:"Component hostname."                                                                                                                                                                                                                                                                             example:"web-01"`
	Status       string                `json:"status,omitempty"        doc:"Component status."                                                                                                                                                                                                                                                                               example:"Ready"                                render:"status"`
	Health       string                `json:"health,omitempty"        doc:"The worst tone of a component, from its status, its conditions and its sub-components: ok, warn or err. Absent on a sub-component."                                                                                                                                                              example:"ok"                                   render:"status"`
	Parts        string                `json:"parts,omitempty"         doc:"The sub-components that are ok, of all, such as 2/3. Absent when the component has none."                                                                                                                                                                                                        example:"2/2"`
	Conditions   []types.ConditionType `json:"conditions,omitempty"    doc:"Active conditions."                                                                                                                                                                                                                                                                                                                                             none:"-"`
	Reasons      []string              `json:"reasons,omitempty"       doc:"The reason of each active condition, in the order of the conditions, such as prod does not answer in 3s. Empty for a condition with none."                                                                                                                                                                                                                                     table:"-"`
	Age          string                `json:"age,omitempty"           doc:"Time since component started."                                                                                                                                                                                                                                                                   example:"7h 6m"`
	CPUPercent   float32               `json:"cpu_percent,omitempty"   doc:"Process CPU usage percentage."                                                                                                                                                                                                                                                                   example:"2.1"                                                                           label:"CPU %"`
	MemBytes     int64                 `json:"mem_bytes,omitempty"     doc:"Process RSS memory in bytes."                                                                                                                                                                                                                                                                    example:"134217728"                            render:"bytes"                           label:"Mem"`
	Version      string                `json:"version,omitempty"       doc:"Build version of the component's binary."                                                                                                                                                                                                                                                        example:"v0.2.1-0.20261119003517-f6bc5af55ceb"`
	Build        string                `json:"build,omitempty"         doc:"Who built the binary of a controller, from the signature of the fleet of its SHA-256: release vX, built by this fleet, key N, signed by a key that is revoked or that the fleet does not have, or not signed. Absent for another component, and when the controller cannot read the signatures." example:"built by this fleet, key 2"`
	BinarySHA256 string                `json:"binary_sha256,omitempty" doc:"The SHA-256 of the binary of a controller. Absent for another component."                                                                                                                                                                                                                                                                                                      table:"-"`
	FIPS         string                `json:"fips,omitempty"          doc:"The FIPS 140-3 mode of the component's process, then what is not approved, by kind, such as off · 1 TLS listener not approved, or approved. pki tls has the section, with each reason."                                                                                                          example:"off"                                                                           label:"FIPS"`
	FIPSMode     types.FIPSMode        `json:"fips_mode,omitempty"     doc:"The FIPS 140-3 mode of the component's process: off, on or only."                                                                                                                                                                                                                                                                                                              table:"-" label:"FIPS mode"`
	FIPSApproved *bool                 `json:"fips_approved"           doc:"Whether the component's process is in FIPS 140-3 mode and each TLS listener and each algorithm is approved: the FIPS verdict that ends in approved. Null when the component reports no crypto."                                                                                                                                                                 none:"unknown" table:"-" label:"FIPS approved"`
	Crypto       *cryptoreport.Report  `json:"crypto,omitempty"        doc:"The crypto of the component's process: the Go Cryptographic Module, its FIPS 140-3 mode, each TLS listener, and each algorithm with whether it is approved."                                                                                                                                                                                                                   table:"-"`
	NATS         *natsconn.Connection  `json:"nats,omitempty"          doc:"The NATS server that the component's process is on, from its heartbeat."                                                                                                                                                                                                                                                                                                                 label:"NATS"`
	Extensions   []types.Extension     `json:"extensions,omitempty"    doc:"The extensions of the binary of a controller, each kind, with what the Go checksum database says of each hash. Absent for another component, and for a controller with no extension."`
	Address      string                `json:"address,omitempty"       doc:"Listen address of a sub-component, such as :8080."`
	URL          string                `json:"url,omitempty"           doc:"Where a person opens a sub-component, from its url config key."`
	Error        string                `json:"error,omitempty"         doc:"Why a sub-component has the status error, such as the loop of the controller that failed."`
	Components   []ComponentEntry      `json:"components,omitempty"    doc:"The sub-components of the component, such as its api and its metrics server, sorted by name."`
}
