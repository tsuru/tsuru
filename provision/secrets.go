// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package provision

import (
	"fmt"
	"strings"

	"github.com/tsuru/tsuru/types/secret"
)

// privateValuesInStorage reports whether the private values of an app or a
// job are in the secret storage. If it returns false, the values are in the
// database.
func privateValuesInStorage(storage secret.SecretStorage, marker *secret.Marker) (bool, error) {
	enabled := storage.Enabled()
	migrated := marker != nil
	if !enabled && !migrated {
		return false, nil
	}
	if enabled {
		return migrated, nil
	}
	// storage off, but the owner has a marker
	if marker.Pruned {
		return false, fmt.Errorf("private values are in the secret storage %q, which is not configured", marker.Backend)
	}
	return false, nil
}

// secretKind is the first part of the path of an owner in the secret storage.
type secretKind string

const (
	secretKindApps secretKind = "apps"
	secretKindJobs secretKind = "jobs"
)

// singular returns the name of one owner of the kind, for error messages.
func (k secretKind) singular() string {
	return strings.TrimSuffix(string(k), "s")
}

// secretPath returns the path of the private values of an owner. The storage
// adds its own prefix.
func secretPath(kind secretKind, owner string) string {
	return string(kind) + "/" + owner
}

// secretServicePath returns the path of the private values that a service
// instance bind exports to an owner.
func secretServicePath(kind secretKind, owner, service, instance string) string {
	return secretPath(kind, owner) + "/services/" + service + "/" + instance
}
