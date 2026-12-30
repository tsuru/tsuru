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
// update the workload of an app. When Get on the secret storage fails, it
// warns on w and returns a copy of the app with SecretStorage.Unresolved set.
func ResolveAppSecretsWithFallback(ctx context.Context, app *appTypes.App, w io.Writer) (*appTypes.App, error) {
	result, err := ResolveAppSecrets(ctx, app)
	// a canceled request is not a failure of the storage
	if !errors.As(err, new(storageGetError)) || ctx.Err() != nil {
		return result, err
	}
	unresolved := *app
	unresolved.SecretStorage = fallback(err, secretKindApps, app.Name, app.SecretStorage, w)
	return &unresolved, nil
}

// ResolveJobSecretsWithFallback does for a job what
// ResolveAppSecretsWithFallback does for an app.
func ResolveJobSecretsWithFallback(ctx context.Context, job *jobTypes.Job, w io.Writer) (*jobTypes.Job, error) {
	result, err := ResolveJobSecrets(ctx, job)
	// a canceled request is not a failure of the storage
	if !errors.As(err, new(storageGetError)) || ctx.Err() != nil {
		return result, err
	}
	unresolved := *job
	unresolved.SecretStorage = fallback(err, secretKindJobs, job.Name, job.SecretStorage, w)
	return &unresolved, nil
}

// fallback reports the failure of the storage and returns a copy of the marker
// with Unresolved set. Only an owner with a marker reads the storage, so the
// marker is never nil here.
func fallback(storageErr error, kind secretKind, owner string, marker *secret.Marker, w io.Writer) *secret.Marker {
	log.Errorf("[secret-storage] %s. Keeping the private variables in the cluster", storageErr)
	secretFallbacks.WithLabelValues(kind.singular()).Inc()
	if w != nil {
		fmt.Fprintf(w, "\nWARNING: the secret storage is unavailable. This operation keeps the private variables of %s %q that are already in the cluster, and these values can be out of date.\n\n", kind.singular(), owner)
	}
	unresolved := *marker
	unresolved.Unresolved = true
	return &unresolved
}
