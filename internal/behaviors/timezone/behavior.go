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

// Package timezone is the timezone behavior: the timezone of the host.
//
//nolint:goconst // the example data of the definition
package timezone

import (
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Behavior is the timezone of the host. gohai reads it, and timedatectl
// sets it, on each Linux family.
var Behavior = behavior.Register(behavior.Define(
	"timezone", "The timezone of the host",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaConfig),
	behavior.CLI,
	behavior.Platform(behavior.PlatformLinux, newReader),
	behavior.Read("get", Get).
		Describe("Get the timezone of the host").
		Explain("Reads the IANA name of the timezone and its offset from UTC now: the "+
			"zone that /etc/localtime links to, or /etc/timezone.").
		Example("A host on UTC", GetInput{}, Entry{Timezone: "UTC", UTCOffset: "+00:00"},
			behavior.Exists("/etc/timezone", "UTC\n"),
		).
		// Fedora, openSUSE and Debian 13 have no /etc/timezone: the link
		// of /etc/localtime names the zone.
		Example("A host with no /etc/timezone", GetInput{},
			Entry{Timezone: "Etc/UTC", UTCOffset: "+00:00"},
			behavior.Links("/etc/localtime", "../usr/share/zoneinfo/Etc/UTC"),
		),
	behavior.Write("update", Update).AdminOnly().
		Runs("timedatectl").
		Root("timedatectl", "set-timezone", behavior.Arg(
			behavior.Class("[A-Za-z0-9_+]", 1), behavior.Class("[A-Za-z0-9_+/-]", 0, 31))).
		Describe("Set the timezone of the host").
		Explain("Sets the timezone with timedatectl set-timezone. A host that already "+
			"has the timezone, as gohai reads it, does not change and reports changed: false.").
		Example("Set a new timezone", UpdateInput{Timezone: "America/New_York"},
			Result{Timezone: "America/New_York", Changed: true},
			behavior.Exists("/etc/timezone", "UTC\n"),
			behavior.ExistsAfter("timedatectl set-timezone America/New_York", "/etc/timezone",
				"America/New_York\n"),
			behavior.Ran("timedatectl", "set-timezone", "America/New_York"),
			behavior.Reads(GetInput{}, Entry{Timezone: "America/New_York"}),
		).
		// After sets the timezone first, as a live host can run it: the
		// integration test runs these on CI's runner and puts its timezone
		// back.
		Example("A host that already has the timezone", UpdateInput{Timezone: "UTC"},
			Result{Timezone: "UTC"},
			behavior.Exists("/etc/timezone", "America/New_York\n"),
			behavior.ExistsAfter("timedatectl set-timezone UTC", "/etc/timezone", "UTC\n"),
			behavior.After(UpdateInput{Timezone: "UTC"}),
			behavior.Reads(GetInput{}, Entry{Timezone: "UTC"}),
		).
		Fails("A name that is not a timezone", UpdateInput{Timezone: "../../etc/passwd"},
			"not a valid timezone name").
		Fails("A name that starts with a dash", UpdateInput{Timezone: "-UTC"},
			"not a valid timezone name").
		// 32 is the longest IANA name, and the longest that the shape
		// of timedatectl permits.
		Fails("A name longer than 32 characters",
			UpdateInput{Timezone: strings.Repeat("a", 33)}, "not a valid timezone name"),
))
