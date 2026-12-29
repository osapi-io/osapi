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

package profiling_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/telemetry/profiling"
)

type ProfilingPublicTestSuite struct {
	suite.Suite
}

func TestProfilingPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ProfilingPublicTestSuite))
}

func (s *ProfilingPublicTestSuite) TearDownSubTest() {
	profiling.ResetListenFn()
}

// listenFailing makes Start listen on 127.0.0.1 with a listener whose
// Accept fails with accept, or whose Close fails with closeErr.
func listenFailing(
	accept error,
	closeErr error,
) {
	profiling.SetListenFn(func(ctx context.Context, network, addr string) (net.Listener, error) {
		ln, err := (&net.ListenConfig{}).Listen(ctx, network, addr)
		if err != nil {
			return nil, err
		}

		return &failListener{Listener: ln, accept: accept, close: closeErr}, nil
	})
}

// failListener is a listener whose Accept or Close fails.
type failListener struct {
	net.Listener
	accept error
	close  error
}

func (l *failListener) Accept() (net.Conn, error) {
	if l.accept != nil {
		return nil, l.accept
	}

	return l.Listener.Accept()
}

func (l *failListener) Close() error {
	return errors.Join(l.Listener.Close(), l.close)
}

// lockedBuffer is a log that the goroutine of the server writes while the
// test reads it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(
	p []byte,
) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// freePort is a port of 127.0.0.1 that nothing listens on.
func (s *ProfilingPublicTestSuite) freePort() int {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	port := ln.Addr().(*net.TCPAddr).Port
	s.Require().NoError(ln.Close())

	return port
}

// get is the status of a GET of path on 127.0.0.1:port, or the error.
func get(
	port int,
	path string,
) (int, error) {
	url := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) + path
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		return 0, err
	}

	return resp.StatusCode, nil
}

func (s *ProfilingPublicTestSuite) TestServer() {
	tests := []struct {
		name         string
		validateFunc func(port int)
	}{
		{
			name: "when it starts, it serves the heap profile on 127.0.0.1",
			validateFunc: func(port int) {
				srv := profiling.New(port, slog.New(slog.DiscardHandler))
				s.Require().NoError(srv.Start())
				defer srv.Stop(context.Background())

				code, err := get(port, "/debug/pprof/heap")
				s.Require().NoError(err)
				s.Equal(http.StatusOK, code)
			},
		},
		{
			name: "when it stopped, it serves nothing",
			validateFunc: func(port int) {
				srv := profiling.New(port, slog.New(slog.DiscardHandler))
				s.Require().NoError(srv.Start())
				srv.Stop(context.Background())

				_, err := get(port, "/debug/pprof/heap")
				s.Error(err)
			},
		},
		{
			name: "when the port is in use, the start fails",
			validateFunc: func(port int) {
				ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp",
					net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
				s.Require().NoError(err)
				defer func() { _ = ln.Close() }()

				err = profiling.New(port, slog.New(slog.DiscardHandler)).Start()
				s.ErrorContains(err, "pprof: listen on 127.0.0.1:")
			},
		},
		{
			name: "when the listener fails under the server, it logs the error",
			validateFunc: func(port int) {
				listenFailing(errors.New("accept failed"), nil)
				var buf lockedBuffer
				srv := profiling.New(port, slog.New(slog.NewTextHandler(&buf, nil)))
				s.Require().NoError(srv.Start())
				defer srv.Stop(context.Background())

				s.Eventually(func() bool {
					return strings.Contains(buf.String(), "pprof server error")
				}, 2*time.Second, 10*time.Millisecond)
				s.Contains(buf.String(), "accept failed")
			},
		},
		{
			name: "when the listener does not close, the stop logs the error",
			validateFunc: func(port int) {
				listenFailing(nil, errors.New("close failed"))
				var buf lockedBuffer
				srv := profiling.New(port, slog.New(slog.NewTextHandler(&buf, nil)))
				s.Require().NoError(srv.Start())
				// A served GET shows that the server holds its listener, so the
				// stop closes it.
				_, err := get(port, "/debug/pprof/heap")
				s.Require().NoError(err)

				srv.Stop(context.Background())
				s.Contains(buf.String(), "pprof server stop")
				s.Contains(buf.String(), "close failed")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(s.freePort())
		})
	}
}
