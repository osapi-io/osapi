//go:build scale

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

// The scale test runs N simulated agents, with the consumer code of the
// agent, against one NATS server in the test process. It measures the
// consumers of the stream, the heap and the goroutines of the server, and
// the latency of a job to one host, to _any and to _all. just scale-test
// runs it; CI does not.
package agent_test

import (
	"bufio"
	"bytes"
	"context"
	"flag"
	"fmt"
	"log/slog"
	"runtime"
	"runtime/metrics"
	"runtime/pprof"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/agent"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/cli/commands/agentcmd"
	"github.com/osapi-io/osapi/internal/cli/commands/natsserver"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// scaleAgents is the number of simulated agents.
var scaleAgents = flag.Int("agents", 1000, "the number of simulated agents")

// scaleRuns is the number of jobs of each target whose latency the test
// measures.
const scaleRuns = 5

type ScalePublicTestSuite struct {
	suite.Suite
}

func (s *ScalePublicTestSuite) TestScale() {
	tests := []struct {
		name   string
		agents int
		labels map[string]string
		// validateFunc gets the number of hosts that ran the job of each
		// target.
		validateFunc func(ran map[string]int)
	}{
		{
			name:   "when agents with three labels consume from one NATS server",
			agents: *scaleAgents,
			labels: map[string]string{"group": "web", "env": "prod", "zone": "a"},
			validateFunc: func(ran map[string]int) {
				s.Equal(map[string]int{"one host": 1, "_any": 1, "_all": *scaleAgents}, ran)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			quiet := slog.New(slog.DiscardHandler)

			ns, err := server.NewServer(&server.Options{
				Host: "127.0.0.1", Port: -1, JetStream: true, StoreDir: s.T().TempDir(),
				NoLog: true, NoSigs: true,
			})
			s.Require().NoError(err)
			ns.Start()
			defer ns.Shutdown()
			s.Require().True(ns.ReadyForConnections(10 * time.Second))

			cfg := config.Config{NATS: natsserver.Defaults, Agent: agentcmd.Defaults}
			cfg.Agent.Labels = tt.labels
			conn := config.NATSConnection{
				URLs: []string{ns.ClientURL()}, Auth: config.NATSAuth{Type: "none"},
			}
			s.Require().NoError(bus.Prepare(ctx, quiet, &natsclient.Options{
				URLs: conn.URLs, Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth},
				Name: "scale-setup",
			}, "", cfg.NATS))
			controller, err := client.Connect(ctx, quiet, conn, bus.RoleController,
				cfg.NATS, time.Minute, nil, nil)
			s.Require().NoError(err)
			js, err := controller.NATS.JetStream()
			s.Require().NoError(err)
			stream := cfg.NATS.Stream.Name
			before := measure()

			// Each agent has its own connection, as on a host.
			agents := make([]*agent.Agent, tt.agents)
			names := map[string]bool{}
			for i := range agents {
				conn.ClientName = fmt.Sprintf("scale-agent-%04d", i)
				c, err := client.Connect(ctx, quiet, conn, bus.RoleAgent,
					cfg.NATS, time.Minute, nil, nil)
				s.Require().NoError(err)
				a := newTestAgent(newTestAgentParams{
					appConfig: cfg, logger: quiet, jobClient: c.Jobs,
					streamName: stream, natsClient: c.NATS,
				})
				id := fmt.Sprintf("m%04d", i)
				agent.SetAgentMachineID(a, id)
				agent.SetAgentHostname(a, fmt.Sprintf("host-%04d", i))
				agent.SetAgentState(a, types.AgentReady)
				c.Jobs.SetPKISigner(agent.GetAgentPKIManager(a))
				c.Jobs.SetMachineID(id)
				for _, kind := range []types.JobType{types.JobTypeQuery, types.JobTypeModify} {
					for _, name := range agent.ExportJobConsumers(a, id, kind) {
						names[name] = true
					}
				}
				agents[i] = a
			}

			start := time.Now()
			for i, a := range agents {
				for _, kind := range []types.JobType{types.JobTypeQuery, types.JobTypeModify} {
					agent.ExportConsumeJobs(ctx, a, fmt.Sprintf("m%04d", i), kind)
				}
			}
			s.Require().Eventually(func() bool {
				info, err := js.Stream(ctx, stream)
				if err != nil {
					return false
				}
				st, err := info.Info(ctx)

				return err == nil && st.State.Consumers == len(names)
			}, 10*time.Minute, 100*time.Millisecond)
			made := time.Since(start)
			// Each consumer of each agent waits with its first fetch.
			time.Sleep(5 * time.Second)
			after := measure()

			s.T().Logf("agents %d, consumers %d, made in %s", tt.agents, len(names),
				made.Round(time.Millisecond))
			s.T().Logf("heap of the process %s, of the NATS server about %s",
				mib(after.heap-before.heap), mib(after.natsHeap-before.natsHeap))
			s.T().Logf("goroutines of the process %d, of the NATS server %d",
				after.goroutines-before.goroutines, after.natsGoroutines-before.natsGoroutines)

			ran := map[string]int{}
			for _, target := range []struct {
				name    string
				subject string
				want    int
			}{
				{name: "one host", subject: "jobs.query.host.m0000", want: 1},
				{name: "_any", subject: "jobs.query._any", want: 1},
				{name: "_all", subject: "jobs.query._all", want: tt.agents},
			} {
				took := make([]time.Duration, 0, scaleRuns)
				for run := range scaleRuns {
					d, n := s.sendJob(ctx, controller.NATS, fmt.Sprintf("%s-%d", target.name, run),
						target.subject, target.want)
					took = append(took, d)
					ran[target.name] = max(ran[target.name], n)
				}
				slices.Sort(took)
				s.T().Logf("%s: p50 %s, max %s, hosts that ran it %d", target.name,
					took[len(took)/2].Round(time.Millisecond),
					took[len(took)-1].Round(time.Millisecond), ran[target.name])
			}
			tt.validateFunc(ran)
		})
	}
}

// sendJob sends the job id on subject, as the controller does, and returns
// the time until want hosts answered and the number of hosts that answered
// in two more seconds.
func (s *ScalePublicTestSuite) sendJob(
	ctx context.Context,
	nc *natsclient.Client,
	id string,
	subject string,
	want int,
) (time.Duration, int) {
	id = strings.NewReplacer("_", "", " ", "-").Replace(id)
	updates, err := nc.KVWatch(ctx, "job-queue", "responses."+id+".>", jetstream.UpdatesOnly())
	s.Require().NoError(err)
	_, err = nc.KVPut(ctx, "job-queue", "jobs."+id, signedJob(fmt.Sprintf(
		`{"id":%q,"subject":%q,"operation":{"type":"network.ping.do","data":{"address":"192.0.2.1"}}}`,
		id,
		subject,
	)))
	s.Require().NoError(err)

	start := time.Now()
	s.Require().NoError(nc.Publish(ctx, subject, []byte(id)))
	var took time.Duration
	hosts := map[string]bool{}
	deadline := time.After(2 * time.Minute)
	for took == 0 || time.Since(start) < took+2*time.Second {
		select {
		case e := <-updates:
			if e != nil {
				hosts[e.Key()] = true
			}
			if took == 0 && len(hosts) >= want {
				took = time.Since(start)
			}
		case <-time.After(100 * time.Millisecond):
		case <-deadline:
			s.FailNow("the hosts did not answer", "%s: %d of %d", id, len(hosts), want)
		}
	}

	return took, len(hosts)
}

// usage is what the process uses at one time.
type usage struct {
	heap, natsHeap             int64
	goroutines, natsGoroutines int
}

// natsFrame is in each stack of the code of the NATS server.
const natsFrame = "nats-server/v2/server."

// measure is the usage of the process after a GC: its live heap, the part
// of the heap profile that the NATS server allocated, and its goroutines.
func measure() usage {
	runtime.GC()
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(sample)
	u := usage{heap: int64(sample[0].Value.Uint64()), goroutines: runtime.NumGoroutine()}

	// A record of the heap profile is "<objects>: <bytes> [...] @ ...",
	// then its frames. The profile samples, so the part of the NATS server
	// is its part of the sampled bytes.
	var all, nats int64
	each(pprof.Lookup("heap"), func(head string, frames string) {
		var objects, bytes int64
		if _, err := fmt.Sscanf(head, "%d: %d", &objects, &bytes); err != nil {
			return
		}
		all += bytes
		if strings.Contains(frames, natsFrame) {
			nats += bytes
		}
	})
	if all > 0 {
		u.natsHeap = u.heap * nats / all
	}
	// A record of the goroutine profile is "<count> @ ...", then its frames.
	each(pprof.Lookup("goroutine"), func(head string, frames string) {
		var n int
		if _, err := fmt.Sscanf(head, "%d @", &n); err == nil &&
			strings.Contains(frames, natsFrame) {
			u.natsGoroutines += n
		}
	})

	return u
}

// each calls fn with the head line and the frames of each record of p.
func each(
	p *pprof.Profile,
	fn func(head string, frames string),
) {
	var b bytes.Buffer
	//nolint:errcheck // a write to a buffer does not fail
	_ = p.WriteTo(&b, 1)
	var head string
	var frames strings.Builder
	scan := bufio.NewScanner(&b)
	for scan.Scan() {
		line := scan.Text()
		switch {
		case strings.Contains(line, " @ "):
			if head != "" {
				fn(head, frames.String())
			}
			head = line
			frames.Reset()
		default:
			frames.WriteString(line)
		}
	}
	if head != "" {
		fn(head, frames.String())
	}
}

// mib is n bytes in MiB.
func mib(
	n int64,
) string {
	return fmt.Sprintf("%.0f MiB", float64(n)/(1<<20))
}

func TestScalePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ScalePublicTestSuite))
}
