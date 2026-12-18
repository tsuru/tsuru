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
	require.ErrorIs(t, s.Put(ctx, "apps/myapp", map[string]string{"A": "1"}), ErrNotEnabled)
	require.ErrorIs(t, s.Delete(ctx, "apps/myapp"), ErrNotEnabled)
}

func TestMockSecretStorage(t *testing.T) {
	ctx := context.Background()
	s := &MockSecretStorage{}
	require.True(t, s.Enabled())

	got, err := s.Get(ctx, "apps/myapp")
	require.NoError(t, err)
	require.Empty(t, got)

	values := map[string]string{"A": "1", "B": "2"}
	require.NoError(t, s.Put(ctx, "apps/myapp", values))
	values["A"] = "changed by the caller"

	got, err = s.Get(ctx, "apps/myapp")
	require.NoError(t, err)
	require.Equal(t, map[string]string{"A": "1", "B": "2"}, got)
	got["B"] = "changed by the caller"

	// Put replaces the whole content of path
	require.NoError(t, s.Put(ctx, "apps/myapp", map[string]string{"B": "2"}))
	got, err = s.Get(ctx, "apps/myapp")
	require.NoError(t, err)
	require.Equal(t, map[string]string{"B": "2"}, got)

	require.NoError(t, s.Delete(ctx, "apps/myapp"))
	got, err = s.Get(ctx, "apps/myapp")
	require.NoError(t, err)
	require.Empty(t, got)

	require.False(t, (&MockSecretStorage{Disabled: true}).Enabled())
}
