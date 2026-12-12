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

// Package natsconn is the NATS connection of an osapi process: the server
// that it is on, which its heartbeat carries and the API shows.
package natsconn

import (
	"time"

	natsclient "github.com/osapi-io/nats-client/pkg/client"
)

// Connection is the state of the connection of a process to NATS, from
// natsclient.Client.Connection. A table shows the name and the address of
// the server, and a section each field. No URL has a user part.
type Connection struct {
	_ struct{} `schema:"NATSConnection"`

	Configured    []string  `json:"configured,omitempty"    doc:"Each URL of NATS that the process was given."                                                       table:"-"`
	URL           string    `json:"url,omitempty"           doc:"The URL of the NATS server that the process is on."                                                 table:"-"`
	ServerName    string    `json:"server_name,omitempty"   doc:"The name of the NATS server that the process is on."                                                          label:"Server"`
	ServerID      string    `json:"server_id,omitempty"     doc:"The ID of that server."                                                                             table:"-" label:"Server ID"`
	Addr          string    `json:"addr,omitempty"          doc:"The IP address and the port of that server."`
	Version       string    `json:"version,omitempty"       doc:"The version of that server."                                                                        table:"-"`
	Known         []string  `json:"known,omitempty"         doc:"The URLs of the other servers that the server announced, such as the other members of its cluster." table:"-"`
	ReconnectedAt time.Time `json:"reconnected_at,omitzero" doc:"When the process last connected again to NATS. Absent before the first."                            table:"-" label:"Last reconnect" render:"age"`
}

// From is c as a Connection.
func From(
	c natsclient.Connection,
) *Connection {
	return &Connection{
		Configured:    c.Configured,
		URL:           c.URL,
		ServerName:    c.ServerName,
		ServerID:      c.ServerID,
		Addr:          c.Addr,
		Version:       c.Version,
		Known:         c.Known,
		ReconnectedAt: c.ReconnectedAt,
	}
}
