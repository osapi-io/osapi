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

// Command gen writes the files built from behaviors, with behaviorgen: in
// the gen directory of each behavior with an API, its endpoint group and
// the test of its routes. Then internal/behaviors/all/gen, which imports
// every behavior's generated code. internal/behavior/gen/group writes the
// rest of each gen directory. It runs from the go:generate directive in
// internal/behaviors/all.
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/osapi-io/osapi/internal/behavior/gen/behaviorgen"
	_ "github.com/osapi-io/osapi/internal/behaviors/all"
	"github.com/osapi-io/osapi/internal/cli/command/gen/filegen"
	_ "github.com/osapi-io/osapi/internal/validation"
)

// genCmd is the generator's command. It is a cobra command with its flags
// bound through viper, the same way osapi's own commands are, so --root can
// also come from OSAPI_GEN_ROOT.
var genCmd = &cobra.Command{
	Use:           "gen",
	Short:         "Write every file generated from the registered behaviors",
	Args:          cobra.NoArgs,
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(_ *cobra.Command, _ []string) error {
		return run(viper.GetString("root"))
	},
}

func init() {
	genCmd.Flags().String("root", ".", "Repository root to write into")
	if err := viper.BindPFlag("root", genCmd.Flags().Lookup("root")); err != nil {
		fmt.Fprintln(os.Stderr, "behavior gen:", err)
		os.Exit(1)
	}

	viper.SetEnvPrefix("osapi_gen")
	viper.AutomaticEnv()
}

func main() {
	// A generated page shows each time in UTC, so it does not change
	// with the time zone of the machine that writes it.
	time.Local = time.UTC

	if err := genCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "behavior gen:", err)
		os.Exit(1)
	}
}

func run(
	root string,
) error {
	w := &filegen.Writer{Root: root}
	if err := behaviorgen.Behaviors(w, behaviorgen.Module); err != nil {
		return err
	}
	if err := behaviorgen.Registry(w); err != nil {
		return err
	}

	return w.Flush()
}
