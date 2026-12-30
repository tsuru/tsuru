// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package secret defines the storage of private environment variables in a
// trusted secret service. See https://github.com/tsuru/tsuru/issues/2958.
package secret

import (
	"context"
	"errors"
)

var ErrNotEnabled = errors.New("secret storage is not enabled")

// Values holds the key/value pairs stored at one path.
type Values map[string]string

type SecretStorage interface {
	// Enabled reports whether values must be kept out of the database.
	Enabled() bool
	// Get returns all key/value pairs stored at path. A path that does not
	// exist returns an empty map and a nil error.
	Get(ctx context.Context, path string) (Values, error)
	// Put replaces the whole content of path.
	Put(ctx context.Context, path string, values Values) error
	// Delete permanently removes path and all of its versions. A path that
	// does not exist returns a nil error.
	Delete(ctx context.Context, path string) error
}

// Marker is stored in the app and job documents once their private values
// were written to a secret storage. It is needed because an empty value
// cannot be told apart from a legitimately empty variable.
type Marker struct {
	// Backend is the name of the storage holding the values, e.g. "vault".
	Backend string
	// Pruned is true when private values were removed from the database.
	Pruned bool
	// Unresolved is set on a copy when Get on the storage failed and the
	// private variables have no values. The provisioner then keeps the values
	// that the cluster already has. It is never saved.
	Unresolved bool `bson:"-"`
}

// IsUnresolved reports whether m is set and Unresolved.
func (m *Marker) IsUnresolved() bool {
	return m != nil && m.Unresolved
}

var _ SecretStorage = NoopStorage{}

// NoopStorage is the default SecretStorage. Enabled returns false, so callers
// keep values in the database and never call the other methods.
type NoopStorage struct{}

func (NoopStorage) Enabled() bool { return false }

func (NoopStorage) Get(ctx context.Context, path string) (Values, error) {
	return nil, ErrNotEnabled
}

func (NoopStorage) Put(ctx context.Context, path string, values Values) error {
	return ErrNotEnabled
}

func (NoopStorage) Delete(ctx context.Context, path string) error {
	return ErrNotEnabled
}
