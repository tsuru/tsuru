// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package secret

import (
	"context"
	"maps"
	"sync"
)

var _ SecretStorage = &MockSecretStorage{}

// MockSecretStorage is an in-memory SecretStorage to use in tests. The zero
// value is ready to use and is enabled.
type MockSecretStorage struct {
	Disabled bool

	mu   sync.Mutex
	data map[string]map[string]string
}

func (m *MockSecretStorage) Enabled() bool { return !m.Disabled }

func (m *MockSecretStorage) Get(ctx context.Context, path string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.data[path]), nil
}

func (m *MockSecretStorage) Put(ctx context.Context, path string, values map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		m.data = map[string]map[string]string{}
	}
	m.data[path] = maps.Clone(values)
	return nil
}

func (m *MockSecretStorage) Delete(ctx context.Context, path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, path)
	return nil
}
