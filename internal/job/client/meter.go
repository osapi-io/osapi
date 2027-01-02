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
	"fmt"

	"go.opentelemetry.io/otel/metric"

	"github.com/osapi-io/osapi/internal/telemetry/instruments"
)

// SetMeterProvider creates OTEL instruments for job metrics. An instrument
// that mp does not make is the error.
func (c *Client) SetMeterProvider(
	mp metric.MeterProvider,
) error {
	counter, err := mp.Meter("osapi-controller").Int64Counter(
		instruments.JobsCreated.Name,
		metric.WithDescription(instruments.JobsCreated.Doc),
	)
	if err != nil {
		return fmt.Errorf("the instrument %s: %w", instruments.JobsCreated.Name, err)
	}
	c.jobsCreated = counter
	cut, err := mp.Meter("osapi-controller").Int64Counter(
		instruments.JobsCut.Name,
		metric.WithDescription(instruments.JobsCut.Doc),
	)
	if err != nil {
		return fmt.Errorf("the instrument %s: %w", instruments.JobsCut.Name, err)
	}
	c.jobsCut = cut
	ignored, err := mp.Meter("osapi-controller").Int64Counter(
		instruments.RecordsIgnored.Name,
		metric.WithDescription(instruments.RecordsIgnored.Doc),
	)
	if err != nil {
		return fmt.Errorf("the instrument %s: %w", instruments.RecordsIgnored.Name, err)
	}
	c.recordsIgnored = ignored

	return nil
}
