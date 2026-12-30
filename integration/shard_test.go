// Copyright 2026 tsuru authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package integration

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// setupFlows run on every shard, before the flows of the shard itself.
var setupFlows = []ExecFlow{
	platformsToInstall(),
	targetTest(),
	loginTest(),
	quotaTest(),
	teamTest(),
	poolAdd(),
	platformAdd(),
}

// shardFlows groups the flows that CI runs in separate jobs. A flow and the
// flows providing what it needs must be in the same group, and groups should
// take about the same time to run. Changing the number of groups also requires
// changing the integration job matrix in .github/workflows/ci.yaml.
var shardFlows = [][]ExecFlow{
	{
		jobCreate(),
		jobDeploy(),
		jobTrigger(),
		jobLogs(),
		jobUpdate(),
		jobEnvSet(),
		jobList(),
		exampleApps(),
		unitAddRemove(),
		deployWithAutoscale(),
		testCases(),
		testApps(),
		serviceImageSetup(),
		serviceCreate(),
		serviceGeneralFlow(),
		serviceBind(),
		serviceFineGrainedPermissionsFlow(),
		serviceFineGrainedPermissionsSharedActionsFlow(),
		appRouters(),
	},
	{
		appVersions(),
		multiversionRoutableStopStartTest(),
		swapAutoScaleTest(),
	},
	{
		multiversionRollbackTest(),
		multiversionRollbackOverrideTest(),
	},
}

// selectFlows returns the flows to run for a shard in the "index/total" format,
// with a 1-based index. An empty shard selects all flows.
func selectFlows(shard string) ([]ExecFlow, error) {
	selected := slices.Clone(setupFlows)
	if shard == "" {
		return append(selected, slices.Concat(shardFlows...)...), nil
	}
	rawIndex, rawTotal, _ := strings.Cut(shard, "/")
	index, indexErr := strconv.Atoi(rawIndex)
	total, totalErr := strconv.Atoi(rawTotal)
	if indexErr != nil || totalErr != nil || total != len(shardFlows) || index < 1 || index > total {
		return nil, fmt.Errorf("invalid shard %q: expected <index>/%d, with index from 1 to %d", shard, len(shardFlows), len(shardFlows))
	}
	return append(selected, shardFlows[index-1]...), nil
}

// TestShards does not need a cluster. It exists because a flow whose
// dependencies are missing is silently skipped instead of failing.
func TestShards(t *testing.T) {
	for i := range shardFlows {
		shard := fmt.Sprintf("%d/%d", i+1, len(shardFlows))
		flows, err := selectFlows(shard)
		if err != nil {
			t.Fatal(err)
		}
		// adminuser is not provided by any flow, it comes from the environment.
		available := map[string]bool{"adminuser": true}
		for position, flow := range flows {
			needed := slices.Clone(flow.requires)
			for _, source := range flow.matrix {
				needed = append(needed, source)
			}
			for _, name := range needed {
				if !available[name] {
					t.Errorf("shard %s: flow at position %d needs %q, which no earlier flow in the shard provides", shard, position, name)
				}
			}
			for _, name := range flow.provides {
				available[name] = true
			}
		}
	}
	for _, shard := range []string{"0/3", "4/3", "1/2", "1", "a/3"} {
		if _, err := selectFlows(shard); err == nil {
			t.Errorf("shard %q: expected an error", shard)
		}
	}
}
