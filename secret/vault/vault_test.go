// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vault

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	vaultapi "github.com/hashicorp/vault/api"
	"github.com/tsuru/config"
	"github.com/tsuru/tsuru/types/secret"
)

func setConfig(t *testing.T, values map[string]any) {
	for key, value := range values {
		config.Set(key, value)
		t.Cleanup(func() { config.Unset(key) })
	}
}

func TestNewUnknownAuthMethod(t *testing.T) {
	setConfig(t, map[string]any{"secrets:vault:auth:method": "other"})
	if _, err := New(context.Background()); err == nil {
		t.Error("expected an error for an unknown auth method")
	}
}

// fakeVault is the part of the KV v2 HTTP API of Vault that the storage uses.
// It keeps the secrets by the path of the request after /v1/<mount>/data/.
type fakeVault struct {
	mu      sync.Mutex
	mount   string
	secrets map[string]map[string]any
}

func (f *fakeVault) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("X-Vault-Token") != "root" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	dataPath, isData := strings.CutPrefix(r.URL.Path, "/v1/"+f.mount+"/data/")
	metadataPath, isMetadata := strings.CutPrefix(r.URL.Path, "/v1/"+f.mount+"/metadata/")
	switch {
	case isData && r.Method == http.MethodGet:
		data, ok := f.secrets[dataPath]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"data": data, "metadata": map[string]any{"version": 1}}})
	case isData && (r.Method == http.MethodPut || r.Method == http.MethodPost):
		var body struct {
			Data map[string]any `json:"data"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		f.secrets[dataPath] = body.Data
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"version": 1}})
	case isMetadata && r.Method == http.MethodDelete:
		delete(f.secrets, metadataPath)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

// newFakeVault starts a fake Vault and points the configuration at it, with
// the token auth method.
func newFakeVault(t *testing.T, mount string) *fakeVault {
	fake := &fakeVault{mount: mount, secrets: map[string]map[string]any{}}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	t.Setenv("VAULT_ADDR", "http://127.0.0.1:1")
	t.Setenv("VAULT_TOKEN", "root")
	setConfig(t, map[string]any{
		"secrets:vault:address":     server.URL,
		"secrets:vault:auth:method": "token",
	})
	return fake
}

// checkStorage checks Get, Put and Delete of one path.
func checkStorage(t *testing.T, s secret.SecretStorage) {
	t.Helper()
	ctx := context.Background()
	path := "apps/myapp/services/service/instance"
	assertValues := func(want secret.Values) {
		t.Helper()
		got, err := s.Get(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	// a path that does not exist has no values, and its delete is not an error
	if err := s.Delete(ctx, path); err != nil {
		t.Fatal(err)
	}
	assertValues(secret.Values{})

	if err := s.Put(ctx, path, secret.Values{"A": "1", "B": "2"}); err != nil {
		t.Fatal(err)
	}
	assertValues(secret.Values{"A": "1", "B": "2"})

	// Put replaces the whole content
	if err := s.Put(ctx, path, secret.Values{"A": "3"}); err != nil {
		t.Fatal(err)
	}
	assertValues(secret.Values{"A": "3"})

	if err := s.Delete(ctx, path); err != nil {
		t.Fatal(err)
	}
	assertValues(secret.Values{})
}

// TestVaultStorage runs against a real Vault, for example:
//
//	vault server -dev -dev-root-token-id=root
//	VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN=root go test ./secret/vault/
func TestVaultStorage(t *testing.T) {
	if os.Getenv("VAULT_ADDR") == "" || os.Getenv("VAULT_TOKEN") == "" {
		t.Skip("set VAULT_ADDR and VAULT_TOKEN to run the tests against a vault server")
	}
	setConfig(t, map[string]any{
		"secrets:vault:auth:method": "token",
		"secrets:vault:path-prefix": "tsuru-test",
	})
	s, err := New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	checkStorage(t, s)
}

func TestVaultStorageWithFakeVault(t *testing.T) {
	// the default mount, and a prefix with slashes around it
	fake := newFakeVault(t, "secret")
	setConfig(t, map[string]any{"secrets:vault:path-prefix": "/tsuru-test/"})
	s, err := New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !s.Enabled() {
		t.Error("the vault storage must be enabled")
	}
	checkStorage(t, s)
	if err = s.Put(context.Background(), "apps/myapp", secret.Values{"A": "1"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.secrets["tsuru-test/apps/myapp"]; !ok {
		t.Errorf("the secret is not under the prefix: %v", fake.secrets)
	}
}

func TestVaultStorageMountAndNoPrefix(t *testing.T) {
	fake := newFakeVault(t, "kv")
	setConfig(t, map[string]any{"secrets:vault:mount": "kv"})
	s, err := New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	checkStorage(t, s)
	if err = s.Put(context.Background(), "apps/myapp", secret.Values{"A": "1"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.secrets["apps/myapp"]; !ok {
		t.Errorf("the secret is not at the path with no prefix: %v", fake.secrets)
	}
}

func TestVaultStorageGetErrors(t *testing.T) {
	fake := newFakeVault(t, "secret")
	s, err := New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// a value that is not a string
	fake.secrets["apps/myapp"] = map[string]any{"A": 1}
	if _, err = s.Get(context.Background(), "apps/myapp"); err == nil || !strings.Contains(err.Error(), `the value of "A" at apps/myapp in vault is not a string`) {
		t.Errorf("unexpected error: %v", err)
	}
	// a request that Vault refuses is an error, not an empty path
	t.Setenv("VAULT_TOKEN", "wrong")
	refused, err := New(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = refused.Get(context.Background(), "apps/other"); err == nil {
		t.Error("expected an error for a refused request")
	}
}

func TestNewTokenAuthWithoutToken(t *testing.T) {
	newFakeVault(t, "secret")
	t.Setenv("VAULT_TOKEN", "")
	if _, err := New(context.Background()); err == nil || !strings.Contains(err.Error(), "VAULT_TOKEN is not set") {
		t.Errorf("unexpected error: %v", err)
	}
}

type fakeAuth struct {
	token string
	err   error
}

func (a fakeAuth) Login(ctx context.Context, client *vaultapi.Client) (*vaultapi.Secret, error) {
	return &vaultapi.Secret{Auth: &vaultapi.SecretAuth{ClientToken: a.token}}, a.err
}

func TestLogin(t *testing.T) {
	client, err := vaultapi.NewClient(vaultapi.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	failed := errors.New("no service account")
	_, err = login(context.Background(), client, func() (vaultapi.AuthMethod, error) { return nil, failed })
	if !errors.Is(err, failed) {
		t.Errorf("got %v, want %v", err, failed)
	}
	_, err = login(context.Background(), client, func() (vaultapi.AuthMethod, error) { return fakeAuth{token: "from-login"}, nil })
	if err != nil {
		t.Fatal(err)
	}
	if client.Token() != "from-login" {
		t.Errorf("the login did not set the token of the client: %q", client.Token())
	}
}
