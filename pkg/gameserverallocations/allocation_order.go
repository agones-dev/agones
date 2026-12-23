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
	"agones.dev/agones/pkg/apis"
	agonesv1 "agones.dev/agones/pkg/apis/agones/v1"
	"agones.dev/agones/pkg/gameservers"
)

// allocationOrder is the order GameServers are allocated in, for a scheduling strategy and its priorities
// The first criterion that tells two GameServers apart decides:
//
//	Packed:       state -> node -> priorities -> name
//	Distributed:                   priorities -> name
//
//	state       Allocated before Ready
//	node        the most Allocated GameServers first, then the most Ready ones
//	priorities  the Counter and List priorities of the allocation, in their order
//	name        alphabetical, so that the order is stable
type allocationOrder struct {
	nodeCounts map[string]gameservers.NodeCount
	scheduling apis.SchedulingStrategy
	priorities []agonesv1.Priority
}

// sortsBefore reports whether first is allocated before second
func (ao allocationOrder) sortsBefore(first, second *agonesv1.GameServer) bool {
	if ao.scheduling == apis.Packed {
		// Search Allocated GameServers first
		if first.Status.State != second.Status.State {
			return first.Status.State == agonesv1.GameServerStateAllocated
		}

		firstNode, firstOK := ao.nodeCounts[first.Status.NodeName]
		secondNode, secondOK := ao.nodeCounts[second.Status.NodeName]
		// a GameServer on a node without counts is last
		if firstOK != secondOK {
			return firstOK
		}

		// neither node has counts to compare
		if !firstOK && !secondOK {
			return ao.sortsBeforeByPriorities(first, second)
		}

		// prefer nodes that have the most Allocated GameServers first
		if firstNode.Allocated != secondNode.Allocated {
			return firstNode.Allocated > secondNode.Allocated
		}
		// prefer nodes that have the most Ready gameservers on them
		if firstNode.Ready != secondNode.Ready {
			return firstNode.Ready > secondNode.Ready
		}
	}

	return ao.sortsBeforeByPriorities(first, second)
}

// sortsBeforeByPriorities compares the priorities, then the name
func (ao allocationOrder) sortsBeforeByPriorities(first, second *agonesv1.GameServer) bool {
	if before := first.CompareCountAndListPriorities(ao.priorities, second); before != nil {
		return *before
	}

	// finally sort lexicographically, so we have a stable order
	return first.GetObjectMeta().GetName() < second.GetObjectMeta().GetName()
}
