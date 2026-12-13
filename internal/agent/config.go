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
// config file with the same keys, and its max jobs replaces the file's
// when it is set, as its log level replaces the level of the file. A
// change of labels or of max jobs restarts the job
// consumers, on the subjects of the labels and with max jobs in flight,
// under lifecycleMu, as a drain does. The heartbeat calls it, so a change applies within one heartbeat.
func (a *Agent) applyConfig(
	ctx context.Context,
) {
	cfg, err := a.jobClient.GetAgentConfig(ctx, a.machineID)
	if err != nil {
		a.logger.Warn("failed to read the agent's config", slog.String("error", err.Error()))

		return
	}
	if cfg.Version == a.configVersion {
		return
	}
	versionFile := filepath.Join(a.appConfig.Agent.PKI.KeyDir, ConfigVersionFile)
	taken, err := a.takenConfigVersion(versionFile)
	if err != nil {
		a.logger.Warn("failed to read the version of the agent's config",
			slog.String("error", err.Error()))

		return
	}
	if cfg.Version < taken {
		a.logger.Warn("refused a config older than the one that the agent took",
			slog.Int("version", cfg.Version), slog.Int("taken", taken))

		return
	}
	if cfg.Version > taken {
		if err := atomicfile.Write(ctx, a.appFs, versionFile,
			[]byte(strconv.Itoa(cfg.Version)), 0o640); err != nil {
			a.logger.Warn("failed to keep the version of the agent's config",
				slog.String("error", err.Error()))

			return
		}
	}
	labels := maps.Clone(a.fileLabels)
	if labels == nil {
		labels = map[string]string{}
	}
	maps.Copy(labels, cfg.Labels)
	maxJobs := a.fileMaxJobs
	if cfg.MaxJobs > 0 {
		maxJobs = cfg.MaxJobs
	}
	level := a.fileLogLevel
	if cfg.LogLevel != "" {
		// The controller refuses any other text, so a level that does not
		// parse keeps the file's.
		//nolint:errcheck // see above
		_ = level.UnmarshalText([]byte(string(cfg.LogLevel)))
	}

	facts := factsIntervalOf(a.fileFactsInterval)
	if cfg.FactsInterval != "" {
		facts = factsIntervalOf(cfg.FactsInterval)
	}

	a.lifecycleMu.Lock()
	a.configVersion = cfg.Version
	refacts := facts != a.currentFactsInterval()
	if refacts {
		a.factsInterval = facts
		// The loop takes the newest; a full channel holds one it has not
		// read, which this one replaces.
		select {
		case <-a.factsReset:
		default:
		}
		select {
		case a.factsReset <- facts:
		default:
		}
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
