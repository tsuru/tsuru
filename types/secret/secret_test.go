// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package secret

import (
	"context"
	"errors"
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

func TestMockSecretStorageFailures(t *testing.T) {
	ctx := context.Background()
	errDown := errors.New("down")
	s := &MockSecretStorage{}
	require.NoError(t, s.Put(ctx, "a", Values{"A": "1"}))
	require.NoError(t, s.Put(ctx, "b", Values{"B": "1"}))
	require.Equal(t, []string{"a", "b"}, s.Puts)

	// the second call from now fails, one time
	s.FailPutCall = 2
	require.NoError(t, s.Put(ctx, "a", Values{"A": "2"}))
	require.ErrorIs(t, s.Put(ctx, "b", Values{"B": "2"}), ErrMockStorageDown)
	require.NoError(t, s.Put(ctx, "b", Values{"B": "3"}))
	require.Equal(t, []string{"a", "b", "a", "b"}, s.Puts)
	s.FailDeleteCall = 2
	require.NoError(t, s.Delete(ctx, "a"))
	require.ErrorIs(t, s.Delete(ctx, "b"), ErrMockStorageDown)
	got, err := s.Get(ctx, "b")
	require.NoError(t, err)
	require.Equal(t, Values{"B": "3"}, got)
	require.NoError(t, s.Delete(ctx, "b"))
	// the countdown stops at zero, so a later call does not fail
	require.Zero(t, s.FailPutCall)
	require.Zero(t, s.FailDeleteCall)

	// every call of a kind fails
	s.GetErr, s.PutErr, s.DeleteErr = errDown, errDown, errDown
	_, err = s.Get(ctx, "a")
	require.ErrorIs(t, err, errDown)
	require.ErrorIs(t, s.Put(ctx, "a", Values{}), errDown)
	require.ErrorIs(t, s.Delete(ctx, "a"), errDown)
	require.Len(t, s.Puts, 4)
}

func TestMarkerIsUnresolved(t *testing.T) {
	var noMarker *Marker
	require.False(t, noMarker.IsUnresolved())
	require.False(t, (&Marker{Pruned: true}).IsUnresolved())
	require.True(t, (&Marker{Unresolved: true}).IsUnresolved())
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
