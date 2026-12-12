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

package ntp

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strconv"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	"github.com/osapi-io/osapi/internal/pattern"
)

// The files that osapi writes the servers to. On the Debian family,
// chrony reads each file of debSourcesDir, and chronyc reload sources
// makes it read them again. On SUSE and the RHEL family, no stock config
// reads a directory of sources: osapi writes a file to confDir, which
// chrony reads only at its start, so a change restarts chronyd.
const (
	debSourcesDir  = "/etc/chrony/sources.d"
	debSourcesFile = debSourcesDir + "/osapi-ntp.sources"
	confDir        = "/etc/chrony.d"
	confFile       = confDir + "/osapi-ntp.conf"
)

// chronyConfs are the configs of chrony on SUSE and the RHEL family, in
// the order that chronyd reads them: openSUSE keeps its stock config in
// /usr/etc, and chronyd reads it when /etc/chrony.conf is not there.
var chronyConfs = []string{"/etc/chrony.conf", "/usr/etc/chrony.conf"}

// linux reads chrony's state with chronyc and writes the servers through
// managedfile, to the file of the host's family.
type linux struct {
	logger *slog.Logger
	exec   host.Exec
	files  managedfile.Provider
	fs     avfs.VFS
	// file is the file that osapi writes the servers to.
	file string
	// apply is the commands, in order, that make chrony use the file.
	apply [][]string
	// check is true when a write must first make chrony read confDir.
	check bool
	// h is the host, whose root broker adds the confdir line.
	h host.Host
}

// Get reads chronyc tracking and chronyc sources.
func (d *linux) Get(
	ctx context.Context,
) (Status, error) {
	tracking, err := d.exec.RunCmd(ctx, "chronyc", []string{"tracking"})
	if err != nil {
		return Status{}, fmt.Errorf("ntp get: chronyc tracking: %w", err)
	}
	status := parseTracking(tracking)

	sources, err := d.exec.RunCmd(ctx, "chronyc", []string{"-c", "sources"})
	if err != nil {
		return Status{}, fmt.Errorf("ntp get: chronyc sources: %w", err)
	}
	status.Servers = parseSources(sources)

	return status, nil
}

// Create writes the servers, and reloads chrony's sources when the file
// changed.
func (d *linux) Create(
	ctx context.Context,
	servers []string,
) (bool, error) {
	return d.write(ctx, "create", servers)
}

// Update writes the servers when osapi manages them already.
func (d *linux) Update(
	ctx context.Context,
	servers []string,
) (bool, error) {
	st, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Status, d.files,
		managedfile.GetInput{Path: d.file})
	switch {
	case err != nil:
		return false, fmt.Errorf("ntp update: %w", err)
	case !st.Deployed:
		return false, fmt.Errorf("ntp update: osapi manages no servers: %w", behavior.ErrNotFound)
	}

	return d.write(ctx, "update", servers)
}

// Delete removes the file, and reloads chrony's sources when it was there.
func (d *linux) Delete(
	ctx context.Context,
) (bool, error) {
	result, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Delete, d.files,
		managedfile.DeleteInput{Path: d.file})
	if err != nil {
		return false, fmt.Errorf("ntp delete: %w", err)
	}
	if result.Changed {
		d.reload(ctx)
	}

	return result.Changed, nil
}

// write makes the file hold the servers.
func (d *linux) write(
	ctx context.Context,
	op string,
	servers []string,
) (bool, error) {
	edited := false
	if d.check {
		var err error
		if edited, err = d.confdir(ctx); err != nil {
			return false, fmt.Errorf("ntp %s: %w", op, err)
		}
	}
	result, err := behavior.Call(ctx, managedfile.Behavior, managedfile.Update, d.files,
		managedfile.UpdateInput{Path: d.file, Content: content(servers)})
	if err != nil {
		return false, fmt.Errorf("ntp %s: %w", op, err)
	}
	changed := result.Changed || edited
	if changed {
		d.reload(ctx)
	}

	return changed, nil
}

// reload runs the commands that make chrony use the file. A failure is a
// warning: the file is written, and chrony reads it at its next start.
func (d *linux) reload(
	ctx context.Context,
) {
	for _, cmd := range d.apply {
		if _, err := d.exec.RunPrivilegedCmd(ctx, cmd[0], cmd[1:]); err != nil {
			d.logger.Warn("chrony reload failed",
				slog.String("command", strings.Join(cmd, " ")),
				slog.String("error", err.Error()))
		}
	}
}

// confdir makes chrony read confDir: it adds the confdir line to
// chronyConf, the config of the RHEL family, when the first config of
// chronyConfs that the host has does not read confDir, and it makes confDir
// when the host does not have it. It reports whether it changed either.
// The stock config of openSUSE, in /usr/etc, reads confDir already. osapi
// does not change a config under /usr, which a package update replaces.
func (d *linux) confdir(
	ctx context.Context,
) (bool, error) {
	for _, conf := range chronyConfs {
		data, err := d.fs.ReadFile(conf)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, fmt.Errorf("read %s: %w", conf, err)
		}
		reads := readsConfDir(data)
		switch {
		case reads && d.hasConfDir():
			return false, nil
		case !reads && conf != chronyConf:
			return false, fmt.Errorf(
				"%s does not read %s, and osapi does not change a config under /usr",
				conf,
				confDir,
			)
		}
		if d.h.Escalator == nil {
			out, err := ConfdirStep(ctx, d.h, struct{}{})

			return out.Changed, err
		}
		out, err := host.Escalate[StepResult](ctx, d.h, Behavior.Name, "confdir", struct{}{})

		return out.Changed, err
	}

	return false, fmt.Errorf("the host has no chrony config: %w", behavior.ErrNotInstalled)
}

// hasConfDir reports whether the host has confDir.
func (d *linux) hasConfDir() bool {
	_, err := d.fs.Stat(confDir)

	return err == nil
}

// content is the sources file for servers.
func content(
	servers []string,
) string {
	var b strings.Builder
	for _, s := range servers {
		b.WriteString("server " + s + " iburst\n")
	}

	return b.String()
}

// parseTracking extracts sync status fields from chronyc tracking output.
func parseTracking(
	output string,
) Status {
	status := Status{}

	for _, line := range strings.Split(output, "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])

		switch key {
		case "Leap status":
			status.Synchronized = value == "Normal"
		case "Stratum":
			if n, err := strconv.Atoi(value); err == nil {
				status.Stratum = n
			}
		case "System time":
			status.Offset = parseOffset(value)
		case "Reference ID":
			status.CurrentSource = parseReferenceID(value)
		}
	}

	return status
}

// parseOffset extracts a human-readable offset from the System time line.
// Input: "0.000003422 seconds fast of NTP time" → "+0.000003422s"
// Input: "0.000001834 seconds slow of NTP time" → "-0.000001834s"
func parseOffset(
	value string,
) string {
	fields := strings.Fields(value)
	if len(fields) < 3 {
		return ""
	}

	sign := "+"
	if fields[2] == "slow" {
		sign = "-"
	}

	return sign + fields[0] + "s"
}

// refIDRegexp matches the parenthesized hostname in a Reference ID line.
var refIDRegexp = pattern.New(`\(([^)]+)\)`)

// parseReferenceID extracts the hostname from parens in the Reference ID line.
// Input: "A29FC801 (time.cloudflare.com)" → "time.cloudflare.com"
func parseReferenceID(
	value string,
) string {
	m := refIDRegexp.FindStringSubmatch(value)
	if len(m) < 2 {
		return ""
	}

	return m[1]
}

// parseSources extracts server names from the CSV output of chronyc -c
// sources. -c is an option of chronyc, not of sources: chronyc sources -c
// prints the table, not CSV.
// Each line has comma-separated fields; the Name is at index 2.
func parseSources(
	output string,
) []string {
	var servers []string

	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}

		fields := strings.Split(line, ",")
		if len(fields) < 3 {
			continue
		}

		name := strings.TrimSpace(fields[2])
		if name != "" {
			servers = append(servers, name)
		}
	}

	return servers
}
