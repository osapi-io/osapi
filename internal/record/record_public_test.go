// Copyright (c) 2027 John Dewey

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

package record_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/record"
)

type RecordPublicTestSuite struct {
	suite.Suite

	pub  pki.PublicKey
	priv pki.PrivateKey
}

func (s *RecordPublicTestSuite) SetupTest() {
	pub, priv, err := pki.GenerateKey()
	s.Require().NoError(err)
	s.pub, s.priv = pub, priv
}

// base is a record of machine m1 at agents.m1 of the bucket registry.
func base() record.Record {
	return record.Record{
		Bucket:    "registry",
		Key:       "agents.m1",
		MachineID: "m1",
		Sequence:  7,
		Time:      time.Date(2027, 1, 1, 0, 0, 0, 5, time.UTC),
		Value:     []byte(`{"hostname":"web-01"}`),
	}
}

// signed is r with the signature of priv.
func signed(
	r record.Record,
	priv pki.PrivateKey,
) record.Record {
	r.Signature = pki.Sign(priv, r.Signed())

	return r
}

// encode is the JSON of r.
func (s *RecordPublicTestSuite) encode(
	r record.Record,
) []byte {
	data, err := json.Marshal(r)
	s.Require().NoError(err)

	return data
}

func (s *RecordPublicTestSuite) TestParse() {
	tests := []struct {
		name         string
		data         func() []byte
		validateFunc func(*record.Record, error)
	}{
		{
			name: "a signed record",
			data: func() []byte { return s.encode(signed(base(), s.priv)) },
			validateFunc: func(r *record.Record, err error) {
				s.Require().NoError(err)
				s.Equal("agents.m1", r.Key)
				s.Equal(uint64(7), r.Sequence)
				s.Equal(base().Time.UnixNano(), r.Time.UnixNano())
				s.JSONEq(`{"hostname":"web-01"}`, string(r.Value))
			},
		},
		{
			name: "a value that is not JSON",
			data: func() []byte { return []byte("2027-01-01T00:00:00Z") },
			validateFunc: func(r *record.Record, err error) {
				s.Nil(r)
				s.ErrorIs(err, record.ErrNoSignature)
			},
		},
		{
			name: "a record with no signature",
			data: func() []byte { return s.encode(base()) },
			validateFunc: func(_ *record.Record, err error) {
				s.ErrorIs(err, record.ErrNoSignature)
			},
		},
		{
			name: "a value of the old form with a signature field",
			data: func() []byte {
				return []byte(`{"machine_id":"m1","hostname":"web-01","signature":"c2ln"}`)
			},
			validateFunc: func(_ *record.Record, err error) {
				s.ErrorIs(err, record.ErrNoSignature)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(record.Parse(tc.data()))
		})
	}
}

func (s *RecordPublicTestSuite) TestOpen() {
	tests := []struct {
		name         string
		record       func() record.Record
		bucket       string
		key          string
		machineID    string
		validateFunc func(*record.Record, error)
	}{
		{
			name:      "a record of its place",
			record:    base,
			bucket:    "registry",
			key:       "agents.m1",
			machineID: "m1",
			validateFunc: func(r *record.Record, err error) {
				s.Require().NoError(err)
				s.Equal("m1", r.MachineID)
			},
		},
		{
			name:      "a record of a different bucket",
			record:    base,
			bucket:    "facts",
			key:       "agents.m1",
			machineID: "m1",
			validateFunc: func(r *record.Record, err error) {
				s.Nil(r)
				s.ErrorIs(err, record.ErrWrongPlace)
			},
		},
		{
			name:      "a record of a different key",
			record:    base,
			bucket:    "registry",
			key:       "agents.m2",
			machineID: "m1",
			validateFunc: func(_ *record.Record, err error) {
				s.ErrorIs(err, record.ErrWrongPlace)
			},
		},
		{
			name:      "a record of a different machine",
			record:    base,
			bucket:    "registry",
			key:       "agents.m1",
			machineID: "m2",
			validateFunc: func(_ *record.Record, err error) {
				s.ErrorIs(err, record.ErrWrongPlace)
			},
		},
		{
			name:      "a value that is not a record",
			record:    func() record.Record { return record.Record{} },
			bucket:    "registry",
			key:       "agents.m1",
			machineID: "m1",
			validateFunc: func(_ *record.Record, err error) {
				s.ErrorIs(err, record.ErrNoSignature)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			data := s.encode(signed(tc.record(), s.priv))
			if tc.record().Bucket == "" {
				data = s.encode(tc.record())
			}
			tc.validateFunc(record.Open(data, tc.bucket, tc.key, tc.machineID))
		})
	}
}

func (s *RecordPublicTestSuite) TestSigned() {
	tests := []struct {
		name         string
		change       func(*record.Record)
		validateFunc func(same bool)
	}{
		{
			name:         "the same fields",
			change:       func(*record.Record) {},
			validateFunc: func(same bool) { s.True(same) },
		},
		{
			name:         "a different bucket",
			change:       func(r *record.Record) { r.Bucket = "facts" },
			validateFunc: func(same bool) { s.False(same) },
		},
		{
			name: "a byte that moves from the key to the machine ID",
			change: func(r *record.Record) {
				r.Key, r.MachineID = "agents.m", "1m1"
			},
			validateFunc: func(same bool) { s.False(same) },
		},
		{
			name:         "a different sequence",
			change:       func(r *record.Record) { r.Sequence++ },
			validateFunc: func(same bool) { s.False(same) },
		},
		{
			name:         "a different time",
			change:       func(r *record.Record) { r.Time = r.Time.Add(time.Nanosecond) },
			validateFunc: func(same bool) { s.False(same) },
		},
		{
			name:         "a different value",
			change:       func(r *record.Record) { r.Value = []byte(`{}`) },
			validateFunc: func(same bool) { s.False(same) },
		},
		{
			name:         "a different signature, which Signed does not cover",
			change:       func(r *record.Record) { r.Signature = []byte("x") },
			validateFunc: func(same bool) { s.True(same) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := base()
			want := r.Signed()
			tc.change(&r)
			tc.validateFunc(string(want) == string(r.Signed()))
			s.Contains(string(r.Signed()), record.Domain)
		})
	}
}

func (s *RecordPublicTestSuite) TestVerify() {
	other, otherPriv, err := pki.GenerateKey()
	s.Require().NoError(err)

	tests := []struct {
		name         string
		record       func() record.Record
		keys         []pki.PublicKey
		validateFunc func(error)
	}{
		{
			name:         "the key of the signer",
			record:       func() record.Record { return signed(base(), s.priv) },
			keys:         []pki.PublicKey{s.pub},
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:         "the key of the signer after a different key",
			record:       func() record.Record { return signed(base(), s.priv) },
			keys:         []pki.PublicKey{other, s.pub},
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:         "a key of a different signer",
			record:       func() record.Record { return signed(base(), otherPriv) },
			keys:         []pki.PublicKey{s.pub},
			validateFunc: func(err error) { s.ErrorIs(err, record.ErrBadSignature) },
		},
		{
			name: "a value that changed after the signature",
			record: func() record.Record {
				r := signed(base(), s.priv)
				r.Value = []byte(`{"hostname":"web-02"}`)

				return r
			},
			keys:         []pki.PublicKey{s.pub},
			validateFunc: func(err error) { s.ErrorIs(err, record.ErrBadSignature) },
		},
		{
			name:         "no key",
			record:       func() record.Record { return signed(base(), s.priv) },
			validateFunc: func(err error) { s.ErrorIs(err, record.ErrBadSignature) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := tc.record()
			tc.validateFunc(r.Verify(tc.keys))
		})
	}
}

func (s *RecordPublicTestSuite) TestReason() {
	tests := []struct {
		name         string
		err          error
		validateFunc func(string)
	}{
		{
			name:         "a cause of the package",
			err:          record.ErrReplay,
			validateFunc: func(got string) { s.Equal("replay", got) },
		},
		{
			name:         "a wrapped cause",
			err:          fmt.Errorf("read agents.m1: %w", record.ErrNotAdmitted),
			validateFunc: func(got string) { s.Equal("not admitted", got) },
		},
		{
			name:         "a different error",
			err:          errors.New("timeout"),
			validateFunc: func(got string) { s.Empty(got) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(record.Reason(tc.err))
		})
	}
}

func TestRecordPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RecordPublicTestSuite))
}
