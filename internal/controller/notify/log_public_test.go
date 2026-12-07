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

package notify_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/controller/notify"
)

type LogNotifierPublicTestSuite struct {
	suite.Suite
}

func (s *LogNotifierPublicTestSuite) TestNotify() {
	// sourced checks that the log line names the component of the
	// condition as its source, and the controller as its component.
	sourced := func(err error, log string) {
		s.Require().NoError(err)
		s.Equal(1, strings.Count(log, `"component":`))
		s.Contains(log, `"component":"controller"`)
		s.Contains(log, `"source":"agent"`)
		s.Contains(log, `"subsystem":"controller.notify.log"`)
	}

	tests := []struct {
		name         string
		event        notify.ConditionEvent
		validateFunc func(err error, log string)
	}{
		{
			name: "logs fired event",
			event: notify.ConditionEvent{
				ComponentType: "agent",
				Hostname:      "web-01",
				Condition:     "MemoryPressure",
				Active:        true,
				Reason:        "memory usage above threshold",
				Timestamp:     time.Now(),
			},
			validateFunc: func(err error, _ string) {
				s.NoError(err)
			},
		},
		{
			name: "logs resolved event",
			event: notify.ConditionEvent{
				ComponentType: "agent",
				Hostname:      "web-01",
				Condition:     "MemoryPressure",
				Active:        false,
				Reason:        "memory usage returned to normal",
				Timestamp:     time.Now(),
			},
			validateFunc: func(err error, _ string) {
				s.NoError(err)
			},
		},
		{
			name: "when a fired event is logged it names the component of the condition as source",
			event: notify.ConditionEvent{
				ComponentType: "agent",
				Hostname:      "web-01",
				Condition:     "DiskPressure",
				Active:        true,
			},
			validateFunc: sourced,
		},
		{
			name: "when a resolved event is logged it names the component of the condition as source",
			event: notify.ConditionEvent{
				ComponentType: "agent",
				Hostname:      "web-01",
				Condition:     "DiskPressure",
				Active:        false,
			},
			validateFunc: sourced,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var out bytes.Buffer
			// The logger of the controller carries component=controller.
			logger := slog.New(slog.NewJSONHandler(&out, nil)).
				With(slog.String("component", "controller"))

			err := notify.NewLogNotifier(logger).Notify(context.Background(), tt.event)

			tt.validateFunc(err, out.String())
		})
	}
}

func TestLogNotifierPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(LogNotifierPublicTestSuite))
}
