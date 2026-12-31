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

package cluster

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/osapi-io/osapi/internal/telemetry/instruments"
)

// Metrics are the instruments of the upgrades of the hosts, which
// NewMetrics makes. Nil Metrics record nothing.
type Metrics struct {
	upgrades metric.Int64Counter
	host     metric.Float64Histogram
	batch    metric.Float64Histogram
}

// NewMetrics makes the instruments of the upgrades from meter.
func NewMetrics(
	meter metric.Meter,
) *Metrics {
	m := &Metrics{}
	//nolint:errcheck // an instrument with a valid name does not fail
	m.upgrades, _ = meter.Int64Counter(instruments.ClusterUpgrades.Name,
		metric.WithDescription(instruments.ClusterUpgrades.Doc))
	//nolint:errcheck // an instrument with a valid name does not fail
	m.host, _ = meter.Float64Histogram(instruments.ClusterUpgradeHost.Name,
		metric.WithDescription(instruments.ClusterUpgradeHost.Doc),
		metric.WithUnit(instruments.ClusterUpgradeHost.Unit))
	//nolint:errcheck // an instrument with a valid name does not fail
	m.batch, _ = meter.Float64Histogram(instruments.ClusterRolloutBatchTime.Name,
		metric.WithDescription(instruments.ClusterRolloutBatchTime.Doc),
		metric.WithUnit(instruments.ClusterRolloutBatchTime.Unit))

	return m
}

// The results of the upgrade of a host.
const (
	resultDone   = "done"
	resultFailed = "failed"
	resultHeld   = "held"
)

// upgraded counts the upgrade of a host from the version from to to, which
// took took and ended with err, and records its time.
func (m *Metrics) upgraded(
	ctx context.Context,
	from string,
	to string,
	took time.Duration,
	err error,
) {
	if m == nil {
		return
	}
	result, reason := resultDone, ""
	if err != nil {
		result, reason = resultFailed, reasonOf(err)
	}
	m.upgrades.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result),
		attribute.String("from", from), attribute.String("to", to),
		attribute.String("reason", reason)))
	m.host.Record(ctx, took.Seconds(), metric.WithAttributes(attribute.String("result", result)))
}

// held counts the upgrade to to of a host whose agent was offline.
func (m *Metrics) held(
	ctx context.Context,
	to string,
) {
	if m == nil {
		return
	}
	m.upgrades.Add(ctx, 1, metric.WithAttributes(attribute.String("result", resultHeld),
		attribute.String("from", "unknown"), attribute.String("to", to),
		attribute.String("reason", reasonAgent)))
}

// batchEnded records the time of a batch that ended.
func (m *Metrics) batchEnded(
	ctx context.Context,
	took time.Duration,
) {
	if m == nil {
		return
	}
	m.batch.Record(ctx, took.Seconds())
}

// The reasons of a failed upgrade: where it stopped.
const (
	reasonQuiet    = "quiet"
	reasonInstall  = "install"
	reasonRestart  = "restart"
	reasonUncordon = "uncordon"
	reasonReady    = "ready"
	reasonVersion  = "version"
	reasonAgent    = "agent"
)

// stopped is the error of an upgrade that stopped at reason.
type stopped struct {
	reason string
	err    error
}

func (s stopped) Error() string { return s.err.Error() }

func (s stopped) Unwrap() error { return s.err }

// at is err, of an upgrade that stopped at reason, or nil.
func at(
	reason string,
	err error,
) error {
	if err == nil {
		return nil
	}

	return stopped{reason: reason, err: err}
}

// reasonOf is the reason of err, the error of an upgrade, which update
// gives each of its errors.
func reasonOf(
	err error,
) string {
	s := stopped{}
	errors.As(err, &s)

	return s.reason
}
