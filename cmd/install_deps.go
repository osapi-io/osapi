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
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/osapi-io/gohai/pkg/gohai/family"
	"github.com/spf13/viper"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/cli/commands/installcmd"
	"github.com/osapi-io/osapi/internal/cli/commands/join"
	"github.com/osapi-io/osapi/internal/config"
	osapiexec "github.com/osapi-io/osapi/internal/exec"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/provider/localstate"
)

// installState is the bucket of the local state of the files that the
// install writes, in localstate.DefaultDir.
const installState = "file-state"

// joinWait is how long the install tries to make the join token of its
// agent: the controller makes the bucket of the tokens at its first start.
var joinWait = time.Minute

// installDeps are the Deps of osapi install and osapi uninstall: the
// install behavior runs in this process, with no broker, as root.
func installDeps() installcmd.Deps {
	return installcmd.Deps{
		EUID:     os.Geteuid,
		Binary:   os.Executable,
		Provider: installProvider,
		Exists: func(path string) bool {
			_, err := appFs.Stat(path)

			return err == nil
		},
		Join: installJoin,
		UI:   installUI,
	}
}

// installProvider is the provider of the install behavior on this host.
// No broker runs yet, so its host has no Root, and its Escalator runs each
// privileged step in this process, which runs as root. The state of each
// file that it writes goes in the local state, as no NATS runs yet.
func installProvider() (install.Provider, error) {
	h := installHost()
	p, err := host.NewBuilder(h).Build(install.Behavior)
	if errors.Is(err, behavior.ErrUnsupported) || (err == nil && p == nil) {
		return nil, fmt.Errorf("osapi install runs on Linux with systemd, not on %s: %w",
			h.Platform, behavior.ErrUnsupported)
	}
	if err != nil {
		return nil, err
	}

	return p.(install.Provider), nil
}

// installHost is the host of the install: this host, with the Escalator
// that runs each privileged step in this process.
func installHost() host.Host {
	fs := osfs.NewWithNoIdm()
	h := host.Host{
		Platform:        behavior.PlatformName(family.Detect()),
		Hostname:        func() string { name, _ := os.Hostname(); return name },
		Logger:          logger,
		FS:              fs,
		Exec:            osapiexec.New(logger),
		FileState:       localstate.New(fs, localstate.DefaultDir),
		FileStateBucket: installState,
		Now:             time.Now,
	}
	h.Escalator = privileged.Local{Host: h}

	return h
}

// installConfig is the config of the controller that the install wrote.
func installConfig() (config.Config, error) {
	var c config.Config
	if _, err := config.Read(viper.New(), install.ControllerConfig, &c); err != nil {
		return c, fmt.Errorf("read %s: %w", install.ControllerConfig, err)
	}

	return config.TrustLocal(c), nil
}

// installJoin makes a join token of one use for the agent of this host,
// with the code of osapi controller join token create, and gives its join
// string. It tries again until the controller made the bucket of the
// tokens, for up to joinWait.
func installJoin(
	ctx context.Context,
) (string, error) {
	c, err := installConfig()
	if err != nil {
		return "", err
	}
	d := joinDeps()
	d.Config, d.Audit = c, nil
	d.Dial = joinDial(c)
	deadline := time.Now().Add(joinWait)
	for {
		out, err := join.Create(ctx, d, join.CreateInput{
			Expires: "10m", Uses: 1, Transport: "nats",
		})
		if err == nil {
			return out.Join, nil
		}
		if time.Now().After(deadline) {
			return "", err
		}
		logger.Debug("the join token is not made yet", slog.String("error", err.Error()))
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// installUI is where a person opens the UI of the controller of this host:
// controller.ui.url, or the hostname and the port of the API.
func installUI() string {
	c, err := installConfig()
	if err != nil {
		return ""
	}
	if c.Controller.UI.URL != "" {
		return c.Controller.UI.URL
	}
	scheme := "http"
	if c.Controller.API.TLS.Enabled {
		scheme = "https"
	}
	hostname, _ := os.Hostname()

	return scheme + "://" + hostname + ":" + strconv.Itoa(c.Controller.API.Port)
}

// applyGroups runs the install of the agent again, so that the unit of the
// broker has the groups of the enabled list, and reports whether the agent
// restarted. A host with no agent installed has nothing to change.
func applyGroups(
	ctx context.Context,
) (bool, error) {
	if _, err := appFs.Stat(install.AgentUnit); err != nil {
		return false, nil
	}
	p, err := installProvider()
	if err != nil {
		return false, err
	}
	bin, err := os.Executable()
	if err != nil {
		return false, fmt.Errorf("find this binary: %w", err)
	}
	r, err := behavior.Call(ctx, install.Behavior, install.Update, p, install.UpdateInput{
		Components: []install.Component{install.Agent}, Binary: bin,
	})

	return len(r.Restarted) > 0, err
}
