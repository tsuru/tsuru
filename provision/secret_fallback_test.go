// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package provision_test

import (
	"bytes"
	"context"
	"errors"

	"github.com/tsuru/tsuru/provision"
	appTypes "github.com/tsuru/tsuru/types/app"
	bindTypes "github.com/tsuru/tsuru/types/bind"
	jobTypes "github.com/tsuru/tsuru/types/job"
	"github.com/tsuru/tsuru/types/secret"
	check "gopkg.in/check.v1"
)

const fallbackWarning = "WARNING: the secret storage is unavailable"

func migratedApp() *appTypes.App {
	return &appTypes.App{
		Name: "myapp",
		Env: map[string]bindTypes.EnvVar{
			"PRIV": {Name: "PRIV"},
			"PUB":  {Name: "PUB", Value: "pub", Public: true},
		},
		ServiceEnvs: []bindTypes.ServiceEnvVar{
			{EnvVar: bindTypes.EnvVar{Name: "DB_PASS"}, ServiceName: "mysql", InstanceName: "db1"},
			{EnvVar: bindTypes.EnvVar{Name: "DB_PASS"}, ServiceName: "mysql", InstanceName: "db2"},
		},
		SecretStorage: &secret.Marker{Backend: "vault", Pruned: true},
	}
}

func (s *S) TestResolveAppSecretsWithFallback(c *check.C) {
	s.mockService.Secret.Disabled = false
	var out bytes.Buffer

	// a variable that the storage lacks is not a failure of Get
	_, err := provision.ResolveAppSecretsWithFallback(context.TODO(), migratedApp(), &out)
	c.Assert(err, check.ErrorMatches, `private variable "PRIV" of app "myapp" is not in the secret storage`)
	c.Assert(out.String(), check.Equals, "")

	s.mockService.Secret.GetErr = errors.New("vault is down")
	a := migratedApp()
	got, err := provision.ResolveAppSecretsWithFallback(context.TODO(), a, &out)
	c.Assert(err, check.IsNil)
	c.Assert(got.SecretStorage.Unresolved, check.Equals, true)
	c.Assert(a.SecretStorage.Unresolved, check.Equals, false)
	c.Assert(out.String(), check.Matches, "(?s).*"+fallbackWarning+".*")
}

func (s *S) TestResolveJobSecretsWithFallback(c *check.C) {
	s.mockService.Secret.Disabled = false
	s.mockService.Secret.GetErr = errors.New("vault is down")
	j := &jobTypes.Job{
		Name:          "myjob",
		Spec:          jobTypes.JobSpec{Envs: []bindTypes.EnvVar{{Name: "PRIV"}}},
		SecretStorage: &secret.Marker{Backend: "vault", Pruned: true},
	}
	got, err := provision.ResolveJobSecretsWithFallback(context.TODO(), j, nil)
	c.Assert(err, check.IsNil)
	c.Assert(got.SecretStorage.Unresolved, check.Equals, true)
	c.Assert(j.SecretStorage.Unresolved, check.Equals, false)
}
