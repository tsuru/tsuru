// Copyright 2020 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package app

import (
	"slices"

	"github.com/tsuru/tsuru/servicemanager"
	appTypes "github.com/tsuru/tsuru/types/app"
	bindTypes "github.com/tsuru/tsuru/types/bind"
)

var SuppressedEnv = "*** (private variable)"

func SuppressSensitiveEnvs(a *appTypes.App) {
	newEnv := map[string]bindTypes.EnvVar{}
	for key, env := range a.Env {
		if !env.Public {
			env.Value = SuppressedEnv
		}
		newEnv[key] = env
	}
	a.Env = newEnv

	for i, serviceEnv := range a.ServiceEnvs {
		if !serviceEnv.EnvVar.Public {
			a.ServiceEnvs[i].Value = SuppressedEnv
		}
	}
}

// DeployEventData returns the options that a deploy or build event persists.
// With the secret storage enabled, the event gets a copy of the app with no
// private value. The deploy itself keeps the app as it is.
func DeployEventData(opts DeployOptions) DeployOptions {
	if !servicemanager.Secret.Enabled() || opts.App == nil {
		return opts
	}
	a := *opts.App
	// SuppressSensitiveEnvs builds a new Env, but changes ServiceEnvs in place
	a.ServiceEnvs = slices.Clone(a.ServiceEnvs)
	SuppressSensitiveEnvs(&a)
	opts.App = &a
	return opts
}
