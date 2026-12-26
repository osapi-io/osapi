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
	"github.com/spf13/cobra"
)

// cliCmd is the parent of the commands about the CLI itself. Its command
// and docs groups are definitions of the command DSL.
var dslCmd = &cobra.Command{
	Use: "dsl",
	// Its help is its purpose in command.RootGroups, which DescribeRoot gives it.
	Long: "These commands read the definitions in the binary. Thus they need no config\n" +
		"file and no controller, and what they print agrees with the build that you run.\n" +
		"osapi dsl behavior verify is the exception: it runs the examples of a behavior\n" +
		"through the controller that the config names.",
}

func init() {
	rootCmd.AddCommand(dslCmd)
	skipConfigCmds["osapi dsl"] = true
}
