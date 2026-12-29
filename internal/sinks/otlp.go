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

package sinks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"time"

	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/pkg/sdk/extension/sink"
)

// The protocols of OTLP that a sink speaks.
const (
	otlpHTTP = "http"
	otlpGRPC = "grpc"
)

// otlpService is the service.name of the resource of each log record.
const otlpService = "osapi-controller"

// otlpScope is the name of the scope of each log record.
const otlpScope = "osapi.audit"

// headerName is the name of a header: a token of RFC 9110.
var headerName = pattern.New(`^[A-Za-z0-9!#$%&'*+.^_|~-]+$`)

// OTLPConfig is the config block of an OTLP sink.
type OTLPConfig struct {
	// URL is where the sink sends: the URL of the logs for http, and the
	// host and the port, with no path, for grpc.
	URL string `mapstructure:"url" validate:"required,http_url" doc:"The https:// URL of the OTLP receiver: with the path of the logs, such as https://otel.example.com:4318/v1/logs, for http, and with no path, such as https://otel.example.com:4317, for grpc."`
	// Protocol is http or grpc.
	Protocol string `mapstructure:"protocol" validate:"required,oneof=http grpc" doc:"The protocol of OTLP: http, protobuf in a POST, or grpc, the Export call of the logs service."`
	// Headers are the headers of each request. Each value is a reference.
	Headers map[string]string `mapstructure:"headers" doc:"The headers of each request, such as authorization. Each value is a reference, secret://<vault>/<key>, so that the config file has no token."`
	// TLS is the TLS of the connection. An OTLP sink always uses TLS.
	TLS config.ClientTLS `mapstructure:"tls" doc:"The TLS of the connection to the receiver, which always uses TLS."`
}

// OTLP sends each entry as one OTLP log record.
var OTLP = sink.Register(sink.Define(
	"otlp",
	"Sends each entry as one OTLP log record, over HTTP or gRPC, to an OTLP log receiver or an OpenTelemetry Collector.",
	checkOTLP,
	openOTLP,
))

// checkOTLP is each problem of c: a URL that is not HTTPS, that has a user,
// or that has a path for grpc, and a header that is not a name or whose
// value is not a reference. The struct rules refuse an empty URL and a
// protocol that is not one.
func checkOTLP(
	c OTLPConfig,
) error {
	var errs []error
	u, err := url.Parse(c.URL)
	switch {
	case c.URL == "":
	case err != nil || u.Scheme != "https" || u.Host == "":
		errs = append(
			errs,
			errors.New("url is not an https:// URL: an OTLP sink sends the log only over TLS"),
		)
	case u.User != nil:
		errs = append(errs, errors.New("url has a user: give a token in headers, as a reference"))
	case c.Protocol == otlpGRPC && u.Path != "" && u.Path != "/":
		errs = append(errs, errors.New("url has a path: grpc takes the host and the port only"))
	}
	for _, name := range slices.Sorted(maps.Keys(c.Headers)) {
		if !headerName.MatchString(name) {
			errs = append(
				errs,
				fmt.Errorf("headers has %q, which is not the name of a header", name),
			)
		}
		if !vault.IsReference(c.Headers[name]) {
			errs = append(
				errs,
				fmt.Errorf("headers.%s is not a reference: give secret://<vault>/<key>, "+
					"so that the value is in a vault and not in the config file", name),
			)
		}
	}

	return errors.Join(errs...)
}

// openOTLP is the sender of the OTLP sink c, with the client of its
// protocol. The gRPC client connects at the first batch.
func openOTLP(
	c OTLPConfig,
	env sink.Env,
) (sink.Sender, error) {
	for _, name := range slices.Sorted(maps.Keys(c.Headers)) {
		// The error of a value that is not a reference would show the
		// value, which can be the token itself.
		if !vault.IsReference(c.Headers[name]) {
			return sink.Sender{}, fmt.Errorf(
				"headers.%s is not a reference, secret://<vault>/<key>",
				name,
			)
		}
	}
	tlsConfig, err := c.TLS.Config()
	if err != nil {
		return sink.Sender{}, err
	}
	u, err := url.Parse(c.URL)
	if err != nil {
		return sink.Sender{}, fmt.Errorf("url: %w", err)
	}
	o := &otlp{url: c.URL, destination: destination(c.URL), headers: c.Headers, env: env}
	if c.Protocol == otlpGRPC {
		// A URL that parses is a target that the client takes: it connects
		// at the first batch.
		conn, err := grpc.NewClient(
			u.Host,
			grpc.WithTransportCredentials(credentials.NewTLS(tlsConfig)),
		)
		o.logs, o.destination = collogspb.NewLogsServiceClient(conn), u.Host

		return sink.Sender{Destination: o.destination, Send: o.send}, err
	}
	transport, _ := http.DefaultTransport.(*http.Transport)
	transport = transport.Clone()
	transport.TLSClientConfig = tlsConfig
	o.client = &http.Client{
		Transport: transport,
		// A redirect would send the log and the headers to a different URL.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	return sink.Sender{Destination: o.destination, Send: o.send}, nil
}

// otlp sends each batch to an OTLP log receiver.
type otlp struct {
	url string
	// destination is the URL with no user and no query, or the host and the
	// port of grpc.
	destination string
	headers     map[string]string
	env         sink.Env
	// client sends over http, and logs over grpc.
	client *http.Client
	logs   collogspb.LogsServiceClient
}

// send exports batch as one ExportLogsServiceRequest. Each header is read
// from its vault for each batch. A partial success takes the batch: the
// receiver rejects the same records again on each try.
func (o *otlp) send(
	ctx context.Context,
	batch []sink.Entry,
) error {
	headers := make(map[string]string, len(o.headers))
	for _, name := range slices.Sorted(maps.Keys(o.headers)) {
		value, err := o.env.Secret(ctx, o.headers[name])
		if err != nil {
			return fmt.Errorf("read the header %s: %w", name, err)
		}
		headers[name] = string(value)
	}
	req := o.request(batch)
	if o.logs != nil {
		_, err := o.logs.Export(metadata.NewOutgoingContext(ctx, metadata.New(headers)), req)
		if err != nil {
			return fmt.Errorf("export to %s: %s", o.destination, status.Convert(err).Message())
		}

		return nil
	}
	data, err := proto.Marshal(req)
	if err != nil {
		return fmt.Errorf("encode the batch: %w", err)
	}
	//nolint:errcheck // the URL parsed in open, so the request is made
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, o.url, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/x-protobuf")
	for name, value := range headers {
		r.Header.Set(name, value)
	}
	resp, err := o.client.Do(r)
	if err != nil {
		// The error of the client names the URL with its query.
		if ue := (*url.Error)(nil); errors.As(err, &ue) {
			err = ue.Err
		}

		return fmt.Errorf("post to %s: %w", o.destination, err)
	}
	defer func() { _ = resp.Body.Close() }()
	//nolint:errcheck // the answer is read only so that the connection is used again
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, answerLimit))
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("post to %s: the receiver answered %s", o.destination, resp.Status)
	}

	return nil
}

// request is batch as OTLP: one log record for each entry, with the entry
// as JSON in its body, the time of the entry, the severity INFO, and its
// sequence and action as attributes, under the resource of the controller.
func (o *otlp) request(
	batch []sink.Entry,
) *collogspb.ExportLogsServiceRequest {
	now := uint64(time.Now().UnixNano()) //nolint:gosec // a time after 1970 fits a uint64
	records := make([]*logspb.LogRecord, 0, len(batch))
	for _, e := range batch {
		records = append(records, &logspb.LogRecord{
			TimeUnixNano:         uint64(e.Time.UnixNano()), //nolint:gosec // a time after 1970
			ObservedTimeUnixNano: now,
			SeverityNumber:       logspb.SeverityNumber_SEVERITY_NUMBER_INFO,
			SeverityText:         "INFO",
			Body:                 stringValue(string(e.JSON)),
			Attributes: []*commonpb.KeyValue{
				{Key: "osapi.audit.seq", Value: &commonpb.AnyValue{
					Value: &commonpb.AnyValue_IntValue{
						IntValue: int64(e.Seq),
					}, //nolint:gosec // a sequence fits an int64
				}},
				{Key: "osapi.audit.action", Value: stringValue(e.Action)},
			},
		})
	}

	return &collogspb.ExportLogsServiceRequest{ResourceLogs: []*logspb.ResourceLogs{{
		Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
			{Key: "service.name", Value: stringValue(otlpService)},
			{Key: "host.name", Value: stringValue(o.env.Hostname)},
		}},
		ScopeLogs: []*logspb.ScopeLogs{{
			Scope:      &commonpb.InstrumentationScope{Name: otlpScope},
			LogRecords: records,
		}},
	}}}
}

// stringValue is s as an OTLP value.
func stringValue(
	s string,
) *commonpb.AnyValue {
	return &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: s}}
}
