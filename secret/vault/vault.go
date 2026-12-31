// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vault

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	vaultapi "github.com/hashicorp/vault/api"
	"github.com/hashicorp/vault/api/auth/kubernetes"
	"github.com/tsuru/config"
	"github.com/tsuru/tsuru/log"
	tsuruNet "github.com/tsuru/tsuru/net"
	"github.com/tsuru/tsuru/types/secret"
)

// vaultStorage keeps the values in a KV v2 secrets engine of Vault. Each path
// of tsuru is one secret, and each variable is one key of it.
type vaultStorage struct {
	kv     *vaultapi.KVv2
	prefix string
}

// New reads secrets:vault and logs in to Vault.
func New(ctx context.Context) (secret.SecretStorage, error) {
	// DefaultConfig reads VAULT_ADDR and the other VAULT_ variables
	cfg := vaultapi.DefaultConfig()
	if cfg.Error != nil {
		return nil, fmt.Errorf("unable to read the vault configuration: %w", cfg.Error)
	}
	if address, _ := config.GetString("secrets:vault:address"); address != "" {
		cfg.Address = address
	} else if os.Getenv(vaultapi.EnvVaultAddress) == "" {
		// without this, the client uses its default address, on localhost
		return nil, errors.New("secrets:storage is vault, but neither secrets:vault:address nor VAULT_ADDR is set")
	}
	if os.Getenv(vaultapi.EnvVaultClientTimeout) == "" {
		// the default of the client, 60 seconds, holds a deploy too long before the fallback
		cfg.Timeout = 10 * time.Second
	}
	cfg.HttpClient.Transport = tsuruNet.OtelTransport(cfg.HttpClient.Transport)
	// NewClient reads VAULT_TOKEN
	client, err := vaultapi.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("unable to create the vault client: %w", err)
	}
	method, _ := config.GetString("secrets:vault:auth:method")
	switch method {
	case "token":
		if client.Token() == "" {
			return nil, errors.New("secrets:vault:auth:method is token, but VAULT_TOKEN is not set")
		}
	case "kubernetes":
		role, _ := config.GetString("secrets:vault:auth:role")
		if role == "" {
			return nil, errors.New("secrets:vault:auth:method is kubernetes, but secrets:vault:auth:role is not set")
		}
		authMount, _ := config.GetString("secrets:vault:auth:mount")
		if authMount == "" {
			authMount = "kubernetes"
		}
		keepLoggedIn(ctx, client, loginRetryInterval, func() (vaultapi.AuthMethod, error) {
			return kubernetes.NewKubernetesAuth(role, kubernetes.WithMountPath(authMount))
		})
	default:
		return nil, fmt.Errorf("unknown vault auth method %q in secrets:vault:auth:method, the options are: kubernetes, token", method)
	}
	mount, _ := config.GetString("secrets:vault:mount")
	if mount == "" {
		mount = "secret"
	}
	prefix, _ := config.GetString("secrets:vault:path-prefix")
	return &vaultStorage{kv: client.KVv2(mount), prefix: strings.Trim(prefix, "/")}, nil
}

// loginRetryInterval is the wait after a failed login to Vault.
const loginRetryInterval = 10 * time.Second

// keepLoggedIn logs in to Vault, then keeps the token alive in the
// background: it renews the token while Vault allows it, and logs in again
// when the token reaches its maximum TTL. A failed login does not stop
// tsurud. It retries after the wait of retry, and until a login works, only
// the operations on secrets fail. The background work ends when ctx is done.
func keepLoggedIn(ctx context.Context, client *vaultapi.Client, retry time.Duration, newAuth func() (vaultapi.AuthMethod, error)) {
	// a Vault that does not answer must not hold the startup of tsurud
	firstLogin, cancel := context.WithTimeout(ctx, 10*time.Second)
	token, err := login(firstLogin, client, newAuth)
	cancel()
	go func() {
		for ctx.Err() == nil {
			if err == nil {
				watchToken(ctx, client, token)
			} else {
				log.Errorf("[secret-storage] unable to log in to vault, retrying in %s: %s", retry, err)
				select {
				case <-ctx.Done():
					return
				case <-time.After(retry):
				}
			}
			token, err = login(ctx, client, newAuth)
		}
	}()
}

// login builds the auth method on each call, because Kubernetes rotates the
// service account token in its file. Login also sets the token of the client.
func login(ctx context.Context, client *vaultapi.Client, newAuth func() (vaultapi.AuthMethod, error)) (*vaultapi.Secret, error) {
	auth, err := newAuth()
	if err != nil {
		return nil, err
	}
	return client.Auth().Login(ctx, auth)
}

// watchToken renews the token and returns when Vault does not renew it again,
// or when ctx is done.
func watchToken(ctx context.Context, client *vaultapi.Client, token *vaultapi.Secret) {
	watcher, err := client.NewLifetimeWatcher(&vaultapi.LifetimeWatcherInput{Secret: token})
	if err != nil {
		log.Errorf("[secret-storage] unable to renew the vault token: %s", err)
		return
	}
	go watcher.Start()
	defer watcher.Stop()
	for {
		select {
		case err := <-watcher.DoneCh():
			if err != nil {
				log.Errorf("[secret-storage] unable to renew the vault token: %s", err)
			}
			return
		case <-watcher.RenewCh():
		case <-ctx.Done():
			return
		}
	}
}

func (s *vaultStorage) Enabled() bool { return true }

func (s *vaultStorage) path(path string) string {
	if s.prefix == "" {
		return path
	}
	return s.prefix + "/" + path
}

func (s *vaultStorage) Get(ctx context.Context, path string) (secret.Values, error) {
	kvSecret, err := s.kv.Get(ctx, s.path(path))
	if errors.Is(err, vaultapi.ErrSecretNotFound) {
		return secret.Values{}, nil
	}
	if err != nil {
		return nil, err
	}
	values := secret.Values{}
	// Data is nil when the latest version is deleted
	for name, value := range kvSecret.Data {
		str, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("the value of %q at %s in vault is not a string", name, path)
		}
		values[name] = str
	}
	return values, nil
}

func (s *vaultStorage) Put(ctx context.Context, path string, values secret.Values) error {
	data := make(map[string]any, len(values))
	for name, value := range values {
		data[name] = value
	}
	_, err := s.kv.Put(ctx, s.path(path), data)
	return err
}

// Delete removes the metadata of the path, which removes all of its versions.
func (s *vaultStorage) Delete(ctx context.Context, path string) error {
	return s.kv.DeleteMetadata(ctx, s.path(path))
}
