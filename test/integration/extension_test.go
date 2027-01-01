//go:build integration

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

package integration_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"golang.org/x/mod/module"
	"golang.org/x/mod/zip"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// extensionsRun is OSAPI_INTEGRATION_EXTENSIONS=1: the binary of the suite
// is a build of osapi xbuild with the sample, and ExtensionSuite calls each
// part of the sample.
var extensionsRun = os.Getenv("OSAPI_INTEGRATION_EXTENSIONS") == "1"

// The names of the sample on the host, in the config and in the calls.
const (
	// sampleFactFile is the file that the collector acme.fact reads:
	// osapi extension create names it /etc/<vendor>/<name>.conf.
	sampleFactFile = "/etc/acme/fact.conf"
	// sampleHelloFile is the file that the behavior acme.hello writes.
	sampleHelloFile = "/etc/acme/hello"
	// sampleOldStore is the file that the migration acme.move-store moves to
	// sampleStore, when the install of the suite runs it.
	sampleOldStore = "/var/lib/acme/old.db"
	sampleStore    = "/var/lib/acme/store/db"
	// sampleText is the line of the fact file and the greeting of acme.hello.
	sampleText  = "int"
	sampleSink  = "int-acme"
	sampleVault = "acme"
	sampleKey   = "int-acme"
)

// sampleModules are the modules of the sample: the module of
// internal/cli/commands/extensioncmd/testdata/acme, with a part of each kind
// but the collector, and the collector acme.fact that osapi extension create
// writes.
var sampleModules = []string{"example.com/acme", "example.com/acme/gohai-fact"}

// sample is the build of the sample, which buildSample makes.
var sample struct {
	// plain is the binary of go build, which runs osapi xbuild.
	plain string
	// version is the version of each module of the sample in the proxy.
	version string
	// env is the environment of osapi xbuild: the proxy of the sample first,
	// and no check of the sample in the checksum database.
	env []string
	// specs are the specs of the parts with routes, for the spec proxy.
	specs []string
}

// buildSample builds the binary of the suite with osapi xbuild and the
// sample, in place of the binary of go build. An admin approves a module
// only at a version with its go.sum hash, and a module of a directory has
// no hash. Thus each module of the sample is in a module proxy in the
// suite's directory, as the lab's just xbuild has it. The agent collects
// the fact of acme.fact when it starts, so the run writes its file first.
func buildSample() error {
	dir := filepath.Join(tempDir, "sample")
	acme, fact := filepath.Join(dir, "acme"), filepath.Join(dir, "fact")
	sample.plain = filepath.Join(tempDir, "osapi-go")
	// The module cache keeps a module at its version, so each run has a
	// version of its own, and a changed sample is not the old one.
	sample.version = fmt.Sprintf("v0.1.0-int.%d", time.Now().Unix())
	if err := os.Rename(binaryPath, sample.plain); err != nil {
		return err
	}
	testdata := filepath.Join(
		repoRoot(), "internal", "cli", "commands", "extensioncmd", "testdata", "acme",
	)
	if err := os.CopyFS(acme, os.DirFS(testdata)); err != nil {
		return fmt.Errorf("copy the module acme: %w", err)
	}
	// As extension-generate-check of the justfile: the module imports the gen
	// packages that osapi extension generate writes.
	for _, c := range []struct {
		dir  string
		args []string
	}{
		{acme, []string{"go", "mod", "edit", "-replace", "github.com/osapi-io/osapi=" + repoRoot()}},
		{acme, []string{"go", "mod", "tidy", "-e"}},
		{acme, []string{"go", "tool", "osapi", "extension", "generate"}},
		{acme, []string{"go", "mod", "tidy"}},
		{acme, []string{"go", "mod", "edit", "-dropreplace", "github.com/osapi-io/osapi"}},
		{dir, []string{
			sample.plain, "extension", "create", "--name", "acme.fact", "--kind", "collector",
			"--dir", fact,
		}},
	} {
		cmd := exec.Command(c.args[0], c.args[1:]...)
		cmd.Dir = c.dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %w: %s", strings.Join(c.args, " "), err, out)
		}
	}
	var err error
	sample.specs, err = filepath.Glob(filepath.Join(acme, "*", "gen", "api.yaml"))
	if err != nil {
		return err
	}
	proxy := filepath.Join(dir, "proxy")
	for i, src := range []string{acme, fact} {
		if err := proxyModule(proxy, sampleModules[i], src); err != nil {
			return fmt.Errorf("put %s in the proxy: %w", sampleModules[i], err)
		}
	}
	goproxy, err := exec.Command("go", "env", "GOPROXY").Output()
	if err != nil {
		return fmt.Errorf("go env GOPROXY: %w", err)
	}
	sample.env = []string{
		"GOPROXY=file://" + proxy + "," + strings.TrimSpace(string(goproxy)),
		"GONOSUMDB=example.com/acme",
	}
	cmd := exec.Command(sample.plain, sampleBuild(binaryPath)...)
	cmd.Env = append(os.Environ(), sample.env...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("osapi xbuild: %w", err)
	}
	for _, f := range []struct {
		path string
		mode os.FileMode
	}{
		// The agent, which runs as its own user, reads the fact file.
		{sampleFactFile, 0o644},
		// The install of the suite runs the migration, which moves it.
		{sampleOldStore, 0o600},
	} {
		if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(f.path, []byte(sampleText+"\n"), f.mode); err != nil {
			return err
		}
	}

	return nil
}

// sampleBuild is the osapi xbuild of the sample to out, with the osapi of
// this checkout.
func sampleBuild(
	out string,
) []string {
	args := []string{"xbuild"}
	for _, mod := range sampleModules {
		args = append(args, "--with", mod+"@"+sample.version)
	}

	return append(args, "--with", "github.com/osapi-io/osapi="+repoRoot(), "-o", out)
}

// proxyModule puts the module mod of the directory src in the module proxy
// at sample.version: its go.mod, its info and its zip.
func proxyModule(
	proxy string,
	mod string,
	src string,
) error {
	at := filepath.Join(proxy, mod, "@v", sample.version)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		return err
	}
	gomod, err := os.ReadFile(filepath.Join(src, "go.mod"))
	if err != nil {
		return err
	}
	info := fmt.Sprintf(`{"Version":%q}`, sample.version)
	for file, data := range map[string][]byte{at + ".mod": gomod, at + ".info": []byte(info)} {
		if err := os.WriteFile(file, data, 0o600); err != nil {
			return err
		}
	}
	f, err := os.Create(at + ".zip")
	if err != nil {
		return err
	}
	if err := zip.CreateFromDir(
		f,
		module.Version{Path: mod, Version: sample.version},
		src,
	); err != nil {
		// The error of the zip is the one to tell.
		_ = f.Close()

		return err
	}

	return f.Close()
}

// sampleConfig adds to cfg the sink of the type acme.relay and the vault of
// the type acme.store, each in the state of the controller, which its unit
// lets it write. The vault default stays the vault of NATS.
func sampleConfig(
	cfg map[string]any,
) {
	controller, _ := cfg["controller"].(map[string]any)
	controller["audit"] = mergeMap(controller["audit"], map[string]any{"sinks": []any{
		map[string]any{
			"name": sampleSink, "type": "acme.relay", "start": "all",
			"config": map[string]any{"path": sampleSinkFile()},
		},
	}})
	controller["secrets"] = mergeMap(controller["secrets"], map[string]any{"vaults": []any{
		map[string]any{"name": "default", "type": "nats"},
		map[string]any{
			"name": sampleVault, "type": "acme.store",
			"config": map[string]any{"dir": sampleVaultDir()},
		},
	}})
}

// sampleSinkFile is the file of the sink of the sample: in the state
// directory of the controller, the parent of its key directory.
func sampleSinkFile() string {
	return filepath.Join(filepath.Dir(keyDirOf(tempDir, "controller")), sampleSink+".jsonl")
}

// sampleVaultDir is the directory of the vault of the sample, beside the
// file of the sink.
func sampleVaultDir() string {
	return filepath.Join(filepath.Dir(keyDirOf(tempDir, "controller")), sampleVault)
}

// fileSHA is the SHA-256 of the file at path, in hex, or "" when it does not
// read.
func fileSHA(
	path string,
) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// ExtensionSuite approves the build of the sample, then calls each part of
// the sample in the binary of the run extensions, its writes too. TestKinds
// fails a kind of extension that no row calls, and the CI step Extensions
// fails a run where TestKinds did not pass.
type ExtensionSuite struct {
	suite.Suite
}

func TestExtensionSuite(t *testing.T) {
	suite.Run(t, new(ExtensionSuite))
}

func (s *ExtensionSuite) SetupSuite() {
	if !extensionsRun {
		s.T().Skip("builds the binary with the sample of each kind of extension: set " +
			"OSAPI_INTEGRATION_EXTENSIONS=1, as the run extensions of runs.txt does")
	}
	// acme.store keeps each key as a file in its directory, which the
	// controller writes as its own user.
	s.Require().NoError(os.MkdirAll(sampleVaultDir(), 0o700))
	if serviceServer() {
		u, err := lookupUser("osapi-controller")
		s.Require().NoError(err)
		s.Require().NoError(os.Chown(sampleVaultDir(), u.uid, u.gid))
	}
}

func (s *ExtensionSuite) TearDownSuite() {
	if extensionsRun {
		// The uninstall removes the state of the controller, and not the files
		// of the sample in /etc and /var/lib.
		s.NoError(os.RemoveAll(filepath.Dir(sampleFactFile)))
		s.NoError(os.RemoveAll(filepath.Dir(sampleOldStore)))
	}
}

// nodeResults is the answer of a method of a behavior on each host.
type nodeResults struct {
	Results []struct {
		Status  string `json:"status"`
		Error   string `json:"error"`
		Changed bool   `json:"changed"`
		Text    string `json:"text"`
	} `json:"results"`
}

func (s *ExtensionSuite) TestKinds() {
	signed := filepath.Join(tempDir, "sample", "osapi-signed")
	// requests is the ID of the approval request of each module.
	requests := map[string]string{}
	kinds := types.ExtensionKind("").Values()
	tests := []struct {
		name string
		// kind is the kind of the part that the row calls, or "" for the
		// build and its approval.
		kind types.ExtensionKind
		// xbuild runs the command with the environment of osapi xbuild, for a
		// build of the sample. The binary of the suite runs it: the config
		// has the sink and the vault of the sample, which only it knows.
		xbuild bool
		args   func() []string
		stdin  string
		// until runs the command again until it holds, or two minutes pass:
		// a reconciler, a sink and the facts of the agent run on their own
		// time.
		until        func(stdout string) bool
		validateFunc func(stdout, stderr string, code int)
	}{
		{
			name: "the binary has a part of each kind of extension",
			args: func() []string { return []string{"extension", "list", "--json"} },
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				var list struct {
					Items []types.Extension `json:"items"`
				}
				s.Require().NoError(parseJSON(stdout, &list))
				have := make([]types.ExtensionKind, 0, len(list.Items))
				for _, e := range list.Items {
					have = append(have, e.Kind)
				}
				slices.Sort(have)
				want := slices.Clone(kinds)
				slices.Sort(want)
				s.Equal(want, slices.Compact(have))
			},
		},
		{
			name:   "a sign of the build of the sample waits for an approval of each module",
			xbuild: true,
			args:   func() []string { return append(sampleBuild(signed), "--sign") },
			validateFunc: func(_, stderr string, code int) {
				s.NotZero(code)
				for _, mod := range sampleModules {
					s.Contains(stderr, mod+"@"+sample.version+" (request ")
				}
			},
		},
		{
			name: "the request of each module waits, with the parts of each kind",
			args: func() []string {
				return []string{
					"client",
					"extension",
					"approval",
					"list",
					"--state",
					"pending",
					"--json",
				}
			},
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				var list struct {
					Items []types.ExtensionApproval `json:"items"`
				}
				s.Require().NoError(parseJSON(stdout, &list))
				parts := map[types.ExtensionKind]bool{}
				for _, a := range list.Items {
					if slices.Contains(sampleModules, a.Module) &&
						a.ModuleVersion == sample.version {
						requests[a.Module] = a.ID
						for _, p := range a.Parts {
							parts[p.Kind] = true
						}
					}
				}
				s.Len(requests, len(sampleModules))
				for _, k := range kinds {
					if !s.True(parts[k]) {
						s.T().Logf("the requests of the sample have no part of the kind %s", k)
					}
				}
			},
		},
		{
			name: "an admin approves the request of the module acme",
			args: func() []string {
				return []string{
					"client",
					"extension",
					"approval",
					"approve",
					"--id",
					requests[sampleModules[0]],
				}
			},
			validateFunc: func(_, stderr string, code int) {
				s.T().Log(stderr)
				s.Zero(code)
			},
		},
		{
			name: "an admin approves the request of the module of the collector",
			args: func() []string {
				return []string{
					"client",
					"extension",
					"approval",
					"approve",
					"--id",
					requests[sampleModules[1]],
				}
			},
			validateFunc: func(_, stderr string, code int) {
				s.T().Log(stderr)
				s.Zero(code)
			},
		},
		{
			name:   "the controller signs a build of the approved modules",
			xbuild: true,
			args:   func() []string { return append(sampleBuild(signed), "--sign") },
			validateFunc: func(_, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				s.FileExists(signed + ".sig")
			},
		},
		{
			name: "the controller has the signature of the build",
			args: func() []string {
				return []string{
					"client",
					"build",
					"signature",
					"get",
					"--sha256",
					fileSHA(signed),
					"--json",
				}
			},
			validateFunc: func(_, stderr string, code int) {
				s.T().Log(stderr)
				s.Zero(code)
			},
		},
		{
			name:  "the agent has the fact of the collector acme.fact, from the file that it reads",
			kind:  types.ExtensionCollector,
			args:  func() []string { return []string{"client", "agent", "list", "--json"} },
			until: func(stdout string) bool { return strings.Contains(stdout, `"acme.fact"`) },
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				var list struct {
					Items []struct {
						Facts map[string]any `json:"facts"`
					} `json:"items"`
				}
				s.Require().NoError(parseJSON(stdout, &list))
				var facts []string
				for _, a := range list.Items {
					if f, ok := a.Facts["acme.fact"]; ok {
						b, err := json.Marshal(f)
						s.Require().NoError(err)
						facts = append(facts, string(b))
					}
				}
				s.Require().NotEmpty(facts)
				s.Contains(facts[0], `"`+sampleText+`"`)
			},
		},
		{
			name:  "the install ran the migration acme.move-store, which moved the store of the sample",
			kind:  types.ExtensionMigration,
			args:  func() []string { return []string{"client", "agent", "list", "--json"} },
			until: func(stdout string) bool { return strings.Contains(stdout, `"acme.move-store"`) },
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				var list struct {
					Items []struct {
						Migrations []struct {
							Name   string `json:"name"`
							Module string `json:"module"`
							Result string `json:"result"`
						} `json:"migrations"`
					} `json:"items"`
				}
				s.Require().NoError(parseJSON(stdout, &list))
				var results []string
				for _, a := range list.Items {
					for _, m := range a.Migrations {
						if m.Name == "acme.move-store" {
							s.Equal(sampleModules[0], m.Module)
							results = append(results, m.Result)
						}
					}
				}
				s.Equal([]string{"ok"}, slices.Compact(results))
				s.NoFileExists(sampleOldStore)
				data, err := os.ReadFile(sampleStore)
				s.Require().NoError(err)
				s.Equal(sampleText+"\n", string(data))
			},
		},
		{
			name: "acme.hello get reads a host with no greeting",
			kind: types.ExtensionBehavior,
			args: func() []string {
				return []string{"client", "node", "acme.hello", "get", "--target", target, "--json"}
			},
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				var r nodeResults
				s.Require().NoError(parseJSON(stdout, &r))
				s.Require().NotEmpty(r.Results)
				s.T().Log(r.Results[0].Error)
				s.Equal("ok", r.Results[0].Status)
				s.Empty(r.Results[0].Text)
			},
		},
		{
			name: "acme.hello update writes the greeting of the host through managedfile",
			kind: types.ExtensionBehavior,
			args: func() []string {
				return []string{
					"client", "node", "acme.hello", "update", "--target", target,
					"--text", sampleText, "--json",
				}
			},
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				var r nodeResults
				s.Require().NoError(parseJSON(stdout, &r))
				s.Require().NotEmpty(r.Results)
				s.T().Log(r.Results[0].Error)
				s.Equal("ok", r.Results[0].Status)
				s.True(r.Results[0].Changed)
				data, err := os.ReadFile(sampleHelloFile)
				s.Require().NoError(err)
				s.Equal(sampleText, string(data))
			},
		},
		{
			name: "acme.hello get reads the greeting that update wrote",
			kind: types.ExtensionBehavior,
			args: func() []string {
				return []string{"client", "node", "acme.hello", "get", "--target", target, "--json"}
			},
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				var r nodeResults
				s.Require().NoError(parseJSON(stdout, &r))
				s.Require().NotEmpty(r.Results)
				s.Equal(sampleText, r.Results[0].Text)
			},
		},
		{
			name: "acme.greet list answers through the API of the controller",
			kind: types.ExtensionEndpoint,
			args: func() []string { return []string{"client", "acme.greet", "list", "--json"} },
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				var list struct {
					Items []string `json:"items"`
				}
				s.Require().NoError(parseJSON(stdout, &list))
				s.Equal([]string{"hello"}, list.Items)
			},
		},
		{
			name: "the reconciler acme.tick runs on the controller, and is healthy",
			kind: types.ExtensionReconciler,
			args: func() []string {
				return []string{"client", "reconciler", "get", "--name", "acme.tick", "--json"}
			},
			until: func(stdout string) bool {
				status, err := statusOf(stdout)

				return err == nil && status == "healthy"
			},
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				status, err := statusOf(stdout)
				s.Require().NoError(err)
				s.Equal("healthy", status)
			},
		},
		{
			name: "the sink of the type acme.relay writes the audit log to its file",
			kind: types.ExtensionSink,
			args: func() []string { return []string{"client", "audit", "sink", "list", "--json"} },
			until: func(stdout string) bool {
				sink, err := sampleSinkOf(stdout)

				return err == nil && sink.DeliveredAt != ""
			},
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				sink, err := sampleSinkOf(stdout)
				s.Require().NoError(err)
				s.Equal("acme.relay", sink.Type)
				s.NotEmpty(sink.DeliveredAt)
				data, err := os.ReadFile(sampleSinkFile())
				s.Require().NoError(err)
				first, _, _ := strings.Cut(string(data), "\n")
				s.True(json.Valid([]byte(first)))
			},
		},
		{
			name:  "a key that secret create puts in the vault of the type acme.store is a file of its directory",
			kind:  types.ExtensionVault,
			args:  func() []string { return secretArgs("create", "--value", "-") },
			stdin: "int-value-1",
			validateFunc: func(_, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				s.FileExists(filepath.Join(sampleVaultDir(), sampleKey))
			},
		},
		{
			name:  "secret update writes a new version of the key",
			kind:  types.ExtensionVault,
			args:  func() []string { return secretArgs("update", "--value", "-") },
			stdin: "int-value-2",
			validateFunc: func(_, stderr string, code int) {
				s.T().Log(stderr)
				s.Zero(code)
			},
		},
		{
			name: "secret get reads the version of the key from the vault",
			kind: types.ExtensionVault,
			args: func() []string { return secretArgs("get", "--json") },
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				var meta struct {
					Version int `json:"version"`
				}
				s.Require().NoError(parseJSON(stdout, &meta))
				s.Equal(2, meta.Version)
			},
		},
		{
			name: "secret reveal reads the value that update wrote",
			kind: types.ExtensionVault,
			args: func() []string { return secretArgs("reveal", "--json") },
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				var v struct {
					Value string `json:"value"`
				}
				s.Require().NoError(parseJSON(stdout, &v))
				s.Equal("int-value-2", v.Value)
			},
		},
		{
			name: "secret list lists the key of the vault",
			kind: types.ExtensionVault,
			args: func() []string {
				return []string{"client", "secret", "list", "--vault", sampleVault, "--json"}
			},
			validateFunc: func(stdout, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				s.Contains(stdout, `"`+sampleKey+`"`)
			},
		},
		{
			name: "secret delete removes the file of the key",
			kind: types.ExtensionVault,
			args: func() []string { return secretArgs("delete") },
			validateFunc: func(_, stderr string, code int) {
				s.T().Log(stderr)
				s.Require().Zero(code)
				s.NoFileExists(filepath.Join(sampleVaultDir(), sampleKey))
			},
		},
	}

	called := map[types.ExtensionKind]bool{}
	for _, tt := range tests {
		called[tt.kind] = true
	}
	for _, k := range kinds {
		if !s.True(called[k]) {
			s.T().Logf("no row calls the part of the kind %s of the sample", k)
		}
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			var stdout, stderr string
			var code int
			waitFor(2*time.Minute, func() bool {
				var env []string
				if tt.xbuild {
					env = sample.env
				}
				stdout, stderr, code = runCLIEnv(tt.stdin, env, tt.args()...)

				return tt.until == nil || code == 0 && tt.until(stdout)
			})
			tt.validateFunc(stdout, stderr, code)
		})
	}
}

// secretArgs is client secret <verb> for the key of the sample in its vault,
// with more.
func secretArgs(
	verb string,
	more ...string,
) []string {
	return append([]string{
		"client", "secret", verb, "--vault", sampleVault, "--key", sampleKey,
	}, more...)
}

// statusOf is the status of the reconciler of client reconciler get --json,
// or the error of an answer that does not parse.
func statusOf(
	stdout string,
) (string, error) {
	var r struct {
		Status string `json:"status"`
	}
	err := parseJSON(stdout, &r)

	return r.Status, err
}

// sinkItem is the row of a sink of client audit sink list --json.
type sinkItem struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	DeliveredAt string `json:"delivered_at"`
}

// sampleSinkOf is the row of the sink of the sample in the list of stdout,
// or an empty row, or the error of an answer that does not parse.
func sampleSinkOf(
	stdout string,
) (sinkItem, error) {
	var list struct {
		Items []sinkItem `json:"items"`
	}
	if err := parseJSON(stdout, &list); err != nil {
		return sinkItem{}, err
	}
	for _, it := range list.Items {
		if it.Name == sampleSink {
			return it, nil
		}
	}

	return sinkItem{}, nil
}
