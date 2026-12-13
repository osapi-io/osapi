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

package config

import (
	"errors"
	"fmt"
	"net/url"

	"github.com/spf13/viper"
)

// AllKVBuckets returns all KV bucket configurations declared in the NATS
// config. Each entry carries a human-readable name and the bucket name from
// config. Entries with an empty Bucket field are still included so that
// callers can filter by their own policy.
func (n NATS) AllKVBuckets() []KVBucketInfo {
	return []KVBucketInfo{
		{Name: "job-queue", Key: "nats.kv.bucket", Bucket: n.KV.Bucket},
		{Name: "registry", Key: "nats.registry.bucket", Bucket: n.Registry.Bucket},
		{Name: "facts", Key: "nats.facts.bucket", Bucket: n.Facts.Bucket},
		{Name: "state", Key: "nats.state.bucket", Bucket: n.State.Bucket},
		{Name: "file-state", Key: "nats.file_state.bucket", Bucket: n.FileState.Bucket},
		{Name: "enrollment", Key: "nats.enrollment.bucket", Bucket: n.Enrollment.Bucket},
		{Name: "secrets", Key: "nats.secrets.bucket", Bucket: n.Secrets.Bucket},
		{Name: "reconcile", Key: "nats.reconcile.bucket", Bucket: n.Reconcile.Bucket},
		{Name: "cluster", Key: "nats.cluster.bucket", Bucket: n.Cluster.Bucket},
	}
}

// AllObjectStoreBuckets returns all Object Store bucket configurations
// declared in the NATS config. Entries with an empty Bucket field are still
// included so that callers can filter by their own policy.
func (n NATS) AllObjectStoreBuckets() []ObjectStoreBucketInfo {
	return []ObjectStoreBucketInfo{
		{Name: "file-objects", Key: "nats.objects.bucket", Bucket: n.Objects.Bucket},
	}
}

// ReplicasKey is the default of each key of ReplicaKeys: the replicas of
// each stream and bucket of osapi that sets none of its own, so that an
// admin of a cluster sets one key, not thirteen. A bucket that keeps one
// replica stops when its server stops, and nothing shows it until then.
const ReplicasKey = "nats.replicas"

// ReplicaKeys are the replicas of each stream and bucket of osapi, whose
// default is ReplicasKey.
var ReplicaKeys = []string{
	"nats.stream.replicas", "nats.kv.replicas", "nats.dlq.replicas",
	"nats.audit.replicas", "nats.registry.replicas", "nats.facts.replicas",
	"nats.state.replicas", "nats.objects.replicas", "nats.file_state.replicas",
	"nats.secrets.replicas", "nats.enrollment.replicas", "nats.reconcile.replicas",
	"nats.cluster.replicas",
}

// defaultReplicas gives the value of ReplicasKey in v to each key of
// ReplicaKeys that v does not set, as its default. Thus config get and
// config list show the value in effect, and the config has it.
func defaultReplicas(
	v *viper.Viper,
) {
	replicas := v.Get(ReplicasKey)
	for _, key := range ReplicaKeys {
		if !v.IsSet(key) {
			v.SetDefault(key, replicas)
		}
	}
}

// sharedBucket returns an error when two settings name the same bucket. Each
// role keeps its own keys, and a shared bucket mixes them: the job queue
// would list registrations as jobs, for example. An unset bucket is a role
// that is off, and is not compared. An Object Store bucket is compared only
// with the other Object Store buckets, because NATS keeps the two kinds in
// different streams.
func (n NATS) sharedBucket() error {
	kv := n.AllKVBuckets()
	keys, buckets := make([]string, 0, len(kv)), make([]string, 0, len(kv))
	for _, b := range kv {
		keys, buckets = append(keys, b.Key), append(buckets, b.Bucket)
	}
	if err := sharedName(keys, buckets); err != nil {
		return err
	}

	objects := n.AllObjectStoreBuckets()
	keys, buckets = make([]string, 0, len(objects)), make([]string, 0, len(objects))
	for _, b := range objects {
		keys, buckets = append(keys, b.Key), append(buckets, b.Bucket)
	}

	return sharedName(keys, buckets)
}

// sharedName returns an error for the first bucket that two keys name.
func sharedName(
	keys []string,
	buckets []string,
) error {
	seen := map[string]string{}
	for i, bucket := range buckets {
		if bucket == "" {
			continue
		}
		if key, ok := seen[bucket]; ok {
			return fmt.Errorf(
				"%s and %s are both %q: each needs its own bucket",
				key, keys[i], bucket,
			)
		}
		seen[bucket] = keys[i]
	}

	return nil
}

// Hosts are the hosts of the URLs of the connection, in their order. A URL
// that does not parse has no host here: the validation refuses it.
func (n NATSConnection) Hosts() []string {
	hosts := make([]string, 0, len(n.URLs))
	for _, raw := range n.URLs {
		if u, err := url.Parse(raw); err == nil {
			hosts = append(hosts, u.Hostname())
		}
	}

	return hosts
}

// natsURLs returns an error when a list of NATS URLs does not agree: each
// URL of a connection has one scheme, tls:// goes with its tls.enabled, and
// a URL has no user and no password, because the credentials are in auth.
// The URLs of the join have one scheme too, which the join string carries
// once.
func (c Config) natsURLs() error {
	var errs []error
	for _, l := range []struct {
		key  string
		urls []string
		tls  *bool
	}{
		{"controller.nats.urls", c.Controller.NATS.URLs, &c.Controller.NATS.TLS.Enabled},
		{"agent.nats.urls", c.Agent.NATS.URLs, &c.Agent.NATS.TLS.Enabled},
		{"controller.join.urls", c.Controller.Join.URLs, nil},
	} {
		first := ""
		for _, raw := range l.urls {
			u, err := url.Parse(raw)
			if err != nil {
				// The url rule of the key reports it.
				continue
			}
			scheme := u.Scheme
			switch {
			case u.User != nil:
				// The error names the host, never the user and the password.
				errs = append(errs, fmt.Errorf(
					"%s: the URL of %s has a user: give the credentials in auth", l.key, u.Host))
			case first != "" && scheme != first:
				errs = append(errs, fmt.Errorf(
					"%s: %s has the scheme %s, and the list has %s", l.key, raw, scheme, first))
			case l.tls != nil && (scheme == "tls") != *l.tls:
				errs = append(errs, fmt.Errorf(
					"%s: %s and tls.enabled: %t do not agree", l.key, raw, *l.tls))
			}
			if first == "" {
				first = scheme
			}
		}
	}

	return errors.Join(errs...)
}
