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

// Package store is the vault type acme.store: a backend that keeps
// the secrets of the fleet.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/vault"
)

// Config is the config block of a vault of acme.store.
type Config struct {
	// Dir is the directory that keeps each secret as a file.
	Dir string `mapstructure:"dir" validate:"required" doc:"The absolute path of the directory that keeps each secret as one file of mode 0600."`
}

// Type is the definition of acme.store.
var Type = vault.Register(vault.Define(
	"acme.store",
	"Each secret as one file of mode 0600 in the directory of its config block.",
	Check,
	Open,
))

// Check refuses a directory that is not absolute. The struct rule refuses
// an empty one.
func Check(
	c Config,
) error {
	if c.Dir != "" && !filepath.IsAbs(c.Dir) {
		return errors.New("dir is not absolute: give the full path of the directory")
	}

	return nil
}

// Open is a vault of c. It does not read the directory: each call does.
func Open(
	_ context.Context,
	c Config,
	_ vault.Env,
) (vault.Vault, error) {
	return &Vault{dir: c.Dir}, nil
}

// Vault keeps each secret of one vault as a file in its directory.
type Vault struct {
	dir string
}

// record is a secret in its file: its version, when it changed, who
// changed it, and its value.
type record struct {
	Version uint64    `json:"version"`
	Changed time.Time `json:"changed"`
	By      string    `json:"by,omitempty"`
	Value   []byte    `json:"value"`
}

// meta is the metadata of r, the record of key.
func (r record) meta(
	key string,
) vault.Meta {
	return vault.Meta{Key: key, Version: r.Version, Changed: r.Changed, By: r.By}
}

// read is the record of key, or vault.ErrNotFound.
func (v *Vault) read(
	key string,
) (record, error) {
	data, err := os.ReadFile(filepath.Join(v.dir, key))
	if errors.Is(err, fs.ErrNotExist) {
		return record{}, vault.ErrNotFound
	}
	if err != nil {
		return record{}, err
	}
	var r record

	return r, json.Unmarshal(data, &r)
}

// Get is the value of key and its metadata.
func (v *Vault) Get(
	_ context.Context,
	key string,
) ([]byte, vault.Meta, error) {
	r, err := v.read(key)
	if err != nil {
		return nil, vault.Meta{}, err
	}

	return r.Value, r.meta(key), nil
}

// Meta is the metadata of key, without its value.
func (v *Vault) Meta(
	_ context.Context,
	key string,
) (vault.Meta, error) {
	r, err := v.read(key)
	if err != nil {
		return vault.Meta{}, err
	}

	return r.meta(key), nil
}

// Put writes value as the next version of key.
func (v *Vault) Put(
	ctx context.Context,
	key string,
	value []byte,
) (vault.Meta, error) {
	r, err := v.read(key)
	if err != nil && !errors.Is(err, vault.ErrNotFound) {
		return vault.Meta{}, err
	}
	r = record{Version: r.Version + 1, Changed: time.Now().UTC(), By: vault.Actor(ctx), Value: value}
	data, err := json.Marshal(r)
	if err != nil {
		return vault.Meta{}, err
	}
	if err := os.WriteFile(filepath.Join(v.dir, key), data, 0o600); err != nil {
		return vault.Meta{}, err
	}

	return r.meta(key), nil
}

// Delete deletes key.
func (v *Vault) Delete(
	_ context.Context,
	key string,
) error {
	err := os.Remove(filepath.Join(v.dir, key))
	if errors.Is(err, fs.ErrNotExist) {
		return vault.ErrNotFound
	}

	return err
}

// List is the metadata of each key, sorted by key, as the directory sorts
// its files.
func (v *Vault) List(
	_ context.Context,
) ([]vault.Meta, error) {
	files, err := os.ReadDir(v.dir)
	if err != nil {
		return nil, err
	}
	out := []vault.Meta{}
	for _, f := range files {
		r, err := v.read(f.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, r.meta(f.Name()))
	}

	return out, nil
}
