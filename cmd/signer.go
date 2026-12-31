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
	"fmt"
	"os/user"
	"strconv"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/spf13/viper"

	"github.com/osapi-io/osapi/internal/cli/commands/signercmd"
	"github.com/osapi-io/osapi/internal/initsys"
)

// signerDeps is what controller signer start uses.
func signerDeps() signercmd.Deps {
	return signercmd.Deps{
		Config:     appConfig,
		ConfigFile: viper.ConfigFileUsed(),
		Logger:     logger,
		FS:         osfs.NewWithNoIdm(),
		LookupUID:  lookupUID,
		Notify:     initsys.Notify,
	}
}

// lookupUID is the user ID of the user name.
func lookupUID(
	name string,
) (uint32, error) {
	u, err := user.Lookup(name)
	if err != nil {
		return 0, err
	}
	uid, err := strconv.ParseUint(u.Uid, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("the user ID of %s: %w", name, err)
	}

	return uint32(uid), nil
}

func init() {
	// The signer reads its own config, which the host can leave out.
	optionalConfigCmds["osapi controller signer"] = true
}
