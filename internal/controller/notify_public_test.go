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

package controller_test

import (
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/internal/controller/notify"
)

type NotifyPublicTestSuite struct {
	suite.Suite
}

func TestNotifyPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(NotifyPublicTestSuite))
}

func (s *NotifyPublicTestSuite) TestNotifier() {
	tests := []struct {
		name         string
		cfg          config.NotificationsConfig
		wantNotifier bool
		wantRenotify time.Duration
	}{
		{name: "when notifications are off gives no notifier"},
		{
			name:         "when the renotify interval is valid gives the log notifier with it",
			cfg:          config.NotificationsConfig{Enabled: true, RenotifyInterval: "1m"},
			wantNotifier: true,
			wantRenotify: time.Minute,
		},
		{
			name:         "when the renotify interval is not valid gives the log notifier without it",
			cfg:          config.NotificationsConfig{Enabled: true, RenotifyInterval: "soon"},
			wantNotifier: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, renotify := controller.ExportNotifier(slog.Default(), tc.cfg)

			if tc.wantNotifier {
				s.IsType(&notify.LogNotifier{}, got)
			} else {
				s.Nil(got)
			}
			s.Equal(tc.wantRenotify, renotify)
		})
	}
}
