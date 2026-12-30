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
	"sync/atomic"
	"testing"
	"time"

	vaultapi "github.com/hashicorp/vault/api"
	"github.com/tsuru/config"
	"github.com/tsuru/tsuru/log"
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

func TestNewKubernetesAuth(t *testing.T) {
	newFakeVault(t, "secret")
	setConfig(t, map[string]any{"secrets:vault:auth:method": "kubernetes"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// the role is required
	if _, err := New(ctx); err == nil || !strings.Contains(err.Error(), "secrets:vault:auth:role is not set") {
		t.Errorf("unexpected error: %v", err)
	}

	// This machine has no service account, so the login fails. That must
	// not stop the startup of tsurud.
	logs := captureLog(t)
	setConfig(t, map[string]any{"secrets:vault:auth:role": "tsurud"})
	s, err := New(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Enabled() {
		t.Error("the vault storage must be enabled")
	}
	time.Sleep(50 * time.Millisecond)
	if !strings.Contains(logs.String(), "unable to log in to vault, retrying in 10s") {
		t.Errorf("the failed login is not in the log: %s", logs.String())
	}
}

type fakeAuth struct {
	token string
	err   error
}

func (a fakeAuth) Login(ctx context.Context, client *vaultapi.Client) (*vaultapi.Secret, error) {
	return &vaultapi.Secret{Auth: &vaultapi.SecretAuth{ClientToken: a.token}}, a.err
}

func TestKeepLoggedIn(t *testing.T) {
	client, err := vaultapi.NewClient(vaultapi.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var logins atomic.Int32
	// the token of fakeAuth has no lifetime, so the watcher ends at once
	keepLoggedIn(ctx, client, loginRetryInterval, func() (vaultapi.AuthMethod, error) {
		logins.Add(1)
		return fakeAuth{token: "from-login"}, nil
	})
	if client.Token() != "from-login" {
		t.Errorf("the first login did not set the token of the client: %q", client.Token())
	}
	deadline := time.Now().Add(5 * time.Second)
	for logins.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatal("no second login after the token ended")
		}
		time.Sleep(time.Millisecond)
	}
	// the loop ends with ctx
	cancel()
	time.Sleep(50 * time.Millisecond)
	stopped := logins.Load()
	time.Sleep(50 * time.Millisecond)
	if logins.Load() != stopped {
		t.Error("the loop did not end with the context")
	}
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

// captureLog returns a buffer that gets the log output until the test ends.
func captureLog(t *testing.T) *syncBuffer {
	buf := &syncBuffer{}
	log.SetLogger(log.NewWriterLogger(buf, true))
	t.Cleanup(func() { log.SetLogger(nil) })
	return buf
}

// syncBuffer is a buffer that a background goroutine can write.
type syncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestLoginRetryIntervalDefault(t *testing.T) {
	if loginRetryInterval != 10*time.Second {
		t.Errorf("got %s, want 10s", loginRetryInterval)
	}
}

func TestKeepLoggedInRetriesAFailedLoginUntilTheContextEnds(t *testing.T) {
	logs := captureLog(t)
	client, err := vaultapi.NewClient(vaultapi.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	var logins atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	keepLoggedIn(ctx, client, 20*time.Millisecond, func() (vaultapi.AuthMethod, error) {
		logins.Add(1)
		return nil, errors.New("no service account")
	})

	// it waits the interval between two logins: about 8 logins in 150ms
	time.Sleep(150 * time.Millisecond)
	if n := logins.Load(); n < 3 || n > 30 {
		t.Errorf("got %d logins in 150ms with an interval of 20ms", n)
	}
	if !strings.Contains(logs.String(), "unable to log in to vault, retrying in 20ms: no service account") {
		t.Errorf("the failed login is not in the log: %s", logs.String())
	}
	if strings.Contains(logs.String(), "unable to renew the vault token") {
		t.Errorf("a failed login must not start the renewal: %s", logs.String())
	}

	// the background work ends with the context
	cancel()
	time.Sleep(60 * time.Millisecond)
	before := logins.Load()
	time.Sleep(60 * time.Millisecond)
	if after := logins.Load(); after != before {
		t.Errorf("got %d more logins after the context ended", after-before)
	}
}

func TestWatchToken(t *testing.T) {
	logs := captureLog(t)
	client, err := vaultapi.NewClient(vaultapi.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	watch := func(ctx context.Context, token *vaultapi.Secret) {
		t.Helper()
		done := make(chan struct{})
		go func() {
			defer close(done)
			watchToken(ctx, client, token)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("watchToken did not return")
		}
	}

	// a token that Vault does not renew: the watch ends with no error
	watch(context.Background(), &vaultapi.Secret{Auth: &vaultapi.SecretAuth{ClientToken: "t"}})
	if strings.Contains(logs.String(), "unable to renew the vault token") {
		t.Errorf("unexpected error in the log: %s", logs.String())
	}

	// the watch ends with the context
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	watch(canceled, &vaultapi.Secret{Auth: &vaultapi.SecretAuth{ClientToken: "t", Renewable: true, LeaseDuration: 3600}})

	// with no token, the watch cannot start, and it logs why
	watch(context.Background(), nil)
	if !strings.Contains(logs.String(), "unable to renew the vault token: missing secret") {
		t.Errorf("the error is not in the log: %s", logs.String())
	}
}
