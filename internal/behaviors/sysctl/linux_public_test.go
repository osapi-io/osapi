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

package sysctl_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	providermocks "github.com/osapi-io/osapi/internal/provider/mocks"
	"github.com/osapi-io/osapi/internal/rescue"
	rescuemocks "github.com/osapi-io/osapi/internal/rescue/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// testMachineID is the machine ID of the host.
func testMachineID() string { return "8d2f4a6c1e3b5d7f9a0c2e4f6b8d0a1c" }

// managedStateJSON returns a JSON-encoded FileState with sysctl metadata.
func managedStateJSON(
	key string,
	value string,
	path string,
) []byte {
	state := managedfile.State{
		Path:       path,
		SHA256:     "abc123",
		Mode:       "0644",
		DeployedAt: "2026-01-01T00:00:00Z",
		Metadata: map[string]string{
			"key":   key,
			"value": value,
		},
	}

	//nolint:errcheck // a State marshals with no error
	b, _ := json.Marshal(state)

	return b
}

type LinuxPublicTestSuite struct {
	suite.Suite

	ctrl        *gomock.Controller
	logger      *slog.Logger
	memFs       avfs.VFS
	mockStateKV *providermocks.MockFileState
	mockExec    *hostmocks.MockExec
	mockEsc     *hostmocks.MockEscalator
	provider    *sysctl.Linux
	// ctx is the context of the call: a row puts a job of the agent in it.
	ctx context.Context
	// steps records the calls of the provider to other behaviors, as the
	// chain of a job records them.
	steps *internalbehavior.Step
}

func (suite *LinuxPublicTestSuite) SetupTest() {
	suite.ctrl = gomock.NewController(suite.T())
	suite.logger = slog.New(slog.NewTextHandler(os.Stdout, nil))
	suite.memFs = memfs.New()
	suite.mockStateKV = providermocks.NewMockFileState(suite.ctrl)
	suite.mockExec = hostmocks.NewMockExec(suite.ctrl)
	suite.mockEsc = hostmocks.NewMockEscalator(suite.ctrl)
	suite.steps = &internalbehavior.Step{}
	suite.ctx = context.Background()

	suite.Require().NoError(suite.memFs.MkdirAll("/etc/sysctl.d", 0o755))

	suite.provider = sysctl.NewLinuxProvider(
		suite.logger,
		suite.memFs,
		managedfile.NewDebian(
			suite.memFs,
			suite.mockStateKV,
			"file-state",
			suite.mockExec,
			testMachineID,
		),
		suite.mockExec,
	).WithDir(sysctl.ConfDir).WithHost(behavior.Host{Escalator: suite.mockEsc})
}

func (suite *LinuxPublicTestSuite) SetupSubTest() {
	suite.SetupTest()
}

func (suite *LinuxPublicTestSuite) TearDownSubTest() {
}

// firstWrite expects the write of a drop-in that has no record: managedfile
// finds none, and writes the record before the file.
func (suite *LinuxPublicTestSuite) firstWrite() {
	suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
		Return(nil, jetstream.ErrKeyNotFound)
	suite.recordFirst()
}

// recordFirst expects the record that managedfile writes before the file of
// a path that it does not manage, marked unapplied until the file is there.
func (suite *LinuxPublicTestSuite) recordFirst() {
	suite.mockStateKV.EXPECT().
		KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Cond(func(v []byte) bool {
			return strings.Contains(string(v), managedfile.Unapplied)
		})).
		Return(uint64(1), nil)
}

// has gives fs the kernel parameter net.ipv4.ip_forward, and expects the
// read of its record that an update makes before it writes, which finds
// none.
func (suite *LinuxPublicTestSuite) has(
	fs avfs.VFS,
) {
	suite.Require().NoError(fs.MkdirAll(rescue.SysctlProc+"/net/ipv4", 0o755))
	suite.Require().
		NoError(fs.WriteFile(rescue.SysctlProc+"/net/ipv4/ip_forward", []byte("1\n"), 0o644))
	suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
		Return(nil, jetstream.ErrKeyNotFound)
}

func (suite *LinuxPublicTestSuite) TestWithDir() {
	tests := []struct {
		name     string
		dir      string
		wantPath string
	}{
		{
			name:     "when behaviors.sysctl.dir is set the files go there",
			dir:      "/srv/sysctl.d",
			wantPath: "/srv/sysctl.d/osapi-vm.swappiness.conf",
		},
		{
			name:     "when it is the drop-ins of sysctl the files go there",
			dir:      sysctl.ConfDir,
			wantPath: sysctl.ConfDir + "/osapi-vm.swappiness.conf",
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			p := suite.provider.WithDir(tc.dir)
			suite.firstWrite()
			suite.mockStateKV.EXPECT().
				KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
				Return(uint64(1), nil)
			suite.mockEsc.EXPECT().
				Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
				Return([]byte("{}"), nil)

			_, err := p.Create(
				context.Background(),
				sysctl.Entry{Key: "vm.swappiness", Value: "10"},
			)
			suite.Require().NoError(err)

			content, readErr := suite.memFs.ReadFile(tc.wantPath)
			suite.Require().NoError(readErr)
			suite.Equal("vm.swappiness = 10\n", string(content))
		})
	}
}

// pendingJob and holderJob are the job of a call, and the job whose change
// is pending on its file.
const (
	pendingJob = "1b2c3d4e-5f60-4a1b-8c2d-3e4f5a6b7c8d"
	holderJob  = "2c3d4e5f-6a7b-4c8d-9e0f-1a2b3c4d5e6f"
)

// pendingOn puts a job of the agent in suite.ctx, with the change of
// holderJob pending on path, and gives the job.
func (suite *LinuxPublicTestSuite) pendingOn(
	path string,
) *rescue.Job {
	run := rescuemocks.NewMockRunner(suite.ctrl)
	run.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl", gomock.Any()).Return("", nil)
	store := rescue.NewAt(suite.memFs, run, rescue.Dir, time.Now)
	holder := &rescue.Job{ID: holderJob, Delay: time.Minute, Store: store}
	suite.Require().NoError(holder.Begin(context.Background(), sysctl.Name, "update "+path,
		[]rescue.File{{Path: path, Existed: true}}))
	j := &rescue.Job{ID: pendingJob, Delay: time.Minute, Store: store}
	suite.ctx = rescue.WithJob(context.Background(), j)

	return j
}

// agentJob puts a job of the agent in suite.ctx, whose start of the rescue
// unit gives startErr, and gives the job.
func (suite *LinuxPublicTestSuite) agentJob(
	startErr error,
) *rescue.Job {
	run := rescuemocks.NewMockRunner(suite.ctrl)
	run.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl",
		[]string{"start", rescue.Unit(pendingJob)}).Return("", startErr).MaxTimes(1)
	j := &rescue.Job{
		ID:    pendingJob,
		Delay: time.Minute,
		Store: rescue.NewAt(suite.memFs, run, rescue.Dir, time.Now),
	}
	suite.ctx = rescue.WithJob(context.Background(), j)

	return j
}

// rolledBack is the rescue unit that rolled the change of pendingJob back,
// as Abort waits for it.
func (suite *LinuxPublicTestSuite) rolledBack() {
	suite.Require().NoError(suite.memFs.MkdirAll(rescue.Dir+"/"+pendingJob+".rolled-back", 0o700))
}

func (suite *LinuxPublicTestSuite) TestCreate() {
	const (
		forwardConf = "/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf"
		v6Conf      = "/etc/sysctl.d/osapi-net.ipv6.conf.all.forwarding.conf"
		v6Proc      = "/proc/sys/net/ipv6/conf/all/forwarding"
	)
	v6 := sysctl.Entry{Key: "net.ipv6.conf.all.forwarding", Value: "1"}
	var j, other *rescue.Job
	var second chan error
	tests := []struct {
		name         string
		entry        sysctl.Entry
		setup        func()
		validateFunc func(*sysctl.CreateResult, error)
	}{
		{
			name:  "when the file has a pending change of another job with the same value, it follows that change",
			entry: sysctl.Entry{Key: "net.ipv4.ip_forward", Value: "1"},
			setup: func() {
				suite.Require().NoError(suite.memFs.WriteFile(forwardConf,
					[]byte("net.ipv4.ip_forward = 1\n"), 0o644))
				j = suite.pendingOn(forwardConf)
			},
			validateFunc: func(result *sysctl.CreateResult, err error) {
				suite.Require().NoError(err)
				suite.False(result.Changed)
				suite.Equal(holderJob, j.Follows())
			},
		},
		{
			name:  "when the file has a pending change of another job with another value, it is refused",
			entry: sysctl.Entry{Key: "net.ipv4.ip_forward", Value: "0"},
			setup: func() {
				suite.Require().NoError(suite.memFs.WriteFile(forwardConf,
					[]byte("net.ipv4.ip_forward = 1\n"), 0o644))
				j = suite.pendingOn(forwardConf)
			},
			validateFunc: func(result *sysctl.CreateResult, err error) {
				suite.Nil(result)
				suite.ErrorContains(err, forwardConf+" has a pending change from job "+holderJob)
				suite.Empty(j.Follows())
				content, readErr := suite.memFs.ReadFile(forwardConf)
				suite.Require().NoError(readErr)
				suite.Equal("net.ipv4.ip_forward = 1\n", string(content))
			},
		},
		{
			name:  "when the key can cut the host off, the write is a pending change",
			entry: v6,
			setup: func() {
				suite.kernel(map[string]string{v6Proc: "0\n"})
				j = suite.agentJob(nil)
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Cond(func(v []byte) bool {
						return strings.Contains(string(v), `"pending":{`) &&
							strings.Contains(string(v), pendingJob)
					})).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply",
						sysctl.ApplyInput{Key: v6.Key, Value: "1"}).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(result *sysctl.CreateResult, err error) {
				suite.Require().NoError(err)
				suite.True(result.Changed)
				suite.True(j.Began())
				c, err := j.Store.Get(pendingJob)
				suite.Require().NoError(err)
				suite.Equal(sysctl.Name, c.Behavior)
				suite.Equal("create "+v6Conf, c.Summary)
				suite.Equal([]rescue.File{{Path: v6Conf}}, c.Files)
				content, readErr := suite.memFs.ReadFile(v6Conf)
				suite.Require().NoError(readErr)
				suite.Equal("# Before: 0\nnet.ipv6.conf.all.forwarding = 1\n", string(content))
			},
		},
		{
			name:  "when another job writes the same key at once, it waits for the first and is refused",
			entry: v6,
			setup: func() {
				suite.kernel(map[string]string{v6Proc: "0\n"})
				run := rescuemocks.NewMockRunner(suite.ctrl)
				run.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl", gomock.Any()).
					Return("", nil).AnyTimes()
				other = &rescue.Job{
					ID:    holderJob,
					Delay: time.Minute,
					Store: rescue.NewAt(suite.memFs, run, rescue.Dir, time.Now),
				}
				second = make(chan error, 1)
				var once sync.Once
				// The clock of the first job runs in its Begin, after the check
				// of the hold and before the snapshot: it starts the second job
				// there, and gives it the time to begin when nothing holds it.
				clock := func() time.Time {
					once.Do(func() {
						go func() {
							_, err := suite.provider.Create(
								rescue.WithJob(context.Background(), other),
								sysctl.Entry{Key: v6.Key, Value: "0"},
							)
							second <- err
						}()
						time.Sleep(50 * time.Millisecond)
					})

					return time.Now()
				}
				j = &rescue.Job{
					ID:    pendingJob,
					Delay: time.Minute,
					Store: rescue.NewAt(suite.memFs, run, rescue.Dir, clock),
				}
				suite.ctx = rescue.WithJob(context.Background(), j)
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", sysctl.ApplyInput{Key: v6.Key, Value: "1"}).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(result *sysctl.CreateResult, err error) {
				suite.Require().NoError(err)
				suite.True(result.Changed)
				select {
				case err := <-second:
					suite.ErrorContains(err, v6Conf+" has a pending change from job "+pendingJob)
				case <-time.After(5 * time.Second):
					suite.Fail("the second job did not return")
				}
				suite.False(other.Began())
			},
		},
		{
			name:  "when the key cannot cut the host off, the write is not pending",
			entry: sysctl.Entry{Key: "net.ipv4.ip_forward", Value: "1"},
			setup: func() {
				j = suite.agentJob(nil)
				suite.firstWrite()
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(result *sysctl.CreateResult, err error) {
				suite.Require().NoError(err)
				suite.True(result.Changed)
				suite.False(j.Began())
			},
		},
		{
			name:  "when the file and the kernel hold the value of a key that can cut the host off, nothing is pending",
			entry: sysctl.Entry{Key: "net.ipv4.conf.all.rp_filter", Value: "1"},
			setup: func() {
				suite.manage("net.ipv4.conf.all.rp_filter", "1")
				suite.kernel(map[string]string{"/proc/sys/net/ipv4/conf/all/rp_filter": "1\n"})
				j = suite.agentJob(nil)
			},
			validateFunc: func(result *sysctl.CreateResult, err error) {
				suite.Require().NoError(err)
				suite.False(result.Changed)
				suite.False(j.Began())
			},
		},
		{
			name:  "when the kernel lost the managed value of a key that can cut the host off, the write is a pending change",
			entry: sysctl.Entry{Key: "net.ipv4.conf.all.rp_filter", Value: "1"},
			setup: func() {
				suite.manage("net.ipv4.conf.all.rp_filter", "1")
				suite.kernel(map[string]string{"/proc/sys/net/ipv4/conf/all/rp_filter": "0\n"})
				j = suite.agentJob(nil)
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).
					AnyTimes()
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply",
						sysctl.ApplyInput{Key: "net.ipv4.conf.all.rp_filter", Value: "1"}).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(result *sysctl.CreateResult, err error) {
				suite.Require().NoError(err)
				suite.True(result.Changed)
				suite.True(j.Began())
				c, err := j.Store.Get(pendingJob)
				suite.Require().NoError(err)
				suite.Equal([]rescue.File{
					{Path: "/etc/sysctl.d/osapi-net.ipv4.conf.all.rp_filter.conf", Existed: true},
				}, c.Files)
			},
		},
		{
			name:  "when the rescue unit does not start, nothing is written",
			entry: v6,
			setup: func() {
				j = suite.agentJob(errors.New("unit not found"))
			},
			validateFunc: func(result *sysctl.CreateResult, err error) {
				suite.Nil(result)
				suite.ErrorContains(err, "sysctl create: make the change pending")
				_, statErr := suite.memFs.Stat(v6Conf)
				suite.Error(statErr)
			},
		},
		{
			name:  "when the file of a pending change is not written, the change is rolled back",
			entry: v6,
			setup: func() {
				j = suite.agentJob(nil)
				suite.rolledBack()
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, errors.New("kv down"))
			},
			validateFunc: func(result *sysctl.CreateResult, err error) {
				suite.Nil(result)
				suite.ErrorContains(err, "kv down, so the change was rolled back")
			},
		},
		{
			name:  "when the apply of a pending change fails, the change is rolled back",
			entry: v6,
			setup: func() {
				j = suite.agentJob(nil)
				suite.rolledBack()
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return(nil, errors.New("sysctl failed"))
			},
			validateFunc: func(result *sysctl.CreateResult, err error) {
				suite.Nil(result)
				suite.ErrorContains(err,
					"sysctl create: apply "+v6Conf+": sysctl failed, so the change was rolled back")
			},
		},
		{
			name:  "when the roll back of a pending change fails, the error says so",
			entry: v6,
			setup: func() {
				j = suite.agentJob(nil)
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					DoAndReturn(func(context.Context, string, string) (jetstream.KeyValueEntry, error) {
						suite.Require().
							NoError(suite.memFs.RemoveAll(rescue.Dir + "/" + pendingJob))

						return nil, errors.New("kv down")
					})
			},
			validateFunc: func(result *sysctl.CreateResult, err error) {
				suite.Nil(result)
				suite.ErrorContains(err, "kv down, and the roll back failed: no pending change")
			},
		},
		{
			name:  "when the pending changes cannot be read, nothing changes",
			entry: sysctl.Entry{Key: "net.ipv4.ip_forward", Value: "1"},
			setup: func() {
				suite.Require().NoError(suite.memFs.MkdirAll("/var/lib/osapi/agent", 0o755))
				suite.Require().NoError(suite.memFs.WriteFile(rescue.Dir, []byte("x"), 0o600))
				suite.ctx = rescue.WithJob(context.Background(), &rescue.Job{
					ID: pendingJob, Store: rescue.NewAt(suite.memFs, nil, rescue.Dir, time.Now),
				})
			},
			validateFunc: func(result *sysctl.CreateResult, err error) {
				suite.Nil(result)
				suite.ErrorContains(err, "sysctl create: read the pending changes")
			},
		},
		{
			name: "when deploy succeeds",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1",
			},
			setup: func() {
				suite.firstWrite()
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.NoError(err)
				suite.Equal("net.ipv4.ip_forward", result.Key)
				suite.True(result.Changed)

				// Verify file was written.
				content, readErr := suite.memFs.ReadFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
				)
				suite.NoError(readErr)
				suite.Equal("net.ipv4.ip_forward = 1\n", string(content))
			},
		},
		{
			name:  "when the kernel holds a value before the first create, the file keeps it",
			entry: sysctl.Entry{Key: "vm.swappiness", Value: "10"},
			setup: func() {
				suite.firstWrite()
				suite.kernel(map[string]string{"/proc/sys/vm/swappiness": "60\n"})
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.NoError(err)
				suite.True(result.Changed)
				content, readErr := suite.memFs.ReadFile("/etc/sysctl.d/osapi-vm.swappiness.conf")
				suite.NoError(readErr)
				suite.Equal("# Before: 60\nvm.swappiness = 10\n", string(content))
			},
		},
		{
			name:  "when the file keeps a value from before, a new value keeps it",
			entry: sysctl.Entry{Key: "vm.swappiness", Value: "10"},
			setup: func() {
				suite.firstWrite()
				suite.kernel(map[string]string{"/proc/sys/vm/swappiness": "5\n"})
				suite.NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-vm.swappiness.conf",
					[]byte("# Before: 60\nvm.swappiness = 5\n"),
					0o644,
				))
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.NoError(err)
				suite.True(result.Changed)
				content, readErr := suite.memFs.ReadFile("/etc/sysctl.d/osapi-vm.swappiness.conf")
				suite.NoError(readErr)
				suite.Equal("# Before: 60\nvm.swappiness = 10\n", string(content))
			},
		},
		{
			name:  "when the kernel gives a value that apply does not allow, the file keeps none",
			entry: sysctl.Entry{Key: "kernel.domainname", Value: "lab"},
			setup: func() {
				suite.firstWrite()
				suite.kernel(map[string]string{"/proc/sys/kernel/domainname": "(none)\n"})
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.NoError(err)
				suite.True(result.Changed)
				content, readErr := suite.memFs.ReadFile(
					"/etc/sysctl.d/osapi-kernel.domainname.conf",
				)
				suite.NoError(readErr)
				suite.Equal("kernel.domainname = lab\n", string(content))
			},
		},
		{
			name: "when the drop-in already holds what was asked for and has no record, it records it",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1",
			},
			setup: func() {
				suite.recordFirst()
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
				// The drop-in has no record, so the write records it.
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				// The write changed the record, so the value is applied.
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
				suite.NoError(suite.memFs.MkdirAll("/etc/sysctl.d", 0o755))
				suite.NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
					[]byte("net.ipv4.ip_forward = 1\n"),
					0o644,
				))
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.NoError(err)
				suite.NotNil(result)
				suite.Equal("net.ipv4.ip_forward", result.Key)
				suite.True(result.Changed)
			},
		},
		{
			// The record says this key is managed and holds 0. The request asks
			// for 1. Deciding from the record reports no change and leaves the
			// host on 0, which is the defect this case exists to catch.
			name: "when a managed key is asked for a different value",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1",
			},
			setup: func() {
				suite.firstWrite()
				suite.NoError(suite.memFs.MkdirAll("/etc/sysctl.d", 0o755))
				suite.NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
					[]byte("net.ipv4.ip_forward = 0\n"),
					0o644,
				))
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.NoError(err)
				suite.True(result.Changed)

				content, readErr := suite.memFs.ReadFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
				)
				suite.NoError(readErr)
				suite.Equal("net.ipv4.ip_forward = 1\n", string(content))
			},
		},
		{
			// Somebody edited the drop-in by hand. osapi owns the state, so the
			// next create overwrites it.
			name: "when the drop-in was edited by hand",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1",
			},
			setup: func() {
				suite.firstWrite()
				suite.NoError(suite.memFs.MkdirAll("/etc/sysctl.d", 0o755))
				suite.NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
					[]byte("# edited by hand\nnet.ipv4.ip_forward = 0\n"),
					0o644,
				))
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.NoError(err)
				suite.True(result.Changed)

				content, readErr := suite.memFs.ReadFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
				)
				suite.NoError(readErr)
				suite.Equal("net.ipv4.ip_forward = 1\n", string(content))
			},
		},
		{
			// The record says managed, the file is gone. Restoring it is the
			// whole point of running create again.
			name: "when the drop-in was deleted",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1",
			},
			setup: func() {
				suite.firstWrite()
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.NoError(err)
				suite.True(result.Changed)

				content, readErr := suite.memFs.ReadFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
				)
				suite.NoError(readErr)
				suite.Equal("net.ipv4.ip_forward = 1\n", string(content))
			},
		},
		{
			name: "when key is empty",
			entry: sysctl.Entry{
				Key:   "",
				Value: "1",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "key must not be empty")
			},
		},
		{
			name: "when value is empty",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "value must not be empty")
			},
		},
		{
			name: "when key attempts path traversal",
			entry: sysctl.Entry{
				Key:   "../../etc/cron.d/pwn",
				Value: "1",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name: "when key contains a slash",
			entry: sysctl.Entry{
				Key:   "a/b",
				Value: "1",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name: "when key contains a space",
			entry: sysctl.Entry{
				Key:   "net.ipv4 ip_forward",
				Value: "1",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name: "when key contains an equals sign",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward=1",
				Value: "1",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name: "when key starts with a hyphen",
			entry: sysctl.Entry{
				Key:   "-pfoo",
				Value: "1",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name: "when key starts with a dot",
			entry: sysctl.Entry{
				Key:   ".hidden",
				Value: "1",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name: "when value contains a newline",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1\nkernel.modprobe = /tmp/evil",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "value must not contain line breaks")
			},
		},
		{
			name: "when value contains a carriage return",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1\r\nkernel.modprobe = /tmp/evil",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "value must not contain line breaks")
			},
		},
		{
			name: "when a previously undeployed key is created again",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1",
			},
			setup: func() {
				suite.firstWrite()
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.NoError(err)
				suite.True(result.Changed)
			},
		},
		{
			name: "when the record before the drop-in fails, the drop-in is not written",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1",
			},
			setup: func() {
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(0), errors.New("kv put error"))
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "update state")
				_, statErr := suite.memFs.Stat("/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf")
				suite.ErrorIs(statErr, os.ErrNotExist)
			},
		},
		{
			name: "when sysctl apply fails it fails",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1",
			},
			setup: func() {
				suite.firstWrite()
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return(nil, errors.New("sysctl failed"))
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.Nil(result)
				suite.ErrorContains(err, "apply /etc/sysctl.d/osapi-net.ipv4.ip_forward.conf")
				suite.ErrorContains(err, "sysctl failed")
			},
		},
		{
			// A run whose apply failed left the file written. The next run
			// finds the file unchanged, but the kernel still holds the old
			// value, so it applies again rather than reporting no change.
			name: "when the drop-in is unchanged but the kernel holds another value",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1",
			},
			setup: func() {
				suite.recordFirst()
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
				// The drop-in has no record, so the write records it.
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
					[]byte("net.ipv4.ip_forward = 1\n"),
					0o644,
				))
				suite.NoError(suite.memFs.MkdirAll("/proc/sys/net/ipv4", 0o755))
				suite.NoError(suite.memFs.WriteFile(
					"/proc/sys/net/ipv4/ip_forward", []byte("0\n"), 0o644,
				))
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.NoError(err)
				suite.True(result.Changed)
			},
		},
		{
			name: "when the managed drop-in is unchanged and the kernel holds the value",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ping_group_range",
				Value: "0 2147483647",
			},
			setup: func() {
				suite.manage("net.ipv4.ping_group_range", "0 2147483647")
				suite.NoError(suite.memFs.MkdirAll("/proc/sys/net/ipv4", 0o755))
				suite.NoError(suite.memFs.WriteFile(
					"/proc/sys/net/ipv4/ping_group_range", []byte("0\t2147483647\n"), 0o644,
				))
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.NoError(err)
				suite.False(result.Changed)
			},
		},
		{
			name: "when the drop-in is unchanged and has no record, it records and applies it",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ping_group_range",
				Value: "0 2147483647",
			},
			setup: func() {
				suite.recordFirst()
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
				// The drop-in has no record, so the write records it.
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				// The write changed the record, so the value is applied.
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
				suite.NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-net.ipv4.ping_group_range.conf",
					[]byte("net.ipv4.ping_group_range = 0 2147483647\n"),
					0o644,
				))
				suite.NoError(suite.memFs.MkdirAll("/proc/sys/net/ipv4", 0o755))
				suite.NoError(suite.memFs.WriteFile(
					"/proc/sys/net/ipv4/ping_group_range", []byte("0\t2147483647\n"), 0o644,
				))
			},
			validateFunc: func(
				result *sysctl.CreateResult,
				err error,
			) {
				suite.NoError(err)
				suite.True(result.Changed)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			tc.setup()

			result, err := suite.provider.Create(suite.ctx, tc.entry)

			tc.validateFunc(result, err)
		})
	}
}

func (suite *LinuxPublicTestSuite) TestUpdate() {
	tests := []struct {
		name         string
		entry        sysctl.Entry
		setup        func()
		validateFunc func(*sysctl.UpdateResult, error)
	}{
		{
			name: "when update succeeds",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "0",
			},
			setup: func() {
				suite.has(suite.memFs)
				suite.firstWrite()
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.NoError(err)
				suite.Equal("net.ipv4.ip_forward", result.Key)
				suite.True(result.Changed)
			},
		},
		{
			name: "when the kernel has no such parameter and osapi does not manage it",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "0",
			},
			setup: func() {
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.ErrorIs(err, behavior.ErrNotFound)
				suite.Nil(result)
				_, statErr := suite.memFs.Stat("/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf")
				suite.ErrorIs(statErr, os.ErrNotExist)
			},
		},
		{
			name: "when key is empty",
			entry: sysctl.Entry{
				Key:   "",
				Value: "1",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "key must not be empty")
			},
		},
		{
			name: "when value is empty",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "value must not be empty")
			},
		},
		{
			name: "when key attempts path traversal",
			entry: sysctl.Entry{
				Key:   "../../etc/cron.d/pwn",
				Value: "1",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name: "when key contains a slash",
			entry: sysctl.Entry{
				Key:   "a/b",
				Value: "1",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name: "when key contains a space",
			entry: sysctl.Entry{
				Key:   "net.ipv4 ip_forward",
				Value: "1",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name: "when key contains an equals sign",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward=1",
				Value: "1",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name: "when value contains a newline",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1\nkernel.modprobe = /tmp/evil",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "value must not contain line breaks")
			},
		},
		{
			name: "when value contains a carriage return",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1\r\nkernel.modprobe = /tmp/evil",
			},
			setup: func() {},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "value must not contain line breaks")
			},
		},
		{
			name: "when the content is unchanged and has no record, it records it",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "1",
			},
			setup: func() {
				suite.has(suite.memFs)
				suite.recordFirst()
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
				// The drop-in has no record, so the write records it.
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				// The write changed the record, so the value is applied.
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return([]byte("{}"), nil)
				suite.NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
					[]byte("net.ipv4.ip_forward = 1\n"),
					0o644,
				))
			},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.NoError(err)
				suite.Equal("net.ipv4.ip_forward", result.Key)
				suite.True(result.Changed)
			},
		},
		{
			name: "when deploy MkdirAll fails returns error",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "0",
			},
			setup: func() {
				baseFs := memfs.New()
				suite.has(baseFs)
				suite.firstWrite()
				// The write of the file fails, so the record is put back as
				// undeployed.
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Cond(func(v []byte) bool {
						return strings.Contains(string(v), "undeployed_at")
					})).
					Return(uint64(1), nil)
				vfs := failfs.New(baseFs)
				suite.Require().NoError(vfs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					_ *failfs.FailParam,
				) error {
					if fn == avfs.FnMkdirAll {
						return errors.New("mkdir failed")
					}

					return nil
				}))
				suite.provider = sysctl.NewLinuxProvider(
					suite.logger,
					vfs,
					managedfile.NewDebian(
						vfs,
						suite.mockStateKV,
						"file-state",
						suite.mockExec,
						testMachineID,
					),
					suite.mockExec,
				).WithDir(sysctl.ConfDir).WithHost(behavior.Host{Escalator: suite.mockEsc})
			},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "create directory")
			},
		},
		{
			name: "when deploy WriteFile fails returns error",
			entry: sysctl.Entry{
				Key:   "net.ipv4.ip_forward",
				Value: "0",
			},
			setup: func() {
				baseFs := memfs.New()
				suite.has(baseFs)
				suite.firstWrite()
				// The write of the file fails, so the record is put back as
				// undeployed.
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Cond(func(v []byte) bool {
						return strings.Contains(string(v), "undeployed_at")
					})).
					Return(uint64(1), nil)
				suite.Require().NoError(baseFs.MkdirAll("/etc/sysctl.d", 0o755))
				vfs := failfs.New(baseFs)
				suite.Require().NoError(vfs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					fp *failfs.FailParam,
				) error {
					if fn == avfs.FnOpenFile && !strings.HasPrefix(fp.Path, rescue.SysctlProc) {
						return errors.New("write failed")
					}

					return nil
				}))
				suite.provider = sysctl.NewLinuxProvider(
					suite.logger,
					vfs,
					managedfile.NewDebian(
						vfs,
						suite.mockStateKV,
						"file-state",
						suite.mockExec,
						testMachineID,
					),
					suite.mockExec,
				).WithDir(sysctl.ConfDir).WithHost(behavior.Host{Escalator: suite.mockEsc})
			},
			validateFunc: func(
				result *sysctl.UpdateResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "write file")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			tc.setup()

			result, err := suite.provider.Update(suite.ctx, tc.entry)

			tc.validateFunc(result, err)
		})
	}
}

func (suite *LinuxPublicTestSuite) TestDelete() {
	tests := []struct {
		name         string
		key          string
		setup        func()
		validateFunc func(*sysctl.DeleteResult, error)
	}{
		{
			name: "when the file has a pending change of another job, the delete is refused",
			key:  "net.ipv4.ip_forward",
			setup: func() {
				conf := "/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf"
				suite.Require().NoError(suite.memFs.WriteFile(conf,
					[]byte("# Before: 0\nnet.ipv4.ip_forward = 1\n"), 0o644))
				suite.pendingOn(conf)
			},
			validateFunc: func(result *sysctl.DeleteResult, err error) {
				suite.Nil(result)
				suite.ErrorContains(
					err,
					"sysctl delete: /etc/sysctl.d/osapi-net.ipv4.ip_forward.conf "+
						"has a pending change from job "+holderJob,
				)
			},
		},
		{
			name: "when delete succeeds",
			key:  "net.ipv4.ip_forward",
			setup: func() {
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
					[]byte("net.ipv4.ip_forward = 1\n"),
					0o644,
				))
				stateData := managedStateJSON(
					"net.ipv4.ip_forward", "1",
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
				)
				mockEntry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				mockEntry.EXPECT().Value().Return(stateData)

				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(mockEntry, nil)
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "reload", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.NoError(err)
				suite.Equal("net.ipv4.ip_forward", result.Key)
				suite.True(result.Changed)
			},
		},
		{
			name: "when nothing else sets the key, the value from before comes back",
			key:  "vm.swappiness",
			setup: func() {
				suite.kernel(map[string]string{"/proc/sys/vm/swappiness": "10\n"})
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-vm.swappiness.conf",
					[]byte("# Before: 60\nvm.swappiness = 10\n"),
					0o644,
				))
				mockEntry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				mockEntry.EXPECT().Value().Return(managedStateJSON(
					"vm.swappiness", "10", "/etc/sysctl.d/osapi-vm.swappiness.conf",
				)).AnyTimes()
				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(mockEntry, nil).
					AnyTimes()
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "reload", gomock.Any()).
					Return([]byte("{}"), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply",
						sysctl.ApplyInput{Key: "vm.swappiness", Value: "60"}).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.NoError(err)
				suite.True(result.Changed)
			},
		},
		{
			name: "when another file sets the key, its value stays",
			key:  "vm.swappiness",
			setup: func() {
				suite.kernel(
					map[string]string{
						"/etc/sysctl.d/99-other.conf": "vm.swappiness = 30\n",
						"/proc/sys/vm/swappiness":     "10\n",
					},
				)
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-vm.swappiness.conf",
					[]byte("# Before: 60\nvm.swappiness = 10\n"),
					0o644,
				))
				mockEntry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				mockEntry.EXPECT().Value().Return(managedStateJSON(
					"vm.swappiness", "10", "/etc/sysctl.d/osapi-vm.swappiness.conf",
				)).AnyTimes()
				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(mockEntry, nil).
					AnyTimes()
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "reload", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.NoError(err)
				suite.True(result.Changed)
			},
		},
		{
			name: "when another file sets the key to the value of osapi, its value stays",
			key:  "vm.swappiness",
			setup: func() {
				suite.kernel(
					map[string]string{
						"/usr/lib/sysctl.d/50-vendor.conf": "-vm/swappiness=10\n",
						"/proc/sys/vm/swappiness":          "10\n",
					},
				)
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-vm.swappiness.conf",
					[]byte("# Before: 60\nvm.swappiness = 10\n"),
					0o644,
				))
				mockEntry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				mockEntry.EXPECT().Value().Return(managedStateJSON(
					"vm.swappiness", "10", "/etc/sysctl.d/osapi-vm.swappiness.conf",
				)).AnyTimes()
				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(mockEntry, nil).
					AnyTimes()
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "reload", gomock.Any()).
					Return([]byte("{}"), nil)
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.NoError(err)
				suite.True(result.Changed)
			},
		},
		{
			name: "when osapi does not manage the file, nothing is put back",
			key:  "vm.swappiness",
			setup: func() {
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-vm.swappiness.conf",
					[]byte("# Before: 60\nvm.swappiness = 10\n"),
					0o644,
				))
				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound).
					AnyTimes()
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.NoError(err)
				suite.False(result.Changed)
				// A file with no record is an answer, not a failed read.
				suite.Equal(
					"(managedfile status, managedfile delete)",
					types.FormatSteps(suite.steps.Wire()),
				)
			},
		},
		{
			name: "when osapi already stopped managing the file, nothing is put back",
			key:  "vm.swappiness",
			setup: func() {
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-vm.swappiness.conf",
					[]byte("# Before: 60\nvm.swappiness = 10\n"),
					0o644,
				))
				state, err := json.Marshal(managedfile.State{
					Path:         "/etc/sysctl.d/osapi-vm.swappiness.conf",
					SHA256:       "abc123",
					UndeployedAt: "2026-01-02T00:00:00Z",
				})
				suite.Require().NoError(err)
				entry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				entry.EXPECT().Value().Return(state).AnyTimes()
				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(entry, nil).
					AnyTimes()
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.NoError(err)
				suite.False(result.Changed)
			},
		},
		{
			name: "when the record of the file cannot be read",
			key:  "vm.swappiness",
			setup: func() {
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-vm.swappiness.conf",
					[]byte("# Before: 60\nvm.swappiness = 10\n"),
					0o644,
				))
				entry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				entry.EXPECT().Value().Return([]byte("not json"))
				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(entry, nil)
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.ErrorContains(err, "sysctl delete: restore vm.swappiness: "+
					"/etc/sysctl.d/osapi-vm.swappiness.conf: record unreadable")
				suite.Nil(result)
			},
		},
		{
			name: "when the value from before cannot be set, the file stays for a retry",
			key:  "vm.swappiness",
			setup: func() {
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-vm.swappiness.conf",
					[]byte("# Before: 60\nvm.swappiness = 10\n"),
					0o644,
				))
				mockEntry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				mockEntry.EXPECT().Value().Return(managedStateJSON(
					"vm.swappiness", "10", "/etc/sysctl.d/osapi-vm.swappiness.conf",
				)).AnyTimes()
				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(mockEntry, nil).
					AnyTimes()
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "apply", gomock.Any()).
					Return(nil, errors.New("permission denied"))
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.EqualError(err,
					"sysctl delete: restore vm.swappiness to 60: permission denied")
				suite.Nil(result)
				_, statErr := suite.memFs.Stat("/etc/sysctl.d/osapi-vm.swappiness.conf")
				suite.NoError(statErr)
			},
		},
		{
			name:  "when key is empty",
			key:   "",
			setup: func() {},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "key must not be empty")
			},
		},
		{
			name:  "when key attempts path traversal",
			key:   "../../etc/cron.d/pwn",
			setup: func() {},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name:  "when key contains a slash",
			key:   "a/b",
			setup: func() {},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name:  "when key contains a space",
			key:   "net.ipv4 ip_forward",
			setup: func() {},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name:  "when key contains an equals sign",
			key:   "net.ipv4.ip_forward=1",
			setup: func() {},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "invalid sysctl key")
			},
		},
		{
			name: "when not managed returns not changed",
			key:  "net.ipv4.ip_forward",
			setup: func() {
				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.NoError(err)
				suite.False(result.Changed)
			},
		},
		{
			name: "when the state cannot be read, it fails",
			key:  "net.ipv4.ip_forward",
			setup: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				mockEntry.EXPECT().Value().Return([]byte("not-json"))

				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(mockEntry, nil)
			},
			validateFunc: func(
				_ *sysctl.DeleteResult,
				err error,
			) {
				suite.ErrorIs(err, managedfile.ErrUnreadable)
			},
		},
		{
			name: "when already undeployed returns not changed",
			key:  "net.ipv4.ip_forward",
			setup: func() {
				state := managedfile.State{
					Path:         "/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
					SHA256:       "abc123",
					DeployedAt:   "2026-01-01T00:00:00Z",
					UndeployedAt: "2026-02-01T00:00:00Z",
					Metadata: map[string]string{
						"key":   "net.ipv4.ip_forward",
						"value": "1",
					},
				}
				stateBytes, err := json.Marshal(state)
				suite.Require().NoError(err)
				mockEntry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				mockEntry.EXPECT().Value().Return(stateBytes)

				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(mockEntry, nil)
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.NoError(err)
				suite.False(result.Changed)
			},
		},
		{
			name: "when file not on disk but state exists",
			key:  "net.ipv4.ip_forward",
			setup: func() {
				// No file on disk.
				stateData := managedStateJSON(
					"net.ipv4.ip_forward", "1",
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
				)
				mockEntry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				mockEntry.EXPECT().Value().Return(stateData)

				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(mockEntry, nil)
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				// No sysctl --system call since changed is false.
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.NoError(err)
				suite.False(result.Changed)
			},
		},
		{
			name: "when the config file cannot be read, the delete stops and restores nothing",
			key:  "net.ipv4.ip_forward",
			setup: func() {
				baseFs := memfs.New()
				suite.Require().NoError(baseFs.MkdirAll("/etc/sysctl.d", 0o755))
				suite.Require().NoError(baseFs.WriteFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
					[]byte("# before: 0\nnet.ipv4.ip_forward = 1\n"),
					0o644,
				))
				vfs := failfs.New(baseFs)
				suite.Require().NoError(vfs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					fp *failfs.FailParam,
				) error {
					if fn == avfs.FnOpenFile && strings.HasPrefix(fp.Path, "/etc/sysctl.d/") {
						return errors.New("permission denied")
					}

					return nil
				}))
				suite.provider = sysctl.NewLinuxProvider(
					suite.logger,
					vfs,
					managedfile.NewDebian(
						vfs,
						suite.mockStateKV,
						"file-state",
						suite.mockExec,
						testMachineID,
					),
					suite.mockExec,
				).WithDir(sysctl.ConfDir).WithHost(behavior.Host{Escalator: suite.mockEsc})
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.Nil(result)
				suite.ErrorContains(err, "sysctl delete: read "+
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf: permission denied")
			},
		},
		{
			name: "when Remove fails returns error",
			key:  "net.ipv4.ip_forward",
			setup: func() {
				baseFs := memfs.New()
				suite.Require().NoError(baseFs.MkdirAll("/etc/sysctl.d", 0o755))
				suite.Require().NoError(baseFs.WriteFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
					[]byte("net.ipv4.ip_forward = 1\n"),
					0o644,
				))
				vfs := failfs.New(baseFs)
				suite.Require().NoError(vfs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					_ *failfs.FailParam,
				) error {
					if fn == avfs.FnRemove {
						return errors.New("remove failed")
					}

					return nil
				}))
				suite.provider = sysctl.NewLinuxProvider(
					suite.logger,
					vfs,
					managedfile.NewDebian(
						vfs,
						suite.mockStateKV,
						"file-state",
						suite.mockExec,
						testMachineID,
					),
					suite.mockExec,
				).WithDir(sysctl.ConfDir).WithHost(behavior.Host{Escalator: suite.mockEsc})
				stateData := managedStateJSON(
					"net.ipv4.ip_forward", "1",
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
				)
				mockEntry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				mockEntry.EXPECT().Value().Return(stateData)

				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(mockEntry, nil)
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "remove file")
			},
		},
		{
			name: "when state put fails",
			key:  "net.ipv4.ip_forward",
			setup: func() {
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
					[]byte("net.ipv4.ip_forward = 1\n"),
					0o644,
				))
				stateData := managedStateJSON(
					"net.ipv4.ip_forward", "1",
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
				)
				mockEntry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				mockEntry.EXPECT().Value().Return(stateData)

				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(mockEntry, nil)
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(0), errors.New("kv put error"))
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.Error(err)
				suite.Nil(result)
				suite.Contains(err.Error(), "update state")
			},
		},
		{
			name: "when sysctl reload fails it fails",
			key:  "net.ipv4.ip_forward",
			setup: func() {
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
					[]byte("net.ipv4.ip_forward = 1\n"),
					0o644,
				))
				stateData := managedStateJSON(
					"net.ipv4.ip_forward", "1",
					"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf",
				)
				mockEntry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				mockEntry.EXPECT().Value().Return(stateData)

				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(mockEntry, nil)
				suite.mockStateKV.EXPECT().
					KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				suite.mockEsc.EXPECT().
					Escalate(gomock.Any(), "sysctl", "reload", gomock.Any()).
					Return(nil, errors.New("sysctl failed"))
			},
			validateFunc: func(
				result *sysctl.DeleteResult,
				err error,
			) {
				suite.Nil(result)
				suite.ErrorContains(err, "sysctl delete: reload: sysctl failed")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			tc.setup()

			result, err := suite.provider.Delete(
				internalbehavior.Record(suite.ctx, suite.steps),
				tc.key,
			)

			tc.validateFunc(result, err)
		})
	}
}

// failing is the provider on suite.memFs with every call fn makes on a path
// failing, so a test reaches the error it cannot set up on a real filesystem.
func (suite *LinuxPublicTestSuite) failing(
	fn avfs.FnVFS,
	path string,
) *sysctl.Linux {
	vfs := failfs.New(suite.memFs)
	suite.Require().
		NoError(vfs.SetFailFunc(func(_ avfs.VFSBase, f avfs.FnVFS, p *failfs.FailParam) error {
			if f == fn && p.Path == path {
				return errors.New("permission denied")
			}

			return nil
		}))

	return sysctl.NewLinuxProvider(
		suite.logger,
		vfs,
		managedfile.NewDebian(vfs, suite.mockStateKV, "file-state", suite.mockExec, testMachineID),
		suite.mockExec,
	).WithDir(sysctl.ConfDir).WithHost(behavior.Host{Escalator: suite.mockEsc})
}

// kernel gives the fake /proc/sys the parameters and values given.
func (suite *LinuxPublicTestSuite) kernel(
	params map[string]string,
) {
	for path, v := range params {
		suite.Require().NoError(suite.memFs.MkdirAll(path[:strings.LastIndex(path, "/")], 0o755))
		suite.Require().NoError(suite.memFs.WriteFile(path, []byte(v), 0o644))
	}
}

// manage records key as managed with value: its file in /etc/sysctl.d and
// a deployed record in the state store.
func (suite *LinuxPublicTestSuite) manage(
	key string,
	value string,
) {
	path := "/etc/sysctl.d/osapi-" + key + ".conf"
	suite.Require().NoError(suite.memFs.WriteFile(path, []byte(key+" = "+value+"\n"), 0o644))
	entry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
	entry.EXPECT().Value().Return(managedStateJSON(key, value, path)).AnyTimes()
	suite.mockStateKV.EXPECT().
		KVGet(gomock.Any(), "file-state", gomock.Any()).
		Return(entry, nil).
		AnyTimes()
}

func (suite *LinuxPublicTestSuite) TestList() {
	tests := []struct {
		name      string
		setup     func()
		want      []sysctl.Entry
		wantErr   string
		wantSteps string
	}{
		{
			name: "when the kernel has parameters and osapi manages one",
			setup: func() {
				suite.kernel(map[string]string{
					"/proc/sys/kernel/panic":                 "0\n",
					"/proc/sys/net/ipv4/ip_forward":          "1\n",
					"/proc/sys/net/ipv4/ping_group_range":    "0\t2147483647\n",
					"/proc/sys/net/ipv4/conf/all/forwarding": "1\n",
				})
				suite.manage("net.ipv4.ip_forward", "1")
			},
			want: []sysctl.Entry{
				{Key: "kernel.panic", Value: "0"},
				{Key: "net.ipv4.conf.all.forwarding", Value: "1"},
				{Key: "net.ipv4.ip_forward", Value: "1", Managed: true},
				{Key: "net.ipv4.ping_group_range", Value: "0 2147483647"},
			},
		},
		{
			name: "when /proc/sys is missing, only what osapi manages is listed",
			setup: func() {
				suite.manage("vm.swappiness", "10")
			},
			want: []sysctl.Entry{{Key: "vm.swappiness", Value: "10", Managed: true}},
		},
		{
			name: "when osapi's directory does not exist, nothing is managed",
			setup: func() {
				suite.Require().NoError(suite.memFs.RemoveAll("/etc/sysctl.d"))
				suite.kernel(map[string]string{"/proc/sys/kernel/panic": "0\n"})
			},
			want: []sysctl.Entry{{Key: "kernel.panic", Value: "0"}},
		},
		{
			name: "when files osapi did not write and directories are there, they are not managed",
			setup: func() {
				suite.kernel(map[string]string{"/proc/sys/kernel/panic": "10\n"})
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/99-local.conf",
					[]byte("kernel.panic = 10\n"),
					0o644,
				))
				suite.Require().NoError(suite.memFs.MkdirAll("/etc/sysctl.d/osapi-archive", 0o755))
			},
			want: []sysctl.Entry{{Key: "kernel.panic", Value: "10"}},
		},
		{
			name: "when a file has the name of osapi and no record, it is not managed and its read is no failed step",
			setup: func() {
				suite.kernel(map[string]string{"/proc/sys/vm/swappiness": "60\n"})
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-vm.swappiness.conf",
					[]byte("vm.swappiness = 10\n"),
					0o644,
				))
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			want:      []sysctl.Entry{{Key: "vm.swappiness", Value: "60"}},
			wantSteps: "managedfile status",
		},
		{
			name: "when a parameter cannot be read, it is left out",
			setup: func() {
				suite.kernel(map[string]string{
					"/proc/sys/kernel/panic":   "0\n",
					"/proc/sys/kernel/cad_pid": "1\n",
				})
				suite.provider = suite.failing(avfs.FnReadFile, "/proc/sys/kernel/cad_pid")
			},
			want: []sysctl.Entry{{Key: "kernel.panic", Value: "0"}},
		},
		{
			name: "when /proc/sys cannot be read",
			setup: func() {
				suite.kernel(map[string]string{"/proc/sys/kernel/panic": "0\n"})
				suite.provider = suite.failing(avfs.FnWalkDir, "/proc/sys")
			},
			wantErr: "sysctl list",
		},
		{
			name: "when osapi's directory cannot be read",
			setup: func() {
				suite.provider = suite.failing(avfs.FnReadDir, "/etc/sysctl.d")
			},
			wantErr: "sysctl list",
		},
		{
			name: "when the record store cannot be read, it fails",
			setup: func() {
				suite.kernel(map[string]string{"/proc/sys/vm/swappiness": "10\n"})
				suite.Require().NoError(suite.memFs.WriteFile(
					"/etc/sysctl.d/osapi-vm.swappiness.conf",
					[]byte("vm.swappiness = 10\n"),
					0o644,
				))
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, errors.New("nats: timeout"))
			},
			wantErr: "sysctl list: read state: nats: timeout",
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			if tc.setup != nil {
				tc.setup()
			}

			got, err := suite.provider.List(
				internalbehavior.Record(context.Background(), suite.steps),
			)

			if tc.wantSteps != "" {
				suite.Equal(tc.wantSteps, types.FormatSteps(suite.steps.Wire()))
			}
			if tc.wantErr != "" {
				suite.ErrorContains(err, tc.wantErr)

				return
			}
			suite.Require().NoError(err)
			suite.Equal(tc.want, got)
		})
	}
}

func (suite *LinuxPublicTestSuite) TestGet() {
	tests := []struct {
		name      string
		setup     func()
		key       string
		want      *sysctl.Entry
		wantErr   string
		wantSteps string
	}{
		{
			name: "when osapi manages it, the kernel's value is returned",
			setup: func() {
				suite.kernel(map[string]string{"/proc/sys/vm/swappiness": "30\n"})
				suite.manage("vm.swappiness", "10")
			},
			key:  "vm.swappiness",
			want: &sysctl.Entry{Key: "vm.swappiness", Value: "30", Managed: true},
		},
		{
			name: "when osapi does not manage it, the read of its record is no failed step",
			setup: func() {
				suite.kernel(map[string]string{"/proc/sys/vm/swappiness": "60\n"})
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			key:       "vm.swappiness",
			want:      &sysctl.Entry{Key: "vm.swappiness", Value: "60"},
			wantSteps: "managedfile status",
		},
		{
			name: "when the kernel's value cannot be read",
			setup: func() {
				suite.kernel(map[string]string{"/proc/sys/kernel/cad_pid": "1\n"})
				suite.mockStateKV.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
				suite.provider = suite.failing(avfs.FnReadFile, "/proc/sys/kernel/cad_pid")
			},
			key:     "kernel.cad_pid",
			wantErr: "permission denied",
		},
		{
			name: "when the record cannot be read",
			setup: func() {
				entry := jobmocks.NewMockKeyValueEntry(suite.ctrl)
				entry.EXPECT().Value().Return([]byte("not json"))
				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(entry, nil)
			},
			key: "vm.swappiness",
			wantErr: `sysctl entry "vm.swappiness": ` +
				`/etc/sysctl.d/osapi-vm.swappiness.conf: record unreadable`,
		},
		{
			name: "when the record store cannot be read, it fails",
			setup: func() {
				suite.kernel(map[string]string{"/proc/sys/vm/swappiness": "60\n"})
				suite.mockStateKV.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, errors.New("nats: timeout"))
			},
			key:     "vm.swappiness",
			wantErr: `sysctl entry "vm.swappiness": read state: nats: timeout`,
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			if tc.setup != nil {
				tc.setup()
			}

			got, err := suite.provider.Get(
				internalbehavior.Record(context.Background(), suite.steps),
				tc.key,
			)

			if tc.wantSteps != "" {
				suite.Equal(tc.wantSteps, types.FormatSteps(suite.steps.Wire()))
			}
			if tc.wantErr != "" {
				suite.ErrorContains(err, tc.wantErr)

				return
			}
			suite.Require().NoError(err)
			suite.Equal(tc.want, got)
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}
