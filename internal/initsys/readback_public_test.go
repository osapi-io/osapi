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

package initsys_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/initsys"
)

type ReadbackPublicTestSuite struct {
	suite.Suite
}

func TestReadbackPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReadbackPublicTestSuite))
}

// gib8 is the bytes of the memory of a host with 8 GiB.
const gib8 = 8 << 30

func (s *ReadbackPublicTestSuite) TestMemoryHigh() {
	tests := []struct {
		name   string
		d      initsys.Directives
		want   uint64
		wantOK bool
	}{
		{
			name: "when the map has no MemoryHigh, there is none",
			d:    initsys.Directives{"CPUWeight": 1},
		},
		{
			name: "when MemoryHigh is a size, it is its bytes",
			d:    initsys.Directives{"memoryhigh": "512M"}, want: 512 << 20, wantOK: true,
		},
		{
			name: "when MemoryHigh is bytes, it is them",
			d:    initsys.Directives{"MemoryHigh": 1024}, want: 1024, wantOK: true,
		},
		{
			name: "when MemoryHigh is a percent, it is the percent of the memory of the host",
			d:    initsys.Directives{"MemoryHigh": "25%"}, want: gib8 / 4, wantOK: true,
		},
		{
			name: "when MemoryHigh is infinity, there is none",
			d:    initsys.Directives{"MemoryHigh": "infinity"},
		},
		{
			name: "when MemoryHigh is refused, there is none",
			d:    initsys.Directives{"MemoryHigh": "1GB"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, ok := tc.d.MemoryHigh(gib8)
			s.Equal(tc.want, got)
			s.Equal(tc.wantOK, ok)
		})
	}
}

func (s *ReadbackPublicTestSuite) TestReadbacks() {
	tests := []struct {
		name string
		d    initsys.Directives
		want []initsys.Readback
	}{
		{name: "when the map is empty, there is nothing to read back", want: []initsys.Readback{}},
		{
			name: "when the map has directives, each has its property and its controller, in order",
			d: initsys.Directives{
				"logratelimitintervalsec": "30s", "IOWeight": 100, "Bogus": 1,
			},
			want: []initsys.Readback{
				{Directive: "IOWeight", Property: "IOWeight", Set: "100", Controller: "io"},
				{
					Directive: "LogRateLimitIntervalSec", Property: "LogRateLimitIntervalUSec",
					Set: "30s",
				},
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.d.Readbacks())
		})
	}
}

func (s *ReadbackPublicTestSuite) TestDiffers() {
	back := func(d initsys.Directives) initsys.Readback {
		return d.Readbacks()[0]
	}
	tests := []struct {
		name string
		r    initsys.Readback
		read string
		want string
	}{
		{
			name: "when the size reads back in bytes, it agrees",
			r:    back(initsys.Directives{"MemoryHigh": "512M"}), read: "536870912",
		},
		{
			name: "when the size reads back as other bytes, it differs",
			r:    back(initsys.Directives{"MemoryHigh": "512M"}), read: "536870913",
			want: "set 512M, read 536870913",
		},
		{
			name: "when a percent reads back within 0.1 percent of the memory, it agrees",
			r:    back(initsys.Directives{"MemoryMax": "50%"}), read: "4294963200",
		},
		{
			name: "when a percent reads back past 0.1 percent of the memory, it differs",
			r:    back(initsys.Directives{"MemoryMax": "50%"}), read: "4000000000",
			want: "set 50%, read 4000000000",
		},
		{
			name: "when infinity reads back as infinity, it agrees",
			r:    back(initsys.Directives{"MemoryMax": "infinity"}), read: "infinity",
		},
		{
			name: "when infinity reads back as bytes, it differs",
			r:    back(initsys.Directives{"MemoryMax": "infinity"}), read: "1024",
			want: "set infinity, read 1024",
		},
		{
			name: "when a size reads back as no number, it differs",
			r:    back(initsys.Directives{"MemoryMax": "1G"}), read: "[not set]",
			want: "set 1G, read [not set]",
		},
		{
			name: "when a weight reads back the same, it agrees",
			r:    back(initsys.Directives{"CPUWeight": 100}), read: "100",
		},
		{
			name: "when a time in seconds reads back as systemd writes it, it agrees",
			r:    back(initsys.Directives{"LogRateLimitIntervalSec": 90}), read: "1min 30s",
		},
		{
			name: "when a time with a unit reads back with another unit, it agrees",
			r:    back(initsys.Directives{"LogRateLimitIntervalSec": "1500ms"}), read: "1.500000s",
		},
		{
			name: "when a time reads back as another time, it differs",
			r:    back(initsys.Directives{"LogRateLimitIntervalSec": "30s"}), read: "1min",
			want: "set 30s, read 1min",
		},
		{
			name: "when a time reads back as no time, it differs",
			r:    back(initsys.Directives{"LogRateLimitIntervalSec": "30s"}), read: "soon",
			want: "set 30s, read soon",
		},
		{
			name: "when nothing reads back, this systemd has no such directive",
			r:    back(initsys.Directives{"MemoryMin": "1G"}),
			want: "this systemd has no MemoryMin",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.r.Differs(tc.read, gib8))
		})
	}
}

func (s *ReadbackPublicTestSuite) TestController() {
	tests := []struct {
		name       string
		controller string
		version    string
		want       string
	}{
		{
			name:       "when IO is on cgroup v2, its controller is io",
			controller: "io",
			version:    "v2",
			want:       "io",
		},
		{
			name:       "when IO is on cgroup v1, its controller is blkio",
			controller: "io",
			version:    "v1",
			want:       "blkio",
		},
		{
			name: "when IO is on a hybrid host, its controller is blkio", controller: "io",
			version: "hybrid", want: "blkio",
		},
		{
			name: "when memory is on cgroup v1, its controller is memory", controller: "memory",
			version: "v1", want: "memory",
		},
		{name: "when a directive of the journal has no controller, it is none", version: "v2"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, initsys.Controller(tc.controller, tc.version))
		})
	}
}
