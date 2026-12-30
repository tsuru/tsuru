// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package secret builds the storage of private environment variables that
// secrets:storage names. See https://github.com/tsuru/tsuru/issues/2958.
package secret

import (
	"context"
	"fmt"

	"github.com/tsuru/config"
	"github.com/tsuru/tsuru/secret/vault"
	"github.com/tsuru/tsuru/types/secret"
)

// SecretService returns the storage that secrets:storage names. With no
// storage configured, it returns the noop storage, so nothing changes.
func SecretService() (secret.SecretStorage, error) {
	backend, _ := config.GetString("secrets:storage")
	switch backend {
	case "":
		return secret.NoopStorage{}, nil
	case "vault":
		return vault.New(context.Background())
	}
	return nil, fmt.Errorf("unknown secret storage %q in secrets:storage, the options are: vault", backend)
}
