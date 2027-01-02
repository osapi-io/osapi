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

package controllercmd

import (
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/secret/vault"
)

// Defaults are the defaults of the controller section of the config, which
// controller start owns: a key that the config file and the environment do
// not set takes its value from here. osapi config default get prints them.
var Defaults = config.Controller{
	// GOMEMLIMIT is 90 percent of MemoryHigh, until the lab measures it. The
	// map sets no limit until the lab measures the use of the component
	// (ADR 0050).
	Resources: config.Resources{GOMEMLimitPercent: 90, NearPercent: 90},
	Client:    config.Client{URL: "https://localhost:8080", Timeout: "10m"},
	API: config.APIServer{
		Port:       8080,
		JobTimeout: "30s",
		// 1 GiB: the most bytes of the body of a file upload or update.
		MaxUpload: 1 << 30,
		// TLS on, with a self-signed certificate made at the first start
		// (osapi-io/osapi#1413).
		TLS: config.ServerTLS{Enabled: true},
	},
	NATS: config.NATSConnection{
		URLs:       []string{"tls://localhost:4222"},
		ClientName: "osapi-controller",
		Namespace:  "osapi",
		Auth:       config.NATSAuth{Type: "none"},
		TLS:        config.ClientTLS{Enabled: true},
	},
	Metrics: config.MetricsServer{
		Enabled: true, Host: "0.0.0.0", Port: 9090, TLS: config.ServerTLS{Enabled: true},
	},
	Notifications: config.NotificationsConfig{
		Enabled:          true,
		Notifier:         "log",
		RenotifyInterval: "5m",
	},
	UI: config.UIConfig{Enabled: true},
	// The callout's own connection, which only a server with auth callout
	// uses. An agent's JWT lasts 30 days, so a host can be off for a month,
	// and the revocations of a month fit the account that NATS takes.
	Join: config.ControllerJoin{
		AgentTTL: "720h",
		Callout:  config.JoinCallout{Auth: config.NATSAuth{Type: "none"}},
	},
	PKI: config.ControllerPKI{
		KeyDir:              "/var/lib/osapi/controller/pki",
		RotationGracePeriod: "24h",
		RetiredKeyLifetime:  "168h",
		// A claim of a name writes its admitted record in seconds.
		NameGracePeriod: "5m",
	},
	// A host that the Cluster reconciler drained for its upgrade gets 5m for
	// its jobs; the stop of its agent waits for the rest.
	Cluster: config.ControllerCluster{QuietTimeout: "5m"},
	// A write waits at most 5s for its audit entry. A sink gets at most 100
	// entries in one delivery. After a failure it waits 1s, then twice as
	// long each time, up to 5m.
	Audit: config.ControllerAudit{
		StoreTimeout: "5s",
		Batch:        100,
		Wait:         "1s",
		Timeout:      "10s",
		RetryMin:     "1s",
		RetryMax:     "5m",
		Behind:       1000,
	},
	// The vault that secret://default/<key> names. The signer makes its key
	// at the first start of the controller. Each vault has 3s to answer the
	// read of its health, so a heartbeat ends in its deadline of 10s.
	Secrets: config.ControllerSecrets{
		Vaults:  []vault.Spec{{Name: "default", Type: "nats"}},
		Timeout: "3s",
	},
	Reconcilers: config.Reconcilers{Resync: "10m", Workers: 1},
}
