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

package controller_test

import (
	"context"
	"log/slog"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/controller"
	filemocks "github.com/osapi-io/osapi/internal/controller/endpoints/file/mocks"
	"github.com/osapi-io/osapi/internal/controller/mocks"
	"github.com/osapi-io/osapi/internal/templates"
)

type FilesPublicTestSuite struct {
	suite.Suite
}

func TestFilesPublicTestSuite(t *testing.T) {
	suite.Run(t, new(FilesPublicTestSuite))
}

func (s *FilesPublicTestSuite) TestOpenFileBuckets() {
	tests := []struct {
		name       string
		objErr     error
		seedErr    error
		kvErr      error
		wantObject bool
		wantState  bool
	}{
		{
			name:       "when both buckets open returns both",
			wantObject: true,
			wantState:  true,
		},
		{
			name:      "when the Object Store fails runs without it",
			objErr:    errBoom,
			wantState: true,
		},
		{
			name:       "when the templates do not seed runs with the Object Store",
			seedErr:    errBoom,
			wantObject: true,
			wantState:  true,
		},
		{
			name:       "when the file-state bucket fails runs without it",
			kvErr:      errBoom,
			wantObject: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			nc := mocks.NewMockFileBuckets(ctrl)
			controller.SetSeedTemplates(func(
				context.Context, *slog.Logger, templates.TemplateStore, string,
			) error {
				return tc.seedErr
			})
			nc.EXPECT().ObjectStoreCreateOrUpdate(gomock.Any(), gomock.Any()).Return(tc.objErr)
			nc.EXPECT().KVStatus(gomock.Any(), "ns-file-state").Return(nil, tc.kvErr)

			objBucket, stateBucket := controller.ExportOpenFileBuckets(
				context.Background(),
				slog.Default(),
				nc,
				"ns",
				natsConfig(),
			)

			s.Equal(tc.wantObject, objBucket != "")
			s.Equal(tc.wantState, stateBucket != "")
		})
	}
}

// TestFileDeps holds the file group's buckets to the names the controller
// opened: each call goes to its bucket, and a bucket that is not open is nil.
// The agents of the registry and the most bytes of an upload go to the
// group as they are.
func (s *FilesPublicTestSuite) TestFileDeps() {
	ctrl := gomock.NewController(s.T())
	nc := mocks.NewMockFileBuckets(ctrl)
	agents := filemocks.NewMockAgents(ctrl)
	ctx := context.Background()

	none := controller.ExportFileDeps(nc, "", "", agents, 1024)
	s.Nil(none.Objects)
	s.Nil(none.States)
	s.Same(agents, none.Agents)
	s.Equal(int64(1024), none.MaxUpload)

	d := controller.ExportFileDeps(nc, "objects", "state", agents, 1024)
	nc.EXPECT().ObjectPut(ctx, "objects", jetstream.ObjectMeta{Name: "a"}, nil).Return(nil, nil)
	nc.EXPECT().ObjectInfo(ctx, "objects", "a").Return(nil, nil)
	nc.EXPECT().ObjectDelete(ctx, "objects", "a").Return(nil)
	nc.EXPECT().ObjectList(ctx, "objects").Return(nil, nil)
	nc.EXPECT().KVKeys(ctx, "state").Return([]string{"k"}, nil)
	nc.EXPECT().KVGet(ctx, "state", "k").Return(nil, nil)

	_, err := d.Objects.Put(ctx, jetstream.ObjectMeta{Name: "a"}, nil)
	s.Require().NoError(err)
	_, err = d.Objects.Info(ctx, "a")
	s.Require().NoError(err)
	s.NoError(d.Objects.Delete(ctx, "a"))
	_, err = d.Objects.List(ctx)
	s.Require().NoError(err)
	keys, err := d.States.Keys(ctx)
	s.Require().NoError(err)
	s.Equal([]string{"k"}, keys)
	_, err = d.States.Get(ctx, "k")
	s.Require().NoError(err)
}

func (s *FilesPublicTestSuite) TearDownSubTest() {
	controller.ResetSeedTemplates()
}
