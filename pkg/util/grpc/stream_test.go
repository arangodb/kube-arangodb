//
// DISCLAIMER
//
// Copyright 2026 ArangoDB GmbH, Cologne, Germany
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// Copyright holder is ArangoDB GmbH, Cologne, Germany
//

package grpc

import (
	"io"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type testSendStream struct {
	grpc.ClientStream

	sendErrAfter int
	sendErr      error

	recv    string
	recvErr error

	sent         int
	closedSend   bool
	closeAndRecv bool
}

func (t *testSendStream) Send(string) error {
	if t.sendErr != nil && t.sent >= t.sendErrAfter {
		return t.sendErr
	}

	t.sent++

	return nil
}

func (t *testSendStream) CloseAndRecv() (string, error) {
	t.closeAndRecv = true

	return t.recv, t.recvErr
}

func (t *testSendStream) CloseSend() error {
	t.closedSend = true

	return nil
}

func testBatches(n int) func() (string, error) {
	i := 0

	return func() (string, error) {
		if i >= n {
			return "", io.EOF
		}

		i++

		return "chunk", nil
	}
}

func Test_Send(t *testing.T) {
	t.Run("all messages sent", func(t *testing.T) {
		s := &testSendStream{recv: "done"}

		resp, err := Send[string, string](s, testBatches(2))
		require.NoError(t, err)
		require.Equal(t, "done", resp)
		require.Equal(t, 2, s.sent)
	})

	t.Run("server ends the stream with a status", func(t *testing.T) {
		s := &testSendStream{sendErrAfter: 1, sendErr: io.EOF, recvErr: status.Error(codes.Unauthenticated, "Unauthenticated")}

		_, err := Send[string, string](s, testBatches(3))
		require.Error(t, err)
		require.NotErrorIs(t, err, io.EOF)
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		require.True(t, s.closeAndRecv)
	})

	t.Run("server completes the stream early", func(t *testing.T) {
		s := &testSendStream{sendErrAfter: 1, sendErr: io.EOF, recv: "early"}

		resp, err := Send[string, string](s, testBatches(3))
		require.NoError(t, err)
		require.Equal(t, "early", resp)
	})

	t.Run("send fails with a transport error", func(t *testing.T) {
		s := &testSendStream{sendErrAfter: 1, sendErr: status.Error(codes.Unavailable, "gone")}

		_, err := Send[string, string](s, testBatches(3))
		require.Equal(t, codes.Unavailable, status.Code(err))
		require.True(t, s.closedSend)
		require.False(t, s.closeAndRecv)
	})
}
