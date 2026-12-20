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

package networkmanager_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/networkmanager"
)

// BusPublicTestSuite calls a peer that exports the objects of
// NetworkManager, over a pipe.
type BusPublicTestSuite struct {
	suite.Suite
}

func (s *BusPublicTestSuite) TearDownSubTest() {
	networkmanager.ResetConnect()
}

// deviceByIface is the method GetDeviceByIpIface of the object of
// NetworkManager that the peer exports.
func deviceByIface(
	iface string,
) (dbus.ObjectPath, *dbus.Error) {
	if iface != "eth0" {
		return "", &dbus.Error{Name: "org.freedesktop.NetworkManager.UnknownDevice"}
	}

	return device, nil
}

// properties are the properties of NetworkManager that the peer exports.
type properties struct{}

func (properties) Get(
	iface string,
	name string,
) (dbus.Variant, *dbus.Error) {
	if iface != "org.freedesktop.NetworkManager" || name != "Checkpoints" {
		return dbus.Variant{}, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownProperty"}
	}

	return dbus.MakeVariant([]dbus.ObjectPath{cp}), nil
}

// serve answers the handshake of a D-Bus client on r and w as a server does.
func serve(
	r *bufio.Reader,
	w io.Writer,
) error {
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		line = strings.TrimPrefix(strings.TrimSpace(line), "\x00")
		switch {
		case line == "AUTH":
			_, err = io.WriteString(w, "REJECTED EXTERNAL\r\n")
		case strings.HasPrefix(line, "AUTH EXTERNAL"):
			_, err = io.WriteString(w, "OK 0123456789abcdef0123456789abcdef\r\n")
		case line == "BEGIN":
			return nil
		default:
			_, err = io.WriteString(w, "ERROR\r\n")
		}
		if err != nil {
			return err
		}
	}
}

// pair connects two godbus connections through a broker of the handshake,
// so that one is NetworkManager and the other is the caller.
func (s *BusPublicTestSuite) pair() (*dbus.Conn, *dbus.Conn) {
	conns := make([]*dbus.Conn, 2)
	ends := make([]net.Conn, 2)
	readers := make([]*bufio.Reader, 2)
	errs := make(chan error, 4)
	for i := range conns {
		a, b := net.Pipe()
		ends[i], readers[i] = b, bufio.NewReader(b)
		conn, err := dbus.NewConn(a)
		s.Require().NoError(err)
		conns[i] = conn
		go func() { errs <- serve(readers[i], b) }()
		go func() { errs <- conn.Auth([]dbus.Auth{dbus.AuthExternal("0")}) }()
	}
	for range 4 {
		s.Require().NoError(<-errs)
	}
	//nolint:errcheck // the copy ends when an end of the pipe closes
	go func() { _, _ = io.Copy(ends[1], readers[0]) }()
	//nolint:errcheck // see above
	go func() { _, _ = io.Copy(ends[0], readers[1]) }()

	return conns[0], conns[1]
}

func (s *BusPublicTestSuite) TestNewBus() {
	tests := []struct {
		name         string
		run          func(b networkmanager.Bus) (any, error)
		validateFunc func(any, error)
	}{
		{
			name: "when a method is called, it gives the body of the reply",
			run: func(b networkmanager.Bus) (any, error) {
				return b.Call(context.Background(), nm,
					"org.freedesktop.NetworkManager.GetDeviceByIpIface", "eth0")
			},
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal([]any{device}, got)
			},
		},
		{
			name: "when a property is read, it gives its value",
			run: func(b networkmanager.Bus) (any, error) {
				return b.Property(
					context.Background(),
					nm,
					"org.freedesktop.NetworkManager",
					"Checkpoints",
				)
			},
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal([]dbus.ObjectPath{cp}, got)
			},
		},
		{
			name: "when the property is not there, the read fails",
			run: func(b networkmanager.Bus) (any, error) {
				return b.Property(
					context.Background(),
					nm,
					"org.freedesktop.NetworkManager",
					"Nope",
				)
			},
			validateFunc: func(_ any, err error) {
				s.ErrorContains(err, "UnknownProperty")
			},
		},
		{
			name: "when NetworkManager has no device, the checkpoint is none",
			run: func(b networkmanager.Bus) (any, error) {
				return networkmanager.New(b).Create(context.Background(), []string{"osapi0"}, 0)
			},
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			client, server := s.pair()
			defer func() { _ = client.Close() }()
			defer func() { _ = server.Close() }()
			s.Require().NoError(server.ExportMethodTable(
				map[string]any{
					"GetDeviceByIpIface": deviceByIface,
				},
				nm,
				"org.freedesktop.NetworkManager",
			))
			s.Require().NoError(server.Export(properties{}, nm, "org.freedesktop.DBus.Properties"))
			got, err := tc.run(networkmanager.NewBus(client))
			tc.validateFunc(got, err)
		})
	}
}

func (s *BusPublicTestSuite) TestDial() {
	tests := []struct {
		name    string
		connect func(...dbus.ConnOption) (*dbus.Conn, error)
		wantErr string
	}{
		{
			name: "when the system bus answers, it gives the checkpoints and a close",
			connect: func(...dbus.ConnOption) (*dbus.Conn, error) {
				client, _ := s.pair()

				return client, nil
			},
		},
		{
			name: "when the system bus does not answer, it fails",
			connect: func(...dbus.ConnOption) (*dbus.Conn, error) {
				return nil, errors.New("no socket")
			},
			wantErr: "connect to the system bus: no socket",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			networkmanager.SetConnect(tc.connect)
			cps, closeFn, err := networkmanager.Dial()
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)
				s.Nil(cps)

				return
			}
			s.Require().NoError(err)
			s.NotNil(cps)
			s.NoError(closeFn())
		})
	}
}

func TestBusPublicTestSuite(t *testing.T) { suite.Run(t, new(BusPublicTestSuite)) }
