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
	"cmp"
	"fmt"
	"time"

	"github.com/osapi-io/osapi/internal/config"
)

// durations are the durations of the config that the controller reads, each
// parsed once, before the controller connects. An empty value is zero.
type durations struct {
	jobTimeout      time.Duration
	signerTimeout   time.Duration
	resync          time.Duration
	rotationGrace   time.Duration
	retiredLifetime time.Duration
	agentTTL        time.Duration
	secretsTimeout  time.Duration
	quietTimeout    time.Duration
	nameGrace       time.Duration
}

// parseDurations parses the durations of cfg. A value that does not parse
// is the error, with its key.
func parseDurations(
	cfg config.Config,
) (durations, error) {
	var d durations
	for _, k := range []struct {
		key   string
		value string
		to    *time.Duration
	}{
		{"controller.api.job_timeout", cfg.Controller.API.JobTimeout, &d.jobTimeout},
		{"signer.timeout", cfg.Signer.Timeout, &d.signerTimeout},
		{"controller.reconcilers.resync", cfg.Controller.Reconcilers.Resync, &d.resync},
		{"controller.pki.rotation_grace_period", cfg.Controller.PKI.RotationGracePeriod, &d.rotationGrace},
		{"controller.pki.retired_key_lifetime", cfg.Controller.PKI.RetiredKeyLifetime, &d.retiredLifetime},
		{"controller.join.agent_ttl", cfg.Controller.Join.AgentTTL, &d.agentTTL},
		{"controller.secrets.timeout", cfg.Controller.Secrets.Timeout, &d.secretsTimeout},
		{"controller.cluster.quiet_timeout", cfg.Controller.Cluster.QuietTimeout, &d.quietTimeout},
		{"controller.pki.name_grace_period", cfg.Controller.PKI.NameGracePeriod, &d.nameGrace},
	} {
		v, err := time.ParseDuration(cmp.Or(k.value, "0"))
		if err != nil {
			return durations{}, fmt.Errorf("%s: %w", k.key, err)
		}
		*k.to = v
	}

	return d, nil
}
