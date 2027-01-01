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

// Package validation provides a shared validator instance.
package validation

import (
	"context"
	"crypto/fips140"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/go-playground/validator/v10"
	"github.com/osapi-io/gohai/pkg/gohai/collector"

	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/validation/rule"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var instance = validator.New()

// MinSigningKeyLen is the minimum character length required for a JWT
// signing key, matching the output of `openssl rand -hex 32`. A short key
// makes brute-forcing the HS256 secret and forging tokens practical.
const MinSigningKeyLen = 32

// tagNamePattern is the rule of the match of a list.
const tagNamePattern = "name_pattern"

// interfaceNamePattern is a Linux interface name: up to 15 characters, such
// as eth0, br-lan or eth0.100. A name never starts with a dot or a dash, so it
// never leaves a directory in a file name.
var interfaceNamePattern = pattern.New(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,14}$`)

// interfaceName reports whether v is an interface name that osapi can manage.
// The network behaviors write one netplan file for each interface:
// osapi-<name>.yaml, osapi-dns-<name>.yaml and osapi-<name>-routes.yaml. A
// name that starts with dns- or ends with -routes would give one behavior
// the file of a different behavior, so it is refused.
func interfaceName(
	v string,
) bool {
	return interfaceNamePattern.MatchString(v) &&
		!strings.HasPrefix(v, "dns-") && !strings.HasSuffix(v, "-routes")
}

// PackageVersionPattern is a Debian package version, such as 8.5.0-2ubuntu10
// or 1:2.3: a digit first, then letters, digits and . + ~ : -. It becomes
// part of an apt-get argument, so the provider checks it again.
var PackageVersionPattern = pattern.New(`^[0-9][A-Za-z0-9.+~:-]*$`)

// itemIndex is the index of a list item, such as [0], or the key of a map
// item, such as [target], in a field's name.
var itemIndex = pattern.New(`\[[^]]*\]`)

// TimezonePattern is an IANA timezone name, such as UTC or
// America/Argentina/Buenos_Aires: segments of letters, digits, _, + and -
// joined by /, never starting with - and with no dot. It becomes an
// argument of timedatectl, so the provider checks it again.
var TimezonePattern = pattern.New(`^[A-Za-z0-9_+][A-Za-z0-9_+-]*(/[A-Za-z0-9_+-]+)*$`)

// accountNamePattern matches a POSIX system account name: it must start with
// a lowercase letter or underscore, followed by lowercase letters, digits,
// underscores, or hyphens, with an optional trailing dollar sign (used by
// machine accounts). This is the Debian `adduser` default (NAME_REGEX)
// without --allow-bad-names, and it rejects a leading hyphen, so the name
// cannot be mistaken for an option when passed as a command-line argument
// to useradd, usermod, userdel, groupadd, groupmod, groupdel, or gpasswd.
var accountNamePattern = pattern.New(`^[a-z_][a-z0-9_-]*\$?$`)

// CalendarPattern matches a calendar of systemd's OnCalendar=, such as
// *-*-* 02:00:00, Mon..Fri 08:00 or daily: at most 255 of the characters
// that a calendar has, on one line. A first "-" is refused, so that
// systemd-analyze does not read the calendar as an option.
var CalendarPattern = pattern.New(`^[A-Za-z0-9*.,:/~+_][A-Za-z0-9*.,:/~+_ -]{0,254}$`)

// limitSizePattern matches a size of a limit of a workload, such as 512M: a
// count of bytes, with K, M, G or T for 1024 to the power of 1 to 4.
var limitSizePattern = pattern.New(`^[1-9][0-9]*[KMGT]?$`)

// limitCPUsPattern matches a count of CPUs of a limit of a workload, such
// as 1.5: at most two decimals, so that it is a whole percent of one CPU.
var limitCPUsPattern = pattern.New(`^[0-9]{1,4}(\.[0-9]{1,2})?$`)

// accountNameMaxLength is the longest account name accepted, matching the
// historical utmp/wtmp field width Debian tools enforce by default.
const accountNameMaxLength = 32

// resourceNamePattern matches a name osapi uses as a file name: letters,
// digits, underscores, and hyphens only. It mirrors the validName regex the
// schedule and certificate providers enforce, so a name the provider will
// reject is rejected on the request path instead of becoming a job. Slashes
// and dots are rejected, so the name cannot escape the directory it is
// written into.
var resourceNamePattern = pattern.New(`^[a-zA-Z0-9_-]+$`)

// extensionNamePattern is the name of an extension, <vendor>.<name>, of
// each kind: the form of a gohai collector, which has the form of a behavior
// and of an endpoint in it, or of a reconciler, whose name has a hyphen at
// any place.
var extensionNamePattern = pattern.New(`^(?:` +
	strings.Trim(collector.ExtensionPattern, "^$") + `|[a-z][a-z0-9]*\.[a-z][a-z0-9-]*)$`)

// behaviorNamePattern is the name of a behavior: a built-in, which has the
// form of resource_name, or a behavior of an extension, <vendor>.<name>, as
// the behavior DSL takes it.
var behaviorNamePattern = pattern.New(`^(?:` + strings.Trim(resourceNamePattern.String(), "^$") +
	`|[a-z][a-z0-9]*\.[a-z][a-z0-9]*)$`)

// dirModePattern is the mode of a directory: three or four octal digits,
// with no setuid or sticky bit, so the first of four is 0 or 2.
var dirModePattern = pattern.New(`^[02]?[0-7]{3}$`)

// envNamePattern is the name of an environment variable.
var envNamePattern = pattern.New(`^[A-Za-z_][A-Za-z0-9_]*$`)

// sha256Pattern is a SHA-256 in hex, as sha256sum prints it.
var sha256Pattern = pattern.New(`^[0-9a-f]{64}$`)

// natsNamePattern matches a name NATS accepts for a KV or Object Store
// bucket: letters, digits, underscores, and hyphens. It is the rule nats.go
// enforces when a bucket is made, so a bad name in the config fails when
// the config loads, not at the first call that uses the bucket. A namespace
// is held to it too, because it becomes the prefix of each bucket name.
var natsNamePattern = pattern.New(`^[a-zA-Z0-9_-]+$`)

// containerIDPattern matches a container name or ID as the container runtime
// accepts it. The first character must be a letter or digit so the value
// cannot be mistaken for a command-line option.
var containerIDPattern = pattern.New(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// imageRefPattern matches an image reference as docker takes it, such as
// alpine:3.20 or ghcr.io/org/app@sha256:..., starting with a letter or
// digit so the value cannot be mistaken for an option of the docker CLI.
var imageRefPattern = pattern.New(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]*$`)

// dnsNamePattern matches a hostname as RFC 1123 has it: letters, digits,
// dots and dashes, starting with a letter or digit.
var dnsNamePattern = pattern.New(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)

// portMappingPattern matches a published port, host:container, such as
// 8080:80.
var portMappingPattern = pattern.New(`^[0-9]{1,5}:[0-9]{1,5}$`)

// volumeMappingPattern matches a bind mount, host:container, each an
// absolute path, such as /srv/data:/data.
var volumeMappingPattern = pattern.New(`^/[^:]*:/[^:]*$`)

// serviceNamePattern matches a service name as the service provider takes
// it, which it checks again before systemctl runs.
var serviceNamePattern = pattern.New(`^[a-zA-Z0-9_@.-]+$`)

// unitNamePattern matches a systemd unit name: letters, digits and :_.@-,
// with its type, such as nginx.service or user@1000.service.
var unitNamePattern = pattern.New(`^[a-zA-Z0-9:_.@-]+$`)

// dnsLabelPattern matches one label of a hostname: 1 to 63 letters, digits
// and dashes, that does not start or end with a dash.
var dnsLabelPattern = pattern.New(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

// dnsName reports whether v is a hostname as RFC 1123 has it: labels that
// dnsLabelPattern matches, separated by dots. dnsNamePattern is what a
// schema can say of it. The length of the whole, 253 characters, is the
// max tag of the field, which gives its own refusal.
func dnsName(
	v string,
) bool {
	for _, label := range strings.Split(v, ".") {
		if !dnsLabelPattern.MatchString(label) {
			return false
		}
	}

	return true
}

// portMapping reports whether v is a published port, host:container, each
// a port from 1 to 65535. portMappingPattern is what a schema can say of
// it.
func portMapping(
	v string,
) bool {
	if !portMappingPattern.MatchString(v) {
		return false
	}
	host, container, _ := strings.Cut(v, ":")
	for _, p := range []string{host, container} {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return false
		}
	}

	return true
}

// volumeMapping reports whether v is a bind mount, host:container, each an
// absolute path with no control character and no .. segment, which would
// climb out of the path that it names. It takes no options, such as :ro.
// volumeMappingPattern is what a schema can say of it.
func volumeMapping(
	v string,
) bool {
	if !volumeMappingPattern.MatchString(v) {
		return false
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return false
		}
	}
	host, container, _ := strings.Cut(v, ":")
	for _, p := range []string{host, container} {
		if slices.Contains(strings.Split(p, "/"), "..") {
			return false
		}
	}

	return true
}

// unitName reports whether v is a systemd unit name that cannot be read as
// an option: unitNamePattern, and no leading dash, except the root units
// that systemd names with one, such as -.mount and -.slice.
func unitName(
	v string,
) bool {
	if !unitNamePattern.MatchString(v) {
		return false
	}

	return !strings.HasPrefix(v, "-") || strings.HasPrefix(v, "-.")
}

// sshFingerprintPattern matches an SSH key fingerprint as the user provider
// computes it: SHA256: and the base64 of the digest.
var sshFingerprintPattern = pattern.New(`^SHA256:[A-Za-z0-9+/]+=*$`)

// certFingerprintPattern matches the fingerprint of a certificate as osapi
// pki cert get gives it: SHA256: and the hex of the digest.
var certFingerprintPattern = pattern.New(`^SHA256:[0-9a-f]{64}$`)

// PackageNamePattern matches a package name as apt and dpkg take it, with an
// architecture (:amd64) or a version (=1.2-1). The first character is a
// letter or digit, so the package manager cannot read the name as an option.
var PackageNamePattern = pattern.New(`^[a-zA-Z0-9][a-zA-Z0-9.+_:~=-]*$`)

func init() {
	// valid_target is registered here, so a struct that has it validates
	// before the controller starts, as the validate command needs. With no
	// AgentLister it passes only _any and _all; RegisterTargetValidator gives
	// it the agents.
	register(instance.RegisterValidationCtx("valid_target", validTarget))

	// free_hostname passes until RegisterHostnameValidator gives it the names
	// of the admitted machines.
	register(instance.RegisterValidationCtx(tagFreeHostname, freeHostname))
	// The rules of lookup.go pass until the controller gives them a lookup.
	register(instance.RegisterValidationCtx(RuleInstallObject, lookedUp))
	register(instance.RegisterValidationCtx(RuleIdleComponents, lookedUp))
	register(instance.RegisterValidationCtx(RuleScheduleCommand, lookedUp))
	register(instance.RegisterValidationCtx(RuleRetryJob, lookedUp))
	register(instance.RegisterValidationCtx(RuleClusterServers, lookedUp))
	// cluster_spec has the lookup that package clusterspec gives at its
	// start, so it refuses a spec wherever the type of the spec is.
	register(instance.RegisterValidationCtx(RuleClusterSpec, lookedUp))
	// template has the lookup that package behavior gives at its start.
	register(instance.RegisterValidationCtx(RuleTemplate, lookedUp))
	register(instance.RegisterValidationCtx(RuleJetStreamNewKey, lookedUp))
	register(instance.RegisterValidationCtx(RuleHandLabels, lookedUp))
	register(instance.RegisterValidationCtx(RuleSeparateApprover, lookedUp))

	// has_extension has the lookup that the controller gives at its start.
	register(instance.RegisterValidationCtx(RuleHasExtension, lookedUp))

	// one_host passes until RegisterOneHostValidator gives it the agents.
	register(instance.RegisterValidationCtx(tagOneHost, oneHost))

	// not_osapi_path refuses a path of osapi in a request: osapi install and
	// the service behavior own them.
	register(instance.RegisterValidationCtx(tagNotOsapiPath, notOsapiPath))

	// has_install refuses, in a request, an enabled list of the root broker
	// without install: the host would then take no later update.
	register(instance.RegisterValidationCtx(tagHasInstall, hasInstall))
	// no_osapi_slice refuses a unit file that names a slice of osapi in
	// Slice=: a workload runs outside them (ADR 0062).
	register(instance.RegisterValidationCtx(tagNoOsapiSlice, noOsapiSlice))

	// alphanum_or_fact accepts alphanumeric values or @fact. prefixed references
	// with a fact key of one value. Fact references are resolved agent-side.
	register(instance.RegisterValidation("alphanum_or_fact", func(fl validator.FieldLevel) bool {
		v := fl.Field().String()
		if strings.HasPrefix(v, facts.Prefix) {
			return facts.ReferenceProblem(v[len(facts.Prefix):], false) == ""
		}
		return instance.Var(v, "alphanum") == nil
	}))

	// interface_name accepts a Linux interface name, or an @fact. reference
	// with a fact key of one value, which the agent resolves to one.
	register(instance.RegisterValidation("interface_name", func(fl validator.FieldLevel) bool {
		v := fl.Field().String()
		if strings.HasPrefix(v, facts.Prefix) {
			return facts.ReferenceProblem(v[len(facts.Prefix):], false) == ""
		}
		return interfaceName(v)
	}))

	// ip_or_fact accepts IP addresses (v4/v6) or @fact. prefixed references
	// with a fact key of one value. Fact references are resolved agent-side.
	register(instance.RegisterValidation("ip_or_fact", func(fl validator.FieldLevel) bool {
		v := fl.Field().String()
		if strings.HasPrefix(v, facts.Prefix) {
			return facts.ReferenceProblem(v[len(facts.Prefix):], false) == ""
		}
		return instance.Var(v, "ip") == nil
	}))

	// fact_refs accepts text whose each @fact. reference names a fact key of
	// one value, such as the arguments of a command, which the agent
	// resolves in place.
	register(instance.RegisterValidation(tagFactRefs, func(fl validator.FieldLevel) bool {
		return facts.ReferencesProblem(fl.Field().String(), false) == ""
	}))

	// go_duration validates a Go time.Duration string (e.g., "30s", "5m",
	// "1h", "720h") of zero or more. A negative one is refused: the code
	// reads a duration of zero or less as "no expiry" or "the default", so
	// agent_ttl: -1h would be a JWT that never expires.
	register(instance.RegisterValidation("go_duration", func(fl validator.FieldLevel) bool {
		d, err := time.ParseDuration(fl.Field().String())
		return err == nil && d >= 0
	}))

	// positive_duration validates a Go duration above zero, for a value that
	// the code waits on, such as a timeout or an interval: zero has no
	// meaning there, and the code puts no value in its place.
	register(instance.RegisterValidation("positive_duration", func(fl validator.FieldLevel) bool {
		d, err := time.ParseDuration(fl.Field().String())
		return err == nil && d > 0
	}))

	// min_duration=D validates a Go duration of D or more, for an interval
	// whose shorter value costs more than it gives, such as a resync.
	register(instance.RegisterValidation("min_duration", func(fl validator.FieldLevel) bool {
		least, err := time.ParseDuration(fl.Param())
		if err != nil {
			return false
		}
		d, err := time.ParseDuration(fl.Field().String())

		return err == nil && d >= least
	}))

	// file_mode validates a file permission mode as three or four octal digits,
	// which is what a provider can actually apply. An unparsable mode used to
	// become 0644 further down, quietly granting more than was asked for.
	register(instance.RegisterValidation("file_mode", func(fl validator.FieldLevel) bool {
		mode := fl.Field().String()
		if len(mode) < 3 || len(mode) > 4 {
			return false
		}

		_, err := strconv.ParseUint(mode, 8, 32)

		return err == nil
	}))

	// jsonmax=N refuses a value whose JSON, as encoding/json writes it, is
	// over N bytes: each <, > and & is 6 bytes. The input of a privileged
	// step is at most 64 KiB of JSON, so a field that goes to a step gets a
	// limit, and a request past it gets 400, not a failure at the broker.
	register(instance.RegisterValidation("jsonmax", func(fl validator.FieldLevel) bool {
		limit, err := strconv.Atoi(fl.Param())
		if err != nil {
			return false
		}
		b, err := json.Marshal(fl.Field().Interface())

		return err == nil && len(b) <= limit
	}))

	// calendar validates a calendar of systemd's OnCalendar=; CalendarPattern
	// says what it permits. The agent checks it with systemd-analyze too.
	register(instance.RegisterValidation("calendar", func(fl validator.FieldLevel) bool {
		return CalendarPattern.MatchString(fl.Field().String())
	}))

	// limit_size validates a size of a limit of a workload, such as 512M;
	// limitSizePattern says what it permits, and the size is under 2^63
	// bytes: systemd ignores a MemoryMax= that it cannot parse, and the
	// workload then runs with no limit.
	register(instance.RegisterValidation("limit_size", func(fl validator.FieldLevel) bool {
		return sizeBytes(fl.Field().String()) > 0
	}))

	// limit_cpus validates a count of CPUs of a limit of a workload, such as
	// 1.5, more than zero.
	register(instance.RegisterValidation("limit_cpus", func(fl validator.FieldLevel) bool {
		s := fl.Field().String()

		return limitCPUsPattern.MatchString(s) && strings.Trim(s, "0.") != ""
	}))

	// limit_reserve validates the memory reservation of a limit of a
	// workload: at most the memory of the same limits, which docker refuses
	// otherwise.
	register(instance.RegisterValidation("limit_reserve", func(fl validator.FieldLevel) bool {
		most := fl.Parent().FieldByName("Memory")
		if !most.IsValid() || most.String() == "" {
			return true
		}

		return sizeBytes(fl.Field().String()) <= sizeBytes(most.String())
	}))

	// api_https validates the servers whose certificate an install loads:
	// api needs the URL of the same input to be https, as an http URL turns
	// the TLS of the API off.
	register(instance.RegisterValidation("api_https", func(fl validator.FieldLevel) bool {
		servers, _ := fl.Field().Interface().([]string)
		url := fl.Parent().FieldByName("URL")

		return !slices.Contains(servers, "api") ||
			url.IsValid() && strings.HasPrefix(url.String(), "https://")
	}))

	// package_version validates a package version; PackageVersionPattern
	// says what it permits.
	register(instance.RegisterValidation("package_version", func(fl validator.FieldLevel) bool {
		return PackageVersionPattern.MatchString(fl.Field().String())
	}))

	// timezone_name validates an IANA timezone name; TimezonePattern says
	// what it permits.
	register(instance.RegisterValidation("timezone_name", func(fl validator.FieldLevel) bool {
		return TimezonePattern.MatchString(fl.Field().String())
	}))

	// resource_name validates a name osapi writes as a file name, rejecting
	// path separators, dots, and anything else that could escape the
	// directory. The same pattern is enforced again in the provider, which is
	// the contract; this one exists so the caller is told their input was
	// wrong rather than told the host failed.
	register(instance.RegisterValidation("resource_name", func(fl validator.FieldLevel) bool {
		return resourceNamePattern.MatchString(fl.Field().String())
	}))

	// extension_name is the name of an extension, <vendor>.<name>.
	register(instance.RegisterValidation("extension_name", func(fl validator.FieldLevel) bool {
		return extensionNamePattern.MatchString(fl.Field().String())
	}))

	// behavior_name is the name of a behavior of the binary: a built-in name,
	// or the name of an extension, <vendor>.<name>.
	register(instance.RegisterValidation("behavior_name", func(fl validator.FieldLevel) bool {
		return behaviorNamePattern.MatchString(fl.Field().String())
	}))

	// sha256_hex validates a SHA-256 in hex, as sha256sum prints it: the
	// binary of an install, and a build that the fleet signs.
	register(instance.RegisterValidation("sha256_hex", func(fl validator.FieldLevel) bool {
		return sha256Pattern.MatchString(fl.Field().String())
	}))

	// nats_name validates a NATS bucket name or the namespace that prefixes
	// one.
	register(instance.RegisterValidation("nats_name", func(fl validator.FieldLevel) bool {
		return natsNamePattern.MatchString(fl.Field().String())
	}))

	// container_id validates a container name or ID.
	register(instance.RegisterValidation("container_id", func(fl validator.FieldLevel) bool {
		return containerIDPattern.MatchString(fl.Field().String())
	}))
	register(instance.RegisterValidation("image_ref", func(fl validator.FieldLevel) bool {
		return imageRefPattern.MatchString(fl.Field().String())
	}))
	register(instance.RegisterValidation("dns_name", func(fl validator.FieldLevel) bool {
		return dnsName(fl.Field().String())
	}))
	register(instance.RegisterValidation("port_mapping", func(fl validator.FieldLevel) bool {
		return portMapping(fl.Field().String())
	}))
	register(instance.RegisterValidation("volume_mapping", func(fl validator.FieldLevel) bool {
		return volumeMapping(fl.Field().String())
	}))

	// service_name, unit_name and ssh_fingerprint validate what a path
	// names: a service, a systemd unit, an SSH key.
	register(instance.RegisterValidation("service_name", func(fl validator.FieldLevel) bool {
		v := fl.Field().String()

		return serviceNamePattern.MatchString(v) && !strings.HasPrefix(v, "-")
	}))
	register(instance.RegisterValidation("unit_name", func(fl validator.FieldLevel) bool {
		return unitName(fl.Field().String())
	}))
	register(instance.RegisterValidation("ssh_fingerprint", func(fl validator.FieldLevel) bool {
		return sshFingerprintPattern.MatchString(fl.Field().String())
	}))

	// cert_fingerprint validates the pin of a certificate: one that is not
	// in the form never matches a certificate.
	register(instance.RegisterValidation("cert_fingerprint", func(fl validator.FieldLevel) bool {
		return certFingerprintPattern.MatchString(fl.Field().String())
	}))

	// package_name validates a package name, which reaches the package
	// manager's command line as root.
	register(instance.RegisterValidation("package_name", func(fl validator.FieldLevel) bool {
		return PackageNamePattern.MatchString(fl.Field().String())
	}))

	// no_option refuses a value that starts with a dash, which a program
	// reads as an option when the value becomes its argument.
	register(instance.RegisterValidation("no_option", func(fl validator.FieldLevel) bool {
		return !strings.HasPrefix(fl.Field().String(), "-")
	}))

	// dir_mode refuses the mode of a directory with a setuid (4000) or a
	// sticky (1000) bit: a directory takes only the setgid bit (2000).
	register(instance.RegisterValidation("dir_mode", func(fl validator.FieldLevel) bool {
		return dirModePattern.MatchString(fl.Field().String())
	}))

	// clean_path refuses a path that is not absolute and clean: with a . or
	// .. part, a // or a / at its end.
	register(instance.RegisterValidation("clean_path", func(fl validator.FieldLevel) bool {
		p := fl.Field().String()

		return path.IsAbs(p) && path.Clean(p) == p
	}))

	// name_pattern is the match of a list, a pattern that path.Match reads,
	// such as nginx*. Each host matches the name of each item with it.
	register(instance.RegisterValidation(tagNamePattern, func(fl validator.FieldLevel) bool {
		_, err := path.Match(fl.Field().String(), "")

		return err == nil
	}))

	// env_name is the name of an environment variable that an env file takes
	// as one: letters, digits and _, not starting with a digit.
	register(instance.RegisterValidation("env_name", func(fl validator.FieldLevel) bool {
		return envNamePattern.MatchString(fl.Field().String())
	}))

	// no_linebreak rejects values containing a carriage return or line feed,
	// which would let the value inject additional lines into a config file.
	register(instance.RegisterValidation("no_linebreak", func(fl validator.FieldLevel) bool {
		return !strings.ContainsAny(fl.Field().String(), "\r\n")
	}))

	// The JSON Schema each custom validator means, so a behavior's generated
	// spec validates what the server does. A tag without one fails schema
	// generation rather than being dropped.
	// required_without, required_without_all, required_with and
	// excluded_with tie one field to others, which the schema of one field
	// cannot say. The server checks them, and an example's .Fails proves each.
	rule.Register("required_without", rule.None)
	rule.Register("required_without_all", rule.None)
	rule.Register("required_with", rule.None)
	rule.Register("excluded_with", rule.None)
	rule.Register(
		"interface_name",
		rule.All(
			rule.Pattern(
				`^(@fact\.[a-z0-9_.]+|`+interfaceNamePattern.String()[1:len(interfaceNamePattern.String())-1]+`)$`,
			),
			rule.Describe("It is an interface name, or "+scalarReference),
		),
	)
	rule.Register("ip_or_fact", rule.Describe("It is an IPv4 or IPv6 address, or "+scalarReference))
	rule.Register("alphanum_or_fact", rule.Describe("It is alphanumeric, or "+scalarReference))
	rule.Register("timezone_name", rule.Pattern(TimezonePattern.String()))
	rule.Register("package_version", rule.Pattern(PackageVersionPattern.String()))
	rule.Register("no_linebreak", rule.Pattern(`^[^\r\n]*$`))
	rule.Register(tagFactRefs, rule.Describe(
		"Each @fact. reference in it names a fact key of one value: a string, a number or a bool.",
	))
	rule.Register("no_option", rule.Pattern(`^[^-]`))
	rule.Register("dir_mode", rule.Pattern(dirModePattern.String()))
	rule.Register("clean_path", rule.All(
		rule.Pattern(`^/`),
		rule.Describe("It is absolute and clean: no . or .. part, no // and no / at its end."),
	))
	rule.Register("env_name", rule.Pattern(envNamePattern.String()))
	rule.Register(tagNamePattern, rule.Describe(
		"It is a pattern that path.Match reads, such as nginx*: * is a run of characters, "+
			"? is one, and [a-z] is one of a class."))
	rule.Register("file_mode", rule.Pattern(`^[0-7]{3,4}$`))
	// base64 is the validator's own rule, standard base64 with padding, which
	// OpenAPI names the format byte.
	rule.Register("base64", rule.Format("byte"))
	rule.Register("http_url", rule.Format("uri"))
	rule.Register("resource_name", rule.Pattern(resourceNamePattern.String()))
	rule.Register("extension_name", rule.Pattern(extensionNamePattern.String()))
	rule.Register("behavior_name", rule.Pattern(behaviorNamePattern.String()))
	rule.Register("nats_name", rule.Pattern(natsNamePattern.String()))
	rule.Register("sha256_hex", rule.Pattern(sha256Pattern.String()))
	rule.Register("container_id", rule.Pattern(containerIDPattern.String()))
	rule.Register("image_ref", rule.Pattern(imageRefPattern.String()))
	rule.Register("dns_name", rule.All(
		rule.Pattern(dnsNamePattern.String()),
		rule.Describe("Each label, between the dots, has 1 to 63 letters, digits and dashes, "+
			"and does not start or end with a dash."),
	))
	rule.RegisterLookup(tagFreeHostname, rule.Describe(
		"It is not the hostname or the machine ID of a different admitted machine, online or "+
			"offline, and the target is one host."))
	rule.RegisterLookup(tagOneHost, rule.Describe(
		"It needs a target of one host, not _all or a label of more hosts."))
	rule.RegisterLookup(RuleHasExtension, rule.Describe(
		"Each host of the target has the extension at the module version of the controller, "+
			"which sends the job of an extension only to an agent that has it."))
	rule.Register(tagNotOsapiPath, rule.Describe(
		"It is not a path of osapi, or below one: /usr/local/bin/osapi, /etc/osapi, "+
			"/var/lib/osapi, /run/osapi, the AppArmor profile /etc/apparmor.d/osapi-agent, "+
			"and each unit of systemd that starts with osapi-."))
	rule.Register(tagHasInstall, rule.Describe(
		"A list that is not empty has install, so that the host takes the next update."))
	rule.RegisterLookup(RuleInstallObject, rule.Describe(
		"It is an osapi binary for Linux and for the CPU of each host of the target."))
	rule.RegisterLookup(RuleIdleComponents, rule.Describe(
		"It has no nats and no controller that runs now on a host of the target."))
	rule.RegisterLookup(RuleScheduleCommand, rule.Describe(
		"The object exists, and a raw one is one command line that starts with an absolute "+
			"path, with no \\ and no ; word."))
	rule.RegisterLookup(RuleRetryJob, rule.Describe(
		"The job has operation data, and the rules of its method accept that data for the "+
			"target of the retry."))
	rule.Register(RuleClusterSpec, rule.Describe(
		"It breaks no rule of the Cluster spec."))
	rule.Register(RuleTemplate, rule.Describe(
		"It is a Go template that reads only .Fact with a fact key of the binary and the fields of its type, "+
			".Hostname and the .Vars that the request gives. With content_type in the input, only a template is checked; "+
			"with no vars field named, as on a file to upload, the vars are not checked.",
	))
	rule.RegisterLookup(RuleJetStreamNewKey, rule.Describe(
		"Only the jetstream key takes it, and it needs it: a file with a key of 32 bytes as hex "+
			"that the store does not have, on a host where osapi-nats runs the server with a key, "+
			"with free space for a second copy of the store, and no rotation that did not complete."))
	rule.RegisterLookup(RuleClusterServers, rule.Describe(
		"The host with nats is the machine of the NATS server, and the host with controller is "+
			"the machine of the controller. With two hosts, the host with nats keeps its address."))
	rule.RegisterLookup(RuleHandLabels, rule.Describe(
		"No key is a label that the stored Cluster spec declares for the host of the agent: "+
			"the cluster file owns it, and osapi cluster apply changes it."))
	rule.RegisterLookup(RuleSeparateApprover, rule.Describe(
		"With controller.extensions.separate_approver, the token is not of the subject that "+
			"asked for the signature of the build of the entry."))
	rule.Register("port_mapping", rule.All(
		rule.Pattern(portMappingPattern.String()),
		rule.Describe("Each port is from 1 to 65535."),
	))
	rule.Register("volume_mapping", rule.All(
		rule.Pattern(volumeMappingPattern.String()),
		rule.Describe("Each path is absolute, with no .. segment and no control character. "+
			"It takes no options, such as :ro."),
	))
	rule.Register("package_name", rule.Pattern(PackageNamePattern.String()))
	rule.Register("service_name", rule.All(
		rule.Pattern(serviceNamePattern.String()),
		rule.Describe("It does not start with a dash."),
	))
	rule.Register("unit_name", rule.All(
		rule.Pattern(unitNamePattern.String()),
		rule.Describe("It does not start with a dash, except a root unit, such as -.mount."),
	))
	rule.Register("ssh_fingerprint", rule.Pattern(sshFingerprintPattern.String()))
	rule.Register("cert_fingerprint", rule.Pattern(certFingerprintPattern.String()))
	rule.Register("account_name", rule.Pattern(accountNamePattern.String()))
	rule.Register("calendar", rule.Pattern(CalendarPattern.String()))
	rule.Register("limit_size", rule.Pattern(limitSizePattern.String()))
	rule.Register("limit_cpus", rule.All(
		rule.Pattern(limitCPUsPattern.String()),
		rule.Describe("It is more than 0."),
	))
	rule.Register("limit_reserve", rule.Describe("It is at most the memory of the same limits."))
	rule.Register("api_https", rule.Describe(
		"With api, the URL is https: an http URL turns the TLS of the API off."))
	rule.Register(tagNoOsapiSlice, rule.Describe("Its Slice= is not osapi.slice or a slice "+
		"whose name starts with osapi-: a unit that osapi deploys runs outside the slices of osapi."))
	for _, tag := range []string{tagSuiteSigningKey, tagSuiteEncryptionKey, tagSuiteSignature} {
		rule.Register(tag, rule.Describe("It starts with the ID of a suite of the suite table, "+
			"and has the size of a key or a signature of that suite."))
	}
	rule.Register("suite", rule.Describe("It names a suite of the suite table: "+
		strings.Join(pki.SuiteNames(), ", ")+"."))
	rule.Register("no_fips_only", rule.Describe("FIPS 140-3 only mode refuses it."))
	// The limit of jsonmax is in the doc of the field.
	rule.Register("jsonmax", rule.None)
	// A pattern cannot say what these check: a target the controller
	// resolves, a known fact key, a duration that a
	// parser reads, or a length that is config. The spec shows the type.
	for _, tag := range []string{
		"valid_target", "go_duration", "positive_duration", "min_duration",
		"signing_key", "no_problem",
	} {
		rule.Register(tag, rule.None)
	}

	// An author can declare a rule with rule.Declare, as behavior.Validator
	// does; each one
	// is registered here, whether its behavior was defined before this ran
	// or after.
	rule.OnDeclare(registerRule)

	// account_name validates a system user or group name: it rejects a
	// leading hyphen, path separators, colons, whitespace, and control
	// characters, so the value cannot be mistaken for a command-line option
	// or used for path traversal when passed to a user/group provider.
	register(instance.RegisterValidation("account_name", func(fl validator.FieldLevel) bool {
		v := fl.Field().String()
		return len(v) <= accountNameMaxLength && accountNamePattern.MatchString(v)
	}))

	// enum accepts a value of a closed set that its type knows: Valid of the
	// type, such as types.ContentType, says. rule.Apply puts the type's
	// Values in the spec.
	register(instance.RegisterValidation(rule.Enum, func(fl validator.FieldLevel) bool {
		v, ok := fl.Field().Interface().(interface{ Valid() bool })

		return ok && v.Valid()
	}))

	// no_problem accepts a value whose type finds nothing wrong with it:
	// Problem of the type, such as cluster.Hosts, says what is.
	register(instance.RegisterValidation("no_problem", func(fl validator.FieldLevel) bool {
		return problemOf(fl.Field().Interface()) == ""
	}))

	// suite_signing_key, suite_encryption_key and suite_signature accept a
	// public signing key and a signature in base64, and a public encryption
	// key in base64url, of a suite of the suite table, with the size of its
	// suite. Each reads the suite ID first.
	register(instance.RegisterValidation(tagSuiteSigningKey, func(fl validator.FieldLevel) bool {
		return suiteProblem(tagSuiteSigningKey, fl.Field().String()) == nil
	}))
	register(
		instance.RegisterValidation(tagSuiteEncryptionKey, func(fl validator.FieldLevel) bool {
			return suiteProblem(tagSuiteEncryptionKey, fl.Field().String()) == nil
		}),
	)
	register(instance.RegisterValidation(tagSuiteSignature, func(fl validator.FieldLevel) bool {
		return suiteProblem(tagSuiteSignature, fl.Field().String()) == nil
	}))

	// suite accepts the name of a suite of the suite table.
	register(instance.RegisterValidation("suite", func(fl validator.FieldLevel) bool {
		_, err := pki.SuiteByName(fl.Field().String())

		return err == nil
	}))

	// no_fips_only refuses a value in FIPS 140-3 only mode, for a setting
	// that the mode cannot run.
	register(instance.RegisterValidation("no_fips_only", func(_ validator.FieldLevel) bool {
		return !fipsOnly()
	}))

	// signing_key rejects a JWT signing key shorter than MinSigningKeyLen,
	// so a weak or placeholder value is caught at startup instead of
	// silently signing tokens with a brute-forceable secret.
	register(instance.RegisterValidation("signing_key", func(fl validator.FieldLevel) bool {
		return len(fl.Field().String()) >= MinSigningKeyLen
	}))
}

// problemOf is what Problem of the type of v finds wrong with v, or "".
func problemOf(
	v any,
) string {
	p, ok := v.(interface{ Problem() string })
	if !ok {
		return "its type has no Problem"
	}

	return p.Problem()
}

// customHints maps validator tags to a hint appended to the default error.
// hintsMu guards customHints, which a behavior's rule adds to.
var hintsMu sync.RWMutex

var customHints = map[string]func(ctx context.Context, fe validator.FieldError) string{
	rule.Enum: func(_ context.Context, fe validator.FieldError) string {
		values, _ := rule.Values(fe.Type())

		return fmt.Sprintf("%q is not one of %s", fe.Value(), strings.Join(values, ", "))
	},
	tagValidTarget: func(ctx context.Context, fe validator.FieldError) string {
		// The check of a job to _any says why no agent runs it.
		if why := refusalHint(ctx, fe); why != "" {
			return why
		}
		target, _ := fe.Value().(string)
		if t, ok := PendingTarget(ctx, target); ok {
			if t == types.TargetAll || t == types.TargetAny {
				return "all agents are pending PKI enrollment; list them with: osapi client admission list --state pending"
			}

			return fmt.Sprintf(
				"agent %q is pending PKI enrollment; admit it with: osapi client admission admit",
				t,
			)
		}

		if a, ok := UnverifiedTarget(ctx, target); ok {
			if a.HeldBy != "" {
				return fmt.Sprintf(
					"the name %q is held by machine %s, so no work for it goes to machine %s, "+
						"which reports it too; target that machine by its machine ID to rename it: "+
						"osapi client node hostname update --target %s --name <name>",
					a.Hostname, a.HeldBy, a.MachineID, a.MachineID,
				)
			}

			return fmt.Sprintf(
				"agent %q is registered, but its registration is not signed by the key that "+
					"the controller admitted, so no work goes to it; its condition KeyMismatch "+
					"says why: osapi client agent get --hostname %s",
				a.Hostname, a.Hostname,
			)
		}

		return fmt.Sprintf("target agent %q not found", fe.Value())
	},
	"go_duration": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a valid Go duration of zero or more (e.g., 30s, 5m, 1h)",
			fe.Value(),
		)
	},
	"positive_duration": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a duration of more than zero, such as 1h",
			fe.Value(),
		)
	},
	"min_duration": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is not a duration of %s or more", fe.Value(), fe.Param())
	},
	"file_mode": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a valid file mode (expected three or four octal digits, e.g., 0644)",
			fe.Value(),
		)
	},
	"jsonmax": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("its JSON is over %s bytes", fe.Param())
	},
	"calendar": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a valid calendar (expected a systemd OnCalendar value, e.g., *-*-* 02:00:00)",
			fe.Value(),
		)
	},
	"limit_size": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is not a size, such as 512M, with K, M, G or T", fe.Value())
	},
	"limit_cpus": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is not a count of CPUs of more than 0, such as 1.5, "+
			"with at most two decimals", fe.Value())
	},
	tagNoOsapiSlice: func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("names Slice=%s: a unit that osapi deploys runs outside osapi.slice "+
			"and the slices whose names start with osapi-, which only osapi install writes, "+
			"and names no specifier, which can expand to one",
			initsys.OsapiSlice(fmt.Sprint(fe.Value())))
	},
	"limit_reserve": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is more than the memory of the limits", fe.Value())
	},
	"api_https": func(_ context.Context, _ validator.FieldError) string {
		return "api needs an https URL: an http URL turns the TLS of the API off"
	},
	"package_version": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is not a valid package version, such as 8.5.0-2ubuntu10", fe.Value())
	},
	"timezone_name": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a valid timezone name, such as UTC or America/New_York",
			fe.Value(),
		)
	},
	"resource_name": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a valid name (expected: %s)",
			fe.Value(),
			resourceNamePattern.String(),
		)
	},
	"extension_name": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not the name of an extension, <vendor>.<name>, such as acme.hello",
			fe.Value(),
		)
	},
	"behavior_name": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not the name of a behavior: a built-in, such as sysctl, or an extension, "+
				"<vendor>.<name>, such as acme.hello",
			fe.Value(),
		)
	},
	"sha256_hex": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is not a SHA-256: 64 digits and lowercase letters from a to f",
			fe.Value())
	},
	"nats_name": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a valid NATS bucket name (expected: %s)",
			fe.Value(),
			natsNamePattern.String(),
		)
	},
	"service_name": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is not a valid service name (expected: %s)",
			fe.Value(), serviceNamePattern.String())
	},
	"unit_name": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is not a valid systemd unit name (expected: %s)",
			fe.Value(), unitNamePattern.String())
	},
	"ssh_fingerprint": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is not a valid SSH key fingerprint (expected: %s)",
			fe.Value(), sshFingerprintPattern.String())
	},
	"cert_fingerprint": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is not a valid certificate fingerprint (expected: %s)",
			fe.Value(), certFingerprintPattern.String())
	},
	"package_name": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a valid package name (expected: %s)",
			fe.Value(),
			PackageNamePattern.String(),
		)
	},
	"image_ref": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is not a valid image reference (expected: %s)",
			fe.Value(), imageRefPattern.String())
	},
	"dns_name": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a valid hostname: labels of 1 to 63 letters, digits and dashes, "+
				"not starting or ending with a dash",
			fe.Value())
	},
	tagFreeHostname:      refusalHint,
	tagOneHost:           refusalHint,
	RuleInstallObject:    refusalHint,
	RuleIdleComponents:   refusalHint,
	RuleScheduleCommand:  refusalHint,
	RuleRetryJob:         refusalHint,
	RuleClusterServers:   refusalHint,
	RuleClusterSpec:      refusalHint,
	RuleTemplate:         refusalHint,
	RuleHasExtension:     refusalHint,
	RuleJetStreamNewKey:  refusalHint,
	RuleHandLabels:       refusalHint,
	RuleSeparateApprover: refusalHint,
	"alphanum_or_fact":   factRefHint,
	"interface_name":     factRefHint,
	"ip_or_fact":         factRefHint,
	tagFactRefs: func(_ context.Context, fe validator.FieldError) string {
		v, _ := fe.Value().(string)

		return facts.ReferencesProblem(v, false)
	},
	tagNotOsapiPath: func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is a path of osapi, which osapi install and the service behavior change",
			fe.Value(),
		)
	},
	tagHasInstall: func(_ context.Context, _ validator.FieldError) string {
		return "add install to the list: without it, the host takes no later update"
	},
	"port_mapping": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a port mapping host:container, each a port from 1 to 65535 (expected: %s)",
			fe.Value(), portMappingPattern.String())
	},
	"volume_mapping": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a bind mount host:container of absolute paths, "+
				"with no .. and no control character (expected: %s)",
			fe.Value(), volumeMappingPattern.String())
	},
	"container_id": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a valid container name or ID (expected: %s)",
			fe.Value(),
			containerIDPattern.String(),
		)
	},
	"no_linebreak": func(_ context.Context, _ validator.FieldError) string {
		return "value must not contain line breaks"
	},
	"no_option": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q starts with a dash, which a program reads as an option", fe.Value())
	},
	"dir_mode": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q has a setuid or sticky bit: a directory takes only setgid (2000)",
			fe.Value(),
		)
	},
	"clean_path": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is not an absolute, clean path", fe.Value())
	},
	tagNamePattern: func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q is not a pattern, such as nginx*", fe.Value())
	},
	"env_name": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not an environment variable name (expected: %s)",
			fe.Value(),
			envNamePattern.String(),
		)
	},
	"account_name": func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf(
			"%q is not a valid account name (expected: %s, max %d characters)",
			fe.Value(),
			accountNamePattern.String(),
			accountNameMaxLength,
		)
	},
	"signing_key": func(_ context.Context, _ validator.FieldError) string {
		return fmt.Sprintf(
			"signing key must be at least %d characters; generate one with: openssl rand -hex 32",
			MinSigningKeyLen,
		)
	},
	"no_problem": func(_ context.Context, fe validator.FieldError) string {
		return problemOf(fe.Value())
	},
	tagSuiteSigningKey: func(_ context.Context, fe validator.FieldError) string {
		return suiteHint(fe)
	},
	tagSuiteEncryptionKey: func(_ context.Context, fe validator.FieldError) string {
		return suiteHint(fe)
	},
	tagSuiteSignature: func(_ context.Context, fe validator.FieldError) string {
		return suiteHint(fe)
	},
	"suite": func(_ context.Context, fe validator.FieldError) string {
		_, err := pki.SuiteByName(fmt.Sprint(fe.Value()))

		return err.Error()
	},
	// The one field with the rule is nats.server.jetstream.key_file.
	"no_fips_only": func(_ context.Context, _ validator.FieldError) string {
		return "FIPS 140-3 only mode cannot encrypt the JetStream store. osapi seals each " +
			"secret that it writes to NATS, and the disk encryption of the host covers the " +
			"rest. Remove key_file, remove the store in store_dir, and join each agent again."
	},
}

// The rules of a key or a signature of a suite of the suite table.
const (
	tagSuiteSigningKey    = "suite_signing_key"
	tagSuiteEncryptionKey = "suite_encryption_key"
	tagSuiteSignature     = "suite_signature"
)

// fipsOnly reports whether the process runs in FIPS 140-3 only mode. A test
// replaces it.
var fipsOnly = fips140.Enforced

// suiteProblem is why value, of the field with the rule tag, is not a key or
// a signature of a suite of the suite table, or nil.
func suiteProblem(
	tag string,
	value string,
) error {
	if tag == tagSuiteEncryptionKey {
		_, _, err := pki.ParseEncryptionKey(value)

		return err
	}
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return errors.New("it is not base64")
	}
	if tag == tagSuiteSigningKey {
		return pki.CheckPublicKey(raw)
	}

	return pki.CheckSignature(raw)
}

// suiteHint is the hint of a suite_ rule: why the value breaks it. The rule
// failed, so suiteProblem finds a problem.
func suiteHint(
	fe validator.FieldError,
) string {
	return suiteProblem(fe.Tag(), fmt.Sprint(fe.Value())).Error()
}

// Struct validates a struct and returns the error message and false if
// invalid. ctx is the request's, so a rule that reads NATS, such as
// valid_target, does it inside the request's trace and stops with it.
func Struct(
	ctx context.Context,
	v any,
) (string, bool) {
	ctx, _ = withRefusals(ctx)

	return result(ctx, reflect.TypeOf(v), instance.StructCtx(ctx, v))
}

// Check is Struct for a caller that can try again: its error is ErrUnread when
// the controller could not read what a rule of v needs.
func Check(
	ctx context.Context,
	v any,
) error {
	ctx, refused := withRefusals(ctx)
	msg, ok := result(ctx, reflect.TypeOf(v), instance.StructCtx(ctx, v))
	switch {
	case ok:
		return nil
	case refused.unread:
		return fmt.Errorf("%w: %s", ErrUnread, msg)
	}

	return errors.New(msg)
}

// Var validates a single variable against a tag string and returns the error
// message and false if invalid. This is useful for path parameters that
// oapi-codegen does not generate validate tags for in strict-server mode.
func Var(
	ctx context.Context,
	field any,
	tag string,
) (string, bool) {
	return result(ctx, nil, instance.VarCtx(ctx, field, tag))
}

// result is the message and the verdict of a check of a value of type root,
// or of one variable for a nil root, that returned err. An error that is not
// the broken rules, such as the one for a nil input or one that is not a
// struct, is a refusal with its own text.
func result(
	ctx context.Context,
	root reflect.Type,
	err error,
) (string, bool) {
	if err == nil {
		return "", true
	}
	var broken validator.ValidationErrors
	if errors.As(err, &broken) {
		return formatErrors(ctx, root, broken), false
	}

	return err.Error(), false
}

// formatErrors is a sentence for each broken rule, for a person: the field
// as its JSON names it, what is wrong, and the rule, which a refusal of a
// definition names, such as (rule max). A custom hint of the rule says what
// is wrong in place of the sentence of the validator's tag.
func formatErrors(
	ctx context.Context,
	root reflect.Type,
	errs validator.ValidationErrors,
) string {
	msgs := make([]string, 0, len(errs))
	for _, fe := range errs {
		name, parent := fieldPath(root, fe)
		text := Hint(ctx, fe)
		if text == "" {
			text = describe(fe, name, parent)
			if name == "" {
				text = "the value " + text
			}
		}
		msg := text + " (rule " + fe.Tag() + ")"
		if name != "" {
			msg = name + ": " + msg
		}
		msgs = append(msgs, msg)
	}

	return strings.Join(msgs, "; ")
}

// describe says what is wrong with the value of the field name, whose
// struct is parent, for a tag that has no custom hint.
func describe(
	fe validator.FieldError,
	name string,
	parent reflect.Type,
) string {
	unit := "characters"
	switch fe.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		unit = "items"
	case reflect.String:
	default:
		unit = ""
	}
	limit := func(more, fewer string) string {
		if unit == "" {
			return fmt.Sprintf("is %s %s", more, fe.Param())
		}

		return fmt.Sprintf("has %s %s %s", fewer, fe.Param(), unit)
	}
	switch fe.Tag() {
	case "required":
		return "is required"
	case "required_without":
		return "is required when " + siblingName(parent, fe.Param()) + " is not given"
	case "required_with":
		return "is required when " + siblingName(parent, fe.Param()) + " is given"
	case "excluded_with":
		return "give " + name + " or " + siblingName(parent, fe.Param()) + ", not both"
	case "max":
		return limit("more than", "more than")
	case "min":
		return limit("less than", "fewer than")
	case "len":
		return limit("not", "not")
	case "oneof":
		return "is not one of: " + fe.Param()
	}

	return "is not valid"
}

// fieldPath is the path of the field of fe by the JSON names of its fields,
// such as body.object_name, and the struct type that holds the field. It walks
// the StructNamespace of fe in root: each name of it is a field of the type
// before it, because the validator made it from root. A field with no JSON name
// keeps its Go name, and an embedded struct with none adds no name, as JSON
// flattens it. An embedded type that is not a struct keeps its name, as in
// JSON. Where the walk meets a type that is not a struct, such as an any that
// holds one, the rest of the path keeps the names of the validator, and the
// holder is nil. Other users of the validator, such as the config, keep the Go
// names, so the names are not the validator's.
func fieldPath(
	root reflect.Type,
	fe validator.FieldError,
) (string, reflect.Type) {
	if root == nil {
		return "", nil
	}
	segments := splitNamespace(fe.StructNamespace())[1:]
	parts := make([]string, 0, len(segments))
	t := deref(root)
	var parent reflect.Type
	for _, seg := range segments {
		name, index, _ := strings.Cut(seg, "[")
		if index != "" {
			index = "[" + index
		}
		f, ok := reflect.StructField{}, false
		if t != nil && t.Kind() == reflect.Struct {
			f, ok = t.FieldByName(name)
		}
		if !ok {
			parts = append(parts, seg)
			t, parent = nil, nil

			continue
		}
		parent = t
		t = deref(f.Type)
		if f.Anonymous && jsontag.Tagged(f) == "" && t.Kind() == reflect.Struct {
			continue
		}
		parts = append(parts, siblingName(parent, name)+index)
		// Each index, such as [0] or [key], is one step into an item.
		for range strings.Count(index, "[") {
			switch t.Kind() {
			case reflect.Array, reflect.Slice, reflect.Map:
				t = deref(t.Elem())
			default:
				t = nil
			}
			if t == nil {
				break
			}
		}
	}

	return strings.Join(parts, "."), parent
}

// splitNamespace splits a namespace of the validator at each dot that is
// not in an index, so a map key such as [a.b] stays whole.
func splitNamespace(
	ns string,
) []string {
	var segments []string
	depth, start := 0, 0
	for i, r := range ns {
		switch {
		case r == '[':
			depth++
		case r == ']' && depth > 0:
			depth--
		case r == '.' && depth == 0:
			segments = append(segments, ns[start:i])
			start = i + 1
		}
	}

	return append(segments, ns[start:])
}

// deref is t with each pointer taken off.
func deref(
	t reflect.Type,
) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	return t
}

// siblingName is the JSON name of the field name of the struct parent, such
// as the field that excluded_with names, or name when parent has no such
// field or there is no parent, as for Var.
func siblingName(
	parent reflect.Type,
	name string,
) string {
	if parent == nil {
		return name
	}
	f, ok := parent.FieldByName(name)
	if !ok {
		return name
	}
	if j := jsontag.Tagged(f); j != "" {
		return j
	}

	return name
}

// Hint is what a failure of a custom validate tag means, such as what a
// signing key must look like, or "" for a tag without one. ctx is the
// request's: the valid_target hint looks up whether the agent is pending.
func Hint(
	ctx context.Context,
	fe validator.FieldError,
) string {
	hintsMu.RLock()
	fn, ok := customHints[fe.Tag()]
	hintsMu.RUnlock()
	if !ok {
		return ""
	}

	return fn(ctx, fe)
}

// tagFactRefs is the rule of text that can hold @fact. references, such as
// the arguments of a command.
const tagFactRefs = "fact_refs"

// scalarReference is what a rule that takes an @fact. reference takes.
const scalarReference = "a scalar @fact. reference: a fact key of one value, a string, a number or a bool, " +
	"which osapi client agent facts list shows."

// factRefHint is why the @fact. reference in fe is refused, or "" for a
// value that is not a reference, whose rule says what it must be.
func factRefHint(
	_ context.Context,
	fe validator.FieldError,
) string {
	v, _ := fe.Value().(string)
	key, isRef := strings.CutPrefix(v, facts.Prefix)
	if !isRef {
		return ""
	}

	return facts.ReferenceProblem(key, false)
}

// AtLeastOneField checks that at least one exported pointer, slice, or map
// field in the struct is non-nil, or that at least one non-pointer field is
// non-zero. Returns an error message and false if all fields are nil/zero
// (i.e., the update body is empty).
func AtLeastOneField(
	v any,
) (string, bool) {
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}

	if rv.Kind() != reflect.Struct {
		return "expected struct", false
	}

	rt := rv.Type()
	for i := range rt.NumField() {
		field := rv.Field(i)
		if !rt.Field(i).IsExported() {
			continue
		}

		switch field.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Map:
			if !field.IsNil() {
				return "", true
			}
		default:
			if !field.IsZero() {
				return "", true
			}
		}
	}

	return "at least one field must be provided", false
}

// Instance returns the shared validator for registering custom validators.
func Instance() *validator.Validate {
	return instance
}

// register reports the error of a registration of a validator to wiring,
// which the start of the process gives. RegisterValidation fails only for
// an empty tag or a nil function.
func register(
	err error,
) {
	if err != nil {
		wiring.Report(fmt.Errorf("register a validator: %w", err))
	}
}

// registerRule adds a rule a behavior declared to the validator, and its
// message to the hints a failure reads.
func registerRule(
	r rule.Custom,
) {
	register(instance.RegisterValidationCtx(r.Tag,
		func(ctx context.Context, fl validator.FieldLevel) bool {
			return r.RequestOnly && inProcess(ctx) || r.Check(fl.Field().String())
		}))
	hintsMu.Lock()
	defer hintsMu.Unlock()
	customHints[r.Tag] = func(_ context.Context, fe validator.FieldError) string {
		return fmt.Sprintf("%q %s", fe.Value(), r.Message)
	}
}

// Breaks is each rule that in breaks, as "<field>:<tag>", with the field as
// its Go path below in, such as "Name:max" or "Body.Target:valid_target". A
// rule on the keys of a map, between keys and endkeys, is
// "<field>:keys:<tag>", as rule.Need names it. A method's declared bad
// inputs are checked against it, so each rule of an input has an input that
// breaks it.
func Breaks(
	in any,
) (out []string) {
	// A tag the validator has no function for panics. The spec check of
	// each DSL reports that tag, so here it breaks nothing.
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()

	err := instance.Struct(in)
	if err == nil {
		return nil
	}
	errs, ok := err.(validator.ValidationErrors)
	if !ok {
		return nil
	}

	seen := map[string]bool{}
	for _, fe := range errs {
		_, field, _ := strings.Cut(fe.StructNamespace(), ".")
		// A rule after dive breaks an item, Servers[0] or Vars[target]: it
		// is the rule of the field, which a refusal names.
		name := itemIndex.ReplaceAllString(field, "")
		// The validator names a broken key and a broken value of one map
		// item the same, and checks the key first: so the first error of an
		// item whose key breaks the key rules is the key's.
		if !seen[field] && keyBroken(in, field) {
			name += ":keys"
		}
		seen[field] = true
		// An OR of rules with a parameter, such as
		// startswith=nats://|startswith=tls://, has its first rule as its
		// name, as rule.Need.Key names it.
		tag, _, _ := strings.Cut(fe.Tag(), "=")
		out = append(out, name+":"+tag)
	}

	return out
}

// keyBroken reports whether field, a map item below in such as
// Body.Vars[target], has a key that breaks the rules between keys and
// endkeys of the map's validate tag.
func keyBroken(
	in any,
	field string,
) bool {
	path, key, ok := strings.Cut(strings.TrimSuffix(field, "]"), "[")
	if !ok {
		return false
	}
	// The path before the first [ is struct fields only.
	v := reflect.Indirect(reflect.ValueOf(in))
	var tag []string
	for name := range strings.SplitSeq(path, ".") {
		f, _ := v.Type().FieldByName(name)
		v = reflect.Indirect(v.FieldByIndex(f.Index))
		tag = strings.Split(f.Tag.Get("validate"), ",")
	}
	start, end := slices.Index(tag, "keys"), slices.Index(tag, "endkeys")
	if v.Kind() != reflect.Map || start < 0 || end <= start+1 {
		return false
	}
	for _, k := range v.MapKeys() {
		// The validator names the item with the key as %v prints it.
		if fmt.Sprint(k) == key {
			return instance.Var(k.Interface(), strings.Join(tag[start+1:end], ",")) != nil
		}
	}

	return false
}

// sizeBytes is s, a size that limit_size permits, such as 512M, in bytes,
// or 0 for a size that it does not permit.
func sizeBytes(
	s string,
) uint64 {
	if !limitSizePattern.MatchString(s) {
		return 0
	}
	shift := strings.Index("KMGT", s[len(s)-1:]) + 1
	n, err := strconv.ParseUint(strings.TrimRight(s, "KMGT"), 10, 64)
	if err != nil || n >= (1<<63)>>(10*shift) {
		return 0
	}

	return n << (10 * shift)
}
