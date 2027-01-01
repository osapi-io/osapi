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

package cluster_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// clusterURL is the URL of the cluster of the entries of the tests.
const clusterURL = "https://controller.example.com:8080"

// clusterDir is the directory of the cluster file of the tests; the kept
// entries are in it.
const clusterDir = "/home/ops/cluster"

// keptPath is the file of the kept entries of the tests.
const keptPath = "/home/ops/cluster/osapi-cluster.audit"

type AuditPublicTestSuite struct {
	suite.Suite
}

func TestAuditPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AuditPublicTestSuite))
}

// kept is the entries of the file of the kept entries of vfs.
func (s *AuditPublicTestSuite) kept(
	vfs avfs.VFS,
) []audit.Entry {
	b, err := avfs.ReadFile(vfs, keptPath)
	if err != nil {
		return nil
	}
	var out []audit.Entry
	s.Require().NoError(json.Unmarshal(b, &out))

	return out
}

// fileVFS is a file system with the directory of the cluster file.
func (s *AuditPublicTestSuite) fileVFS() avfs.VFS {
	vfs := memfs.New()
	s.Require().NoError(vfs.MkdirAll(clusterDir, 0o700))

	return vfs
}

func (s *AuditPublicTestSuite) TestKeep() {
	tests := []struct {
		name string
		// before is the content of the file before the keep; "" is no file.
		before string
		// noDir is a run that gives no directory of its cluster file.
		noDir        bool
		validateFunc func(vfs avfs.VFS, err error)
	}{
		{
			name: "when there is no file, it makes it with the entry and the mode 0600",
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().NoError(err)
				got := s.kept(vfs)
				s.Require().Len(got, 1)
				s.Equal("e2", got[0].ID)
				info, err := vfs.Stat(keptPath)
				s.Require().NoError(err)
				s.Equal("-rw-------", info.Mode().Perm().String())
			},
		},
		{
			name:   "when the file has entries, it adds the entry after them",
			before: `[{"id":"e1","timestamp":"2026-12-30T09:00:00Z","user":"ops"}]`,
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().NoError(err)
				got := s.kept(vfs)
				s.Require().Len(got, 2)
				s.Equal("e1", got[0].ID)
				s.Equal("e2", got[1].ID)
			},
		},
		{
			name:   "when the file does not parse, it goes to .bad, and the entry is the only one",
			before: "not json",
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().NoError(err)
				s.Len(s.kept(vfs), 1)
				bad, rerr := avfs.ReadFile(vfs, keptPath+".bad")
				s.Require().NoError(rerr)
				s.Equal("not json", string(bad))
			},
		},
		{
			name:  "when the run gives no directory of its cluster file, it keeps nothing",
			noDir: true,
			validateFunc: func(vfs avfs.VFS, err error) {
				s.EqualError(err, "the run gave no directory of its cluster file")
				_, serr := vfs.Stat(keptPath)
				s.Error(serr)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			vfs := s.fileVFS()
			if tc.before != "" {
				s.Require().NoError(avfs.WriteFile(vfs, keptPath, []byte(tc.before), 0o600))
			}
			ctx := cluster.WithDir(context.Background(), clusterDir)
			if tc.noDir {
				ctx = context.Background()
			}

			tc.validateFunc(vfs, cluster.Keep(vfs)(ctx, audit.Entry{ID: "e2", User: "ops"}))
		})
	}
}

func (s *AuditPublicTestSuite) TestRecord() {
	file := cluster.File{
		URL: clusterURL,
		Hosts: cluster.Hosts{
			{Address: "controller.example.com"}, {Address: "web-01.example.com"},
		},
	}
	tests := []struct {
		name         string
		action       types.LocalAction
		failed       error
		hostnameErr  error
		noAudit      bool
		validateFunc func(entry audit.Entry)
	}{
		{
			name:   "when an apply is done, its entry has the user, the machine, the version and the hosts",
			action: types.LocalActionClusterApply,
			validateFunc: func(entry audit.Entry) {
				s.Equal(audit.ActorLocal, entry.Actor)
				s.Equal(audit.LocalUser(), entry.User)
				s.Equal("cluster.apply", entry.Action)
				s.Equal(clusterURL, entry.Target)
				s.Equal(http.StatusOK, entry.ResponseCode)
				s.Equal("machine=laptop version=v1.0.0 "+
					"hosts=controller.example.com,web-01.example.com", entry.RequestSummary)
				s.NotEmpty(entry.ID)
			},
		},
		{
			name:   "when an apply failed, its entry has the code 500 and the error",
			action: types.LocalActionClusterApply,
			failed: errors.New("on controller.example.com, osapi install exited 1"),
			validateFunc: func(entry audit.Entry) {
				s.Equal(http.StatusInternalServerError, entry.ResponseCode)
				s.Contains(
					entry.RequestSummary,
					"error=on controller.example.com, osapi install exited 1",
				)
			},
		},
		{
			name:   "when a reset starts, its entry is cluster.reset",
			action: types.LocalActionClusterReset,
			validateFunc: func(entry audit.Entry) {
				s.Equal("cluster.reset", entry.Action)
				s.Equal(http.StatusOK, entry.ResponseCode)
			},
		},
		{
			name:        "when the hostname does not read, the machine is unknown",
			action:      types.LocalActionClusterReset,
			hostnameErr: errors.New("no name"),
			validateFunc: func(entry audit.Entry) {
				s.Contains(entry.RequestSummary, "machine=unknown")
			},
		},
		{
			name:    "when there is no recorder, it keeps nothing",
			action:  types.LocalActionClusterApply,
			noAudit: true,
			validateFunc: func(entry audit.Entry) {
				s.Empty(entry.ID)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			w := auditmocks.NewMockWriter(ctrl)
			var entry audit.Entry
			capture := func(_ context.Context, e audit.Entry) error {
				entry = e

				return nil
			}
			d := cluster.Deps{
				Version:  "v1.0.0",
				Hostname: func() (string, error) { return "laptop", tc.hostnameErr },
			}
			switch {
			case tc.noAudit:
			case tc.action == types.LocalActionClusterApply:
				w.EXPECT().
					Write(gomock.Any(), audittest.Action("cluster.apply")).
					DoAndReturn(capture)
				d.Audit = w.Write
			default:
				w.EXPECT().
					Write(gomock.Any(), audittest.Action("cluster.reset")).
					DoAndReturn(capture)
				d.Audit = w.Write
			}

			cluster.Record(context.Background(), d, tc.action, clusterDir, file, tc.failed)

			tc.validateFunc(entry)
		})
	}
}

func (s *AuditPublicTestSuite) TestSend() {
	entry := func(id string, target string, summary string) audit.Entry {
		return audit.Entry{
			ID: id, User: "ops", Actor: audit.ActorLocal, Action: "cluster.apply",
			Target: target, ResponseCode: http.StatusOK, RequestSummary: summary,
		}
	}
	migrate := func(id string, summary string) audit.Entry {
		e := entry(id, "move-audit-log", summary)
		e.Action = "install.migrate"

		return e
	}
	tests := []struct {
		name string
		kept []audit.Entry
		// code is the answer of the controller to each entry; 0 is no client.
		code int
		// fail is the call of the file system that fails, none when 0.
		fail         avfs.FnVFS
		validateFunc func(left []audit.Entry, got []map[string]any)
	}{
		{
			name: "when the file cannot be written again, the entries that the controller took stay",
			kept: []audit.Entry{
				entry("e1", clusterURL, "a"),
				entry("e2", "https://other.example.com", "b"),
			},
			code: http.StatusNoContent,
			fail: avfs.FnRename,
			validateFunc: func(left []audit.Entry, got []map[string]any) {
				s.Len(got, 1)
				s.Len(left, 2)
			},
		},
		{
			name: "when the file cannot be removed, the entries that the controller took stay",
			kept: []audit.Entry{entry("e1", clusterURL, "a")},
			code: http.StatusNoContent,
			fail: avfs.FnRemove,
			validateFunc: func(left []audit.Entry, got []map[string]any) {
				s.Len(got, 1)
				s.Len(left, 1)
			},
		},
		{
			name: "when the controller takes each entry of its URL, the file goes",
			kept: []audit.Entry{entry("e1", clusterURL, "machine=laptop")},
			code: http.StatusNoContent,
			validateFunc: func(left []audit.Entry, got []map[string]any) {
				s.Empty(left)
				s.Require().Len(got, 1)
				s.Equal("e1", got[0]["id"])
				s.Equal("cluster.apply", got[0]["action"])
				s.Equal(clusterURL, got[0]["target"])
			},
		},
		{
			name: "when an entry is of a different cluster, it stays",
			kept: []audit.Entry{
				entry("e1", clusterURL, "a"),
				entry("e2", "https://other.example.com:8080", "b"),
			},
			code: http.StatusNoContent,
			validateFunc: func(left []audit.Entry, got []map[string]any) {
				s.Len(got, 1)
				s.Require().Len(left, 1)
				s.Equal("e2", left[0].ID)
			},
		},
		{
			name: "when an entry install.migrate has the URL of the cluster first in its summary, " +
				"the controller gets it, and an entry of a different cluster stays",
			kept: []audit.Entry{
				migrate("e1", "cluster="+clusterURL+" host=h number=5"),
				migrate("e2", "cluster=https://other.example.com:8080 host=h number=5"),
				migrate("e3", "cluster="+clusterURL+"0 host=h number=5"),
			},
			code: http.StatusNoContent,
			validateFunc: func(left []audit.Entry, got []map[string]any) {
				s.Require().Len(got, 1)
				s.Equal("e1", got[0]["id"])
				s.Equal("install.migrate", got[0]["action"])
				s.Equal("move-audit-log", got[0]["target"])
				s.Require().Len(left, 2)
				s.Equal("e2", left[0].ID)
				s.Equal("e3", left[1].ID)
			},
		},
		{
			name: "when the controller does not take the entry, it stays",
			kept: []audit.Entry{entry("e1", clusterURL, "a")},
			code: http.StatusServiceUnavailable,
			validateFunc: func(left []audit.Entry, _ []map[string]any) {
				s.Require().Len(left, 1)
				s.Equal("e1", left[0].ID)
			},
		},
		{
			name: "when no controller answered, each entry stays",
			kept: []audit.Entry{entry("e1", clusterURL, "a")},
			validateFunc: func(left []audit.Entry, got []map[string]any) {
				s.Len(left, 1)
				s.Empty(got)
			},
		},
		{
			name: "when a summary is over 2048 bytes, the controller gets its first 2048",
			kept: []audit.Entry{entry("e1", clusterURL, strings.Repeat("s", 3000))},
			code: http.StatusNoContent,
			validateFunc: func(left []audit.Entry, got []map[string]any) {
				s.Empty(left)
				s.Require().Len(got, 1)
				s.Len(got[0]["summary"], 2048)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			vfs := s.fileVFS()
			b, err := json.Marshal(tc.kept)
			s.Require().NoError(err)
			s.Require().NoError(avfs.WriteFile(vfs, keptPath, b, 0o600))
			var got []map[string]any
			var c *client.Client
			if tc.code != 0 {
				srv := httptest.NewServer(
					http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						s.Equal("/api/audit/local", r.URL.Path)
						body, rerr := io.ReadAll(r.Body)
						s.NoError(rerr)
						var m map[string]any
						s.Require().NoError(json.Unmarshal(body, &m))
						got = append(got, m)
						w.WriteHeader(tc.code)
					}),
				)
				defer srv.Close()
				c = client.New(srv.URL, "token")
			}
			fsys := vfs
			if tc.fail != 0 {
				fsys = failing(vfs, tc.fail)
			}
			d := cluster.Deps{FS: fsys}

			cluster.Send(context.Background(), d, c, clusterDir, clusterURL)

			tc.validateFunc(s.kept(vfs), got)
		})
	}
}
