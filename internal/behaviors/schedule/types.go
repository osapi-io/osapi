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

package schedule

import "github.com/osapi-io/osapi/pkg/sdk/types"

// ListInput takes nothing: list reads every schedule that osapi deployed.
type ListInput struct{}

// GetInput names the schedule to read.
type GetInput struct {
	Name string `json:"name" validate:"required,max=64,resource_name,no_option" doc:"The schedule, such as backup"`
}

// CreateInput is a schedule for osapi to deploy: the command of an object of
// the object store, run as user at the times of the calendar, as the units
// osapi-<name>.service and osapi-<name>.timer.
type CreateInput struct {
	Name        string            `json:"name"                   validate:"required,max=64,resource_name,no_option"               doc:"The schedule, and the name of its units, such as backup for osapi-backup.timer"                                       telemetry:"attr"`
	Object      string            `json:"object"                 validate:"required,min=1,max=255,schedule_command"               doc:"The object that holds the command, from osapi client file upload"`
	Schedule    string            `json:"schedule"               validate:"required,calendar"                                     doc:"A calendar of systemd OnCalendar=, such as *-*-* 02:00:00, Mon..Fri 08:00 or daily"`
	User        string            `json:"user,omitempty"         validate:"omitempty,account_name"                                doc:"The user the command runs as; root when empty"`
	ContentType types.ContentType `json:"content_type,omitempty" validate:"omitempty,enum"                                        doc:"The content type: raw, or template to render the object with the agent's facts and vars; the object's own when empty"`
	Vars        map[string]string `json:"vars,omitempty"         validate:"omitempty,dive,keys,no_linebreak,endkeys,no_linebreak" doc:"The vars of a template, as key=value; a key or a value has no line breaks"`
	Limits      types.Limits      `json:"limits,omitzero"        validate:"omitempty"                                             doc:"The resource limits of the command, which osapi writes in its service unit; none when empty"                          telemetry:"attr"`
}

// UpdateInput is a new object, or new settings, for a schedule that osapi
// deployed. An empty field keeps what the schedule has.
type UpdateInput struct {
	Name        string            `json:"name"                   validate:"required,max=64,resource_name,no_option"               doc:"The schedule, such as backup"                                                                             telemetry:"attr"`
	Object      string            `json:"object,omitempty"       validate:"omitempty,min=1,max=255,schedule_command"              doc:"The object of the command; the schedule's own when empty"`
	Schedule    string            `json:"schedule,omitempty"     validate:"omitempty,calendar"                                    doc:"A new calendar; the schedule's own when empty"`
	User        string            `json:"user,omitempty"         validate:"omitempty,account_name"                                doc:"The user the command runs as; the schedule's own when empty"`
	ContentType types.ContentType `json:"content_type,omitempty" validate:"omitempty,enum"                                        doc:"The content type, raw or template; the object's own when empty"`
	Vars        map[string]string `json:"vars,omitempty"         validate:"omitempty,dive,keys,no_linebreak,endkeys,no_linebreak" doc:"The vars of a template, as key=value; a key or a value has no line breaks"`
	Limits      types.Limits      `json:"limits,omitzero"        validate:"omitempty"                                             doc:"The resource limits of the command, in place of all of the schedule's own; the schedule's own when empty" telemetry:"attr"`
}

// DeleteInput names the schedule that osapi removes.
type DeleteInput struct {
	Name string `json:"name" validate:"required,max=64,resource_name,no_option" doc:"The schedule, such as backup" telemetry:"attr"`
}

// Entry is a schedule that osapi deployed.
type Entry struct {
	Name     string       `json:"name"     doc:"The schedule"`
	Object   string       `json:"object"   doc:"The object of its command"`
	Schedule string       `json:"schedule" doc:"Its calendar, as systemd OnCalendar= takes it"`
	User     string       `json:"user"     doc:"The user its command runs as"`
	Limits   types.Limits `json:"limits"   doc:"The resource limits of its command"`
}

// Result is a schedule after a write.
type Result struct {
	Name    string       `json:"name"    doc:"The schedule"`
	Changed bool         `json:"changed" doc:"Whether the host changed"`
	Limits  types.Limits `json:"limits"  doc:"The resource limits of its command after the write"`
}
