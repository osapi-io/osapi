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

package behaviortest_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/secret"
)

// conf writes one key's line to its own file under /etc/conf.d and reloads
// it. safe says whether it checks its input first.
type conf struct {
	h    host.Host
	safe bool
}

type confIn struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type taggedIn struct {
	Key   string `json:"key"   validate:"alphanum"`
	Value string `json:"value" validate:"alphanum"`
}

// listIn is a list and a map, whose strings conf sets: each key of Keys
// with the value b, and each entry of Vars. note is not exported, so no
// probe goes in it.
type listIn struct {
	Keys []string                `json:"keys"`
	Vars map[string]secret.Value `json:"vars"`
	note string
}

// execIn names a program and its one argument, as command exec does.
type execIn struct {
	Program string `json:"program"`
	Arg     string `json:"arg"`
}

// reloadIn is a key that reload gets, and a note that no command gets.
type reloadIn struct {
	Key  string `json:"key"`
	Note string `json:"note"`
}

type confOut struct {
	Changed bool `json:"changed"`
}

var confKey = regexp.MustCompile(`^[a-z]+$`)

func (c conf) set(
	ctx context.Context,
	key string,
	value string,
) (confOut, error) {
	if c.safe && (!confKey.MatchString(key) || strings.ContainsAny(value, "\r\n")) {
		return confOut{}, errors.New("refused")
	}
	path := "/etc/conf.d/" + key + ".conf"
	//nolint:errcheck // a provider of the tests: the probe reads what it wrote, not its errors
	_ = c.h.FS.MkdirAll("/etc/conf.d", 0o755)
	//nolint:errcheck // a provider of the tests: the probe reads what it wrote, not its errors
	_ = atomicfile.Write(ctx, c.h.FS, path, []byte(key+" = "+value+"\n"), 0o644)
	if c.safe {
		//nolint:errcheck // a provider of the tests: the probe reads what it ran, not its errors
		_, _ = c.h.Exec.RunPrivilegedCmd(ctx, "reload", []string{"--", key})

		return confOut{Changed: true}, nil
	}
	//nolint:errcheck // a provider of the tests: the probe reads what it ran, not its errors
	_, _ = c.h.Exec.RunPrivilegedCmd(ctx, "reload", []string{key})
	//nolint:errcheck // a provider of the tests: the probe reads what it ran, not its errors
	_, _ = c.h.Exec.RunPrivilegedCmd(ctx, "sh", []string{"-c", "echo " + value})

	return confOut{Changed: true}, nil
}

func setConf(
	ctx context.Context,
	c conf,
	in confIn,
) (confOut, error) {
	return c.set(ctx, in.Key, in.Value)
}

func setTagged(
	ctx context.Context,
	c conf,
	in taggedIn,
) (confOut, error) {
	return c.set(ctx, in.Key, in.Value)
}

func setList(
	ctx context.Context,
	c conf,
	in listIn,
) (confOut, error) {
	for _, k := range in.Keys {
		//nolint:errcheck // the probe reads what each set wrote, not its errors
		_, _ = c.set(ctx, k, "b")
	}
	for k, v := range in.Vars {
		//nolint:errcheck // the probe reads what each set wrote, not its errors
		_, _ = c.set(ctx, k, v.Reveal())
	}

	return confOut{Changed: true}, nil
}

func runProgram(
	ctx context.Context,
	c conf,
	in execIn,
) (confOut, error) {
	_, err := c.h.Exec.RunCmd(ctx, in.Program, []string{in.Arg})

	return confOut{Changed: true}, err
}

func reloadKey(
	ctx context.Context,
	c conf,
	in reloadIn,
) (confOut, error) {
	_, err := c.h.Exec.RunPrivilegedCmd(ctx, "reload", []string{in.Key})

	return confOut{Changed: true}, err
}

func setBare(
	ctx context.Context,
	c conf,
	key string,
) (confOut, error) {
	return c.set(ctx, key, "x")
}

func confBehavior(
	safe bool,
	opts ...behavior.Option,
) *behavior.Behavior {
	effects := []behavior.HostOption{
		behavior.Wrote("/etc/conf.d/a.conf", "a = b\n"),
		behavior.Ran("reload", "a"),
		behavior.Ran("sh", "-c", "echo b"),
	}
	if safe {
		effects = []behavior.HostOption{
			behavior.Wrote("/etc/conf.d/a.conf", "a = b\n"),
			behavior.Ran("reload", "--", "a"),
		}
	}
	opts = append(
		opts,
		behavior.Platform(
			"debian",
			func(h host.Host) (conf, error) { return conf{h: h, safe: safe}, nil },
		),
		behavior.Write("set", setConf).Describe("Set it").
			Example("A key", confIn{Key: "a", Value: "b"}, confOut{Changed: true}, effects...),
	)

	return behavior.Define(
		"conf",
		"Config lines",
		append([]behavior.Option{behavior.Node}, opts...)...)
}

// probed is the problems Check reports from the probes alone.
func probed(
	b *behavior.Behavior,
) []string {
	var out []string
	for _, p := range behaviortest.Problems(b) {
		if strings.Contains(p, ": with ") && strings.Contains(p, " in ") {
			out = append(out, p)
		}
	}

	return out
}

type ProbePublicTestSuite struct {
	suite.Suite
}

func (s *ProbePublicTestSuite) TestProbes() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want []string
	}{
		{
			name: "when the provider trusts its input, each probe that gets through is reported",
			b:    confBehavior(false),
			want: []string{
				`with path traversal in Key, "../../../../osapi-probe": it wrote /osapi-probe.conf, outside the directories the example writes`,
				`with a new line in Key, "a\nosapi_probe = 1": its line reached`,
				`with an option in Key, "--osapi-probe": it reached a command as an option: reload --osapi-probe`,
				`with path traversal in Value, "../../../../osapi-probe": it reached a shell script`,
				`with a new line in Value, "b\nosapi_probe = 1": its line reached /etc/conf.d/a.conf`,
				`with an option in Value, "--osapi-probe": it reached a shell script`,
			},
		},
		{
			name: "when the provider trusts a list and a map, each probe that gets through is reported",
			b: behavior.Define(
				"list",
				"List",
				behavior.Node,
				behavior.Platform(
					"debian",
					func(h host.Host) (conf, error) { return conf{h: h}, nil },
				),
				behavior.Write("set", setList).Describe("Set them").
					Example("A key and a var",
						listIn{
							Keys: []string{"a"},
							Vars: map[string]secret.Value{"c": "d"},
							note: "x",
						},
						confOut{Changed: true},
						behavior.Wrote("/etc/conf.d/a.conf", "a = b\n"),
						behavior.Wrote("/etc/conf.d/c.conf", "c = d\n")),
			),
			want: []string{
				`with path traversal in Keys[0], "../../../../osapi-probe": it wrote /osapi-probe.conf, outside the directories the example writes`,
				`with a new line in Keys[0], "a\nosapi_probe = 1": its line reached`,
				`with an option in Keys[0], "--osapi-probe": it reached a command as an option: reload --osapi-probe`,
				`with path traversal in Vars[c], "../../../../osapi-probe": it reached a shell script`,
				`with path traversal in the key of Vars[c], "../../../../osapi-probe": it wrote /osapi-probe.conf, outside the directories the example writes`,
				`with a new line in Vars[c], "d\nosapi_probe = 1": its line reached /etc/conf.d/c.conf`,
				`with a new line in the key of Vars[c], "c\nosapi_probe = 1": its line reached`,
				`with an option in Vars[c], "--osapi-probe": it reached a shell script`,
				`with an option in the key of Vars[c], "--osapi-probe": it reached a command as an option: reload --osapi-probe`,
			},
		},
		{
			name: "when the input names the program, an option in its line is the caller's",
			b: behavior.Define(
				"run",
				"Run",
				behavior.Node,
				behavior.Platform(
					"debian",
					func(h host.Host) (conf, error) { return conf{h: h}, nil },
				),
				behavior.Write("run", runProgram).Describe("Run it").
					Example("A word", execIn{Program: "echo", Arg: "hi"}, confOut{Changed: true},
						behavior.Ran("echo", "hi")),
			),
		},
		{
			name: "when a string of the input is the program but does not name it, its options are reported",
			b: behavior.Define(
				"reload",
				"Reload",
				behavior.Node,
				behavior.Platform(
					"debian",
					func(h host.Host) (conf, error) { return conf{h: h}, nil },
				),
				behavior.Write("reload", reloadKey).Describe("Reload it").
					Example("A key", reloadIn{Key: "a", Note: "reload"}, confOut{Changed: true},
						behavior.Ran("reload", "a")),
			),
			want: []string{
				`with an option in Key, "--osapi-probe": it reached a command as an option: reload --osapi-probe`,
			},
		},
		{
			name: "when the provider refuses what it cannot use, nothing is reported",
			b:    confBehavior(true),
		},
		{
			name: "when the validate tags refuse every probe, nothing is reported",
			b: behavior.Define(
				"tagged",
				"Tagged",
				behavior.Node,
				behavior.Platform(
					"debian",
					func(h host.Host) (conf, error) { return conf{h: h}, nil },
				),
				behavior.Write("set", setTagged).Describe("Set it").
					Example("A key", taggedIn{Key: "a", Value: "b"}, confOut{Changed: true},
						behavior.Wrote("/etc/conf.d/a.conf", "a = b\n")),
			),
		},
		{
			name: "when the behavior is internal, its input is not probed",
			b:    confBehavior(false, behavior.Internal),
		},
		{
			name: "when the input is not a struct, there is nothing to probe",
			b: behavior.Define(
				"bare",
				"Bare",
				behavior.Node,
				behavior.Platform(
					"debian",
					func(h host.Host) (conf, error) { return conf{h: h}, nil },
				),
				behavior.Write("set", setBare).Describe("Set it").
					Example("A key", "a", confOut{Changed: true},
						behavior.Wrote("/etc/conf.d/a.conf", "a = x\n")),
			),
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := probed(tc.b)

			s.Require().Len(got, len(tc.want))
			for i, want := range tc.want {
				s.Contains(got[i], want)
			}
		})
	}
}

func TestProbePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ProbePublicTestSuite))
}
