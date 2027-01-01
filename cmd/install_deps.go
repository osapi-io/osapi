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
	"debug/buildinfo"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/internal/cli/commands/installcmd"
	"github.com/osapi-io/osapi/internal/cli/commands/join"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/privileged"
)

// joinWait is how long the install tries to make the join token of its
// agent: the controller makes the bucket of the tokens at its first start.
var joinWait = time.Minute

// joinTransport is how the agent of an install joins: over the NATS server.
const joinTransport = "nats"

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
		Join:      installJoin,
		UI:        installUI,
		Hostname:  os.Hostname,
		Audit:     installAudit,
		ReadFile:  appFs.ReadFile,
		FS:        appFs,
		BuildInfo: buildinfo.Read,
		Release:   verifyThisRelease,
	}
}

// verifyThisRelease is nil when data is the binary of the release of this
// osapi for this platform, whose attestation the release workflow of osapi
// signed: the check of osapi cluster apply. A development build has no
// release.
func verifyThisRelease(
	ctx context.Context,
	data []byte,
) error {
	version := releaseVersion()
	if version == "" {
		return errors.New("a development build is not a release")
	}
	name := "osapi_" + strings.TrimPrefix(version, "v") + "_" + runtime.GOOS + "_" + runtime.GOARCH

	return cluster.Verify(ctx, download, trustedRoot, version, name, data)
}

// installProvider is the provider of the install behavior on this host.
// No broker runs yet, so its host has no Root, and its Escalator runs each
// privileged step in this process, which runs as root. The state of each
// file that it writes goes in the local state, as no NATS runs yet.
func installProvider() (install.Provider, error) {
	h, err := privileged.LocalHost(logger, execTimeout())
	if err != nil {
		return nil, err
	}
	p, err := host.NewBuilder(h).Build(behavior.Lookup(install.Behavior.Name()))
	if errors.Is(err, behavior.ErrUnsupported) || (err == nil && p == nil) {
		return nil, fmt.Errorf("osapi install runs on Linux with systemd, not on %s: %w",
			h.Platform, behavior.ErrUnsupported)
	}
	if err != nil {
		return nil, err
	}

	return p.(install.Provider), nil
}

// installConfig is the config of the controller that the install wrote,
// and whether the host has it.
func installConfig() (config.Config, bool, error) {
	var c config.Config
	found, err := config.Read(viper.New(), install.ControllerConfig, &c)
	if err != nil {
		return c, false, fmt.Errorf("read %s: %w", install.ControllerConfig, err)
	}

	return config.TrustLocal(c), found, nil
}

// installJoin makes a join token of one use for the agent of this host,
// with the code of osapi controller join token create, and gives its join
// string. It tries again until the controller made the bucket of the
// tokens, for up to joinWait.
func installJoin(
	ctx context.Context,
) (string, error) {
	c, _, err := installConfig()
	if err != nil {
		return "", err
	}
	d := joinDeps()
	d.Config, d.Audit = c, nil
	d.Dial = joinDial(c)
	deadline := time.Now().Add(joinWait)
	for {
		out, err := join.Create(ctx, d, join.CreateInput{
			Expires: "10m", Uses: 1, Transport: joinTransport,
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

// installAudit writes e to the audit log of the controller that the install
// put on this host. A host with no config of the controller, such as the
// host of an agent, keeps no audit log: e is a line of the log.
func installAudit(
	ctx context.Context,
	e audit.Entry,
) error {
	c, found, err := installConfig()
	if err != nil {
		return err
	}

	return audit.Local{
		Logger: logger, Config: c, Controller: found, Timeout: localAuditTimeout,
	}.Write(ctx, e)
}

// installUI is where a person opens the UI of the controller of this host.
func installUI() string {
	c, _, err := installConfig()
	if err != nil {
		return ""
	}

	return uiURL(c, os.Hostname)
}

// uiURL is where a person opens the UI of the controller of c:
// controller.ui.url, or the hostname and the port of the API. A host whose
// name does not read has no URL to give.
func uiURL(
	c config.Config,
	hostname func() (string, error),
) string {
	if c.Controller.UI.URL != "" {
		return c.Controller.UI.URL
	}
	scheme := "http"
	if c.Controller.API.TLS.Enabled {
		scheme = "https"
	}
	name, err := hostname()
	if err != nil {
		return ""
	}

	return scheme + "://" + name + ":" + strconv.Itoa(c.Controller.API.Port)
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
	r, err := behavior.Call(
		ctx,
		behavior.Lookup(install.Behavior.Name()),
		install.Update,
		p,
		install.UpdateInput{
			Components: []install.Part{install.Agent}, Binary: bin, KeepConfig: true,
		},
	)

	return len(r.Restarted) > 0, err
}
