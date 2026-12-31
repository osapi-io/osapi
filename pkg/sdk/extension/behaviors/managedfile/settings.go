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

package managedfile

import (
	"context"
	"fmt"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/validation"
)

// Settings is the configuration of managedfile, under behaviors.managedfile:
// the limits of a file that is larger than MaxContent, which goes through a
// staged file and the copy step (ADR 0067 of specs). The root broker reads
// no config. Thus the agent gives free_disk to the copy step in its input,
// the broker names the staging directory to the step, and the unit of the
// step runs for agent.broker.runtime, which the install gives the broker.
type Settings struct {
	// Staging is the directory of the staged files, in the state of the
	// agent, which the unit of the agent lets it write.
	Staging string `mapstructure:"staging" doc:"The directory in /var/lib/osapi/agent where the agent puts a file that is larger than 48 KiB, for the copy step to copy as root. Mount a larger disk there to stage larger files. The install writes it into the unit of the root broker, which names it to the copy step, and the agent does not start when the broker names another directory." validate:"required,clean_path,startswith=/var/lib/osapi/agent/"`
	// MaxSize is the largest file that a write takes, in bytes.
	MaxSize int64 `mapstructure:"max_size" doc:"The largest file that the agent writes, in bytes." validate:"min=1"`
	// FreeDisk is the free disk, in bytes, that a staged file and a copy
	// must keep on their filesystem.
	FreeDisk int64 `mapstructure:"free_disk" doc:"The free disk, in bytes, that the agent keeps when it stages a file, and that the copy step keeps when it copies one: the agent gives it to the step." validate:"min=0"`
	// MaxStaged is the most staged files at one time.
	MaxStaged int `mapstructure:"max_staged" doc:"The most staged files at one time. A write that needs one more fails." validate:"min=1"`
	// StaleAfter is the age of a staged file that a write no longer uses.
	StaleAfter string `mapstructure:"stale_after" doc:"The age (Go duration) after which the agent removes a staged file: when it starts, and before it stages a file." validate:"required,positive_duration"`
}

// defaults are the settings of managedfile when nothing sets them.
var defaults = Settings{
	Staging:    "/var/lib/osapi/agent/staging",
	MaxSize:    1 << 30,
	FreeDisk:   256 << 20,
	MaxStaged:  4,
	StaleAfter: "1h",
}

// StagingKey is the key of the staging directory. The agent reads it from
// its config. The root broker reads it from its flag, which the install
// writes into the unit of the broker, and names it to the copy step with
// the same flag.
const StagingKey = "behaviors." + Name + ".staging"

// Staging is the staging directory of the settings.
func Staging() string {
	return settings().Staging
}

// SetStaging makes dir the staging directory of the settings, in a process
// that reads no config: the root broker, which reads dir from its flag,
// and the copy step, which gets it from the broker. It refuses a dir that
// the validate tag of Staging refuses, with an error that names StagingKey.
func SetStaging(
	ctx context.Context,
	dir string,
) error {
	cfg := settings()
	cfg.Staging = dir
	if err := validation.Check(ctx, cfg); err != nil {
		return fmt.Errorf("%s %q: %w", StagingKey, dir, err)
	}
	if b := internalbehavior.Lookup(Name); b != nil {
		b.SetSettings(cfg)
	}

	return nil
}

// settings are the settings of managedfile: the config of the agent, or
// the defaults in a process that reads no config, such as the root
// broker, and in a registry that does not have managedfile.
func settings() Settings {
	b := internalbehavior.Lookup(Name)
	if b == nil {
		return defaults
	}

	return internalbehavior.Settings[Settings](b)
}
