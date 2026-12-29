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
	"path/filepath"
	"strconv"
	"strings"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	clicommand "github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/signercmd"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/signer"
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

// controllerSignerAdoptCmd moves the keys that the controller kept in its
// own state to the key directory of the signer, and gives them to the user
// of the signer. The unit of the signer runs it as root before each start,
// so an upgrade of a host keeps its keys. It reads the config of the
// controller, whose audit log gets the entry of the move.
var controllerSignerAdoptCmd = &cobra.Command{
	Use:    "adopt",
	Short:  "Move the keys of the controller to the key directory of the signer",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		owner, err := lookupUID(initsys.SignerUser)
		if err != nil {
			return fmt.Errorf("the user of the signer: %w", err)
		}
		g, err := user.LookupGroup(install.Admin)
		if err != nil {
			return fmt.Errorf("the group of the admin: %w", err)
		}
		gid, err := strconv.Atoi(g.Gid)
		if err != nil {
			return fmt.Errorf("the group ID of %s: %w", install.Admin, err)
		}
		keyDir := appConfig.Controller.PKI.KeyDir
		moves := signer.Moves(filepath.Dir(keyDir), keyDir, appConfig.Signer.KeyDir)
		moved, err := signer.Adopt(cmd.Context(), osfs.New(), moves, int(owner), gid)
		if len(moved) > 0 {
			audit.RecordLocal(cmd.Context(), localAudit, "signer.adopt", "signer",
				"files="+strings.Join(moved, ","))
		}

		return err
	},
}

func init() {
	clicommand.AddCommands(signercmd.Group, controllerSignerAdoptCmd)
	// The signer reads its own config, which the host can leave out, and
	// adopt reads the config of the controller.
	optionalConfigCmds["osapi controller signer"] = true
}
