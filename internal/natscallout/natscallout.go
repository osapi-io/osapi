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

// Package natscallout is osapi's NATS auth callout service. A NATS server
// with an auth_callout block sends each new connection to it, and it decides
// who the connection is: a host with a join token, or an admitted agent with
// its NATS user key. It answers with a user JWT that has the permissions of
// that role, signed with the issuer key that the server's block names.
package natscallout

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/natsjwt"
)

// Subject is where a NATS server sends each authorization request.
const Subject = "$SYS.REQ.USER.AUTH"

// ErrRefused is a connection that the callout does not admit.
var ErrRefused = errors.New("refused")

// Undecided is the reason that the server gets for a connection that the
// callout could not decide, such as when it could not read the enrollment
// bucket. The cause can name a bucket or a NATS error, so it goes to the log
// of the controller, not to the server.
const Undecided = "the callout could not decide the connection"

// maxInFlight is the most authorization requests that Serve answers at
// once. A NATS subscription calls its handler for one message at a time.
// Without this, each KV read of one decision holds up every connection that
// waits behind it, and a reconnect of many agents at once can pass the
// server's callout timeout.
var maxInFlight = 32

// Decision is who a connection is: its name, and what it may do until it
// expires.
type Decision struct {
	// Name is the user's name in the server, such as agent:<machine ID>.
	Name string
	// Permissions are the subjects of its role.
	Permissions bus.Permissions
	// Expires is when the server closes the connection, or zero for never.
	Expires time.Time
}

// Decide is who the connection of req is, or an error that refuses it. The
// message of an ErrRefused error goes back to the server, so it must hold no
// secret. Each other error goes to the log, and the server gets Undecided.
// Serve calls Decide for many connections at once.
type Decide func(ctx context.Context, req *jwt.AuthorizationRequest) (Decision, error)

// Service answers the authorization requests of a NATS server.
type Service struct {
	// Issuer is the account key that the server's auth_callout names as its
	// issuer. It signs each answer and each user JWT.
	Issuer nkeys.KeyPair
	// Account is the account that a user joins, such as OSAPI.
	Account string
	// Decide decides each connection.
	Decide Decide
	Logger *slog.Logger
}

// Reply is the answer to the authorization request in data: a signed
// response with a user JWT, or with the reason of a refusal.
func (s Service) Reply(
	ctx context.Context,
	data []byte,
) ([]byte, error) {
	rc, err := jwt.DecodeAuthorizationRequestClaims(string(data))
	if err != nil {
		return nil, fmt.Errorf("the authorization request: %w", err)
	}
	req := &rc.AuthorizationRequest
	resp := jwt.NewAuthorizationResponseClaims(req.UserNkey)
	resp.Audience = req.Server.ID
	d, err := s.Decide(ctx, req)
	switch {
	case errors.Is(err, ErrRefused):
		resp.Error = err.Error()
	case err != nil:
		s.logger().Warn("could not decide a connection", slog.String("error", err.Error()))
		resp.Error = Undecided
	default:
		uc := jwt.NewUserClaims(req.UserNkey)
		uc.Name = d.Name
		uc.Audience = s.Account
		uc.Pub.Allow = d.Permissions.Publish
		uc.Sub.Allow = d.Permissions.Subscribe
		if d.Permissions.Responses {
			r := natsjwt.Response
			uc.Resp = &r
		}
		if !d.Expires.IsZero() {
			uc.Expires = d.Expires.Unix()
		}
		token, err := uc.Encode(s.Issuer)
		if err != nil {
			return nil, fmt.Errorf("sign the user: %w", err)
		}
		resp.Jwt = token
	}
	out, err := resp.Encode(s.Issuer)
	if err != nil {
		return nil, fmt.Errorf("sign the answer: %w", err)
	}

	return []byte(out), nil
}

// Conn is the connection that the callout answers on: it subscribes to the
// authorization requests and sends each answer. A *natsclient.Client is one.
type Conn interface {
	QueueSubscribe(
		ctx context.Context,
		subject string,
		queue string,
		handler natsclient.MsgHandler,
	) (*nats.Subscription, error)
	Respond(ctx context.Context, msg *nats.Msg, data []byte) error
}

// logger is the Logger, or the default logger when it is nil.
func (s Service) logger() *slog.Logger {
	l := s.Logger
	if l == nil {
		l = slog.Default()
	}

	return l.With(slog.String("subsystem", "controller.callout"))
}

// Serve subscribes to the authorization requests, and answers each one until
// ctx ends or the subscription stops, at most maxInFlight at once. It does not
// block. conn must be a connection of one of the server's auth_users, which
// the callout does not decide. The subscription is in bus.ControllerQueue:
// the server sends each request as a message, so one controller of the group
// answers it and writes its audit entry.
func (s Service) Serve(
	ctx context.Context,
	conn Conn,
) (*nats.Subscription, error) {
	slots := make(chan struct{}, maxInFlight)
	sub, err := conn.QueueSubscribe(
		ctx,
		Subject,
		bus.ControllerQueue,
		func(msgCtx context.Context, msg *nats.Msg) {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			go func() {
				defer func() { <-slots }()
				s.answer(msgCtx, conn, msg)
			}()
		},
	)
	if err != nil {
		return nil, fmt.Errorf("subscribe to %s: %w", Subject, err)
	}

	return sub, nil
}

// answer sends the reply to the authorization request msg.
func (s Service) answer(
	ctx context.Context,
	conn Conn,
	msg *nats.Msg,
) {
	out, err := s.Reply(ctx, msg.Data)
	if err != nil {
		s.logger().Warn("could not answer an authorization request",
			slog.String("error", err.Error()))

		return
	}
	if err := conn.Respond(ctx, msg, out); err != nil {
		s.logger().Warn("could not send the answer to an authorization request",
			slog.String("error", err.Error()))
	}
}

// VerifyNkey is nil when the connection of req holds the seed of its nkey:
// the server's nonce, signed with that key. The server does not check it,
// because the callout decides the connection.
func VerifyNkey(
	req *jwt.AuthorizationRequest,
) error {
	o := req.ConnectOptions
	if o.Nkey == "" || o.SignedNonce == "" {
		return fmt.Errorf("%w: no nkey", ErrRefused)
	}
	key, err := nkeys.FromPublicKey(o.Nkey)
	if err != nil {
		return fmt.Errorf("%w: the nkey is not a public key", ErrRefused)
	}
	sig, err := decodeSig(o.SignedNonce)
	if err != nil || key.Verify([]byte(req.ClientInformation.Nonce), sig) != nil {
		return fmt.Errorf("%w: the nonce is not signed by the nkey", ErrRefused)
	}

	return nil
}

// decodeSig is a signature as a client sends it, in raw URL base64.
func decodeSig(
	s string,
) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(s)
}
