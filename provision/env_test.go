// Copyright 2017 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package provision_test

import (
	"bytes"
	"context"
	"errors"
	"sort"

	"github.com/tsuru/config"
	"github.com/tsuru/tsuru/app/version"
	"github.com/tsuru/tsuru/db/storagev2"
	"github.com/tsuru/tsuru/log"
	"github.com/tsuru/tsuru/provision"
	"github.com/tsuru/tsuru/provision/provisiontest"
	"github.com/tsuru/tsuru/servicemanager"
	servicemock "github.com/tsuru/tsuru/servicemanager/mock"
	_ "github.com/tsuru/tsuru/storage/mongodb"
	appTypes "github.com/tsuru/tsuru/types/app"
	bindTypes "github.com/tsuru/tsuru/types/bind"
	jobTypes "github.com/tsuru/tsuru/types/job"
	"github.com/tsuru/tsuru/types/secret"
	check "gopkg.in/check.v1"
)

type S struct {
	mockService servicemock.MockService
}

var _ = check.Suite(&S{})

func (s *S) SetUpTest(c *check.C) {
	config.Set("database:url", "127.0.0.1:27017?maxPoolSize=100")
	config.Set("database:name", "provision_tests_2_s")
	err := storagev2.ClearAllCollections(nil)
	c.Assert(err, check.IsNil)

	servicemock.SetMockService(&s.mockService)
}

func (s *S) TestWebProcessDefaultPort(c *check.C) {
	port := provision.WebProcessDefaultPort()
	c.Assert(port, check.Equals, "8888")
}

func (s *S) TestWebProcessDefaultPortWithConfig(c *check.C) {
	config.Set("docker:run-cmd:port", "9191")
	defer config.Unset("docker:run-cmd:port")
	port := provision.WebProcessDefaultPort()
	c.Assert(port, check.Equals, "9191")
}

func (s *S) TestEnvsForApp(c *check.C) {
	a := provisiontest.NewFakeApp("myapp", "crystal", 1)
	a.Env = map[string]bindTypes.EnvVar{
		"e1": {Name: "e1", Value: "v1"},
	}
	envs := provision.EnvsForAppAndVersion(a, "p1", nil)
	c.Assert(envs, check.DeepEquals, []bindTypes.EnvVar{
		{Name: "TSURU_APPDIR", Value: "/home/application/current", ManagedBy: "tsuru", Public: true},
		{Name: "TSURU_APPNAME", Value: "myapp", ManagedBy: "tsuru", Public: true},
		{Name: "TSURU_SERVICES", Value: "{}", ManagedBy: "tsuru"},
		{Name: "e1", Value: "v1"},
		{Name: "TSURU_PROCESSNAME", Value: "p1", Public: true},
		{Name: "TSURU_HOST", Value: "", Public: true},
		{Name: "port", Value: "8888", Public: true},
		{Name: "PORT", Value: "8888", Public: true},
	})
}

func (s *S) TestEnvsForAppWithVersion(c *check.C) {
	a := provisiontest.NewFakeApp("myapp", "crystal", 1)
	a.Env = map[string]bindTypes.EnvVar{
		"e1": {Name: "e1", Value: "v1"},
	}

	svc, err := version.AppVersionService()
	c.Assert(err, check.IsNil)
	version, err := svc.NewAppVersion(context.TODO(), appTypes.NewVersionArgs{App: a})
	c.Assert(err, check.IsNil)

	envs := provision.EnvsForAppAndVersion(a, "p1", version)
	c.Assert(envs, check.DeepEquals, []bindTypes.EnvVar{
		{Name: "TSURU_APPDIR", Value: "/home/application/current", ManagedBy: "tsuru", Public: true},
		{Name: "TSURU_APPNAME", Value: "myapp", ManagedBy: "tsuru", Public: true},
		{Name: "TSURU_SERVICES", Value: "{}", ManagedBy: "tsuru"},
		{Name: "e1", Value: "v1"},
		{Name: "TSURU_PROCESSNAME", Value: "p1", Public: true},
		{Name: "TSURU_APPVERSION", Value: "1", Public: true},
		{Name: "TSURU_HOST", Value: "", Public: true},
		{Name: "port", Value: "8888", Public: true},
		{Name: "PORT", Value: "8888", Public: true},
	})

}

func (s *S) TestEnvsForAppCustomConfig(c *check.C) {
	config.Set("host", "cloud.tsuru.io")
	config.Set("docker:run-cmd:port", "8989")
	defer config.Unset("host")
	defer config.Unset("docker:run-cmd:port")
	a := provisiontest.NewFakeApp("myapp", "crystal", 1)
	a.Env = map[string]bindTypes.EnvVar{
		"e1": {Name: "e1", Value: "v1"},
	}
	envs := provision.EnvsForAppAndVersion(a, "p1", nil)
	c.Assert(envs, check.DeepEquals, []bindTypes.EnvVar{
		{Name: "TSURU_APPDIR", Value: "/home/application/current", ManagedBy: "tsuru", Public: true},
		{Name: "TSURU_APPNAME", Value: "myapp", ManagedBy: "tsuru", Public: true},
		{Name: "TSURU_SERVICES", Value: "{}", ManagedBy: "tsuru"},
		{Name: "e1", Value: "v1"},
		{Name: "TSURU_PROCESSNAME", Value: "p1", Public: true},
		{Name: "TSURU_HOST", Value: "cloud.tsuru.io", Public: true},
		{Name: "port", Value: "8989", Public: true},
		{Name: "PORT", Value: "8989", Public: true},
	})
}

func (s *S) TestResolveAppSecretsFromDatabase(c *check.C) {
	a := &appTypes.App{Name: "myapp", Env: map[string]bindTypes.EnvVar{"A": {Name: "A", Value: "db"}}}
	got, err := provision.ResolveAppSecrets(context.TODO(), a)
	c.Assert(err, check.IsNil)
	c.Assert(got, check.Equals, a)

	// the storage is enabled, but the app is not migrated yet
	s.mockService.Secret.Disabled = false
	got, err = provision.ResolveAppSecrets(context.TODO(), a)
	c.Assert(err, check.IsNil)
	c.Assert(got, check.Equals, a)
}

func (s *S) TestResolveAppSecretsFromStorage(c *check.C) {
	ctx := context.TODO()
	s.mockService.Secret.Disabled = false
	err := s.mockService.Secret.Put(ctx, "apps/myapp", secret.Values{"PRIV": "s3cret", "PUB": "ignored"})
	c.Assert(err, check.IsNil)
	err = s.mockService.Secret.Put(ctx, "apps/myapp/services/mysql/db1", secret.Values{"DB_PASS": "one"})
	c.Assert(err, check.IsNil)
	err = s.mockService.Secret.Put(ctx, "apps/myapp/services/mysql/db2", secret.Values{"DB_PASS": "two"})
	c.Assert(err, check.IsNil)
	a := &appTypes.App{
		Name: "myapp",
		Env: map[string]bindTypes.EnvVar{
			"PRIV": {Name: "PRIV"},
			"PUB":  {Name: "PUB", Value: "pub", Public: true},
		},
		ServiceEnvs: []bindTypes.ServiceEnvVar{
			{EnvVar: bindTypes.EnvVar{Name: "DB_PASS"}, ServiceName: "mysql", InstanceName: "db1"},
			{EnvVar: bindTypes.EnvVar{Name: "DB_PASS"}, ServiceName: "mysql", InstanceName: "db2"},
			{EnvVar: bindTypes.EnvVar{Name: "DB_HOST", Value: "host", Public: true}, ServiceName: "mysql", InstanceName: "db1"},
		},
		SecretStorage: &secret.Marker{Backend: "vault", Pruned: true},
	}
	got, err := provision.ResolveAppSecrets(ctx, a)
	c.Assert(err, check.IsNil)
	c.Assert(got.Env["PRIV"].Value, check.Equals, "s3cret")
	c.Assert(got.Env["PUB"].Value, check.Equals, "pub")
	c.Assert(got.ServiceEnvs[0].Value, check.Equals, "one")
	c.Assert(got.ServiceEnvs[1].Value, check.Equals, "two")
	c.Assert(got.ServiceEnvs[2].Value, check.Equals, "host")
	// the original app keeps no value, so a save of it cannot leak one
	c.Assert(a.Env["PRIV"].Value, check.Equals, "")
	c.Assert(a.ServiceEnvs[0].Value, check.Equals, "")
}

func (s *S) TestResolveAppSecretsErrors(c *check.C) {
	a := &appTypes.App{
		Name:          "myapp",
		Env:           map[string]bindTypes.EnvVar{"PRIV": {Name: "PRIV"}},
		SecretStorage: &secret.Marker{Backend: "vault", Pruned: true},
	}
	// pruned app with no storage configured
	_, err := provision.ResolveAppSecrets(context.TODO(), a)
	c.Assert(err, check.ErrorMatches, `app "myapp": private values are in the secret storage "vault", which is not configured`)

	// the storage does not have the variable
	s.mockService.Secret.Disabled = false
	_, err = provision.ResolveAppSecrets(context.TODO(), a)
	c.Assert(err, check.ErrorMatches, `private variable "PRIV" of app "myapp" is not in the secret storage`)
}

// countingSecretStorage records the paths that the code reads.
type countingSecretStorage struct {
	secret.SecretStorage
	gets []string
}

func (s *countingSecretStorage) Get(ctx context.Context, path string) (secret.Values, error) {
	s.gets = append(s.gets, path)
	return s.SecretStorage.Get(ctx, path)
}

func (s *S) TestResolveAppSecretsReadsEachPrivateInstanceOnce(c *check.C) {
	ctx := context.TODO()
	s.mockService.Secret.Disabled = false
	err := s.mockService.Secret.Put(ctx, "apps/myapp/services/mysql/db1", secret.Values{"DB_USER": "u", "DB_PASS": "p"})
	c.Assert(err, check.IsNil)
	storage := &countingSecretStorage{SecretStorage: s.mockService.Secret}
	servicemanager.Secret = storage
	a := &appTypes.App{
		Name: "myapp",
		ServiceEnvs: []bindTypes.ServiceEnvVar{
			{EnvVar: bindTypes.EnvVar{Name: "DB_USER"}, ServiceName: "mysql", InstanceName: "db1"},
			{EnvVar: bindTypes.EnvVar{Name: "DB_PASS"}, ServiceName: "mysql", InstanceName: "db1"},
			{EnvVar: bindTypes.EnvVar{Name: "REDIS_HOST", Value: "host", Public: true}, ServiceName: "redis", InstanceName: "cache"},
		},
		SecretStorage: &secret.Marker{Backend: "vault", Pruned: true},
	}
	got, err := provision.ResolveAppSecrets(ctx, a)
	c.Assert(err, check.IsNil)
	c.Assert(got.ServiceEnvs[0].Value, check.Equals, "u")
	c.Assert(got.ServiceEnvs[1].Value, check.Equals, "p")
	// one read for db1, and no read for the instance with only public variables
	c.Assert(storage.gets, check.DeepEquals, []string{"apps/myapp", "apps/myapp/services/mysql/db1"})
}

func (s *S) TestStoreAppSecrets(c *check.C) {
	ctx := context.TODO()
	const appPath, db1Path, db2Path = "apps/myapp", "apps/myapp/services/mysql/db1", "apps/myapp/services/mysql/db2"
	s.mockService.Secret.Disabled = false
	// the app and db1 each have a variable that the app removed, db2 has none
	err := s.mockService.Secret.Put(ctx, appPath, secret.Values{"PRIV": "old", "REMOVED": "x"})
	c.Assert(err, check.IsNil)
	err = s.mockService.Secret.Put(ctx, db1Path, secret.Values{"DB_PASS": "old", "REMOVED": "x"})
	c.Assert(err, check.IsNil)
	storage := s.mockService.Secret
	a := &appTypes.App{
		Name: "myapp",
		Env: map[string]bindTypes.EnvVar{
			"PRIV": {Name: "PRIV", Value: "s3cret"},
			"PUB":  {Name: "PUB", Value: "pub", Public: true},
		},
		ServiceEnvs: []bindTypes.ServiceEnvVar{
			{EnvVar: bindTypes.EnvVar{Name: "DB_PASS", Value: "one"}, ServiceName: "mysql", InstanceName: "db1"},
			{EnvVar: bindTypes.EnvVar{Name: "DB_PASS", Value: "two"}, ServiceName: "mysql", InstanceName: "db2"},
			{EnvVar: bindTypes.EnvVar{Name: "DB_HOST", Value: "host", Public: true}, ServiceName: "mysql", InstanceName: "db1"},
		},
	}
	stored := func(path string) secret.Values {
		values, getErr := s.mockService.Secret.Get(ctx, path)
		c.Assert(getErr, check.IsNil)
		return values
	}

	removeOld, _, err := provision.StoreAppSecrets(ctx, a, provision.EnvsField, nil)
	c.Assert(err, check.IsNil)
	c.Assert(a.SecretStorage, check.DeepEquals, &secret.Marker{})
	// the removed variables stay until the database write succeeds
	c.Assert(stored(appPath), check.DeepEquals, secret.Values{"PRIV": "s3cret", "REMOVED": "x"})
	c.Assert(stored(db1Path), check.DeepEquals, secret.Values{"DB_PASS": "one", "REMOVED": "x"})
	c.Assert(stored(db2Path), check.DeepEquals, secret.Values{"DB_PASS": "two"})

	storage.Puts = nil
	err = removeOld(ctx)
	c.Assert(err, check.IsNil)
	c.Assert(stored(appPath), check.DeepEquals, secret.Values{"PRIV": "s3cret"})
	c.Assert(stored(db1Path), check.DeepEquals, secret.Values{"DB_PASS": "one"})
	c.Assert(stored(db2Path), check.DeepEquals, secret.Values{"DB_PASS": "two"})
	// no write for db2, which had no removed variable
	sort.Strings(storage.Puts)
	c.Assert(storage.Puts, check.DeepEquals, []string{appPath, db1Path})
}

func (s *S) TestStoreAppSecretsSkipsAnEmptyPath(c *check.C) {
	ctx := context.TODO()
	s.mockService.Secret.Disabled = false
	storage := s.mockService.Secret
	a := &appTypes.App{
		Name: "myapp",
		Env:  map[string]bindTypes.EnvVar{"PUB": {Name: "PUB", Value: "1", Public: true}},
	}

	// no private variable, in the write and in the storage: no write
	removeOld, _, err := provision.StoreAppSecrets(ctx, a, provision.EnvsField, nil)
	c.Assert(err, check.IsNil)
	c.Assert(removeOld(ctx), check.IsNil)
	c.Assert(storage.Puts, check.HasLen, 0)

	// the unset of the last private variable still empties the path
	err = storage.Put(ctx, "apps/myapp", secret.Values{"PRIV": "old"})
	c.Assert(err, check.IsNil)
	removeOld, _, err = provision.StoreAppSecrets(ctx, a, provision.EnvsField, nil)
	c.Assert(err, check.IsNil)
	c.Assert(removeOld(ctx), check.IsNil)
	values, err := storage.Get(ctx, "apps/myapp")
	c.Assert(err, check.IsNil)
	c.Assert(values, check.HasLen, 0)
}

func (s *S) TestStoreAppSecretsWritesOnlyChangedPaths(c *check.C) {
	ctx := context.TODO()
	s.mockService.Secret.Disabled = false
	storage := s.mockService.Secret
	db1 := bindTypes.ServiceEnvVar{EnvVar: bindTypes.EnvVar{Name: "DB_PASS", Value: "one"}, ServiceName: "mysql", InstanceName: "db1"}
	db2 := bindTypes.ServiceEnvVar{EnvVar: bindTypes.EnvVar{Name: "DB_PASS", Value: "two"}, ServiceName: "mysql", InstanceName: "db2"}
	newApp := func(marker *secret.Marker) *appTypes.App {
		return &appTypes.App{
			Name:          "myapp",
			Env:           map[string]bindTypes.EnvVar{"PRIV": {Name: "PRIV", Value: "s3cret"}},
			ServiceEnvs:   []bindTypes.ServiceEnvVar{db1, db2},
			SecretStorage: marker,
		}
	}
	const appPath, db1Path, db2Path = "apps/myapp", "apps/myapp/services/mysql/db1", "apps/myapp/services/mysql/db2"
	tests := []struct {
		about   string
		marker  *secret.Marker
		changed provision.EnvField
		added   []bindTypes.ServiceEnvVar
		want    []string
	}{
		{"the first write migrates every path", nil, provision.ServiceEnvsField, nil, []string{appPath, db1Path, db2Path}},
		{"an env write", &secret.Marker{}, provision.EnvsField, nil, []string{appPath}},
		{"a bind", &secret.Marker{}, provision.ServiceEnvsField, []bindTypes.ServiceEnvVar{db2}, []string{db2Path}},
		{"an unbind", &secret.Marker{}, provision.ServiceEnvsField, nil, nil},
	}
	for _, tt := range tests {
		storage.Puts = nil
		_, _, err := provision.StoreAppSecrets(ctx, newApp(tt.marker), tt.changed, tt.added)
		c.Assert(err, check.IsNil, check.Commentf(tt.about))
		sort.Strings(storage.Puts)
		c.Assert(storage.Puts, check.DeepEquals, tt.want, check.Commentf(tt.about))
	}
}

func (s *S) TestStoreJobSecrets(c *check.C) {
	ctx := context.TODO()
	s.mockService.Secret.Disabled = false
	config.Set("secrets:prune-mongodb", true)
	defer config.Unset("secrets:prune-mongodb")
	storage := s.mockService.Secret
	newJob := func() *jobTypes.Job {
		return &jobTypes.Job{Name: "myjob", Spec: jobTypes.JobSpec{
			Envs: []bindTypes.EnvVar{{Name: "PRIV", Value: "s3cret"}, {Name: "PUB", Value: "pub", Public: true}},
			ServiceEnvs: []bindTypes.ServiceEnvVar{
				{EnvVar: bindTypes.EnvVar{Name: "DB_PASS", Value: "one"}, ServiceName: "mysql", InstanceName: "db1"},
			},
		}}
	}

	storage.PutErr = errors.New("storage down")
	j := newJob()
	_, _, err := provision.StoreJobSecrets(ctx, j, provision.EnvsField, nil)
	c.Assert(err, check.ErrorMatches, `unable to write the private variables of job "myjob" to the secret storage: storage down`)
	c.Assert(j.SecretStorage, check.IsNil)
	c.Assert(j.Spec.Envs[0].Value, check.Equals, "s3cret")

	storage.PutErr = nil
	_, _, err = provision.StoreJobSecrets(ctx, j, provision.EnvsField, nil)
	c.Assert(err, check.IsNil)
	c.Assert(j.SecretStorage, check.DeepEquals, &secret.Marker{Pruned: true})
	// with prune, the job keeps the public value and no private one
	c.Assert(j.Spec.Envs[0].Value, check.Equals, "")
	c.Assert(j.Spec.Envs[1].Value, check.Equals, "pub")
	c.Assert(j.Spec.ServiceEnvs[0].Value, check.Equals, "")
	values, err := s.mockService.Secret.Get(ctx, "jobs/myjob")
	c.Assert(err, check.IsNil)
	c.Assert(values, check.DeepEquals, secret.Values{"PRIV": "s3cret"})
	values, err = s.mockService.Secret.Get(ctx, "jobs/myjob/services/mysql/db1")
	c.Assert(err, check.IsNil)
	c.Assert(values, check.DeepEquals, secret.Values{"DB_PASS": "one"})
}

func (s *S) TestDeleteAppAndJobSecrets(c *check.C) {
	ctx := context.TODO()
	storage := s.mockService.Secret
	serviceEnvs := []bindTypes.ServiceEnvVar{
		{EnvVar: bindTypes.EnvVar{Name: "DB_USER"}, ServiceName: "mysql", InstanceName: "db1"},
		{EnvVar: bindTypes.EnvVar{Name: "DB_PASS"}, ServiceName: "mysql", InstanceName: "db1"},
		{EnvVar: bindTypes.EnvVar{Name: "DB_PASS"}, ServiceName: "mysql", InstanceName: "db2"},
	}
	a := &appTypes.App{Name: "myapp", ServiceEnvs: serviceEnvs}
	j := &jobTypes.Job{Name: "myjob", Spec: jobTypes.JobSpec{ServiceEnvs: serviceEnvs}}
	paths := []string{
		"apps/myapp", "apps/myapp/services/mysql/db1", "apps/myapp/services/mysql/db2",
		"jobs/myjob", "jobs/myjob/services/mysql/db1", "jobs/myjob/services/mysql/db2",
	}
	fill := func() {
		for _, path := range append(paths, "apps/other") {
			c.Assert(storage.Put(ctx, path, secret.Values{"A": "1"}), check.IsNil)
		}
	}
	left := func() []string {
		var withValues []string
		for _, path := range paths {
			values, err := storage.Get(ctx, path)
			c.Assert(err, check.IsNil)
			if len(values) > 0 {
				withValues = append(withValues, path)
			}
		}
		return withValues
	}

	// a disabled storage gets no call
	fill()
	storage.DeleteErr = errors.New("storage down")
	c.Assert(provision.DeleteAppSecrets(ctx, a), check.IsNil)
	c.Assert(provision.DeleteJobSecrets(ctx, j), check.IsNil)

	storage.Disabled = false
	err := provision.DeleteAppSecrets(ctx, a)
	c.Assert(err, check.ErrorMatches, `unable to remove the private variables of app "myapp" from the secret storage: storage down`)
	err = provision.DeleteJobSecrets(ctx, j)
	c.Assert(err, check.ErrorMatches, `unable to remove the private variables of job "myjob" from the secret storage: storage down`)
	c.Assert(left(), check.DeepEquals, paths)

	// one delete that fails does not stop the delete of the other paths
	storage.DeleteErr, storage.FailDeleteCall = nil, 1
	err = provision.DeleteAppSecrets(ctx, a)
	c.Assert(err, check.ErrorMatches, `unable to remove the private variables of app "myapp" from the secret storage: storage down`)
	c.Assert(left(), check.HasLen, 4)

	// the error is the one of the first delete that fails
	fill()
	storage.FailDeleteCall, storage.DeleteErr = 1, errors.New("later error")
	err = provision.DeleteAppSecrets(ctx, a)
	c.Assert(err, check.ErrorMatches, `.*: storage down`)

	storage.DeleteErr = nil
	c.Assert(provision.DeleteAppSecrets(ctx, a), check.IsNil)
	c.Assert(left(), check.DeepEquals, paths[3:])
	c.Assert(provision.DeleteJobSecrets(ctx, j), check.IsNil)
	c.Assert(left(), check.HasLen, 0)
	// the paths of another owner stay
	values, err := storage.Get(ctx, "apps/other")
	c.Assert(err, check.IsNil)
	c.Assert(values, check.DeepEquals, secret.Values{"A": "1"})
}

func (s *S) TestStoreAppSecretsRollbackOfAWriteThatAppliedAndFailed(c *check.C) {
	ctx := context.TODO()
	s.mockService.Secret.Disabled = false
	err := s.mockService.Secret.Put(ctx, "apps/myapp", secret.Values{"PRIV": "old"})
	c.Assert(err, check.IsNil)
	a := &appTypes.App{
		Name: "myapp",
		Env:  map[string]bindTypes.EnvVar{"PRIV": {Name: "PRIV", Value: "new"}},
	}

	// the storage commits the write, but the client gets an error
	s.mockService.Secret.LateFailPutCall = 1
	_, _, err = provision.StoreAppSecrets(ctx, a, provision.EnvsField, nil)
	c.Assert(err, check.ErrorMatches, `unable to write the private variables of app "myapp" to the secret storage: storage down`)
	values, err := s.mockService.Secret.Get(ctx, "apps/myapp")
	c.Assert(err, check.IsNil)
	c.Assert(values, check.DeepEquals, secret.Values{"PRIV": "old"})
}

func (s *S) TestStoreAppSecretsRollback(c *check.C) {
	ctx := context.TODO()
	const appPath, dbPath = "apps/myapp", "apps/myapp/services/mysql/db1"
	s.mockService.Secret.Disabled = false
	err := s.mockService.Secret.Put(ctx, appPath, secret.Values{"PRIV": "old"})
	c.Assert(err, check.IsNil)
	err = s.mockService.Secret.Put(ctx, dbPath, secret.Values{"DB_PASS": "old"})
	c.Assert(err, check.IsNil)
	newApp := func() *appTypes.App {
		return &appTypes.App{
			Name: "myapp",
			Env:  map[string]bindTypes.EnvVar{"PRIV": {Name: "PRIV", Value: "new"}},
			ServiceEnvs: []bindTypes.ServiceEnvVar{
				{EnvVar: bindTypes.EnvVar{Name: "DB_PASS", Value: "new"}, ServiceName: "mysql", InstanceName: "db1"},
			},
		}
	}
	assertOldValues := func() {
		for path, want := range map[string]secret.Values{appPath: {"PRIV": "old"}, dbPath: {"DB_PASS": "old"}} {
			values, getErr := s.mockService.Secret.Get(ctx, path)
			c.Assert(getErr, check.IsNil)
			c.Assert(values, check.DeepEquals, want)
		}
	}

	// the write of the second path fails, so the first path gets its old value back
	s.mockService.Secret.FailPutCall = 2
	_, _, err = provision.StoreAppSecrets(ctx, newApp(), provision.EnvsField, nil)
	c.Assert(err, check.ErrorMatches, `unable to write the private variables of app "myapp" to the secret storage: storage down`)
	assertOldValues()

	// the caller rolls back, as it does when the database write fails
	_, rollback, err := provision.StoreAppSecrets(ctx, newApp(), provision.EnvsField, nil)
	c.Assert(err, check.IsNil)
	values, err := s.mockService.Secret.Get(ctx, appPath)
	c.Assert(err, check.IsNil)
	c.Assert(values, check.DeepEquals, secret.Values{"PRIV": "new"})
	var logs bytes.Buffer
	log.SetLogger(log.NewWriterLogger(&logs, true))
	defer log.SetLogger(nil)
	rollback(ctx)
	assertOldValues()
	c.Assert(logs.String(), check.Equals, "")

	// a rollback that fails can only log the error
	_, rollback, err = provision.StoreAppSecrets(ctx, newApp(), provision.EnvsField, nil)
	c.Assert(err, check.IsNil)
	s.mockService.Secret.PutErr = errors.New("storage down")
	rollback(ctx)
	c.Assert(logs.String(), check.Matches, `(?s).*\[rollback-secrets: myapp\] unable to restore .* in the secret storage: storage down.*`)
}

func (s *S) TestStoreAppSecretsErrors(c *check.C) {
	ctx := context.TODO()
	s.mockService.Secret.Disabled = false
	err := s.mockService.Secret.Put(ctx, "apps/myapp", secret.Values{"REMOVED": "x"})
	c.Assert(err, check.IsNil)
	storage := s.mockService.Secret
	a := &appTypes.App{Name: "myapp", Env: map[string]bindTypes.EnvVar{"PRIV": {Name: "PRIV", Value: "s3cret"}}}

	storage.GetErr = errors.New("storage down")
	_, _, err = provision.StoreAppSecrets(ctx, a, provision.EnvsField, nil)
	c.Assert(err, check.ErrorMatches, `unable to read the private variables of app "myapp" from the secret storage: storage down`)
	c.Assert(a.SecretStorage, check.IsNil)

	storage.GetErr, storage.PutErr = nil, errors.New("storage down")
	_, _, err = provision.StoreAppSecrets(ctx, a, provision.EnvsField, nil)
	c.Assert(err, check.ErrorMatches, `unable to write the private variables of app "myapp" to the secret storage: storage down`)
	c.Assert(a.SecretStorage, check.IsNil)

	storage.PutErr = nil
	removeOld, _, err := provision.StoreAppSecrets(ctx, a, provision.EnvsField, nil)
	c.Assert(err, check.IsNil)
	storage.PutErr = errors.New("storage down")
	err = removeOld(ctx)
	c.Assert(err, check.ErrorMatches, `unable to write the private variables of app "myapp" to the secret storage: storage down`)
}

func (s *S) TestResolveJobSecretsFromDatabase(c *check.C) {
	j := &jobTypes.Job{Name: "myjob", Spec: jobTypes.JobSpec{Envs: []bindTypes.EnvVar{{Name: "A", Value: "db"}}}}
	got, err := provision.ResolveJobSecrets(context.TODO(), j)
	c.Assert(err, check.IsNil)
	c.Assert(got, check.Equals, j)

	// the storage is enabled, but the job is not migrated yet
	s.mockService.Secret.Disabled = false
	got, err = provision.ResolveJobSecrets(context.TODO(), j)
	c.Assert(err, check.IsNil)
	c.Assert(got, check.Equals, j)
}

func (s *S) TestResolveJobSecretsFromStorage(c *check.C) {
	ctx := context.TODO()
	s.mockService.Secret.Disabled = false
	err := s.mockService.Secret.Put(ctx, "jobs/myjob", secret.Values{"PRIV": "s3cret", "PUB": "ignored"})
	c.Assert(err, check.IsNil)
	err = s.mockService.Secret.Put(ctx, "jobs/myjob/services/mysql/db1", secret.Values{"DB_PASS": "one"})
	c.Assert(err, check.IsNil)
	err = s.mockService.Secret.Put(ctx, "jobs/myjob/services/mysql/db2", secret.Values{"DB_PASS": "two"})
	c.Assert(err, check.IsNil)
	// an app with the same name must not give its values to the job
	err = s.mockService.Secret.Put(ctx, "apps/myjob", secret.Values{"PRIV": "from the app"})
	c.Assert(err, check.IsNil)
	j := &jobTypes.Job{
		Name: "myjob",
		Spec: jobTypes.JobSpec{
			Envs: []bindTypes.EnvVar{
				{Name: "PRIV"},
				{Name: "PUB", Value: "pub", Public: true},
			},
			ServiceEnvs: []bindTypes.ServiceEnvVar{
				{EnvVar: bindTypes.EnvVar{Name: "DB_PASS"}, ServiceName: "mysql", InstanceName: "db1"},
				{EnvVar: bindTypes.EnvVar{Name: "DB_PASS"}, ServiceName: "mysql", InstanceName: "db2"},
				{EnvVar: bindTypes.EnvVar{Name: "DB_HOST", Value: "host", Public: true}, ServiceName: "mysql", InstanceName: "db1"},
			},
		},
		SecretStorage: &secret.Marker{Backend: "vault", Pruned: true},
	}
	got, err := provision.ResolveJobSecrets(ctx, j)
	c.Assert(err, check.IsNil)
	c.Assert(got.Spec.Envs[0].Value, check.Equals, "s3cret")
	c.Assert(got.Spec.Envs[1].Value, check.Equals, "pub")
	c.Assert(got.Spec.ServiceEnvs[0].Value, check.Equals, "one")
	c.Assert(got.Spec.ServiceEnvs[1].Value, check.Equals, "two")
	c.Assert(got.Spec.ServiceEnvs[2].Value, check.Equals, "host")
	// the original job keeps no value, so a save of it cannot leak one
	c.Assert(j.Spec.Envs[0].Value, check.Equals, "")
	c.Assert(j.Spec.ServiceEnvs[0].Value, check.Equals, "")
}

func (s *S) TestResolveJobSecretsErrors(c *check.C) {
	j := &jobTypes.Job{
		Name:          "myjob",
		Spec:          jobTypes.JobSpec{Envs: []bindTypes.EnvVar{{Name: "PRIV"}}},
		SecretStorage: &secret.Marker{Backend: "vault", Pruned: true},
	}
	// pruned job with no storage configured
	_, err := provision.ResolveJobSecrets(context.TODO(), j)
	c.Assert(err, check.ErrorMatches, `job "myjob": private values are in the secret storage "vault", which is not configured`)

	// the storage does not have the variable
	s.mockService.Secret.Disabled = false
	_, err = provision.ResolveJobSecrets(context.TODO(), j)
	c.Assert(err, check.ErrorMatches, `private variable "PRIV" of job "myjob" is not in the secret storage`)
}
