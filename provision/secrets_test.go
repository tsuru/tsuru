// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package provision

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tsuru/tsuru/types/secret"
)

func TestPrivateValuesInStorage(t *testing.T) {
	enabled := &secret.MockSecretStorage{}
	tests := []struct {
		name    string
		storage secret.SecretStorage
		marker  *secret.Marker
		want    bool
		wantErr bool
	}{
		{"noop, no marker", secret.NoopStorage{}, nil, false, false},
		{"noop, not pruned", secret.NoopStorage{}, &secret.Marker{Backend: "vault"}, false, false},
		{"noop, pruned", secret.NoopStorage{}, &secret.Marker{Backend: "vault", Pruned: true}, false, true},
		{"enabled, no marker", enabled, nil, false, false},
		{"enabled, not pruned", enabled, &secret.Marker{Backend: "vault"}, true, false},
		{"enabled, pruned", enabled, &secret.Marker{Backend: "vault", Pruned: true}, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := privateValuesInStorage(tt.storage, tt.marker)
			require.Equal(t, tt.wantErr, err != nil)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestSecretPaths(t *testing.T) {
	require.Equal(t, "apps/myapp", secretPath(secretKindApps, "myapp"))
	require.Equal(t, "apps/myapp/services/mysql/db1", secretServicePath(secretKindApps, "myapp", "mysql", "db1"))
}
