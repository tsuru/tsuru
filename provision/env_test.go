// Copyright 2017 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package provision_test

import (
	"context"

	"github.com/tsuru/config"
	"github.com/tsuru/tsuru/app/version"
	"github.com/tsuru/tsuru/db/storagev2"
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
