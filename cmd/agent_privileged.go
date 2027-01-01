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

package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/osapi-io/gohai/pkg/gohai/family"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	clicommand "github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/agentcmd"
	"github.com/osapi-io/osapi/internal/exec"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// brokerTimeout bounds one request to the root broker, such as a package
// install.
const brokerTimeout = 30 * time.Minute

// brokerRuntime is the value of --runtime of the broker:
// agent.broker.runtime, which the install writes into the unit.
var brokerRuntime string

// agentPrivilegedServeCmd is the root broker: systemd starts it as root
// for each connection to its socket, with the connection as its standard
// input and output. It reads no config file and no environment. Its unit
// gives it --runtime and --managedfile-staging, which the install writes
// from the config of the agent.
var agentPrivilegedServeCmd = &cobra.Command{
	Use:    "serve",
	Short:  "Answer one request of the agent on the socket of the root broker",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		platform := behavior.PlatformName(family.Detect())
		peer, err := privileged.PeerUID(int(os.Stdin.Fd()))
		if err != nil {
			return fmt.Errorf("the peer of the socket: %w", err)
		}
		agent, err := user.Lookup(behavior.AgentUser)
		if err != nil {
			return fmt.Errorf("the user of the agent: %w", err)
		}
		uid, err := strconv.ParseUint(agent.Uid, 10, 32)
		if err != nil {
			return fmt.Errorf("the user ID of the agent: %w", err)
		}
		bin, err := os.Executable()
		if err != nil {
			return fmt.Errorf("find this binary: %w", err)
		}
		if bin, err = filepath.EvalSymlinks(bin); err != nil {
			return fmt.Errorf("find this binary: %w", err)
		}
		runtime, err := time.ParseDuration(brokerRuntime)
		if err != nil || runtime <= 0 {
			return fmt.Errorf("--runtime %q: a Go duration above zero", brokerRuntime)
		}
		// The flag of the key that the agent reads, bound to viper, names the
		// staging directory to each step (ADR 0067 of specs).
		staging := viper.GetString(managedfile.StagingKey)
		if err := managedfile.SetStaging(cmd.Context(), staging); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), brokerTimeout)
		defer cancel()
		// Each call and step runs in a transient unit, which the broker
		// asks systemd for on its private socket, and whose streams are
		// files in the runtime directory of the broker.
		sd, closeSystemd, err := privileged.DialSystemd()
		if err != nil {
			return err
		}
		defer func() { _ = closeSystemd() }()
		stop := privileged.StopUnit(sd, privileged.Record)
		run := privileged.UnitRun(os.Getenv("RUNTIME_DIRECTORY"), privileged.BusRun(sd), stop)
		s := &privileged.Server{
			Platform:    platform,
			AgentUID:    uint32(uid),
			Enabled:     privileged.EnabledPath,
			Binary:      bin,
			Run:         run,
			Stop:        stop,
			Record:      privileged.Record,
			Unmountable: privileged.SELinuxRefuses,
			ReadTimeout: privileged.RequestTimeout,
			Grace:       privileged.StopGrace,
			Runtime:     runtime,
			Staging:     staging,
		}

		return s.Serve(ctx, struct {
			io.Reader
			io.Writer
		}{os.Stdin, os.Stdout}, peer)
	},
}

// agentPrivilegedRunCmd runs one privileged step of a behavior as root.
// Only the broker runs it, in the transient unit of the step, with the
// input as JSON on standard input. It reads no config file and no
// environment. The broker names the staging directory with
// --managedfile-staging.
var agentPrivilegedRunCmd = &cobra.Command{
	Use:    "run <behavior> <step>",
	Short:  "Run a privileged step of a behavior as root",
	Hidden: true,
	Args:   cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		log := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), nil))
		name, err := os.Hostname()
		if err != nil {
			return fmt.Errorf("read the hostname: %w", err)
		}

		err = managedfile.SetStaging(cmd.Context(), viper.GetString(managedfile.StagingKey))
		if err == nil {
			err = privileged.Main(cmd.Context(), args[0], args[1], cmd.InOrStdin(),
				cmd.OutOrStdout(), host.Host{
					Platform: behavior.PlatformName(family.Detect()),
					Hostname: func() string { return name },
					Logger:   log,
					FS:       osfs.New(),
					// The step runs as root, so it runs each program itself.
					Exec: exec.New(log, execTimeout()),
					Now:  time.Now,
				})
		}
		if err == nil {
			return nil
		}
		// The broker passes the standard error to the agent as the error of
		// the step, so it is the bare error, with no mark of the terminal,
		// and the exit code to the agent as the kind of the error.
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), err)

		return errors.Join(clicommand.Fail(), privileged.StepFailed(err))
	},
}

// agentPrivilegedMigrateCmd runs the apply of one migration of an extension
// as root, and prints its changes as JSON. Only the install runs it, in the
// transient unit of the domain of the migration, which writes only what the
// migration declares. It reads no config file and no environment.
var agentPrivilegedMigrateCmd = &cobra.Command{
	Use:    "migrate <name>",
	Short:  "Run one migration of an extension as root, in its own unit",
	Hidden: true,
	Args:   cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		m, ok := migration.Lookup(args[0])
		if !ok {
			return fmt.Errorf("no migration %s: osapi dsl migration list has each one", args[0])
		}
		changes, err := m.Apply(cmd.Context(), migration.Host{FS: osfs.New()})
		if err != nil {
			return err
		}
		if changes == nil {
			changes = []migration.Change{}
		}

		return json.NewEncoder(cmd.OutOrStdout()).Encode(changes)
	},
}

func init() {
	agentPrivilegedServeCmd.Flags().
		StringVar(&brokerRuntime, "runtime", agentcmd.Defaults.Broker.Runtime,
			"The runtime of a call or a step that sets no MaxRuntime: agent.broker.runtime, which the install gives")
	// The broker and the steps read no config: the agent owns it.
	skipConfigCmds["osapi agent privileged"] = true
}
