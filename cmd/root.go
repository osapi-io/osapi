// Copyright (c) 2024 John Dewey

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

// Package cmd provides CLI commands for OSAPI.
package cmd

import (
	"log/slog"
	"os"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"golang.org/x/term"

	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/telemetry/tracing"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

var (
	appConfig  config.Config
	appFs      avfs.VFS = osfs.New()
	logger              = slog.New(slog.NewTextHandler(os.Stdout, nil))
	jsonOutput bool

	// skipConfigCmds lists subcommands that don't need a config file. Matched
	// against the resolved command and its parents, so `completion bash` is
	// covered by `completion`.
	// skipConfigCmds are the commands, by their path, that read no config
	// file. A path, not a name: osapi client agent config is a command of
	// the API, which reads the config, and osapi config is not.
	skipConfigCmds = map[string]bool{
		"osapi version":         true,
		"osapi install":         true,
		"osapi uninstall":       true,
		"osapi help":            true,
		"osapi completion":      true,
		"osapi config":          true,
		"osapi controller role": true,
		"osapi skill":           true,
		"osapi sdk":             true,
		// The parts of an extension are the spec of this binary.
		"osapi extension spec": true,
	}

	// optionalConfigCmds are the commands, by their path, that run on the
	// defaults when the config file that -f names is not there: a new cluster
	// has none. They read a file that is there, also under a command of
	// skipConfigCmds: verify sends its spans as the config says.
	optionalConfigCmds = map[string]bool{
		"osapi cluster apply":       true,
		"osapi dsl behavior verify": true,
	}
)

// rootCmd represents the base command when called without any subcommands.
var rootCmd = &cobra.Command{
	Use:   "osapi",
	Short: "Typed, repeatable operations for Linux hosts",
}

// Root is the osapi command tree, with each generated and hand-written
// command attached. The integration suite's gate checks that each step of
// a scenario names a command and flags that exist.
func Root() *cobra.Command {
	return rootCmd
}

// Execute runs the command of the arguments, and is the exit code of the
// process. main exits with it: Execute does not exit, so the deferred work
// runs.
func Execute() int {
	return cli.Execute(rootCmd, os.Stderr, func() bool { return jsonOutput }, endCommandTrace)
}

func init() {
	cobra.OnInitialize(func() { cli.SetJSONOutput(jsonOutput) })
	// Each command runs the PersistentPreRunE of its parents, the root's
	// first, so a config file that does not load fails each command.
	cobra.EnableTraverseRunHooks = true
	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if err := initConfig(); err != nil {
			return err
		}
		// After the config: its debug sets the level.
		initLogger()

		return gate(appFs, cmd.CommandPath())
	}
	cli.ApplyTheme(rootCmd, displayVersion())

	rootCmd.PersistentFlags().BoolP("debug", "d", false, "Enable or disable debug mode")
	rootCmd.PersistentFlags().BoolVarP(&jsonOutput, "json", "j", false, "Enable JSON output")

	rootCmd.PersistentFlags().
		StringP("osapi-file", "f", config.DefaultFile, "Path to config file; without one at the default path, osapi runs on the defaults")

	wiring.Report(viper.BindPFlag("debug", rootCmd.PersistentFlags().Lookup("debug")))
	wiring.Report(viper.BindPFlag("osapiFile", rootCmd.PersistentFlags().Lookup("osapi-file")))

	// The environment is read before any command resolves its config file, so
	// OSAPI_OSAPIFILE picks the file as -f does. config.Read sets the same up
	// again for the file's keys, but by then the path has been chosen.
	viper.SetEnvPrefix(config.EnvPrefix)
	viper.AutomaticEnv()

	// Each word under the root gets its purpose from command.RootGroups.
	// The groups attach in the inits of commands.go and the hand-written
	// parents, which run before this one.
	command.DescribeRoot(rootCmd)
}

// gated are the commands that the units of osapi run, by their path, with
// the unit of each.
var gated = map[string]string{
	"osapi nats start":              "osapi-nats",
	"osapi controller start":        "osapi-controller",
	"osapi controller signer start": "osapi-signer",
	"osapi agent start":             "osapi-agent",
	"osapi agent privileged serve":  "osapi-privileged",
}

// gate is migration.ErrPending when path is the command of a unit, and a
// migration of this build that names the unit is pending in the ledger of
// vfs: no unit runs on a state that its build did not move yet (ADR 0068).
func gate(
	vfs avfs.VFS,
	path string,
) error {
	unit, ok := gated[path]
	if !ok {
		return nil
	}

	return migration.Gate(vfs, unit)
}

// skipConfig reports whether the command being run needs no config file.
func skipConfig() bool {
	return cli.SkipsConfig(rootCmd, os.Args[1:], skipConfigCmds) &&
		!cli.SkipsConfig(rootCmd, os.Args[1:], optionalConfigCmds)
}

// initConfig reads the config file into appConfig. A file that does not
// load is a *cli.FatalError.
func initConfig() error {
	// A command that needs no config file runs on the defaults of each key,
	// with no file and no environment.
	if skipConfig() {
		c, err := config.Decode(nil)
		appConfig = c
		if err != nil {
			return err
		}

		return parseTimeouts()
	}

	load := config.Load
	if cli.SkipsConfig(rootCmd, os.Args[1:], optionalConfigCmds) {
		load = config.LoadOptional
	}
	file := viper.GetString("osapiFile")
	if err := load(viper.GetViper(), file, &appConfig); err != nil {
		return cli.Fatal("invalid config", err, slog.String("osapiFile", file))
	}
	// A client on this host trusts the self-signed certificate of a server
	// of osapi on it, with TLS on by default (osapi-io/osapi#1413).
	appConfig = config.TrustLocal(appConfig)

	// Auto-enable tracing in debug mode so trace_id appears in log lines.
	// No exporter is set: the trace ID correlates the log lines, and no span
	// is written.
	if appConfig.Debug && !appConfig.Telemetry.Tracing.Enabled {
		appConfig.Telemetry.Tracing.Enabled = true
	}

	return parseTimeouts()
}

// logLevel is the level that the process logs at: debug with --debug, else
// info. The agent changes it when the controller's config of the agent
// sets a log level.
var logLevel = new(slog.LevelVar)

func initLogger() {
	logLevel.Set(slog.LevelInfo)
	if viper.GetBool("debug") {
		logLevel.Set(slog.LevelDebug)
	}

	handler := tracing.NewTraceHandler(cli.LogHandler(
		os.Stderr, logLevel, jsonOutput, term.IsTerminal(int(os.Stdout.Fd()))))
	logger = slog.New(handler)
	cli.SetJSONOutput(jsonOutput)
}

// displayVersion is the version help reports: the release version, or "dev"
// for a build without one.
func displayVersion() string {
	if version == "" {
		return "dev"
	}

	return version
}
