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

package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/reconcilers/agentfacts"
)

// ConfigVersionFile is the file in agent.pki.key_dir of the version of
// the last config that the agent took from the controller.
const ConfigVersionFile = "config.version"

// applyConfig reads the config that the controller holds for the agent,
// and applies a new version. The job client refuses a config that a
// controller key did not sign, or that names a different machine. The
// agent also refuses a version that is lower than the last one that it
// took, which it keeps in ConfigVersionFile, so the version that it applies
// only goes up, also after a restart. At its start, the agent applies the
// version that it took before again. Its labels replace the labels of the agent's
// config file and of its join token with the same keys, each key that it
// removes goes away, and its max jobs replaces the file's
// when it is set, as its log level replaces the level of the file. A
// change of labels or of max jobs restarts the job
// consumers, on the subjects of the labels and with max jobs in flight,
// under lifecycleMu, as a drain does. agent-config calls it at each run, so a
// change applies within its interval. A new facts interval runs agent-facts
// now.
func (a *Agent) applyConfig(
	ctx context.Context,
) error {
	cfg, err := a.jobClient.GetAgentConfig(ctx, a.machineID, a.currentHostname())
	if err != nil {
		return fmt.Errorf("read the agent's config: %w", err)
	}
	if _, applied := a.settings(); cfg.Version == applied {
		return nil
	}
	versionFile := filepath.Join(a.appConfig.Agent.PKI.KeyDir, ConfigVersionFile)
	taken, err := a.takenConfigVersion(versionFile)
	if err != nil {
		return fmt.Errorf("the version of the agent's config: %w", err)
	}
	if cfg.Version < taken {
		return fmt.Errorf("refused the config version %d, older than %d, which the agent took",
			cfg.Version, taken)
	}
	if cfg.Version > taken {
		if err := atomicfile.Write(ctx, a.appFs, versionFile,
			[]byte(strconv.Itoa(cfg.Version)), 0o640); err != nil {
			return fmt.Errorf("keep the version of the agent's config: %w", err)
		}
	}
	labels := maps.Clone(a.fileLabels)
	if labels == nil {
		labels = map[string]string{}
	}
	maps.Copy(labels, cfg.Labels)
	for _, k := range cfg.RemovedLabels {
		delete(labels, k)
	}
	maxJobs := a.fileMaxJobs
	if cfg.MaxJobs > 0 {
		maxJobs = cfg.MaxJobs
	}
	level := a.fileLogLevel
	if cfg.LogLevel != "" {
		// The controller refuses any other text.
		if err := level.UnmarshalText([]byte(string(cfg.LogLevel))); err != nil {
			return fmt.Errorf("refused the config version %d: %w", cfg.Version, err)
		}
	}

	// A config of the controller with no interval above zero keeps the
	// file's.
	file, err := configDuration("agent.facts.interval", a.fileFactsInterval)
	if err != nil {
		return err
	}
	facts := file
	d, err := configDuration("facts_interval", cfg.FactsInterval)
	if err != nil {
		return fmt.Errorf("refused the config version %d: %w", cfg.Version, err)
	}
	if d > 0 {
		facts = d
	}

	a.lifecycleMu.Lock()
	a.configVersion = cfg.Version
	// The interval that the controller's config set, or the file's.
	refacts := facts != cmp.Or(a.factsInterval, file)
	if refacts {
		a.factsInterval = facts
	}
	relevel := a.logLevel != nil && a.logLevel.Level() != level
	if relevel {
		a.logLevel.Set(level)
	}
	restart := !maps.Equal(labels, a.appConfig.Agent.Labels) ||
		maxJobs != a.appConfig.Agent.MaxJobs
	changed := restart || relevel || refacts
	if restart {
		running := a.consumerCancel != nil
		if running {
			a.cancelConsumersLocked()
		}
		a.appConfig.Agent.Labels = labels
		a.appConfig.Agent.MaxJobs = maxJobs
		if running {
			a.startConsumersLocked()
		}
	}
	a.lifecycleMu.Unlock()
	if refacts {
		a.wake(ctx, agentfacts.Reconciler.Name())
	}

	a.logger.Info("applied the agent's config",
		slog.Int("version", cfg.Version), slog.Any("labels", labels),
		slog.Int("max_jobs", maxJobs), slog.String("log_level", level.String()),
		slog.Duration("facts_interval", facts))
	if changed {
		a.lifecycle(
			ctx,
			"config_applied",
			fmt.Sprintf(
				"config version %d, labels %s, max jobs %d, log level %s, facts interval %s",
				cfg.Version,
				labelString(labels),
				maxJobs,
				strings.ToLower(level.String()),
				facts,
			),
		)
	}

	return nil
}

// takenConfigVersion is the version in file, or 0 when there is no file.
func (a *Agent) takenConfigVersion(
	file string,
) (int, error) {
	data, err := avfs.ReadFile(a.appFs, file)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", file, err)
	}
	version, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", file, err)
	}

	return version, nil
}

// labelString is labels as k=v, in order.
func labelString(
	labels map[string]string,
) string {
	parts := make([]string, 0, len(labels))
	for _, k := range slices.Sorted(maps.Keys(labels)) {
		parts = append(parts, k+"="+labels[k])
	}

	return strings.Join(parts, ",")
}
