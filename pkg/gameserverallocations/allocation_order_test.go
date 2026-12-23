// Copyright Contributors to Agones a Series of LF Projects, LLC.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package gameserverallocations

import (
	"testing"

	"agones.dev/agones/pkg/apis"
	agonesv1 "agones.dev/agones/pkg/apis/agones/v1"
	"agones.dev/agones/pkg/gameservers"
	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestAllocationOrderSortsBefore(t *testing.T) {
	t.Parallel()

	ready, allocated := agonesv1.GameServerStateReady, agonesv1.GameServerStateAllocated
	newGameServer := func(name, node string, state agonesv1.GameServerState) *agonesv1.GameServer {
		return &agonesv1.GameServer{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: defaultNs},
			Status:     agonesv1.GameServerStatus{NodeName: node, State: state},
		}
	}
	withPlayers := func(gs *agonesv1.GameServer, players int64) *agonesv1.GameServer {
		gs.Status.Counters = map[string]agonesv1.CounterStatus{"players": {Count: players, Capacity: 10}}
		return gs
	}
	nodeCounts := map[string]gameservers.NodeCount{
		"mostAllocated": {Allocated: 2, Ready: 1},
		"mostReady":     {Allocated: 1, Ready: 3},
		"leastReady":    {Allocated: 1, Ready: 1},
	}
	fewestPlayersFirst := []agonesv1.Priority{{Type: agonesv1.GameServerPriorityCounter, Key: "players", Order: agonesv1.GameServerPriorityDescending}}
	mostPlayersFirst := []agonesv1.Priority{{Type: agonesv1.GameServerPriorityCounter, Key: "players", Order: agonesv1.GameServerPriorityAscending}}

	fixtures := map[string]struct {
		order  allocationOrder
		first  *agonesv1.GameServer
		second *agonesv1.GameServer
	}{
		"packed: an Allocated GameServer is before a Ready one, whatever their nodes": {
			order:  allocationOrder{nodeCounts: nodeCounts, scheduling: apis.Packed},
			first:  newGameServer("gs2", "leastReady", allocated),
			second: newGameServer("gs1", "mostAllocated", ready),
		},
		"packed: the node with the most Allocated GameServers is first": {
			order:  allocationOrder{nodeCounts: nodeCounts, scheduling: apis.Packed},
			first:  newGameServer("gs2", "mostAllocated", ready),
			second: newGameServer("gs1", "mostReady", ready),
		},
		"packed: with as many Allocated GameServers, the node with the most Ready ones is first": {
			order:  allocationOrder{nodeCounts: nodeCounts, scheduling: apis.Packed},
			first:  newGameServer("gs2", "mostReady", ready),
			second: newGameServer("gs1", "leastReady", ready),
		},
		"packed: a GameServer on a node without counts is last": {
			order:  allocationOrder{nodeCounts: nodeCounts, scheduling: apis.Packed},
			first:  newGameServer("gs2", "leastReady", ready),
			second: newGameServer("gs1", "unknown", ready),
		},
		"packed: the priorities break a tie between GameServers on nodes without counts": {
			order:  allocationOrder{nodeCounts: nodeCounts, scheduling: apis.Packed, priorities: mostPlayersFirst},
			first:  withPlayers(newGameServer("gs2", "unknown", ready), 8),
			second: withPlayers(newGameServer("gs1", "otherUnknown", ready), 3),
		},
		"packed: the name breaks the last tie between GameServers on nodes without counts": {
			order:  allocationOrder{nodeCounts: nodeCounts, scheduling: apis.Packed, priorities: mostPlayersFirst},
			first:  withPlayers(newGameServer("gs1", "unknown", ready), 3),
			second: withPlayers(newGameServer("gs2", "otherUnknown", ready), 3),
		},
		"packed: the priorities break a tie between GameServers of the same node": {
			order:  allocationOrder{nodeCounts: nodeCounts, scheduling: apis.Packed, priorities: mostPlayersFirst},
			first:  withPlayers(newGameServer("gs2", "mostReady", ready), 8),
			second: withPlayers(newGameServer("gs1", "mostReady", ready), 3),
		},
		"packed: the node is compared before the priorities": {
			order:  allocationOrder{nodeCounts: nodeCounts, scheduling: apis.Packed, priorities: mostPlayersFirst},
			first:  withPlayers(newGameServer("gs2", "mostAllocated", ready), 3),
			second: withPlayers(newGameServer("gs1", "leastReady", ready), 8),
		},
		"packed: the name breaks the last tie": {
			order:  allocationOrder{nodeCounts: nodeCounts, scheduling: apis.Packed, priorities: mostPlayersFirst},
			first:  withPlayers(newGameServer("gs1", "mostReady", ready), 3),
			second: withPlayers(newGameServer("gs2", "mostReady", ready), 3),
		},
		"distributed: the state and the node are not compared": {
			order:  allocationOrder{nodeCounts: nodeCounts, scheduling: apis.Distributed},
			first:  newGameServer("gs1", "leastReady", ready),
			second: newGameServer("gs2", "mostAllocated", allocated),
		},
		"distributed: the priorities are compared first": {
			order:  allocationOrder{scheduling: apis.Distributed, priorities: fewestPlayersFirst},
			first:  withPlayers(newGameServer("gs2", "leastReady", ready), 3),
			second: withPlayers(newGameServer("gs1", "leastReady", ready), 8),
		},
		"distributed: the name breaks the last tie": {
			order:  allocationOrder{scheduling: apis.Distributed, priorities: fewestPlayersFirst},
			first:  withPlayers(newGameServer("gs1", "leastReady", ready), 3),
			second: withPlayers(newGameServer("gs2", "leastReady", ready), 3),
		},
	}

	for name, fixture := range fixtures {
		t.Run(name, func(t *testing.T) {
			assert.True(t, fixture.order.sortsBefore(fixture.first, fixture.second))
			assert.False(t, fixture.order.sortsBefore(fixture.second, fixture.first))
		})
	}
}
