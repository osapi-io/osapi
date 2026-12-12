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

package networkmanager

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/godbus/dbus/v5"
)

// ErrNoCheckpoint is a checkpoint that NetworkManager does not have: it
// rolled back at its timeout, a restart of NetworkManager or a reboot lost
// it, or it was destroyed.
var ErrNoCheckpoint = errors.New("NetworkManager has no such checkpoint")

// errUnknownDevice is the error of NetworkManager for an interface that it
// has no device of.
const errUnknownDevice = "org.freedesktop.NetworkManager.UnknownDevice"

// Checkpoints makes, rolls back and destroys the checkpoints of
// NetworkManager. A checkpoint keeps the profile, the addresses, the routes
// and the DNS of its devices, and NetworkManager rolls them back by itself
// at its timeout.
type Checkpoints struct {
	bus Bus
}

// New is the Checkpoints of bus.
func New(
	bus Bus,
) *Checkpoints {
	return &Checkpoints{bus: bus}
}

// Create makes a checkpoint of the device of each interface that
// NetworkManager has, with no flag, which rolls back after timeout. It gives
// the path of the checkpoint, or "" when NetworkManager has a device of no
// interface, such as a new dummy.
func (c *Checkpoints) Create(
	ctx context.Context,
	ifaces []string,
	timeout time.Duration,
) (string, error) {
	devices := []dbus.ObjectPath{}
	for _, iface := range ifaces {
		body, err := c.bus.Call(ctx, busPath, busName+".GetDeviceByIpIface", iface)
		if unknownDevice(err) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("find the device of %s: %w", iface, err)
		}
		devices = append(devices, path(body))
	}
	if len(devices) == 0 {
		return "", nil
	}
	body, err := c.bus.Call(ctx, busPath, busName+".CheckpointCreate",
		devices, uint32(timeout.Seconds()), uint32(0))
	if err != nil {
		return "", fmt.Errorf("make a checkpoint: %w", err)
	}

	return string(path(body)), nil
}

// Rollback rolls the devices of the checkpoint back, which destroys it. A
// checkpoint that NetworkManager does not have is ErrNoCheckpoint.
func (c *Checkpoints) Rollback(
	ctx context.Context,
	checkpoint string,
) error {
	if err := c.has(ctx, checkpoint); err != nil {
		return err
	}
	body, err := c.bus.Call(ctx, busPath, busName+".CheckpointRollback",
		dbus.ObjectPath(checkpoint))
	if err != nil {
		return fmt.Errorf("roll back %s: %w", checkpoint, err)
	}
	// The reply gives each device and its result: 0 is a device that rolled
	// back.
	var failed []string
	if len(body) > 0 {
		results, _ := body[0].(map[string]uint32)
		for device, result := range results {
			if result != 0 {
				failed = append(failed, fmt.Sprintf("%s (%d)", device, result))
			}
		}
	}
	if len(failed) > 0 {
		slices.Sort(failed)

		return fmt.Errorf("roll back %s: devices failed: %v", checkpoint, failed)
	}

	return nil
}

// Destroy destroys the checkpoint, so that it does not roll back. A
// checkpoint that NetworkManager does not have is destroyed already.
func (c *Checkpoints) Destroy(
	ctx context.Context,
	checkpoint string,
) error {
	err := c.has(ctx, checkpoint)
	if errors.Is(err, ErrNoCheckpoint) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := c.bus.Call(ctx, busPath, busName+".CheckpointDestroy",
		dbus.ObjectPath(checkpoint)); err != nil {
		return fmt.Errorf("destroy %s: %w", checkpoint, err)
	}

	return nil
}

// has is nil when NetworkManager has the checkpoint, and ErrNoCheckpoint
// when it does not.
func (c *Checkpoints) has(
	ctx context.Context,
	checkpoint string,
) error {
	v, err := c.bus.Property(ctx, busPath, busName, "Checkpoints")
	if err != nil {
		return fmt.Errorf("read the checkpoints: %w", err)
	}
	paths, _ := v.([]dbus.ObjectPath)
	if !slices.Contains(paths, dbus.ObjectPath(checkpoint)) {
		return fmt.Errorf("%s: %w", checkpoint, ErrNoCheckpoint)
	}

	return nil
}

// unknownDevice is whether err is the error of NetworkManager for an
// interface that it has no device of. godbus gives the error as a value or
// as a pointer.
func unknownDevice(
	err error,
) bool {
	var e dbus.Error
	if errors.As(err, &e) {
		return e.Name == errUnknownDevice
	}
	var pe *dbus.Error

	return errors.As(err, &pe) && pe.Name == errUnknownDevice
}

// path is the object path that the reply body has first, or "".
func path(
	body []any,
) dbus.ObjectPath {
	if len(body) == 0 {
		return ""
	}
	p, _ := body[0].(dbus.ObjectPath)

	return p
}
