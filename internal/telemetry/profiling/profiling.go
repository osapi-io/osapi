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

// Package profiling serves the Go profiles of a process, net/http/pprof, on
// 127.0.0.1 only: a heap profile shows what holds the memory of the
// process, and no host but this one reads it.
package profiling

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"strconv"
	"time"
)

// host is the one address of the listener: a profile names the code of the
// process, and a CPU profile or a trace costs the process time.
const host = "127.0.0.1"

// readHeaderTimeout bounds the read of the header of a request. A CPU
// profile or a trace writes for its seconds, so no write has a bound.
const readHeaderTimeout = 10 * time.Second

// Server serves /debug/pprof/ on 127.0.0.1 at one port.
type Server struct {
	srv    *http.Server
	logger *slog.Logger
}

// New is the Server of the profiles of this process on 127.0.0.1:port.
func New(
	port int,
	logger *slog.Logger,
) *Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	return &Server{
		srv: &http.Server{
			Addr:              net.JoinHostPort(host, strconv.Itoa(port)),
			Handler:           mux,
			ReadHeaderTimeout: readHeaderTimeout,
		},
		logger: logger.With(slog.String("subsystem", "pprof")),
	}
}

// Start listens on 127.0.0.1 at the port, then serves without blocking. A
// listen that fails, such as on a port in use, is the error.
func (s *Server) Start() error {
	ln, err := listenFn(context.Background(), "tcp", s.srv.Addr)
	if err != nil {
		return fmt.Errorf("pprof: listen on %s: %w", s.srv.Addr, err)
	}
	s.logger.Info("pprof server started", slog.String("addr", s.srv.Addr))
	go func() {
		if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logger.Error("pprof server error", slog.String("error", err.Error()))
		}
	}()

	return nil
}

// listenFn opens the listener of the server. A test replaces it.
var listenFn = func(
	ctx context.Context,
	network string,
	addr string,
) (net.Listener, error) {
	return (&net.ListenConfig{}).Listen(ctx, network, addr)
}

// Stop stops the server, in the time that ctx gives.
func (s *Server) Stop(
	ctx context.Context,
) {
	if err := s.srv.Shutdown(ctx); err != nil {
		s.logger.Error("pprof server stop", slog.String("error", err.Error()))
	}
	s.logger.Info("pprof server stopped")
}
