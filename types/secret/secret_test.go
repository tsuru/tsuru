// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package secret

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNoopStorage(t *testing.T) {
	ctx := context.Background()
	s := NoopStorage{}
	require.False(t, s.Enabled())
	_, err := s.Get(ctx, "apps/myapp")
	require.ErrorIs(t, err, ErrNotEnabled)
	require.ErrorIs(t, s.Put(ctx, "apps/myapp", Values{"A": "1"}), ErrNotEnabled)
	require.ErrorIs(t, s.Delete(ctx, "apps/myapp"), ErrNotEnabled)
}

func TestMockSecretStorage(t *testing.T) {
	ctx := context.Background()
	s := &MockSecretStorage{}
	require.True(t, s.Enabled())

	got, err := s.Get(ctx, "apps/myapp")
	require.NoError(t, err)
	require.Empty(t, got)

	values := Values{"A": "1", "B": "2"}
	require.NoError(t, s.Put(ctx, "apps/myapp", values))
	values["A"] = "changed by the caller"

	got, err = s.Get(ctx, "apps/myapp")
	require.NoError(t, err)
	require.Equal(t, Values{"A": "1", "B": "2"}, got)
	got["B"] = "changed by the caller"

	// Put replaces the whole content of path
	require.NoError(t, s.Put(ctx, "apps/myapp", Values{"B": "2"}))
	got, err = s.Get(ctx, "apps/myapp")
	require.NoError(t, err)
	require.Equal(t, Values{"B": "2"}, got)

	require.NoError(t, s.Delete(ctx, "apps/myapp"))
	got, err = s.Get(ctx, "apps/myapp")
	require.NoError(t, err)
	require.Empty(t, got)

	require.False(t, (&MockSecretStorage{Disabled: true}).Enabled())
}

func TestMockSecretStorageFailPutCall(t *testing.T) {
	ctx := context.Background()
	m := &MockSecretStorage{}
	// with no failure asked, the counters stay at zero
	require.NoError(t, m.Put(ctx, "p", Values{"A": "0"}))
	require.Zero(t, m.FailPutCall)
	require.Zero(t, m.LateFailPutCall)

	// the second write from now fails, and nothing is written
	m.FailPutCall = 2
	require.NoError(t, m.Put(ctx, "p", Values{"A": "1"}))
	require.ErrorIs(t, m.Put(ctx, "p", Values{"A": "2"}), ErrMockStorageDown)
	require.NoError(t, m.Put(ctx, "p", Values{"A": "3"}))
	values, err := m.Get(ctx, "p")
	require.NoError(t, err)
	require.Equal(t, Values{"A": "3"}, values)

	// the second write from now applies, and still fails
	m.Puts = nil
	m.LateFailPutCall = 2
	require.NoError(t, m.Put(ctx, "p", Values{"A": "4"}))
	require.ErrorIs(t, m.Put(ctx, "p", Values{"A": "5"}), ErrMockStorageDown)
	values, err = m.Get(ctx, "p")
	require.NoError(t, err)
	require.Equal(t, Values{"A": "5"}, values)
	require.Equal(t, []string{"p", "p"}, m.Puts)
	require.NoError(t, m.Put(ctx, "p", Values{"A": "6"}))
}
