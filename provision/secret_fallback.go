// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package provision

import (
	"context"
	"fmt"
	"io"

	"github.com/pkg/errors"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/tsuru/tsuru/log"
	appTypes "github.com/tsuru/tsuru/types/app"
	jobTypes "github.com/tsuru/tsuru/types/job"
	"github.com/tsuru/tsuru/types/secret"
)

var secretFallbacks = promauto.NewCounterVec(prometheus.CounterOpts{
	Namespace: "tsuru",
	Subsystem: "secret_storage",
	Name:      "fallback_total",
	Help:      "The number of operations that kept the private values in the cluster because the secret storage failed",
}, []string{"kind"})

// ResolveAppSecretsWithFallback is ResolveAppSecrets for the operations that
// update the workload of an app: deploy, restart and rollback. When Get on
// the secret storage fails, it returns a copy of the app with
// SecretStorage.Unresolved set, and the provisioner keeps the values in the
// cluster, which can be out of date. It writes a warning to w.
func ResolveAppSecretsWithFallback(ctx context.Context, app *appTypes.App, w io.Writer) (*appTypes.App, error) {
	result, err := ResolveAppSecrets(ctx, app)
	if !isStorageGetError(err) {
		return result, err
	}
	fallback(err, secretKindApps, app.Name, w)
	unresolved := *app
	unresolved.SecretStorage = unresolvedMarker(app.SecretStorage)
	return &unresolved, nil
}

// ResolveJobSecretsWithFallback does for a job what
// ResolveAppSecretsWithFallback does for an app.
func ResolveJobSecretsWithFallback(ctx context.Context, job *jobTypes.Job, w io.Writer) (*jobTypes.Job, error) {
	result, err := ResolveJobSecrets(ctx, job)
	if !isStorageGetError(err) {
		return result, err
	}
	fallback(err, secretKindJobs, job.Name, w)
	unresolved := *job
	unresolved.SecretStorage = unresolvedMarker(job.SecretStorage)
	return &unresolved, nil
}

// unresolvedMarker returns a copy of m with Unresolved set. m is never nil
// here, because only an owner with a marker reads the storage.
func unresolvedMarker(m *secret.Marker) *secret.Marker {
	result := *m
	result.Unresolved = true
	return &result
}

func isStorageGetError(err error) bool {
	var getErr storageGetError
	return errors.As(err, &getErr)
}

func fallback(storageErr error, kind secretKind, owner string, w io.Writer) {
	log.Errorf("[secret-storage] %s. Keeping the private variables in the cluster", storageErr)
	secretFallbacks.WithLabelValues(kind.singular()).Inc()
	if w != nil {
		fmt.Fprintf(w, "\nWARNING: the secret storage is unavailable. This operation keeps the private variables of %s %q that are already in the cluster, and these values can be out of date.\n\n", kind.singular(), owner)
	}
}
