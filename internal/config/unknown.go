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
	"log/slog"
	"slices"
	"strings"

	"github.com/spf13/viper"
)

// Unknown is a problem for each key of the file at path that osapi does not
// have: a key that is not a key of osapi, a key under one of the type map,
// such as a label, or a section of keys. A file that it cannot read has
// none, because Check reports it.
func Unknown(
	path string,
) []Problem {
	f := viper.New()
	f.SetConfigFile(path)
	f.SetConfigType("yaml")
	if f.ReadInConfig() != nil {
		return nil
	}
	keys := Keys()
	has := func(name string) bool {
		return slices.ContainsFunc(keys, func(k Key) bool {
			return k.Name == name ||
				strings.HasPrefix(k.Name, name+".") ||
				k.Type == "map" && strings.HasPrefix(name, k.Name+".")
		})
	}
	var out []Problem
	for _, name := range f.AllKeys() {
		if !has(name) {
			out = append(out, Problem{
				Rule:    RuleKey,
				Key:     name,
				Message: "osapi has no key " + name,
				Fix:     Checks.Fix(RuleKey),
			})
		}
	}
	slices.SortFunc(
		out,
		func(a, b Problem) int { return strings.Compare(a.Key, b.Key) },
	)

	return out
}

// WarnUnknown logs a warning for each key of the file at path that osapi does
// not have. A start calls it and goes on: if a release drops a key, each
// agent that has the key must still start after the upgrade.
func WarnUnknown(
	log *slog.Logger,
	path string,
) {
	for _, p := range Unknown(path) {
		log.Warn("the config has a key that osapi does not have, and ignores it",
			slog.String("key", p.Key),
			slog.String("config_file", path),
			slog.String("fix", p.Fix),
		)
	}
}
