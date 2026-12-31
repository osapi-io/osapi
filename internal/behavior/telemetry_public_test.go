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

package behavior_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
)

type TelemetryPublicTestSuite struct {
	suite.Suite

	spans  *tracetest.SpanRecorder
	reader *sdkmetric.ManualReader
}

func (s *TelemetryPublicTestSuite) SetupTest() {
	s.spans = tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
	s.reader = sdkmetric.NewManualReader()
	behavior.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(s.reader)))
}

// secretKey has a key that is a secret, beside a tagged field.
type secretKey struct {
	Key  secret.Value `json:"key"`
	Name string       `json:"name" telemetry:"attr"`
}

func readTagged(context.Context, testProvider, tagged) (entry, error) {
	return entry{}, nil
}

func readSecretKey(context.Context, testProvider, secretKey) (entry, error) {
	return entry{}, nil
}

type tagged struct {
	Key    string       `json:"key"    telemetry:"attr"`
	On     bool         `json:"on"     telemetry:"attr"`
	Count  int          `json:"count"  telemetry:"attr"`
	Ratio  float64      `json:"ratio"  telemetry:"attr"`
	List   []int        `json:"list"   telemetry:"attr"`
	Secret string       `json:"secret"`
	Token  secret.Value `json:"token"  telemetry:"attr"`
}

// kinds has a tagged field of each kind that a list or an unsigned int
// records.
type kinds struct {
	Names  []string  `json:"names"  telemetry:"attr"`
	Flags  []bool    `json:"flags"  telemetry:"attr"`
	Ratios []float64 `json:"ratios" telemetry:"attr"`
	Size   uint      `json:"size"   telemetry:"attr"`
	Big    uint64    `json:"big"    telemetry:"attr"`
	Rows   []tagged  `json:"rows"   telemetry:"attr"`
}

func (s *TelemetryPublicTestSuite) metrics() map[string]int64 {
	var rm metricdata.ResourceMetrics
	s.Require().NoError(s.reader.Collect(context.Background(), &rm))

	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			switch d := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, p := range d.DataPoints {
					out[m.Name] += p.Value
				}
			case metricdata.Histogram[float64]:
				for _, p := range d.DataPoints {
					out[m.Name] += int64(p.Count)
				}
			}
		}
	}

	return out
}

// labels are the label names that each metric's values carry, as
// Prometheus names them: a dot is an underscore.
func (s *TelemetryPublicTestSuite) labels() map[string][]string {
	var rm metricdata.ResourceMetrics
	s.Require().NoError(s.reader.Collect(context.Background(), &rm))

	out := map[string][]string{}
	add := func(name string, set attribute.Set) {
		keys := make([]string, 0, set.Len())
		for _, kv := range set.ToSlice() {
			keys = append(keys, strings.ReplaceAll(string(kv.Key), ".", "_"))
		}
		out[name] = keys
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			switch d := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, p := range d.DataPoints {
					add(m.Name, p.Attributes)
				}
			case metricdata.Histogram[float64]:
				for _, p := range d.DataPoints {
					add(m.Name, p.Attributes)
				}
			}
		}
	}

	return out
}

func (s *TelemetryPublicTestSuite) TestInvoke() {
	b := top()
	tests := []struct {
		name         string
		method       string
		input        string
		validateFunc func(spans []sdktrace.ReadOnlySpan, metrics map[string]int64)
	}{
		{
			name:   "when a write changes the host",
			method: "create",
			input:  `{"key":"vm.swappiness"}`,
			validateFunc: func(spans []sdktrace.ReadOnlySpan, metrics map[string]int64) {
				s.Require().Len(spans, 1)
				s.Equal("behavior.sysctl.create", spans[0].Name())
				attrs := attribute.NewSet(spans[0].Attributes()...)
				v, _ := attrs.Value(behavior.AttrChanged)
				s.True(v.AsBool())
				v, _ = attrs.Value(behavior.AttrOutcome)
				s.Equal(behavior.OutcomeOK, v.AsString())
				s.EqualValues(1, metrics[instruments.BehaviorCalls.Name])
				s.EqualValues(1, metrics[instruments.BehaviorDuration.Name])
				s.EqualValues(1, metrics[instruments.BehaviorChanges.Name])
				got := s.labels()
				for _, i := range []instruments.Instrument{
					instruments.BehaviorCalls,
					instruments.BehaviorDuration,
					instruments.BehaviorChanges,
				} {
					s.ElementsMatch(i.Labels, got[i.Name])
				}
			},
		},
		{
			name:   "when a read fails",
			method: "get",
			input:  `{"key":"boom"}`,
			validateFunc: func(spans []sdktrace.ReadOnlySpan, metrics map[string]int64) {
				s.Require().Len(spans, 1)
				s.Equal(codes.Error, spans[0].Status().Code)
				attrs := attribute.NewSet(spans[0].Attributes()...)
				_, ok := attrs.Value(behavior.AttrChanged)
				s.False(ok)
				s.EqualValues(1, metrics[instruments.BehaviorCalls.Name])
				s.Zero(metrics[instruments.BehaviorChanges.Name])
			},
		},
		{
			name:   "when a read does not find its item, the span is no error and has the cause",
			method: "get",
			input:  `{"key":"missing"}`,
			validateFunc: func(spans []sdktrace.ReadOnlySpan, metrics map[string]int64) {
				s.Require().Len(spans, 1)
				s.Equal(codes.Unset, spans[0].Status().Code)
				attrs := attribute.NewSet(spans[0].Attributes()...)
				v, _ := attrs.Value(behavior.AttrOutcome)
				s.Equal(behavior.OutcomeNotFound, v.AsString())
				s.Require().Len(spans[0].Events(), 1)
				s.Equal("behavior.not_found", spans[0].Events()[0].Name)
				event := attribute.NewSet(spans[0].Events()[0].Attributes...)
				v, _ = event.Value(behavior.AttrError)
				s.Equal(`key "missing": not found`, v.AsString())
				s.EqualValues(1, metrics[instruments.BehaviorCalls.Name])
			},
		},
		{
			name:   "when a write does not find its item, the span is an error",
			method: "update",
			input:  `{"key":"missing"}`,
			validateFunc: func(spans []sdktrace.ReadOnlySpan, _ map[string]int64) {
				s.Require().Len(spans, 1)
				s.Equal(codes.Error, spans[0].Status().Code)
				attrs := attribute.NewSet(spans[0].Attributes()...)
				v, _ := attrs.Value(behavior.AttrOutcome)
				s.Equal(behavior.OutcomeError, v.AsString())
			},
		},
		{
			name:   "when the input does not decode",
			method: "get",
			input:  `{"key":`,
			validateFunc: func(spans []sdktrace.ReadOnlySpan, _ map[string]int64) {
				s.Require().Len(spans, 1)
				s.Equal(codes.Error, spans[0].Status().Code)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			_, _ = b.Method(tc.method).
				Invoke(context.Background(), testProvider{}, json.RawMessage(tc.input))
			tc.validateFunc(s.spans.Ended(), s.metrics())
		})
	}
}

// pathIn is an input whose path a request may not give as a path of osapi.
type pathIn struct {
	Path string `json:"path" validate:"required,not_osapi_path" doc:"The path"`
}

// pathOf is a method that answers with the path of its input.
func pathOf(
	_ context.Context,
	_ testProvider,
	in pathIn,
) (entry, error) {
	return entry{Key: in.Path}, nil
}

func (s *TelemetryPublicTestSuite) TestCall() {
	b := top()
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "runs the method inside its span, under the caller",
			validateFunc: func() {
				s.SetupTest()
				ctx, parent := otel.Tracer("test").
					Start(context.Background(), "behavior.other.create")

				out, err := behavior.Call(ctx, b, get, testProvider{prefix: "v-"}, getIn{Key: "k"})
				parent.End()

				s.Require().NoError(err)
				s.Equal(entry{Key: "k", Value: "v-k"}, out)
				spans := s.spans.Ended()
				s.Require().Len(spans, 2)
				s.Equal(
					"behavior.sysctl.list",
					spans[0].Name(),
				)
				s.Equal(parent.SpanContext().SpanID(), spans[0].Parent().SpanID())
				s.EqualValues(1, s.metrics()[instruments.BehaviorCalls.Name])
			},
		},
		{
			name: "a failed call marks its span",
			validateFunc: func() {
				s.SetupTest()

				_, err := behavior.Call(
					context.Background(),
					b,
					get,
					testProvider{},
					getIn{Key: "boom"},
				)

				s.EqualError(err, "boom")
				s.Equal(codes.Error, s.spans.Ended()[0].Status().Code)
			},
		},
		{
			name: "an input that breaks a validate rule is an error, and the method does not run",
			validateFunc: func() {
				s.SetupTest()

				_, err := behavior.Call(context.Background(), b, get, testProvider{}, getIn{})

				s.ErrorContains(err, "method list")
				s.ErrorContains(err, "required")
				s.Equal(codes.Error, s.spans.Ended()[0].Status().Code)
			},
		},
		{
			name: "a path of osapi runs the method, which a request may not name",
			validateFunc: func() {
				files := behavior.Define("files", "Files", behavior.Node,
					behavior.Read("list", pathOf))
				in := pathIn{Path: "/etc/osapi/osapi.yaml"}

				out, err := behavior.Call(context.Background(), files, pathOf, testProvider{}, in)

				s.Require().NoError(err)
				s.Equal(in.Path, out.Key)
				s.ErrorContains(files.Method("list").
					Check(context.Background(), []byte(`{"path":"/etc/osapi/osapi.yaml"}`)),
					"rule not_osapi_path")
			},
		},
		{
			name: "a function that is not a method of the behavior is an error",
			validateFunc: func() {
				s.SetupTest()

				_, err := behavior.Call(
					context.Background(),
					underLog(),
					set,
					testProvider{},
					getIn{},
				)

				s.ErrorContains(err, "is not a method of behavior source")
				s.Empty(s.spans.Ended())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestQuiet: a method that runs in a Quiet ctx makes no span and records no
// metric, and still answers.
func (s *TelemetryPublicTestSuite) TestQuiet() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a quiet call records no span and no metric",
			validateFunc: func() {
				out, err := top().Method("get").Invoke(
					behavior.Quiet(context.Background()),
					testProvider{},
					nil,
				)

				s.Require().NoError(err)
				s.NotNil(out)
				s.Empty(s.spans.Ended())
				var rm metricdata.ResourceMetrics
				s.Require().NoError(s.reader.Collect(context.Background(), &rm))
				s.Empty(rm.ScopeMetrics)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *TelemetryPublicTestSuite) TestSetMeterProvider() {
	tests := []struct {
		name string
		// set is how the provider of the row reaches the behaviors.
		set func(*sdkmetric.MeterProvider)
		// wantErr is what the error handler of OpenTelemetry gets, when the
		// instruments fail.
		wantErr string
	}{
		{
			name: "when a provider is set, a call records its metric there",
			set: func(mp *sdkmetric.MeterProvider) {
				behavior.SetMeterProvider(mp)
			},
		},
		{
			name: "when no provider was set, the global one gets the metric",
			set: func(mp *sdkmetric.MeterProvider) {
				old := otel.GetMeterProvider()
				s.T().Cleanup(func() { otel.SetMeterProvider(old) })
				otel.SetMeterProvider(mp)
				behavior.ResetInstruments()
			},
		},
		{
			name: "when the instruments fail, the error handler of OpenTelemetry gets the error",
			set: func(*sdkmetric.MeterProvider) {
				behavior.SetMeterProvider(failingMeterProvider{})
			},
			wantErr: "the instruments of the behaviors: no instrument",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var handled []string
			old := otel.GetErrorHandler()
			s.T().Cleanup(func() { otel.SetErrorHandler(old) })
			otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
				handled = append(handled, err.Error())
			}))
			s.reader = sdkmetric.NewManualReader()
			tc.set(sdkmetric.NewMeterProvider(sdkmetric.WithReader(s.reader)))

			_, err := top().Method("get").Invoke(context.Background(), testProvider{}, nil)

			s.Require().NoError(err)
			if tc.wantErr != "" {
				s.Contains(strings.Join(handled, "\n"), tc.wantErr)

				return
			}
			s.Equal(int64(1), s.metrics()[instruments.BehaviorCalls.Name])
		})
	}
}

// failingMeterProvider gives a meter whose instruments fail.
type failingMeterProvider struct{ noop.MeterProvider }

func (failingMeterProvider) Meter(string, ...metric.MeterOption) metric.Meter {
	return failingMeter{}
}

// failingMeter makes no instrument.
type failingMeter struct{ noop.Meter }

func (failingMeter) Int64Counter(
	string,
	...metric.Int64CounterOption,
) (metric.Int64Counter, error) {
	return noop.Int64Counter{}, errors.New("no instrument")
}

func (failingMeter) Float64Histogram(
	string,
	...metric.Float64HistogramOption,
) (metric.Float64Histogram, error) {
	return noop.Float64Histogram{}, errors.New("no instrument")
}

func (s *TelemetryPublicTestSuite) TestInputAttributes() {
	all := []string{"key", "on", "count", "ratio", "list", "token"}

	tests := []struct {
		name   string
		in     any
		fields []string
		want   map[string]any
	}{
		{
			name: "when fields are named each kind is recorded and a secret is not",
			in: tagged{
				Key: "k", On: true, Count: 3, Ratio: 0.5, Secret: "hunter2", Token: "s3cret",
			},
			fields: all,
			want: map[string]any{
				"osapi.behavior.input.key":   "k",
				"osapi.behavior.input.on":    true,
				"osapi.behavior.input.count": int64(3),
				"osapi.behavior.input.ratio": 0.5,
			},
		},
		{
			name:   "when the input is a pointer it is followed",
			in:     &tagged{Key: "k"},
			fields: all,
			want: map[string]any{
				"osapi.behavior.input.key":   "k",
				"osapi.behavior.input.on":    false,
				"osapi.behavior.input.count": int64(0),
				"osapi.behavior.input.ratio": float64(0),
			},
		},
		{
			name:   "when a field is not named it is not recorded",
			in:     tagged{Key: "k", On: true},
			fields: []string{"key"},
			want:   map[string]any{"osapi.behavior.input.key": "k"},
		},
		{
			name: "when the pointer is nil",
			in:   (*tagged)(nil), fields: all, want: map[string]any{},
		},
		{
			name: "when a struct is named, each field that it gives is recorded, and a secret is not",
			in: struct {
				Limits struct {
					Memory   string       `json:"memory"`
					Tasks    int          `json:"tasks"`
					CPUs     string       `json:"cpus"`
					Password secret.Value `json:"password"`
				} `json:"limits"`
			}{Limits: struct {
				Memory   string       `json:"memory"`
				Tasks    int          `json:"tasks"`
				CPUs     string       `json:"cpus"`
				Password secret.Value `json:"password"`
			}{Memory: "512M", Tasks: 64, Password: "hunter2"}},
			fields: []string{"limits"},
			want: map[string]any{
				"osapi.behavior.input.limits.memory": "512M",
				"osapi.behavior.input.limits.tasks":  int64(64),
			},
		},
		{
			name:   "when a list of ints is set it is recorded, and an empty one is not",
			in:     tagged{Key: "k", List: []int{1, 2}},
			fields: []string{"key", "list", "on"},
			want: map[string]any{
				"osapi.behavior.input.key":  "k",
				"osapi.behavior.input.list": []int64{1, 2},
				"osapi.behavior.input.on":   false,
			},
		},
		{
			name: "when lists and unsigned ints are tagged they are recorded, and a list of structs is not",
			in: kinds{
				Names:  []string{"0.pool.ntp.org", "1.pool.ntp.org"},
				Flags:  []bool{true},
				Ratios: []float64{0.5},
				Size:   7,
				Big:    math.MaxUint64,
				Rows:   []tagged{{Key: "k"}},
			},
			fields: []string{"names", "flags", "ratios", "size", "big", "rows"},
			want: map[string]any{
				"osapi.behavior.input.names":  []string{"0.pool.ntp.org", "1.pool.ntp.org"},
				"osapi.behavior.input.flags":  []bool{true},
				"osapi.behavior.input.ratios": []float64{0.5},
				"osapi.behavior.input.size":   int64(7),
				"osapi.behavior.input.big":    "18446744073709551615",
			},
		},
		{name: "when the input is not a struct", in: "x", fields: all, want: map[string]any{}},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := map[string]any{}
			for _, kv := range behavior.InputAttributes(tc.in, tc.fields) {
				got[string(kv.Key)] = kv.Value.AsInterface()
			}
			s.Equal(tc.want, got)
		})
	}
}

func (s *TelemetryPublicTestSuite) TestChanged() {
	tests := []struct {
		name        string
		out         any
		wantChanged bool
		wantOK      bool
	}{
		{
			name:        "when the output has changed",
			out:         result{Changed: true},
			wantChanged: true,
			wantOK:      true,
		},
		{name: "when the output has no changed field", out: entry{}, wantOK: false},
		{name: "when the output is not a struct", out: []entry{}, wantOK: false},
		{name: "when there is no output", out: nil, wantOK: false},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			changed, ok := behavior.Changed(tc.out)
			s.Equal(tc.wantChanged, changed)
			s.Equal(tc.wantOK, ok)
		})
	}
}

func (s *TelemetryPublicTestSuite) TestSpanInputs() {
	tests := []struct {
		name string
		m    *behavior.Method
		want []string
	}{
		{
			name: "when the method has a key it comes first, then the tagged fields",
			m:    behavior.Read("get", readTagged).Key("on"),
			want: []string{"on", "key", "count", "ratio", "list"},
		},
		{
			name: "when the key is not tagged it is still recorded",
			m:    behavior.Read("get", get).Key("key"),
			want: []string{"key"},
		},
		{
			name: "when the method has no key only the tagged fields are recorded",
			m:    behavior.Read("get", readTagged),
			want: []string{"key", "on", "count", "ratio", "list"},
		},
		{
			name: "when nothing is tagged and there is no key",
			m:    behavior.Read("get", get),
			want: nil,
		},
		{
			name: "when the key is a secret it is not recorded",
			m:    behavior.Read("get", readSecretKey).Key("key"),
			want: []string{"name"},
		},
		{
			name: "when the input is a pointer it is followed",
			m:    &behavior.Method{In: reflect.TypeFor[*getIn](), KeyField: "key"},
			want: []string{"key"},
		},
		{
			name: "when the input is not a struct",
			m:    &behavior.Method{In: reflect.TypeFor[string]()},
			want: nil,
		},
		{name: "when there is no input", m: &behavior.Method{}, want: nil},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.m.SpanInputs())
		})
	}
}

func (s *TelemetryPublicTestSuite) TestSpanRecordsKey() {
	s.Run("when a method has a key its span records it without a tag", func() {
		s.SetupTest()

		_, err := top().Method("get").
			Invoke(context.Background(), testProvider{}, []byte(`{"key":"vm.swappiness"}`))
		s.Require().NoError(err)

		spans := s.spans.Ended()
		s.Require().Len(spans, 1)
		got := map[string]any{}
		for _, kv := range spans[0].Attributes() {
			got[string(kv.Key)] = kv.Value.AsInterface()
		}
		s.Equal("vm.swappiness", got["osapi.behavior.input.key"])
	})
}

func (s *TelemetryPublicTestSuite) TestSpanName() {
	tests := []struct {
		name   string
		method string
		want   string
	}{
		{
			name:   "a span is named for the behavior and the method",
			method: "get",
			want:   "behavior.sysctl.get",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := top()
			s.Equal(tc.want, b.SpanName(b.Method(tc.method)))
		})
	}
}

func TestTelemetryPublicTestSuite(t *testing.T) {
	suite.Run(t, new(TelemetryPublicTestSuite))
}
