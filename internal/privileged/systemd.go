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
// the manager without the system bus, as systemctl does for root.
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
	Start(ctx context.Context, unit string, props []Property) error
	// State is the state of the unit.
	State(ctx context.Context, unit string) (UnitState, error)
	// Release removes the unit after the broker read its state, or when
	// the broker cannot read it. It stops a unit that still runs.
	Release(ctx context.Context, unit string) error
	// Stop stops the unit, waits until it ended or ctx ends, and removes
	// it.
	Stop(ctx context.Context, unit string) error
	// Kill sends SIGKILL to each process of the unit.
	Kill(ctx context.Context, unit string) error
}

// Bus calls methods and reads properties of the objects of systemd. Each
// call ends when ctx ends, or after callTimeout, so a systemd that does not
// answer does not hold a request of the agent.
type Bus interface {
	// Call calls method on the object at path, and gives the body of
	// the reply.
	Call(ctx context.Context, path string, method string, args ...any) ([]any, error)
	// GetAll reads each property of the interface iface of the object at
	// path, in one call, so the values are of one moment.
	GetAll(ctx context.Context, path string, iface string) (map[string]any, error)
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
	ctx context.Context,
	path string,
	method string,
	args ...any,
) ([]any, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	call := b.conn.Object(systemdName, dbus.ObjectPath(path)).
		CallWithContext(ctx, method, 0, args...)

	return call.Body, call.Err
}

// callTimeout is the time that the broker waits for an answer of systemd.
var callTimeout = StopGrace

// GetAll reads each property of the interface iface of the object at path.
func (b godbusBus) GetAll(
	ctx context.Context,
	path string,
	iface string,
) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var all map[string]dbus.Variant
	if err := b.conn.Object(systemdName, dbus.ObjectPath(path)).CallWithContext(ctx,
		"org.freedesktop.DBus.Properties.GetAll", 0, iface).Store(&all); err != nil {
		return nil, err
	}
	props := make(map[string]any, len(all))
	for name, v := range all {
		props[name] = v.Value()
	}

	return props, nil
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
	ctx context.Context,
	unit string,
	props []Property,
) error {
	p := make([]busProperty, 0, len(props))
	for _, prop := range props {
		p = append(p, busProperty{Name: prop.Name, Value: dbus.MakeVariant(prop.Value)})
	}
	if _, err := s.bus.Call(ctx, managerPath, managerIface+".StartTransientUnit",
		unit, "fail", p, []busAux{}); err != nil {
		return fmt.Errorf("start %s: %w", unit, err)
	}

	return nil
}

// State is the state of the unit. A unit has ended when no job of it waits,
// and it is inactive, failed, or active with the sub-state "exited", as
// RemainAfterExit keeps it. A unit that systemd did not start yet is
// inactive too, with its start job.
//
// State reads the unit in one call: with two reads, a start job can end
// between them, and a unit that runs looks inactive with no job.
func (s *systemd) State(
	ctx context.Context,
	unit string,
) (UnitState, error) {
	path, err := s.path(ctx, unit)
	if err != nil {
		return UnitState{}, err
	}
	u, err := s.bus.GetAll(ctx, path, unitIface)
	if err != nil {
		return UnitState{}, fmt.Errorf("the state of %s: %w", unit, err)
	}
	active, sub := u["ActiveState"], u["SubState"]
	if jobID(u["Job"]) != 0 || (active != "inactive" && active != "failed" &&
		(active != "active" || sub != "exited")) {
		return UnitState{}, nil
	}
	// The exit of a unit that ended does not change, so a second read is
	// of the same exit.
	svc, err := s.bus.GetAll(ctx, path, serviceIface)
	if err != nil {
		return UnitState{}, fmt.Errorf("the exit of %s: %w", unit, err)
	}
	st := UnitState{Ended: true, Exit: exitException}
	st.Result, _ = svc["Result"].(string)
	if c, _ := svc["ExecMainCode"].(int32); c == cldExited {
		n, _ := svc["ExecMainStatus"].(int32)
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
// A unit that systemd does not have is removed already. Release sends the
// stop also when the reset fails, so a systemd that stalls past the reset
// still gets the stop of a unit that it starts late.
func (s *systemd) Release(
	ctx context.Context,
	unit string,
) error {
	var errs []error
	for _, method := range []string{"ResetFailedUnit", "StopUnit"} {
		args := []any{unit}
		if method == "StopUnit" {
			args = append(args, "replace")
		}
		_, err := s.bus.Call(ctx, managerPath, managerIface+"."+method, args...)
		if err := unitErr(err); err != nil && !errors.Is(err, ErrNoUnit) {
			errs = append(errs, fmt.Errorf("release %s: %w", unit, err))
		}
	}

	return errors.Join(errs...)
}

// Stop stops the unit, and waits on each tick of pollTicks until it ended,
// systemd removed it, or ctx ends. Then it resets the unit, when it
// failed, so systemd removes it.
func (s *systemd) Stop(
	ctx context.Context,
	unit string,
) error {
	if _, err := s.bus.Call(ctx, managerPath, managerIface+".StopUnit", unit,
		"replace"); err != nil {
		return fmt.Errorf("stop %s: %w", unit, unitErr(err))
	}
	ticks, stop := pollTicks()
	defer stop()
	for {
		st, err := s.State(ctx, unit)
		if errors.Is(err, ErrNoUnit) {
			return nil
		}
		if st.Ended {
			return s.Release(ctx, unit)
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
	ctx context.Context,
	unit string,
) error {
	if _, err := s.bus.Call(ctx, managerPath, managerIface+".KillUnit", unit, "all",
		int32(9)); err != nil {
		return fmt.Errorf("kill %s: %w", unit, unitErr(err))
	}

	return nil
}

// path is the object path of the unit.
func (s *systemd) path(
	ctx context.Context,
	unit string,
) (string, error) {
	body, err := s.bus.Call(ctx, managerPath, managerIface+".GetUnit", unit)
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
// A cancel does not end the start call, so a stop after ctx ended finds
// the unit. A start that fails, also by its deadline, releases the unit,
// because systemd can still start it after the call ended. Thus no unit
// runs after its agent went away (osapi-io/osapi#1971). A read of the
// state that systemd does not answer in time is read again on the next
// tick. A unit that systemd removed, as the stop of UnitRun or a signal
// does, ended with exit 255.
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
		// The release runs also after ctx ended, so systemd removes the unit.
		//nolint:errcheck // a unit that is gone is released already
		release := func() { _ = sd.Release(context.WithoutCancel(ctx), unit) }
		// A cancel does not stop the start, so the stop after it finds the
		// unit (osapi-io/osapi#1971).
		if err := sd.Start(context.WithoutCancel(ctx), unit, props); err != nil {
			// systemd can start the unit after the call ran out of time. The
			// release comes after the start on the connection, so it removes
			// the unit.
			release()

			return Output{}, err
		}
		ticks, stop := pollTicks()
		defer stop()
		for {
			st, err := sd.State(ctx, unit)
			if errors.Is(err, ErrNoUnit) {
				return Output{Exit: exitException}, nil
			}
			// A systemd that is slow, as under a daemon-reload on a host with
			// no free memory, does not answer one read in callTimeout. The
			// unit still runs, so the broker reads it again on the next tick,
			// until ctx ends. A release there stopped the install of osapi
			// in the middle, and it failed.
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				err = nil
			}
			if err != nil {
				// The broker cannot follow the unit, and RemainAfterExit
				// would keep it until a reboot.
				release()

				return Output{}, err
			}
			if st.Ended {
				release()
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
// when the kill fails too, or when the unit stays after the kill. A unit
// that systemd does not have ended already: the stop and the kill take it
// as stopped.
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
		// The stop can use up ctx, and the kill must still run.
		if err := sd.Kill(context.WithoutCancel(ctx), unit); err != nil {
			if errors.Is(err, ErrNoUnit) {
				return nil
			}

			return errors.Join(stopErr, err)
		}
		// SIGKILL leaves the unit failed. The stop waits for its end and
		// removes it, with a grace of its own.
		removeCtx, cancelRemove := context.WithTimeout(context.WithoutCancel(ctx), StopGrace)
		defer cancelRemove()
		if err := sd.Stop(removeCtx, unit); err != nil && !errors.Is(err, ErrNoUnit) {
			return errors.Join(stopErr, err)
		}

		return nil
	}
}
