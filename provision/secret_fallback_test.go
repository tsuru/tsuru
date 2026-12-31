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

func (s *S) TestResolveAppSecretsWithFallback(c *check.C) {
	s.mockService.Secret.Disabled = false
	var out bytes.Buffer
	a := &appTypes.App{
		Name:          "myapp",
		Env:           map[string]bindTypes.EnvVar{"PRIV": {Name: "PRIV"}},
		SecretStorage: &secret.Marker{Backend: "vault", Pruned: true},
	}

	// a variable that the storage lacks is not a failure of Get
	_, err := provision.ResolveAppSecretsWithFallback(context.TODO(), a, &out)
	c.Assert(err, check.ErrorMatches, `private variable "PRIV" of app "myapp" is not in the secret storage`)
	c.Assert(out.String(), check.Equals, "")

	s.mockService.Secret.GetErr = errors.New("vault is down")
	got, err := provision.ResolveAppSecretsWithFallback(context.TODO(), a, &out)
	c.Assert(err, check.IsNil)
	c.Assert(got.SecretStorage.Unresolved, check.Equals, true)
	c.Assert(a.SecretStorage.Unresolved, check.Equals, false)
	// the warning shows the error of the storage
	c.Assert(out.String(), check.Matches, `(?s).*WARNING: the secret storage is unavailable: unable to read the private variables of app "myapp" from the secret storage: vault is down\..*`)

	// a canceled request is not a failure of the storage
	canceled, cancel := context.WithCancel(context.TODO())
	cancel()
	_, err = provision.ResolveAppSecretsWithFallback(canceled, a, &out)
	c.Assert(err, check.ErrorMatches, `unable to read the private variables of app "myapp" from the secret storage: vault is down`)
}

func (s *S) TestResolveJobSecretsWithFallback(c *check.C) {
	s.mockService.Secret.Disabled = false
	j := &jobTypes.Job{
		Name:          "myjob",
		Spec:          jobTypes.JobSpec{Envs: []bindTypes.EnvVar{{Name: "PRIV"}}},
		SecretStorage: &secret.Marker{Backend: "vault", Pruned: true},
	}

	// a variable that the storage lacks is not a failure of Get
	_, err := provision.ResolveJobSecretsWithFallback(context.TODO(), j, nil)
	c.Assert(err, check.ErrorMatches, `private variable "PRIV" of job "myjob" is not in the secret storage`)

	s.mockService.Secret.GetErr = errors.New("vault is down")
	got, err := provision.ResolveJobSecretsWithFallback(context.TODO(), j, nil)
	c.Assert(err, check.IsNil)
	c.Assert(got.SecretStorage.Unresolved, check.Equals, true)
	c.Assert(j.SecretStorage.Unresolved, check.Equals, false)

	// a canceled request is not a failure of the storage
	canceled, cancel := context.WithCancel(context.TODO())
	cancel()
	_, err = provision.ResolveJobSecretsWithFallback(canceled, j, nil)
	c.Assert(err, check.ErrorMatches, `unable to read the private variables of job "myjob" from the secret storage: vault is down`)
}

// In dual-write mode the database holds current values, so a
// storage outage must not fail the read.
func (s *S) TestResolveSecretsUseTheDatabaseWhenNotPruned(c *check.C) {
	s.mockService.Secret.Disabled = false
	s.mockService.Secret.GetErr = errors.New("vault is down")
	a := &appTypes.App{
		Name:          "myapp",
		Env:           map[string]bindTypes.EnvVar{"PRIV": {Name: "PRIV", Value: "s3cret"}},
		SecretStorage: &secret.Marker{Backend: "vault"},
	}
	gotApp, err := provision.ResolveAppSecrets(context.TODO(), a)
	c.Assert(err, check.IsNil)
	c.Assert(gotApp.Env["PRIV"].Value, check.Equals, "s3cret")

	j := &jobTypes.Job{
		Name:          "myjob",
		Spec:          jobTypes.JobSpec{Envs: []bindTypes.EnvVar{{Name: "PRIV", Value: "s3cret"}}},
		SecretStorage: &secret.Marker{Backend: "vault"},
	}
	gotJob, err := provision.ResolveJobSecrets(context.TODO(), j)
	c.Assert(err, check.IsNil)
	c.Assert(gotJob.Spec.Envs[0].Value, check.Equals, "s3cret")
}
