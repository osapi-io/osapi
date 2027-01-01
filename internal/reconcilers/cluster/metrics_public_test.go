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

package cluster_test

import (
	"testing"

	"github.com/stretchr/testify/suite"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/osapi-io/osapi/internal/reconcilers/cluster"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
)

type MetricsPublicTestSuite struct {
	suite.Suite
}

// upgradesName is the name of the instrument of the upgrades, which a row
// replaces.
var upgradesName = instruments.ClusterUpgrades.Name

// TearDownSubTest puts back the name of the instrument of the upgrades.
func (s *MetricsPublicTestSuite) TearDownSubTest() {
	instruments.ClusterUpgrades.Name = upgradesName
}

func (s *MetricsPublicTestSuite) TestNewMetrics() {
	tests := []struct {
		name string
		// badName gives the counter of the upgrades a name that the meter
		// refuses.
		badName      bool
		validateFunc func(m *cluster.Metrics, err error)
	}{
		{
			name: "when each instrument is made, it gives the metrics",
			validateFunc: func(m *cluster.Metrics, err error) {
				s.NoError(err)
				s.NotNil(m)
			},
		},
		{
			name:    "when an instrument has a bad name, it is the error",
			badName: true,
			validateFunc: func(m *cluster.Metrics, err error) {
				s.Error(err)
				s.Nil(m)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.badName {
				instruments.ClusterUpgrades.Name = "a bad name"
			}
			m, err := cluster.NewMetrics(sdkmetric.NewMeterProvider().Meter("test"))
			tc.validateFunc(m, err)
		})
	}
}

func TestMetricsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MetricsPublicTestSuite))
}
