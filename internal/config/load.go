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
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/spf13/cast"
	"github.com/spf13/viper"

	// The permission rule of a custom role's permissions.
	_ "github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/validation"
)

// Where a key's value came from, highest precedence first.
const (
	SourceEnv     = "env"
	SourceFile    = "file"
	SourceDefault = "default"
	SourceUnset   = "unset"
)

// Load reads the config file at path into v and c, with every key's default
// and environment variable applied, then checks it. It is what each
// process runs: a missing file or a value that breaks a rule is an error,
// with the rule of the first problem and the message of each. A key that
// osapi does not have is not: a start warns of it with WarnUnknown.
func Load(
	v *viper.Viper,
	path string,
	c *Config,
) error {
	if err := read(v, path, c); err != nil {
		return err
	}

	return firstProblem(c)
}

// LoadOptional is Load, but a missing file is the defaults, for a command
// that a person runs before the file exists, such as osapi cluster apply.
func LoadOptional(
	v *viper.Viper,
	path string,
	c *Config,
) error {
	if _, err := Read(v, path, c); err != nil {
		return err
	}

	return firstProblem(c)
}

// firstProblem is the rules that c breaks, as one error with the rule of the
// first and the message of each, or nil.
func firstProblem(
	c *Config,
) error {
	problems := Validate(context.Background(), c)
	if len(problems) == 0 {
		// Each key that the process makes from now on is of this suite.
		return pki.UseSuite(c.Crypto.Suite)
	}

	return &Error{Rule: problems[0].Rule, Err: joined(problems)}
}

// Check reads the config file at path into v and c as Load does, and returns
// every problem, each with its rule and fix, not only the first: each key of
// the file that osapi does not have, then each rule that c breaks. It is
// what osapi config validate runs. A file that cannot be read or parsed is
// one problem, because nothing after it can be checked.
func Check(
	ctx context.Context,
	v *viper.Viper,
	path string,
	c *Config,
) []Problem {
	if err := read(v, path, c); err != nil {
		return withFixes([]Problem{{Rule: RuleOf(err), Message: err.Error()}})
	}

	return append(Unknown(path), Validate(ctx, c)...)
}

// CheckData is Check for data, the content of a config file of YAML that is
// not written yet, such as the file of a component that the install writes
// from the Cluster spec, or the config of a host that osapi cluster validate
// builds. It applies each default, as a start does, but no environment
// variable. The rule file is of a file on the host, so it does not run.
func CheckData(
	ctx context.Context,
	data []byte,
) []Problem {
	c, err := Decode(data)
	if err != nil {
		return withFixes([]Problem{{Rule: RuleParse, Message: err.Error()}})
	}

	return append(UnknownData(data), Validate(ctx, &c)...)
}

// Decode is the config of data, the content of a config file of YAML, with
// each default and no environment variable, and the settings of each
// behavior and endpoint group in it. It does not check it, and it gives no
// owner its settings.
func Decode(
	data []byte,
) (Config, error) {
	v := viper.New()
	v.SetConfigType("yaml")
	for _, k := range keysFn() {
		if k.Default != nil {
			v.SetDefault(k.Name, k.Default)
		}
	}
	var c Config
	if err := v.ReadConfig(bytes.NewReader(data)); err != nil {
		return c, err
	}
	defaultReplicas(v)
	if err := v.Unmarshal(&c, decodeHook()); err != nil {
		return c, err
	}
	settings, err := settingsOf(v)
	c.settings = settings

	return c, err
}

// Settings is the settings of the behavior or the endpoint group whose key
// is key, such as behaviors.managedfile, as Read or Decode gave them to c,
// or nil when c has none.
func (c Config) Settings(
	key string,
) any {
	return c.settings[key]
}

// DefaultFile is the config file that osapi reads when -f and
// OSAPI_OSAPIFILE name none.
//
//hiddendefault:allow the default of the flag --osapi-file, which --help shows
const DefaultFile = "/etc/osapi/osapi.yaml"

// read is Read, with a missing file as an error, but the default file: a
// host with no /etc/osapi/osapi.yaml runs on the defaults, as each key has
// one, while a file that -f names and that is not there is a typo.
func read(
	v *viper.Viper,
	path string,
	c *Config,
) error {
	found, err := Read(v, path, c)
	if err != nil {
		return err
	}
	if !found && path != DefaultFile {
		return broke(RuleFile, fmt.Errorf("read %s: %w", path, os.ErrNotExist))
	}

	return nil
}

// Validate is each rule that c, as read, breaks, with its fix: each value
// against its validate tag, each setting of a behavior and an endpoint group
// against its tag, the vaults, the references, the buckets and the URLs of
// NATS. It is the one check of a config: of a start, of osapi config
// validate, of the install of a config from the Cluster spec and of osapi
// cluster validate. The settings are those that c has, or, for a config that
// Read and Decode did not make, those of each owner.
func Validate(
	ctx context.Context,
	c *Config,
) []Problem {
	var problems []Problem
	v := validation.Instance()
	if err := registerValidatorsFn(v); err != nil {
		problems = append(problems, Problem{Rule: RuleValue, Message: err.Error()})
	} else if err := v.Struct(*c); err != nil {
		// A reference passes the rule of its key when it is resolved.
		refs := referenceKeys(c)
		for _, p := range valueProblems(ctx, err, RuleValue, reflect.TypeOf(*c), "") {
			if !refs[p.Key] {
				problems = append(problems, p)
			}
		}
	}
	for _, o := range settingsOwners() {
		if o.SettingsType() == nil {
			continue
		}
		settings := o.CurrentSettings()
		if s, ok := c.settings[o.SettingsKey()]; ok {
			settings = s
		}
		if err := v.Struct(settings); err != nil {
			problems = append(problems,
				valueProblems(ctx, err, RuleSetting, o.SettingsType(), o.SettingsKey())...)
		}
	}
	problems = append(problems, vaultProblems(ctx, v, c.Controller.Secrets.Vaults)...)
	problems = append(problems, referenceProblems(c)...)
	problems = append(problems, sinkProblems(ctx, v, c)...)
	if err := c.NATS.sharedBucket(); err != nil {
		problems = append(problems, Problem{Rule: RuleBucket, Message: err.Error()})
	}
	if err := c.natsURLs(); err != nil {
		problems = append(problems, Problem{Rule: RuleURLs, Message: err.Error()})
	}

	return withFixes(problems)
}

// Read reads the config file at path into v and c, with every key's default
// and environment variable applied, without checking it. A missing file is
// not an error, so defaults and the environment can be shown without one;
// found says whether it was there. Every key is bound to its environment
// variable, so one set in the environment applies even when the file does not
// mention the key.
func Read(
	v *viper.Viper,
	path string,
	c *Config,
) (found bool, err error) {
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.SetConfigType("yaml")
	v.SetEnvPrefix(EnvPrefix)
	v.AutomaticEnv()

	keys := keysFn()
	for _, k := range keys {
		if k.Default != nil {
			v.SetDefault(k.Name, k.Default)
		}
		_ = v.BindEnv(k.Name)
	}
	setDefaults(keys)

	found = true
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			rule := RuleFile
			if errors.As(err, &viper.ConfigParseError{}) {
				rule = RuleParse
			}

			return false, broke(rule, fmt.Errorf("read %s: %w", path, err))
		}
		found = false
	}
	defaultReplicas(v)
	if err := v.Unmarshal(c, decodeHook()); err != nil {
		return found, broke(RuleParse, fmt.Errorf("parse %s: %w", path, err))
	}

	// Each behavior's and endpoint group's settings are decoded into its own
	// struct and handed to it, where its methods read them.
	settings, err := settingsOf(v)
	if err != nil {
		return found, broke(RuleParse, fmt.Errorf("parse %s: %w", path, err))
	}
	c.settings = settings
	for _, o := range settingsOwners() {
		if s, ok := settings[o.SettingsKey()]; ok {
			o.SetSettings(s)
		}
	}

	return found, nil
}

// settingsOf are the settings of each behavior and endpoint group in v, each
// as the struct that its owner declares, by the key of the owner.
// UnmarshalKey would read only the file's part of a section, missing the
// defaults and the environment, so each section is built from the resolved
// value of each key first.
func settingsOf(
	v *viper.Viper,
) (map[string]any, error) {
	owners := map[string]settingsOwner{}
	for _, o := range settingsOwners() {
		owners[o.SettingsKey()] = o
	}
	sections := map[string]*viper.Viper{}
	for _, k := range Keys() {
		o := ownerOf(owners, k)
		if o == nil {
			continue
		}
		section, ok := sections[o.SettingsKey()]
		if !ok {
			section = viper.New()
			sections[o.SettingsKey()] = section
		}
		if val := v.Get(k.Name); val != nil {
			section.Set(strings.TrimPrefix(k.Name, o.SettingsKey()+"."), val)
		}
	}
	out := make(map[string]any, len(sections))
	for key, section := range sections {
		o := owners[key]
		settings := reflect.New(o.SettingsType())
		if err := section.Unmarshal(settings.Interface()); err != nil {
			return nil, fmt.Errorf("%s: %w", o.SettingsKey(), err)
		}
		out[key] = settings.Elem().Interface()
	}

	return out, nil
}

// Source is where key's value in v came from: the environment, the config
// file, a default, or nowhere.
func Source(
	v *viper.Viper,
	key string,
) string {
	if _, ok := os.LookupEnv(EnvName(key)); ok {
		return SourceEnv
	}
	if v.InConfig(key) {
		return SourceFile
	}
	if _, ok := defaultOf(key); ok {
		return SourceDefault
	}
	if slices.Contains(ReplicaKeys, key) && v.Get(key) != nil {
		return SourceDefault
	}

	return SourceUnset
}

// Value is k's value in v, as k's type: an environment variable arrives as
// text, and is converted so it reads the same as a value from the file.
func Value(
	v *viper.Viper,
	k Key,
) any {
	raw := v.Get(k.Name)
	if raw == nil {
		return nil
	}

	switch k.Type {
	case kindInt:
		return cast.ToInt64(raw)
	case kindFloat:
		return cast.ToFloat64(raw)
	case kindBool:
		return cast.ToBool(raw)
	default:
		return raw
	}
}

// settingsOwner is what declares its own settings: a behavior, or an
// endpoint group.
type settingsOwner interface {
	SettingsKey() string
	SettingsType() reflect.Type
	SetSettings(v any)
	CurrentSettings() any
}

// settingsOwners are each registered behavior and endpoint group.
func settingsOwners() []settingsOwner {
	behaviors, groups := behavior.All(), endpoint.All()
	out := make([]settingsOwner, 0, len(behaviors)+len(groups))
	for _, b := range behaviors {
		out = append(out, b)
	}
	for _, g := range groups {
		out = append(out, g)
	}

	return out
}

// ownerOf is the owner of the key k among owners, or nil for a key of
// osapi's own config.
func ownerOf(
	owners map[string]settingsOwner,
	k Key,
) settingsOwner {
	switch {
	case k.Behavior != "":
		return owners[behavior.SettingsPrefix+"."+k.Behavior]
	case k.Group != "":
		return owners[endpoint.SettingsPrefix+"."+k.Group]
	default:
		return nil
	}
}
