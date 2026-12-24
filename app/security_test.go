// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package app

import (
	appTypes "github.com/tsuru/tsuru/types/app"
	bindTypes "github.com/tsuru/tsuru/types/bind"
	check "gopkg.in/check.v1"
)

func (s *S) TestDeployEventDataSecretStorage(c *check.C) {
	s.mockService.Secret.Disabled = false
	a := &appTypes.App{
		Name: "myapp",
		Env: map[string]bindTypes.EnvVar{
			"PRIV": {Name: "PRIV", Value: "s3cret"},
			"PUB":  {Name: "PUB", Value: "visible", Public: true},
		},
		ServiceEnvs: []bindTypes.ServiceEnvVar{
			{EnvVar: bindTypes.EnvVar{Name: "DATABASE_HOST", Value: "localhost"}, ServiceName: "service", InstanceName: "instance"},
		},
	}
	data := DeployEventData(DeployOptions{App: a})
	c.Assert(data.App.Env["PRIV"].Value, check.Equals, SuppressedEnv)
	c.Assert(data.App.Env["PUB"].Value, check.Equals, "visible")
	c.Assert(data.App.ServiceEnvs[0].Value, check.Equals, SuppressedEnv)
	// the deploy keeps the values
	c.Assert(a.Env["PRIV"].Value, check.Equals, "s3cret")
	c.Assert(a.ServiceEnvs[0].Value, check.Equals, "localhost")

	s.mockService.Secret.Disabled = true
	c.Assert(DeployEventData(DeployOptions{App: a}).App, check.Equals, a)
}
