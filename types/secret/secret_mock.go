// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package secret

import (
	"context"
	"errors"
	"maps"
	"sync"
)

// ErrMockStorageDown is the error of a call that FailPutCall or FailDeleteCall
// makes fail.
var ErrMockStorageDown = errors.New("storage down")

var _ SecretStorage = &MockSecretStorage{}

// MockSecretStorage is an in-memory SecretStorage to use in tests. The zero
// value is ready to use and is enabled.
type MockSecretStorage struct {
	Disabled bool

	// GetErr, PutErr and DeleteErr make every call of that kind fail.
	GetErr, PutErr, DeleteErr error
	// FailPutCall makes one write fail: the write number FailPutCall from now.
	// FailDeleteCall does the same for one delete.
	FailPutCall, FailDeleteCall int
	// LateFailPutCall makes one write apply and still fail, like a write that
	// the storage commits but answers after the timeout of the client: the
	// write number LateFailPutCall from now.
	LateFailPutCall int
	// Puts records the path of each write that succeeds.
	Puts []string

	mu   sync.Mutex
	data map[string]Values
}

func (m *MockSecretStorage) Enabled() bool { return !m.Disabled }

func (m *MockSecretStorage) Get(ctx context.Context, path string) (Values, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.GetErr != nil {
		return nil, m.GetErr
	}
	return maps.Clone(m.data[path]), nil
}

func (m *MockSecretStorage) Put(ctx context.Context, path string, values Values) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailPutCall > 0 {
		m.FailPutCall--
		if m.FailPutCall == 0 {
			return ErrMockStorageDown
		}
	}
	if m.PutErr != nil {
		return m.PutErr
	}
	m.Puts = append(m.Puts, path)
	if m.data == nil {
		m.data = map[string]Values{}
	}
	m.data[path] = maps.Clone(values)
	if m.LateFailPutCall > 0 {
		m.LateFailPutCall--
		if m.LateFailPutCall == 0 {
			return ErrMockStorageDown
		}
	}
	return nil
}

func (m *MockSecretStorage) Delete(ctx context.Context, path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailDeleteCall > 0 {
		m.FailDeleteCall--
		if m.FailDeleteCall == 0 {
			return ErrMockStorageDown
		}
	}
	if m.DeleteErr != nil {
		return m.DeleteErr
	}
	delete(m.data, path)
	return nil
}
