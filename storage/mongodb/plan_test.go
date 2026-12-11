// Copyright 2017 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mongodb

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tsuru/tsuru/storage/storagetest"
	"github.com/tsuru/tsuru/types/app"
	"go.mongodb.org/mongo-driver/bson"
	check "gopkg.in/check.v1"
)

var _ = check.Suite(&storagetest.PlanSuite{
	PlanStorage: &PlanStorage{},
	SuiteHooks:  &mongodbBaseTest{},
})

func TestPlanExtendedResourcesBSON(t *testing.T) {
	for _, embedded := range []bool{false, true} {
		for _, hasResources := range []bool{false, true} {
			name := "standalone"
			if embedded {
				name = "embedded"
			}
			if hasResources {
				name += "/with resources"
			} else {
				name += "/empty"
			}
			t.Run(name, func(t *testing.T) {
				resources := []app.PlanExtendedResource{}
				if hasResources {
					resources = append(resources, app.PlanExtendedResource{Name: "nvidia.com/gpu", Quantity: 2})
				}
				var value any = planOnMongoDB{ExtendedResources: resources}
				if embedded {
					value = app.App{Plan: app.Plan{ExtendedResources: resources}}
				}
				data, err := bson.Marshal(value)
				require.NoError(t, err)
				var document bson.M
				require.NoError(t, bson.Unmarshal(data, &document))
				if embedded {
					document = document["plan"].(bson.M)
				}
				require.NotContains(t, document, "extendedresources")
				if hasResources {
					require.Contains(t, document, "extendedResources")
				} else {
					require.NotContains(t, document, "extendedResources")
					resources = nil
				}
				if embedded {
					var decoded app.App
					require.NoError(t, bson.Unmarshal(data, &decoded))
					require.Equal(t, resources, decoded.Plan.ExtendedResources)
				} else {
					var decoded planOnMongoDB
					require.NoError(t, bson.Unmarshal(data, &decoded))
					require.Equal(t, resources, decoded.ExtendedResources)
				}
			})
		}
	}
}
