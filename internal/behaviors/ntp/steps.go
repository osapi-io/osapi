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
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	"github.com/osapi-io/osapi/internal/pattern"
)

// chronyConf is the config of chrony that osapi adds the confdir line to.
// The stock config of the RHEL family is there, and reads no directory
// under /etc.
const chronyConf = "/etc/chrony.conf"

// confdirLines are the lines that osapi adds to chronyConf, so chrony reads
// the file of the servers in confDir.
const confdirLines = "# osapi: read the servers of osapi in " + confDir + ".\n" +
	"confdir " + confDir + "\n"

// StepResult is the output of the confdir step.
type StepResult struct {
	// Changed is true when the step added the line or made confDir.
	Changed bool `json:"changed"`
}

// confdirStep is the privileged step confdir. It takes no input: the file
// and the line are constants, so root does not check a path that the agent
// sends.
func confdirStep() *behavior.PrivilegedStep {
	return behavior.Privileged("confdir", ConfdirStep).
		Describe("Add the line confdir "+confDir+" to "+chronyConf+
			", and make "+confDir+", so chrony reads the servers of osapi").
		Writes(chronyConf, confDir).
		// CAP_CHOWN keeps an owner of the config that is not root.
		// CAP_DAC_OVERRIDE writes a config that root does not own.
		Needs("CAP_CHOWN", "CAP_DAC_OVERRIDE")
}

// ConfdirStep makes confDir when the host does not have it, and adds
// confdirLines to the end of chronyConf when chronyConf is there and no
// confdir line of it names confDir. It runs as root. The unit of a write
// opens only the directories that it writes, and a directory that is not
// there is not opened, so the agent cannot make confDir under /etc in the
// unit of the write of the servers. The step can, because it writes in /etc.
// It writes a new file and renames it
// over the config, so chrony never reads half a file, and the new file
// keeps the mode, the owner and the SELinux label of the config. osapi does
// not record the config: it owns only the file of the servers. Thus a
// delete leaves the line in the config.
func ConfdirStep(
	ctx context.Context,
	h host.Host,
	_ struct{},
) (StepResult, error) {
	made := false
	if _, err := h.FS.Stat(confDir); errors.Is(err, fs.ErrNotExist) {
		if err := h.FS.MkdirAll(confDir, 0o755); err != nil {
			return StepResult{}, fmt.Errorf("make %s: %w", confDir, err)
		}
		made = true
	}
	data, err := h.FS.ReadFile(chronyConf)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// The config is under /usr, which osapi does not change.
		return StepResult{Changed: made}, nil
	case err != nil:
		return StepResult{}, fmt.Errorf("read %s: %w", chronyConf, err)
	case readsConfDir(data):
		return StepResult{Changed: made}, nil
	}
	content := bytes.Clone(data)
	if len(content) > 0 && content[len(content)-1] != '\n' {
		content = append(content, '\n')
	}
	content = append(content, []byte(confdirLines)...)
	if err := atomicfile.Replace(ctx, h.FS, chronyConf, content); err != nil {
		return StepResult{}, fmt.Errorf("write %s: %w", chronyConf, err)
	}

	return StepResult{Changed: true}, nil
}

// readsConfDir reports whether the chrony config data has a confdir line
// that names confDir.
func readsConfDir(
	data []byte,
) bool {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && fields[0] == "confdir" && slices.Contains(fields[1:], confDir) {
			return true
		}
	}

	return false
}

// sourceLine is a line of the file of the servers, as content writes it.
var sourceLine = pattern.New(`\Aserver ` + serverName + ` iburst\n\z`)

// ErrNotSources is the error of a file of the servers with a line that is
// not a server line.
var ErrNotSources = errors.New("each line of the file of the servers is server <name> iburst")

// checkSources refuses a file of the servers with a line that content does
// not write. It runs as root, before the write step writes the file, so the
// file holds only server lines.
func checkSources(
	in managedfile.WriteInput,
) error {
	for line := range strings.Lines(string(in.Content)) {
		if !sourceLine.MatchString(line) {
			return fmt.Errorf("%s: %q: %w", in.Path, strings.TrimSuffix(line, "\n"), ErrNotSources)
		}
	}

	return nil
}
