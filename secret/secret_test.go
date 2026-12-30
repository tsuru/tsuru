// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package secret

import (
	"testing"

	"github.com/tsuru/config"
)

func TestSecretServiceUnknownStorage(t *testing.T) {
	config.Set("secrets:storage", "other")
	defer config.Unset("secrets:storage")
	if _, err := SecretService(); err == nil {
		t.Error("expected an error for an unknown storage")
	}
}

func TestSecretServiceDefaultIsNoop(t *testing.T) {
	storage, err := SecretService()
	if err != nil {
		t.Fatal(err)
	}
	if storage.Enabled() {
		t.Error("with no secrets:storage, the storage must not be enabled")
	}
}

func TestSecretServiceVault(t *testing.T) {
	t.Setenv("VAULT_TOKEN", "root")
	t.Setenv("VAULT_ADDR", "http://127.0.0.1:1")
	for key, value := range map[string]any{"secrets:storage": "vault", "secrets:vault:auth:method": "token"} {
		config.Set(key, value)
		defer config.Unset(key)
	}
	storage, err := SecretService()
	if err != nil {
		t.Fatal(err)
	}
	if !storage.Enabled() {
		t.Error("the vault storage must be enabled")
	}
}
