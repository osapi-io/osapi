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
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/signer"
)

// ServiceUsersSuite checks, as root, that each component of the suite's own
// server runs as its own user under its real unit: osapi-nats,
// osapi-controller, osapi-signer and osapi.
type ServiceUsersSuite struct {
	suite.Suite
}

func TestServiceUsersSuite(t *testing.T) {
	suite.Run(t, new(ServiceUsersSuite))
}

func (s *ServiceUsersSuite) TestUnitUser() {
	if !serviceServer() {
		s.T().
			Skip("the components run under their real units only as root, against the suite's own server, with osapi's NATS")
	}
	tests := []struct {
		name string
		unit string
		want string
	}{
		{
			name: "when NATS runs, its process is osapi-nats",
			unit: "osapi-nats",
			want: serviceUnits["osapi-nats"],
		},
		{
			name: "when the controller runs, its process is osapi-controller",
			unit: "osapi-controller", want: serviceUnits["osapi-controller"],
		},
		{
			name: "when the signer runs, its process is osapi-signer",
			unit: "osapi-signer", want: serviceUnits["osapi-signer"],
		},
		{
			name: "when the agent runs, its process is osapi",
			unit: "osapi-agent",
			want: serviceUnits["osapi-agent"],
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			pid, err := exec.Command("systemctl", "show", "-p", "MainPID", "--value", tc.unit).
				Output()
			s.Require().NoError(err)
			s.Require().NotEqual("0", strings.TrimSpace(string(pid)))
			user, err := exec.Command("ps", "-o", "user=", "-p", strings.TrimSpace(string(pid))).
				Output()
			s.Require().NoError(err)
			s.Equal(tc.want, strings.TrimSpace(string(user)))
		})
	}
}

// TestSignerKeys: the signer holds the controller key, the build key and the
// vault key, which the controller cannot read, and answers no process but the
// controller (ADR 0044).
func (s *ServiceUsersSuite) TestSignerKeys() {
	if !serviceServer() {
		s.T().
			Skip("the signer runs under its real unit only as root, against the suite's own server, with osapi's NATS")
	}
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the controller started, its keys are in the key directory of the signer",
			validateFunc: func() {
				for _, f := range []string{"controller.skey", "build.skey", "vault-default.key"} {
					s.FileExists(filepath.Join(install.SignerDir, f))
				}
				s.NoFileExists(filepath.Join(install.ControllerKeyDir, "controller.skey"))
				s.NoFileExists(filepath.Join(install.ControllerKeyDir, "build.skey"))
				s.NoFileExists(filepath.Join(install.ControllerDir, "secrets.key"))
			},
		},
		{
			name: "when the user of the controller reads a key of the signer, it is refused",
			validateFunc: func() {
				out, err := exec.Command("sudo", "-u", "osapi-controller", "cat",
					filepath.Join(install.SignerDir, "controller.skey")).CombinedOutput()
				s.Error(err)
				s.Contains(string(out), "Permission denied")
			},
		},
		{
			name: "when a process that is not the controller asks the signer, it is refused",
			validateFunc: func() {
				c := &signer.Client{
					Socket:  "/run/osapi-signer/signer.sock",
					Timeout: 10 * time.Second,
				}

				_, err := c.Load(context.Background(), signer.ControllerKey, false)

				s.ErrorIs(err, signer.ErrRefused)
				s.ErrorContains(err, "is the user ID 0, not the controller")
			},
		},
		{
			name: "when the signer answered a request, its journal has the record",
			validateFunc: func() {
				// The signer logs into the namespace of osapi (ADR 0050).
				out, err := exec.Command("journalctl", "--namespace=+osapi", "-u", "osapi-signer",
					"--no-pager", "-o", "cat").CombinedOutput()
				s.Require().NoError(err)
				s.Contains(string(out), "signer request")
				s.Contains(string(out), "code=ok")
			},
		},
		{
			name: "when root rotates the key of the default vault, the signer still reads it",
			validateFunc: func() {
				_, stderr, code := runCLI("pki", "key", "rotate", "--name", "vault:default")
				s.Require().NoError(exitError(code, stderr))

				fi, err := os.Stat(filepath.Join(install.SignerDir, "vault-default.key"))
				s.Require().NoError(err)
				signerUser, err := lookupUser("osapi-signer")
				s.Require().NoError(err)
				s.Equal(signerUser.uid, int(fi.Sys().(*syscall.Stat_t).Uid))
				s.Equal(os.FileMode(0o640), fi.Mode().Perm())

				const key, value = "int-signer-rotate", "value-after-rotate"
				defer func() {
					_, _, _ = runCLI(
						"client",
						"secret",
						"delete",
						"--vault",
						"default",
						"--key",
						key,
					)
				}()
				_, stderr, code = runCLIStdin(
					value,
					"client",
					"secret",
					"create",
					"--vault",
					"default",
					"--key",
					key,
					"--value",
					"-",
				)
				s.Require().NoError(exitError(code, stderr))
				out, stderr, code := runCLI(
					"client", "secret", "reveal", "--vault", "default", "--key", key, "--json")
				s.Require().NoError(exitError(code, stderr))
				var got struct {
					Value string `json:"value"`
				}
				s.Require().NoError(json.Unmarshal([]byte(out), &got))
				s.Equal(value, got.Value)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}
