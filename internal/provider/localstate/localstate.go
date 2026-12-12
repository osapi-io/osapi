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

// Package localstate is a provider.FileState that keeps each record in a
// file on the host, for a host with no NATS, such as one that osapi install
// sets up before NATS exists. The agent uses the file-state bucket, not this.
package localstate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"
	"time"

	"github.com/avfs/avfs"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/provider"
)

// DefaultDir is the directory of the records on a host.
const DefaultDir = "/var/lib/osapi/state"

// The modes of the directories and of each record: only root reads them.
const (
	dirMode  fs.FileMode = 0o700
	fileMode fs.FileMode = 0o600
)

// name is a bucket or a key that a record may have: a letter, a digit, a
// dot, an underscore or a hyphen. path also refuses "." and "..". Thus a
// name cannot make a path outside its bucket.
var name = pattern.New(`^[A-Za-z0-9._-]+$`)

// ErrName is a bucket or a key that name refuses.
var ErrName = errors.New("a bucket or a key has only letters, digits, '.', '_' and '-'")

// Store keeps the records of each bucket in dir.
type Store struct {
	fs  avfs.VFS
	dir string
	now func() time.Time
	// mu keeps one read-and-write of a revision at a time.
	mu sync.Mutex
}

var _ provider.FileState = (*Store)(nil)

// New is a Store of the records in dir on fs.
func New(
	fs avfs.VFS,
	dir string,
) *Store {
	return &Store{fs: fs, dir: dir, now: time.Now}
}

// record is a record as its file holds it.
type record struct {
	Value    []byte    `json:"value"`
	Revision uint64    `json:"revision"`
	Created  time.Time `json:"created"`
}

// path is the file of key in bucket.
func (s *Store) path(
	bucket string,
	key string,
) (string, error) {
	for _, n := range []string{bucket, key} {
		if !name.MatchString(n) || n == "." || n == ".." {
			return "", fmt.Errorf("%q: %w", n, ErrName)
		}
	}

	return filepath.Join(s.dir, bucket, key), nil
}

// read is the record in the file p, or jetstream.ErrKeyNotFound.
func (s *Store) read(
	p string,
) (record, error) {
	data, err := s.fs.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return record{}, jetstream.ErrKeyNotFound
	}
	if err != nil {
		return record{}, fmt.Errorf("read the record %s: %w", p, err)
	}
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		return record{}, fmt.Errorf("read the record %s: %w", p, err)
	}

	return r, nil
}

// KVGet is the record of key in bucket, or jetstream.ErrKeyNotFound.
func (s *Store) KVGet(
	_ context.Context,
	bucket string,
	key string,
) (jetstream.KeyValueEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.path(bucket, key)
	if err != nil {
		return nil, err
	}
	r, err := s.read(p)
	if err != nil {
		return nil, err
	}

	return entry{bucket: bucket, key: key, r: r}, nil
}

// KVPut writes value as the record of key in bucket, with the next
// revision, and returns that revision.
func (s *Store) KVPut(
	ctx context.Context,
	bucket string,
	key string,
	value []byte,
) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.path(bucket, key)
	if err != nil {
		return 0, err
	}
	r, err := s.read(p)
	if err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
		return 0, err
	}
	if err := s.fs.MkdirAll(filepath.Dir(p), dirMode); err != nil {
		return 0, fmt.Errorf("make the directory of %s: %w", p, err)
	}
	next := record{Value: value, Revision: r.Revision + 1, Created: s.now().UTC()}
	//nolint:errcheck // a record of a byte slice, an int and a time marshals with no error
	data, _ := json.Marshal(next)
	if err := atomicfile.Write(ctx, s.fs, p, data, fileMode); err != nil {
		return 0, fmt.Errorf("write the record %s: %w", p, err)
	}

	return next.Revision, nil
}

// entry is a record as jetstream.KeyValueEntry.
type entry struct {
	bucket string
	key    string
	r      record
}

func (e entry) Bucket() string                  { return e.bucket }
func (e entry) Key() string                     { return e.key }
func (e entry) Value() []byte                   { return e.r.Value }
func (e entry) Revision() uint64                { return e.r.Revision }
func (e entry) Created() time.Time              { return e.r.Created }
func (e entry) Delta() uint64                   { return 0 }
func (e entry) Operation() jetstream.KeyValueOp { return jetstream.KeyValuePut }
