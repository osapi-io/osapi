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

package client

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/kvconflict"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// signedAgentConfig is how the config bucket holds the config of an agent:
// the config, the machine that it is for, and the signature of the
// controller over the two.
type signedAgentConfig struct {
	MachineID string          `json:"machine_id"`
	Config    job.AgentConfig `json:"config"`
	Signature []byte          `json:"signature"`
}

// payload is what the signature covers: a domain prefix, so that it is not
// the signature of anything else, then the machine ID and the config.
func (s signedAgentConfig) payload() []byte {
	// A struct of strings, numbers, a time and a map of strings marshals
	// with no error, and json sorts the keys of the map.
	//nolint:errcheck // a struct of strings, numbers, a time and a map always marshals
	data, _ := json.Marshal(struct {
		MachineID string          `json:"machine_id"`
		Config    job.AgentConfig `json:"config"`
	}{s.MachineID, s.Config})

	return append([]byte("osapi-agent-config-v1\n"), data...)
}

// GetAgentConfig is the config that the controller holds for the agent
// with machineID, in an agent.config.get span. An agent that has none has
// the zero config, version 0. A config that a controller key did not sign,
// or that names a different machine, is an error, and nobody applies it.
func (c *Client) GetAgentConfig(
	ctx context.Context,
	machineID string,
) (job.AgentConfig, error) {
	ctx, span := opspan.Start(ctx, tracerName, "agent.config.get",
		attribute.String("osapi.agent.machine_id", machineID),
	)
	cfg, err := c.agentConfig(ctx, machineID)

	return cfg, opspan.End(span, err)
}

// agentConfig reads the signed config of machineID, and checks it.
func (c *Client) agentConfig(
	ctx context.Context,
	machineID string,
) (job.AgentConfig, error) {
	if c.configBucket == "" {
		return job.AgentConfig{}, fmt.Errorf("agent config bucket not configured")
	}
	entry, err := c.natsClient.KVGet(ctx, c.configBucket, bus.AgentConfigPrefix+machineID)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return job.AgentConfig{}, nil
	}
	if err != nil {
		return job.AgentConfig{}, fmt.Errorf("read the config of %s: %w", machineID, err)
	}
	var s signedAgentConfig
	if err := json.Unmarshal(entry.Value(), &s); err != nil {
		return job.AgentConfig{}, fmt.Errorf("the config of %s: %w", machineID, err)
	}
	if s.MachineID != machineID {
		return job.AgentConfig{}, fmt.Errorf(
			"the config of %s names the machine %q", machineID, s.MachineID)
	}
	if c.pkiSigner == nil || !slices.ContainsFunc(c.pkiSigner.StoredRecordKeys(),
		func(key ed25519.PublicKey) bool {
			return len(key) == ed25519.PublicKeySize &&
				ed25519.Verify(key, s.payload(), s.Signature)
		}) {
		return job.AgentConfig{}, fmt.Errorf(
			"the config of %s is not signed by a key of the controller", machineID)
	}

	return s.Config, nil
}

// SetAgentConfig sets the labels, the max jobs, the log level and the facts
// interval of set as the config of the agent with machineID, as its next
// version, signed, in an agent.config.set span.
func (c *Client) SetAgentConfig(
	ctx context.Context,
	machineID string,
	set job.AgentConfig,
) (job.AgentConfig, error) {
	ctx, span := opspan.Start(ctx, tracerName, "agent.config.set",
		attribute.String("osapi.agent.machine_id", machineID),
	)
	cfg, err := c.setAgentConfig(ctx, machineID, set)
	span.SetAttributes(attribute.Int("osapi.agent.config_version", cfg.Version))

	return cfg, opspan.End(span, err)
}

// configWriteAttempts is how many times setAgentConfig reads and writes
// the version when a different write changes it at the same time.
const configWriteAttempts = 3

// setAgentConfig takes the next version of machineID, one higher than the
// highest version that the controller wrote for it, and writes the config
// with it, signed. It takes the version only over the revision that it
// read, so two writes at the same time cannot both take the same version.
// The version comes from its own key, not from the config in the bucket,
// so it only goes up.
func (c *Client) setAgentConfig(
	ctx context.Context,
	machineID string,
	set job.AgentConfig,
) (job.AgentConfig, error) {
	if c.configBucket == "" {
		return job.AgentConfig{}, fmt.Errorf("agent config bucket not configured")
	}
	if c.pkiSigner == nil {
		return job.AgentConfig{}, fmt.Errorf("sign the config of %s: no signer", machineID)
	}
	version, err := c.nextConfigVersion(ctx, machineID)
	if err != nil {
		return job.AgentConfig{}, err
	}
	cfg := job.AgentConfig{
		Version:       version,
		Labels:        set.Labels,
		MaxJobs:       set.MaxJobs,
		LogLevel:      set.LogLevel,
		FactsInterval: set.FactsInterval,
		UpdatedAt:     time.Now().UTC(),
	}
	s := signedAgentConfig{MachineID: machineID, Config: cfg}
	s.Signature = c.pkiSigner.Sign(s.payload())
	data, err := c.JSONMarshalFn(s)
	if err != nil {
		return job.AgentConfig{}, fmt.Errorf("marshal the config of %s: %w", machineID, err)
	}
	if _, err := c.natsClient.KVPut(ctx, c.configBucket, bus.AgentConfigPrefix+machineID,
		data); err != nil {
		return job.AgentConfig{}, fmt.Errorf("write the config of %s: %w", machineID, err)
	}

	return cfg, nil
}

// nextConfigVersion takes the version one higher than the highest version
// that the controller wrote for machineID, and keeps it as the highest.
func (c *Client) nextConfigVersion(
	ctx context.Context,
	machineID string,
) (int, error) {
	key := bus.AgentConfigVersionPrefix + machineID
	for range configWriteAttempts {
		version, revision := 0, uint64(0)
		entry, err := c.natsClient.KVGet(ctx, c.configBucket, key)
		switch {
		case errors.Is(err, jetstream.ErrKeyNotFound):
		case err != nil:
			return 0, fmt.Errorf("read the config version of %s: %w", machineID, err)
		default:
			version, err = strconv.Atoi(string(entry.Value()))
			if err != nil {
				return 0, fmt.Errorf("the config version of %s: %w", machineID, err)
			}
			revision = entry.Revision()
		}
		next := []byte(strconv.Itoa(version + 1))
		if revision == 0 {
			_, err = c.natsClient.KVCreate(ctx, c.configBucket, key, next)
		} else {
			_, err = c.natsClient.KVUpdate(ctx, c.configBucket, key, next, revision)
		}
		if err == nil {
			return version + 1, nil
		}
		if !kvconflict.Is(err) {
			return 0, fmt.Errorf("write the config version of %s: %w", machineID, err)
		}
	}

	return 0, fmt.Errorf(
		"write the config version of %s: it changed %d times during the write",
		machineID,
		configWriteAttempts,
	)
}
