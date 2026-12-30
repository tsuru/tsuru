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
	"github.com/tsuru/tsuru/log"
	"github.com/tsuru/tsuru/servicemanager"
	appTypes "github.com/tsuru/tsuru/types/app"
	bindTypes "github.com/tsuru/tsuru/types/bind"
	jobTypes "github.com/tsuru/tsuru/types/job"
	"github.com/tsuru/tsuru/types/secret"
)

func WebProcessDefaultPort() string {
	port, err := config.Get("docker:run-cmd:port")
	if err != nil {
		return "8888"
	}
	return fmt.Sprint(port)
}

// ResolveAppSecrets returns the app with the values of its private
// environment variables. Call it before any code that needs the values. When
// the values are in the secret storage, the result is a shallow copy with its
// own Env and ServiceEnvs, so the values never reach the database through a
// save of the original app. The other fields still point to the data of the
// original app.
func ResolveAppSecrets(ctx context.Context, app *appTypes.App) (*appTypes.App, error) {
	fromStorage, err := privateValuesInStorage(servicemanager.Secret, app.SecretStorage)
	if err != nil {
		return nil, errors.Wrapf(err, "app %q", app.Name)
	}
	if !fromStorage {
		return app, nil
	}
	appWithSecrets := *app
	appWithSecrets.Env, err = envWithSecrets(ctx, app.Name, app.Env)
	if err != nil {
		return nil, err
	}
	appWithSecrets.ServiceEnvs, err = serviceEnvsWithSecrets(ctx, secretKindApps, app.Name, app.ServiceEnvs)
	if err != nil {
		return nil, err
	}
	return &appWithSecrets, nil
}

// ResolveJobSecrets does for a job what ResolveAppSecrets does for an app.
func ResolveJobSecrets(ctx context.Context, job *jobTypes.Job) (*jobTypes.Job, error) {
	fromStorage, err := privateValuesInStorage(servicemanager.Secret, job.SecretStorage)
	if err != nil {
		return nil, errors.Wrapf(err, "job %q", job.Name)
	}
	if !fromStorage {
		return job, nil
	}
	values, err := servicemanager.Secret.Get(ctx, secretPath(secretKindJobs, job.Name))
	if err != nil {
		return nil, errors.Wrapf(err, "unable to read the private variables of job %q from the secret storage", job.Name)
	}
	jobWithSecrets := *job
	jobWithSecrets.Spec.Envs = slices.Clone(job.Spec.Envs)
	for i := range jobWithSecrets.Spec.Envs {
		e := &jobWithSecrets.Spec.Envs[i]
		if e.Public {
			continue
		}
		e.Value, err = secretValue(secretKindJobs, job.Name, values, e.Name)
		if err != nil {
			return nil, err
		}
	}
	jobWithSecrets.Spec.ServiceEnvs, err = serviceEnvsWithSecrets(ctx, secretKindJobs, job.Name, job.Spec.ServiceEnvs)
	if err != nil {
		return nil, err
	}
	return &jobWithSecrets, nil
}

// EnvField is a field of an app or a job that holds environment variables.
type EnvField int

const (
	EnvsField EnvField = iota
	ServiceEnvsField
)

// StoreAppSecrets writes the values of the private variables that the write
// changes to the secret storage and sets the marker of the app. The first
// write migrates the app, so it writes every path. A later write of the envs
// writes only the app path, and a later bind writes only the paths of the
// added service envs. The other paths can be out of date in this copy of the
// app, so a later write leaves them. An unbind writes no path, because the
// caller deletes the path of the instance.
//
// The app must hold the values, so call ResolveAppSecrets first. When
// secrets:prune-mongodb is true, it also removes the private values from the
// app, so that the caller saves none in the database.
//
// Call removeOld after the database write succeeds, or rollback if it fails,
// see putSecrets.
func StoreAppSecrets(ctx context.Context, app *appTypes.App, changed EnvField, added []bindTypes.ServiceEnvVar) (removeOld func(context.Context) error, rollback func(context.Context), err error) {
	valuesByPath := appSecretValues(app)
	if app.SecretStorage != nil {
		keepChangedPaths(valuesByPath, app.Name, changed, added)
	}
	removeOld, rollback, err = putSecrets(ctx, app.Name, valuesByPath)
	if err != nil {
		return nil, nil, err
	}
	backend, _ := config.GetString("secrets:storage")
	prune, _ := config.GetBool("secrets:prune-mongodb")
	app.SecretStorage = &secret.Marker{Backend: backend, Pruned: prune}
	if prune {
		for name, e := range app.Env {
			if !e.Public {
				e.Value = ""
				app.Env[name] = e
			}
		}
		for i := range app.ServiceEnvs {
			if !app.ServiceEnvs[i].Public {
				app.ServiceEnvs[i].Value = ""
			}
		}
	}
	return removeOld, rollback, nil
}

// keepChangedPaths removes from valuesByPath every path that the write does
// not change. It keeps the app path when changed is the envs, and the paths of
// the added service envs.
func keepChangedPaths(valuesByPath map[string]secret.Values, appName string, changed EnvField, added []bindTypes.ServiceEnvVar) {
	changedPaths := map[string]bool{}
	if changed == EnvsField {
		changedPaths[secretPath(secretKindApps, appName)] = true
	}
	for _, e := range added {
		changedPaths[secretServicePath(secretKindApps, appName, e.ServiceName, e.InstanceName)] = true
	}
	maps.DeleteFunc(valuesByPath, func(path string, _ secret.Values) bool {
		return !changedPaths[path]
	})
}

// appSecretValues groups the private values of the app by storage path.
func appSecretValues(app *appTypes.App) map[string]secret.Values {
	// always write the app path, so that an unset of the last private variable empties it
	appPath := secretPath(secretKindApps, app.Name)
	valuesByPath := map[string]secret.Values{appPath: {}}
	for _, e := range app.Env {
		if !e.Public {
			valuesByPath[appPath][e.Name] = e.Value
		}
	}
	for _, e := range app.ServiceEnvs {
		if e.Public {
			continue
		}
		path := secretServicePath(secretKindApps, app.Name, e.ServiceName, e.InstanceName)
		if valuesByPath[path] == nil {
			valuesByPath[path] = secret.Values{}
		}
		valuesByPath[path][e.Name] = e.Value
	}
	return valuesByPath
}

// putSecrets writes the new values of each path, but keeps the variables that
// the app removed. If the database write fails after it, the database still
// names those variables, and the storage still has them.
//
// removeOld removes the old variables. Call it after the database write
// succeeds. rollback writes back the values that the paths had before. Call it
// if the database write fails, so that a failed write does not change a value.
// It can only log an error, because the write already failed.
func putSecrets(ctx context.Context, appName string, valuesByPath map[string]secret.Values) (removeOld func(context.Context) error, rollback func(context.Context), err error) {
	pathsWithOld := map[string]secret.Values{}
	previous := map[string]secret.Values{}
	rollback = func(ctx context.Context) {
		for path, values := range previous {
			if err := servicemanager.Secret.Put(ctx, path, values); err != nil {
				log.Errorf("[rollback-secrets: %s] unable to restore %q in the secret storage: %s", appName, path, err)
			}
		}
	}
	for path, values := range valuesByPath {
		current, err := servicemanager.Secret.Get(ctx, path)
		if err != nil {
			rollback(ctx)
			return nil, nil, errors.Wrapf(err, "unable to read the private variables of app %q from the secret storage", appName)
		}
		merged := secret.Values{}
		maps.Copy(merged, current)
		maps.Copy(merged, values)
		if len(merged) > len(values) {
			pathsWithOld[path] = values
		}
		err = servicemanager.Secret.Put(ctx, path, merged)
		if err != nil {
			rollback(ctx)
			return nil, nil, errors.Wrapf(err, "unable to write the private variables of app %q to the secret storage", appName)
		}
		previous[path] = current
	}
	removeOld = func(ctx context.Context) error {
		for path, values := range pathsWithOld {
			err := servicemanager.Secret.Put(ctx, path, values)
			if err != nil {
				return errors.Wrapf(err, "unable to write the private variables of app %q to the secret storage", appName)
			}
		}
		return nil
	}
	return removeOld, rollback, nil
}

// DeleteAppBindSecrets removes from the secret storage the private values
// that a service instance bind exports to the app.
func DeleteAppBindSecrets(ctx context.Context, app *appTypes.App, serviceName, instanceName string) error {
	err := servicemanager.Secret.Delete(ctx, secretServicePath(secretKindApps, app.Name, serviceName, instanceName))
	return errors.Wrapf(err, "unable to remove the private variables of the instance %q of app %q from the secret storage", instanceName, app.Name)
}

// envWithSecrets returns a copy of the app envs with the values of the
// private variables.
func envWithSecrets(ctx context.Context, appName string, appEnvs map[string]bindTypes.EnvVar) (map[string]bindTypes.EnvVar, error) {
	values, err := servicemanager.Secret.Get(ctx, secretPath(secretKindApps, appName))
	if err != nil {
		return nil, errors.Wrapf(err, "unable to read the private variables of app %q from the secret storage", appName)
	}
	envs := maps.Clone(appEnvs)
	for name, e := range envs {
		if e.Public {
			continue
		}
		e.Value, err = secretValue(secretKindApps, appName, values, e.Name)
		if err != nil {
			return nil, err
		}
		envs[name] = e
	}
	return envs, nil
}

// serviceEnvsWithSecrets returns a copy of the service envs of an app or a
// job with the values of the private variables.
func serviceEnvsWithSecrets(ctx context.Context, kind secretKind, owner string, serviceEnvs []bindTypes.ServiceEnvVar) ([]bindTypes.ServiceEnvVar, error) {
	envs := slices.Clone(serviceEnvs)

	// read each service instance that has a private variable, one time
	valuesByPath := map[string]secret.Values{}
	for _, e := range envs {
		path := secretServicePath(kind, owner, e.ServiceName, e.InstanceName)
		if _, ok := valuesByPath[path]; ok || e.Public {
			continue
		}
		values, err := servicemanager.Secret.Get(ctx, path)
		if err != nil {
			return nil, errors.Wrapf(err, "unable to read the private variables of %s %q from the secret storage", kind.singular(), owner)
		}
		valuesByPath[path] = values
	}

	// fill the private variables
	for i := range envs {
		e := &envs[i]
		if e.Public {
			continue
		}
		value, err := secretValue(kind, owner, valuesByPath[secretServicePath(kind, owner, e.ServiceName, e.InstanceName)], e.Name)
		if err != nil {
			return nil, err
		}
		e.Value = value
	}
	return envs, nil
}

func secretValue(kind secretKind, owner string, values secret.Values, name string) (string, error) {
	v, ok := values[name]
	if !ok {
		// an empty value here would reach the units as an empty secret
		return "", errors.Errorf("private variable %q of %s %q is not in the secret storage", name, kind.singular(), owner)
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
