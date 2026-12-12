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

// Package networkmanager talks to NetworkManager over the system bus: the
// checkpoints that roll a change of the network back.
package networkmanager

import (
	"context"
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"
)

// The names of NetworkManager on the bus.
const (
	busName = "org.freedesktop.NetworkManager"
	busPath = "/org/freedesktop/NetworkManager"
)

// callTimeout is the time that a call waits for an answer of NetworkManager.
var callTimeout = 30 * time.Second

// connect connects to the system bus (injectable for testing).
var connect = dbus.ConnectSystemBus

// NewBus is the Bus of a connection to the bus of NetworkManager.
func NewBus(
	conn *dbus.Conn,
) Bus {
	return godbusBus{conn: conn}
}

// godbusBus is the Bus of a connection of godbus.
type godbusBus struct {
	conn *dbus.Conn
}

// Call calls method on the object at path.
func (b godbusBus) Call(
	ctx context.Context,
	path string,
	method string,
	args ...any,
) ([]any, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	call := b.conn.Object(busName, dbus.ObjectPath(path)).CallWithContext(ctx, method, 0, args...)

	return call.Body, call.Err
}

// Property reads one property of the object at path.
func (b godbusBus) Property(
	ctx context.Context,
	path string,
	iface string,
	name string,
) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var v dbus.Variant
	if err := b.conn.Object(busName, dbus.ObjectPath(path)).CallWithContext(ctx,
		"org.freedesktop.DBus.Properties.Get", 0, iface, name).Store(&v); err != nil {
		return nil, err
	}

	return v.Value(), nil
}

// Dial connects to NetworkManager on the system bus, as root, and gives its
// checkpoints and the function that closes the connection.
func Dial() (*Checkpoints, func() error, error) {
	conn, err := connect()
	if err != nil {
		return nil, nil, fmt.Errorf("connect to the system bus: %w", err)
	}

	return New(NewBus(conn)), conn.Close, nil
}
