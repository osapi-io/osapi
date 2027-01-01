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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/kvconflict"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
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
	// A struct of strings, numbers, a time, a list and a map of strings
	// marshals with no error, and json sorts the keys of the map.
	data, _ := json.Marshal(struct {
		MachineID string          `json:"machine_id"`
		Config    job.AgentConfig `json:"config"`
	}{s.MachineID, s.Config})

	return append([]byte("osapi-agent-config-v1\n"), data...)
}

// GetAgentConfig is the config that the controller holds for the agent
// with machineID, in an agent.config.get span that names the agent by its
// machine ID and its hostname. An agent that has none has the zero config,
// version 0. A config that a controller key did not sign, or that names a
// different machine, is an error, and nobody applies it.
func (c *Client) GetAgentConfig(
	ctx context.Context,
	machineID string,
	hostname string,
) (job.AgentConfig, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "agent.config.get",
		trace.WithAttributes(
			attribute.String("osapi.agent.machine_id", machineID),
			attribute.String("osapi.agent.hostname", hostname),
		),
	)
	defer span.End()
	cfg, err := c.agentConfig(ctx, machineID)

	return cfg, opspan.Status(span, err)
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
	s, err := c.openAgentConfig(machineID, entry.Value())

	return s.Config, err
}

// openAgentConfig is the signed config of machineID in value. One that a
// controller key did not sign, or that names a different machine, is an
// error.
func (c *Client) openAgentConfig(
	machineID string,
	value []byte,
) (signedAgentConfig, error) {
	var s signedAgentConfig
	if err := json.Unmarshal(value, &s); err != nil {
		return signedAgentConfig{}, fmt.Errorf("the config of %s: %w", machineID, err)
	}
	if s.MachineID != machineID {
		return signedAgentConfig{}, fmt.Errorf(
			"the config of %s names the machine %q", machineID, s.MachineID)
	}
	if c.pkiSigner == nil || !slices.ContainsFunc(c.pkiSigner.StoredRecordKeys(),
		func(key pki.PublicKey) bool {
			return pki.Verified(key, s.payload(), s.Signature)
		}) {
		return signedAgentConfig{}, fmt.Errorf(
			"the config of %s is not signed by a key of the controller", machineID)
	}

	return s, nil
}

// SignAgentConfigs signs again each stored agent config that the current
// key of the controller did not sign, in an agent.config.sign span: an agent
// has only the current and the previous key of the controller, so it refuses
// a config that an earlier key signed. The version and the values stay as
// they are. A config that no key of the controller signed is not the
// controller's, so it stays as it is, with a warning. It gives the machine
// ID of each config that it signed, also with an error.
func (c *Client) SignAgentConfigs(
	ctx context.Context,
) ([]string, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "agent.config.sign")
	defer span.End()
	signed, err := c.signAgentConfigs(ctx)
	span.SetAttributes(attribute.Int("osapi.agent.configs_signed", len(signed)))

	return signed, opspan.Status(span, err)
}

// signAgentConfigs writes each config only over the revision that it read: a
// config that changes at the same time is an error, and the next call reads
// it again.
func (c *Client) signAgentConfigs(
	ctx context.Context,
) ([]string, error) {
	if c.configBucket == "" {
		return nil, fmt.Errorf("agent config bucket not configured")
	}
	if c.pkiSigner == nil {
		return nil, ErrNoSigner
	}
	keys, err := c.natsClient.KVKeys(ctx, c.configBucket, bus.AgentConfigPrefix+">")
	if err != nil {
		return nil, fmt.Errorf("list the agent configs: %w", err)
	}
	var signed []string
	for _, key := range keys {
		machineID := strings.TrimPrefix(key, bus.AgentConfigPrefix)
		entry, err := c.natsClient.KVGet(ctx, c.configBucket, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return signed, fmt.Errorf("read the config of %s: %w", machineID, err)
		}
		s, err := c.openAgentConfig(machineID, entry.Value())
		if err != nil {
			c.logger.Warn("an agent config is not signed again: set it again",
				slog.String("machine_id", machineID), slog.String("error", err.Error()))

			continue
		}
		// A signature of a suite is the same each time, so the current key
		// signed a config whose signature does not change.
		signature, err := c.pkiSigner.SignContext(ctx, s.payload())
		if err != nil {
			return signed, fmt.Errorf("sign the config of %s: %w", machineID, err)
		}
		if bytes.Equal(signature, s.Signature) {
			continue
		}
		s.Signature = signature
		data, err := c.JSONMarshalFn(s)
		if err != nil {
			return signed, fmt.Errorf("marshal the config of %s: %w", machineID, err)
		}
		if _, err := c.natsClient.KVUpdate(ctx, c.configBucket, key, data,
			entry.Revision()); err != nil {
			return signed, fmt.Errorf("write the config of %s: %w", machineID, err)
		}
		signed = append(signed, machineID)
	}

	return signed, nil
}

// SetAgentConfig sets the labels, the removed labels, the max jobs, the log
// level and the facts interval of set as the config of the agent with
// machineID, as its next version, signed, in an agent.config.set span.
func (c *Client) SetAgentConfig(
	ctx context.Context,
	machineID string,
	set job.AgentConfig,
) (job.AgentConfig, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "agent.config.set",
		trace.WithAttributes(
			attribute.String("osapi.agent.machine_id", machineID),
		),
	)
	defer span.End()
	cfg, err := c.setAgentConfig(ctx, machineID, set)
	span.SetAttributes(attribute.Int("osapi.agent.config_version", cfg.Version))

	return cfg, opspan.Status(span, err)
}

// configWriteAttempts is how many times setAgentConfig reads and writes
// the version when a different write changes it at the same time.
const configWriteAttempts = 3

// setAgentConfig takes the next version of machineID, one higher than the
// highest version that the controller wrote for it, and writes the config
// with it, signed (writeAgentConfig). It takes the version only over the
// revision that it read, so two writes at the same time cannot both take the
// same version. The version comes from its own key, not from the config in
// the bucket, so it only goes up.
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
		RemovedLabels: set.RemovedLabels,
		MaxJobs:       set.MaxJobs,
		LogLevel:      set.LogLevel,
		FactsInterval: set.FactsInterval,
		UpdatedAt:     time.Now().UTC(),
	}
	s := signedAgentConfig{MachineID: machineID, Config: cfg}
	signature, err := c.pkiSigner.SignContext(ctx, s.payload())
	if err != nil {
		return job.AgentConfig{}, fmt.Errorf("sign the config of %s: %w", machineID, err)
	}
	s.Signature = signature
	data, err := c.JSONMarshalFn(s)
	if err != nil {
		return job.AgentConfig{}, fmt.Errorf("marshal the config of %s: %w", machineID, err)
	}
	if err := c.writeAgentConfig(ctx, machineID, version, data); err != nil {
		return job.AgentConfig{}, err
	}

	return cfg, nil
}

// writeAgentConfig writes data, the config of machineID with version, at the
// revision of the config that it read. A config in the bucket with a higher
// version stays: the versions give the order of the writes, so a write that
// took its version later already replaced data. A config that does not open
// (openAgentConfig) has no version, and data replaces it.
func (c *Client) writeAgentConfig(
	ctx context.Context,
	machineID string,
	version int,
	data []byte,
) error {
	key := bus.AgentConfigPrefix + machineID
	for range configWriteAttempts {
		entry, err := c.natsClient.KVGet(ctx, c.configBucket, key)
		switch {
		case errors.Is(err, jetstream.ErrKeyNotFound):
			_, err = c.natsClient.KVCreate(ctx, c.configBucket, key, data)
		case err != nil:
			return fmt.Errorf("read the config of %s: %w", machineID, err)
		default:
			stored, oerr := c.openAgentConfig(machineID, entry.Value())
			if oerr == nil && stored.Config.Version >= version {
				return nil
			}
			_, err = c.natsClient.KVUpdate(ctx, c.configBucket, key, data, entry.Revision())
		}
		if err == nil {
			return nil
		}
		if !kvconflict.Is(err) {
			return fmt.Errorf("write the config of %s: %w", machineID, err)
		}
	}

	return fmt.Errorf(
		"write the config of %s: it changed %d times during the write",
		machineID,
		configWriteAttempts,
	)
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
