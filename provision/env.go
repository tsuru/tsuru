// Copyright 2017 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package provision

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"

	"github.com/pkg/errors"
	"github.com/tsuru/config"
	tsuruEnvs "github.com/tsuru/tsuru/envs"
	"github.com/tsuru/tsuru/servicemanager"
	appTypes "github.com/tsuru/tsuru/types/app"
	bindTypes "github.com/tsuru/tsuru/types/bind"
	"github.com/tsuru/tsuru/types/secret"
)

func WebProcessDefaultPort() string {
	port, err := config.Get("docker:run-cmd:port")
	if err != nil {
		return "8888"
	}
	return fmt.Sprint(port)
}

// secretOwner is the app or the job that owns private variables.
type secretOwner struct {
	kind string // "app" or "job"
	name string
}

func (o secretOwner) String() string {
	return fmt.Sprintf("%s %q", o.kind, o.name)
}

func (o secretOwner) path() string {
	return secretPath(o.kind+"s", o.name)
}

func (o secretOwner) servicePath(e bindTypes.ServiceEnvVar) string {
	return secretServicePath(o.kind+"s", o.name, e.ServiceName, e.InstanceName)
}

// ResolveAppSecrets returns the app with the values of its private
// environment variables. Call it before any code that needs the values. When
// the values are in the secret storage, the result is a copy, so the values
// never reach the database through a save of the original app.
func ResolveAppSecrets(ctx context.Context, app *appTypes.App) (*appTypes.App, error) {
	owner := secretOwner{kind: "app", name: app.Name}
	fromStorage, err := privateValuesInStorage(servicemanager.Secret, app.SecretStorage)
	if err != nil {
		return nil, errors.Wrap(err, owner.String())
	}
	if !fromStorage {
		return app, nil
	}
	appWithSecrets := *app
	appWithSecrets.Env, err = envWithSecrets(ctx, owner, app.Env)
	if err != nil {
		return nil, err
	}
	appWithSecrets.ServiceEnvs, err = serviceEnvsWithSecrets(ctx, owner, app.ServiceEnvs)
	if err != nil {
		return nil, err
	}
	return &appWithSecrets, nil
}

// envWithSecrets returns a copy of the app envs with the values of the
// private variables.
func envWithSecrets(ctx context.Context, owner secretOwner, appEnvs map[string]bindTypes.EnvVar) (map[string]bindTypes.EnvVar, error) {
	values, err := secretGet(ctx, owner, owner.path())
	if err != nil {
		return nil, err
	}
	envs := maps.Clone(appEnvs)
	for name, e := range envs {
		if e.Public {
			continue
		}
		e.Value, err = secretValue(owner, values, e.Name)
		if err != nil {
			return nil, err
		}
		envs[name] = e
	}
	return envs, nil
}

// serviceEnvsWithSecrets returns a copy of the service envs of the owner with
// the values of the private variables.
func serviceEnvsWithSecrets(ctx context.Context, owner secretOwner, serviceEnvs []bindTypes.ServiceEnvVar) ([]bindTypes.ServiceEnvVar, error) {
	envs := slices.Clone(serviceEnvs)

	// read each service instance that has a private variable, one time
	valuesByPath := map[string]secret.Values{}
	for _, e := range envs {
		path := owner.servicePath(e)
		if _, ok := valuesByPath[path]; ok || e.Public {
			continue
		}
		values, err := secretGet(ctx, owner, path)
		if err != nil {
			return nil, err
		}
		valuesByPath[path] = values
	}

	// fill the private variables
	for i := range envs {
		e := &envs[i]
		if e.Public {
			continue
		}
		value, err := secretValue(owner, valuesByPath[owner.servicePath(*e)], e.Name)
		if err != nil {
			return nil, err
		}
		e.Value = value
	}
	return envs, nil
}

func secretGet(ctx context.Context, owner secretOwner, path string) (secret.Values, error) {
	values, err := servicemanager.Secret.Get(ctx, path)
	return values, errors.Wrapf(err, "unable to read the private variables of %s from the secret storage", owner)
}

func secretValue(owner secretOwner, values secret.Values, name string) (string, error) {
	v, ok := values[name]
	if !ok {
		// an empty value here would reach the units as an empty secret
		return "", errors.Errorf("private variable %q of %s is not in the secret storage", name, owner)
	}
	return v, nil
}

// Envs returns a map representing the apps environment variables.
func EnvsForApp(app *appTypes.App) map[string]bindTypes.EnvVar {
	mergedEnvs := make(map[string]bindTypes.EnvVar, len(app.Env)+len(app.ServiceEnvs)+1)
	toInterpolate := make(map[string]string)
	var toInterpolateKeys []string
	for _, e := range app.Env {
		mergedEnvs[e.Name] = e
		if e.Alias != "" {
			toInterpolate[e.Name] = e.Alias
			toInterpolateKeys = append(toInterpolateKeys, e.Name)
		}
	}
	for _, e := range app.ServiceEnvs {
		envVar := e.EnvVar
		envVar.ManagedBy = fmt.Sprintf("%s/%s", e.ServiceName, e.InstanceName)
		mergedEnvs[e.Name] = envVar
	}
	sort.Strings(toInterpolateKeys)
	for _, envName := range toInterpolateKeys {
		tsuruEnvs.Interpolate(mergedEnvs, toInterpolate, envName, toInterpolate[envName])
	}
	mergedEnvs[tsuruEnvs.TsuruServicesEnvVar] = tsuruEnvs.ServiceEnvsFromEnvVars(app.ServiceEnvs)

	mergedEnvs["TSURU_APPNAME"] = bindTypes.EnvVar{
		Name:      "TSURU_APPNAME",
		Value:     app.Name,
		ManagedBy: "tsuru",
		Public:    true,
	}

	mergedEnvs["TSURU_APPDIR"] = bindTypes.EnvVar{
		Name:      "TSURU_APPDIR",
		Value:     appTypes.DefaultAppDir,
		ManagedBy: "tsuru",
		Public:    true,
	}

	return mergedEnvs
}

func EnvsForAppAndVersion(a *appTypes.App, process string, version appTypes.AppVersion) []bindTypes.EnvVar {
	var envs []bindTypes.EnvVar

	for _, envData := range EnvsForApp(a) {
		envs = append(envs, envData)
	}
	sort.Slice(envs, func(i int, j int) bool {
		return envs[i].Name < envs[j].Name
	})
	envs = append(envs, bindTypes.EnvVar{Name: "TSURU_PROCESSNAME", Value: process, Public: true})
	if version != nil {
		envs = append(envs, bindTypes.EnvVar{Name: "TSURU_APPVERSION", Value: strconv.Itoa(version.Version()), Public: true})
	}

	host, _ := config.GetString("host")
	envs = append(envs, bindTypes.EnvVar{Name: "TSURU_HOST", Value: host, Public: true})

	envs = append(envs, DefaultWebPortEnvs()...)

	return envs
}

func DefaultWebPortEnvs() []bindTypes.EnvVar {
	port := WebProcessDefaultPort()
	return []bindTypes.EnvVar{
		{Name: "port", Value: port, Public: true},
		{Name: "PORT", Value: port, Public: true},
	}
}
