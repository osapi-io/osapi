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

package privileged

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// The names of systemd on D-Bus.
const (
	systemdName  = "org.freedesktop.systemd1"
	managerPath  = "/org/freedesktop/systemd1"
	managerIface = systemdName + ".Manager"
	unitIface    = systemdName + ".Unit"
	serviceIface = systemdName + ".Service"
	noSuchUnit   = systemdName + ".NoSuchUnit"
)

// SystemdSocket is the private socket of systemd, on which root talks to
// the manager without the system bus, as systemd-run and systemctl do.
var SystemdSocket = "/run/systemd/private"

// ErrNoUnit is the error for a unit that systemd does not have: it ended,
// or it never started.
var ErrNoUnit = errors.New("systemd has no such unit")

// cldExited is the ExecMainCode of a process that exited, not one that a
// signal ended.
const cldExited = 1

// exitException is the exit that the broker gives for a unit whose process
// did not exit, as systemd-run --wait does: a signal ended it, or it never
// ran.
const exitException = 255

// Property is one property of a transient unit, with the name and the
// value that the D-Bus API of systemd takes.
type Property struct {
	Name  string
	Value any
}

// UnitState is the state of a transient unit.
type UnitState struct {
	// Ended is true when the process of the unit ended: the unit is
	// inactive, failed, or active with the sub-state "exited", with no job.
	Ended bool
	// Exit is the exit code of its process, once it ended.
	Exit int
	// Result is the result of systemd for the unit, such as "exit-code"
	// or "timeout", once it ended.
	Result string
}

// Systemd is the manager of systemd, which the broker asks for each
// transient unit. The broker is root, so systemd does not ask polkit.
type Systemd interface {
	// Start starts the transient unit with props.
	Start(unit string, props []Property) error
	// State is the state of the unit.
	State(unit string) (UnitState, error)
	// Release removes the unit after the broker read its state, or when
	// the broker cannot read it. It stops a unit that still runs.
	Release(unit string) error
	// Stop stops the unit, waits until it ended or ctx ends, and removes
	// it.
	Stop(ctx context.Context, unit string) error
	// Kill sends SIGKILL to each process of the unit.
	Kill(unit string) error
}

// Bus calls methods and reads properties of the objects of systemd. Each
// call ends after callTimeout, so a systemd that does not answer does not
// hold a request of the agent.
type Bus interface {
	// Call calls method on the object at path, and gives the body of
	// the reply.
	Call(path string, method string, args ...any) ([]any, error)
	// Get reads the property prop of the object at path.
	Get(path string, prop string) (any, error)
}

// NewBus is the Bus of a connection to systemd.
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
	path string,
	method string,
	args ...any,
) ([]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	call := b.conn.Object(systemdName, dbus.ObjectPath(path)).
		CallWithContext(ctx, method, 0, args...)

	return call.Body, call.Err
}

// callTimeout is the time that the broker waits for an answer of systemd.
var callTimeout = StopGrace

// Get reads the property prop of the object at path.
func (b godbusBus) Get(
	path string,
	prop string,
) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	dot := strings.LastIndex(prop, ".")
	var v dbus.Variant
	if err := b.conn.Object(systemdName, dbus.ObjectPath(path)).CallWithContext(ctx,
		"org.freedesktop.DBus.Properties.Get", 0, prop[:dot], prop[dot+1:]).Store(&v); err != nil {
		return nil, err
	}

	return v.Value(), nil
}

// DialSystemd connects to the private socket of systemd as the user of
// the broker, and gives the Systemd of the connection and the function
// that closes it.
func DialSystemd() (Systemd, func() error, error) {
	conn, err := dbus.Dial("unix:path=" + SystemdSocket)
	if err != nil {
		return nil, nil, fmt.Errorf("connect to systemd: %w", err)
	}
	uid := strconv.Itoa(os.Geteuid())
	if err := conn.Auth([]dbus.Auth{dbus.AuthExternal(uid)}); err != nil {
		_ = conn.Close()

		return nil, nil, fmt.Errorf("connect to systemd: %w", err)
	}

	return NewSystemd(NewBus(conn)), conn.Close, nil
}

// NewSystemd is the Systemd that talks to systemd on bus.
func NewSystemd(
	bus Bus,
) Systemd {
	return &systemd{bus: bus}
}

// systemd is the Systemd of a Bus.
type systemd struct {
	bus Bus
}

// busProperty is a Property as D-Bus sends it, the signature (sv).
type busProperty struct {
	Name  string
	Value dbus.Variant
}

// busAux is a unit that StartTransientUnit starts with the unit, the
// signature (sa(sv)). The broker starts none.
type busAux struct {
	Name  string
	Props []busProperty
}

// Start starts the transient unit with props. The start job fails, and
// does not replace a job, when another job of the unit is there.
//
// The broker holds no reference to the unit: systemd refuses AddRef on its
// private socket. The unit has RemainAfterExit=yes instead, so systemd
// keeps it, and its exit, until Release.
func (s *systemd) Start(
	unit string,
	props []Property,
) error {
	p := make([]busProperty, 0, len(props))
	for _, prop := range props {
		p = append(p, busProperty{Name: prop.Name, Value: dbus.MakeVariant(prop.Value)})
	}
	if _, err := s.bus.Call(managerPath, managerIface+".StartTransientUnit",
		unit, "fail", p, []busAux{}); err != nil {
		return fmt.Errorf("start %s: %w", unit, err)
	}

	return nil
}

// State is the state of the unit. A unit has ended when no job of it waits,
// and it is inactive, failed, or active with the sub-state "exited", as
// RemainAfterExit keeps it. A unit that systemd did not start yet is
// inactive too, with its start job.
func (s *systemd) State(
	unit string,
) (UnitState, error) {
	path, err := s.path(unit)
	if err != nil {
		return UnitState{}, err
	}
	active, err := s.bus.Get(path, unitIface+".ActiveState")
	if err != nil {
		return UnitState{}, fmt.Errorf("the state of %s: %w", unit, err)
	}
	job, err := s.bus.Get(path, unitIface+".Job")
	if err != nil {
		return UnitState{}, fmt.Errorf("the job of %s: %w", unit, err)
	}
	if jobID(job) != 0 {
		return UnitState{}, nil
	}
	if active != "inactive" && active != "failed" {
		sub, err := s.bus.Get(path, unitIface+".SubState")
		if err != nil {
			return UnitState{}, fmt.Errorf("the state of %s: %w", unit, err)
		}
		if active != "active" || sub != "exited" {
			return UnitState{}, nil
		}
	}
	code, err := s.bus.Get(path, serviceIface+".ExecMainCode")
	if err != nil {
		return UnitState{}, fmt.Errorf("the exit of %s: %w", unit, err)
	}
	status, err := s.bus.Get(path, serviceIface+".ExecMainStatus")
	if err != nil {
		return UnitState{}, fmt.Errorf("the exit of %s: %w", unit, err)
	}
	result, err := s.bus.Get(path, serviceIface+".Result")
	if err != nil {
		return UnitState{}, fmt.Errorf("the result of %s: %w", unit, err)
	}
	st := UnitState{Ended: true, Exit: exitException}
	st.Result, _ = result.(string)
	if c, _ := code.(int32); c == cldExited {
		n, _ := status.(int32)
		st.Exit = int(n)
	}

	return st, nil
}

// jobID is the ID of the job of a Job property, the signature (uo): 0 when
// the unit has no job.
func jobID(
	job any,
) uint32 {
	fields, _ := job.([]any)
	if len(fields) == 0 {
		return 0
	}
	id, _ := fields[0].(uint32)

	return id
}

// Release removes the unit: it resets a failed unit, and stops a unit that
// runs or that RemainAfterExit keeps active. systemd then removes the unit.
// A unit that systemd does not have is removed already.
func (s *systemd) Release(
	unit string,
) error {
	for _, method := range []string{"ResetFailedUnit", "StopUnit"} {
		args := []any{unit}
		if method == "StopUnit" {
			args = append(args, "replace")
		}
		_, err := s.bus.Call(managerPath, managerIface+"."+method, args...)
		if err := unitErr(err); err != nil && !errors.Is(err, ErrNoUnit) {
			return fmt.Errorf("release %s: %w", unit, err)
		}
	}

	return nil
}

// Stop stops the unit, and waits on each tick of pollTicks until it ended,
// systemd removed it, or ctx ends. Then it resets the unit, when it
// failed, so systemd removes it.
func (s *systemd) Stop(
	ctx context.Context,
	unit string,
) error {
	if _, err := s.bus.Call(managerPath, managerIface+".StopUnit", unit,
		"replace"); err != nil {
		return fmt.Errorf("stop %s: %w", unit, unitErr(err))
	}
	ticks, stop := pollTicks()
	defer stop()
	for {
		st, err := s.State(unit)
		if errors.Is(err, ErrNoUnit) {
			return nil
		}
		if st.Ended {
			return s.Release(unit)
		}
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("stop %s: %w", unit, ctx.Err())
		case <-ticks:
		}
	}
}

// Kill sends SIGKILL to each process of the unit.
func (s *systemd) Kill(
	unit string,
) error {
	if _, err := s.bus.Call(managerPath, managerIface+".KillUnit", unit, "all",
		int32(9)); err != nil {
		return fmt.Errorf("kill %s: %w", unit, unitErr(err))
	}

	return nil
}

// path is the object path of the unit.
func (s *systemd) path(
	unit string,
) (string, error) {
	body, err := s.bus.Call(managerPath, managerIface+".GetUnit", unit)
	if err != nil {
		return "", fmt.Errorf("find %s: %w", unit, unitErr(err))
	}
	if len(body) == 1 {
		if p, ok := body[0].(dbus.ObjectPath); ok {
			return string(p), nil
		}
	}

	return "", fmt.Errorf("find %s: systemd gave %v, not a path", unit, body)
}

// unitErr is err, with ErrNoUnit when systemd does not have the unit.
func unitErr(
	err error,
) error {
	if err == nil {
		return nil
	}
	var name string
	var e dbus.Error
	var pe *dbus.Error
	switch {
	case errors.As(err, &e):
		name = e.Name
	case errors.As(err, &pe):
		name = pe.Name
	}
	if name == noSuchUnit {
		return fmt.Errorf("%w: %w", ErrNoUnit, err)
	}

	return err
}

// pollTicks gives the ticks on which the broker reads the state of a
// unit, every 100 ms, and the function that stops them. A test gives its
// own ticks.
var pollTicks = func() (<-chan time.Time, func()) {
	t := time.NewTicker(100 * time.Millisecond)

	return t.C, t.Stop
}

// BusRun is the Runner that runs the transient unit that argv describes,
// in the syntax of UnitArgv, with sd. It gives the exit of the unit. The
// output of the unit is in the files that UnitRun gives it.
//
// The start does not end with ctx. When Start returns, systemd has the
// unit, or refused it. Thus a stop after ctx ended finds the unit, and
// no unit runs after its agent went away (osapi-io/osapi#1971).
func BusRun(
	sd Systemd,
) Runner {
	return func(
		ctx context.Context,
		argv []string,
		_ string,
	) (Output, error) {
		unit, props, err := UnitProperties(argv)
		if err != nil {
			return Output{}, err
		}
		if err := ctx.Err(); err != nil {
			return Output{}, err
		}
		if err := sd.Start(unit, props); err != nil {
			return Output{}, err
		}
		ticks, stop := pollTicks()
		defer stop()
		for {
			st, err := sd.State(unit)
			if err != nil {
				// The broker cannot follow the unit, and RemainAfterExit
				// would keep it until a reboot.
				_ = sd.Release(unit)

				return Output{}, err
			}
			if st.Ended {
				_ = sd.Release(unit)
				out := Output{Exit: st.Exit}
				if st.Exit == exitException && st.Result != "success" {
					out.Stderr = "systemd: " + unit + " ended with the result " + st.Result + "\n"
				}

				return out, nil
			}
			select {
			case <-ctx.Done():
				return Output{}, ctx.Err()
			case <-ticks:
			}
		}
	}
}

// StopUnit is the Stop of a Server that stops a unit with sd. When the
// stop fails, it writes the failure to the log of the host with record,
// and kills each process of the unit with SIGKILL. It gives an error only
// when the kill fails too. A unit that systemd does not have ended
// already: the stop and the kill take it as stopped.
func StopUnit(
	sd Systemd,
	record func(Entry),
) func(unit string) error {
	return func(unit string) error {
		ctx, cancel := context.WithTimeout(context.Background(), StopGrace)
		defer cancel()
		stopErr := sd.Stop(ctx, unit)
		if stopErr == nil || errors.Is(stopErr, ErrNoUnit) {
			return nil
		}
		record(Entry{
			Behavior: "broker",
			What:     "stop " + unit,
			Result:   "failed: " + stopErr.Error() + "; the broker kills it with SIGKILL",
		})
		if err := sd.Kill(unit); err != nil && !errors.Is(err, ErrNoUnit) {
			return errors.Join(stopErr, err)
		}

		return nil
	}
}
