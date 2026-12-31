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
	"context"
	goErrors "errors"
	"maps"
	"sort"
	"time"

	agonesv1 "agones.dev/agones/pkg/apis/agones/v1"
	allocationv1 "agones.dev/agones/pkg/apis/allocation/v1"
	"agones.dev/agones/pkg/gameservers"
)

// allocationCandidates are the GameServers that a batch of GameServerAllocations is allocated on, in memory only
// Example with Packed, all on the same node, for a GameServerAllocation that matches gs3:
//
//	newAllocationCandidates     gs3 Ready       gs1 Allocated    gs2 Ready   not sorted yet
//	allocateInMemory
//	  sort                      gs1 Allocated   gs2 Ready        gs3 Ready   the first time, or for another Scheduling or Priorities
//	  applyAllocationInMemory   gs3' Allocated                               on a copy of gs3, the first match
//	  reorderAfterAllocation    gs1 Allocated   gs3' Allocated   gs2 Ready   gs3' replaces gs3, only it moves
//	allocateInMemory            the next GameServerAllocation starts from this list
type allocationCandidates struct {
	// order has the node counts of the candidates: an allocation in memory does not change them, so only the allocated GameServer moves
	order       allocationOrder
	allocator   *Allocator
	gameServers []*agonesv1.GameServer
	// sortCriteriaHash is the SortKey of the GameServerAllocation that last sorted them
	sortCriteriaHash uint64
	isSorted         bool
}

func newAllocationCandidates(allocator *Allocator, gameServers []*agonesv1.GameServer, nodeCounts map[string]gameservers.NodeCount) *allocationCandidates {
	return &allocationCandidates{
		order:       allocationOrder{nodeCounts: nodeCounts},
		allocator:   allocator,
		gameServers: gameServers,
	}
}

// allocateInMemory selects a GameServer for the given GameServerAllocation, allocates it in memory
// and reorders the candidates to maintain the sorted order
// It returns the allocated GameServer or an error if no suitable GameServer is found, or if the Wasm plugin failed
func (ac *allocationCandidates) allocateInMemory(ctx context.Context, gsa *allocationv1.GameServerAllocation) (*agonesv1.GameServer, error) {
	// check if the candidates need to be sorted based on the current GameServerAllocation's sort key
	sortCriteriaHash, err := gsa.SortKey()
	if err != nil || !ac.isSorted || sortCriteriaHash != ac.sortCriteriaHash {
		ac.sort(gsa, sortCriteriaHash)
	}

	// find the GameServer that matches the allocation criteria
	selected, index, err := findGameServerForAllocation(gsa, ac.gameServers)
	if err != nil {
		return nil, err
	}

	// allocate a copy of the selected GameServer in memory
	allocated, _, _, err := ac.allocator.applyAllocationInMemory(ctx, selected.DeepCopy(), gsa)
	if err != nil {
		return nil, err
	}

	// reorder the candidates to maintain the sorted order after allocation
	ac.reorderAfterAllocation(index, allocated)

	return allocated, nil
}

// sort sorts the candidates based on the given GameServerAllocation and updates the sort criteria hash
func (ac *allocationCandidates) sort(gsa *allocationv1.GameServerAllocation, sortCriteriaHash uint64) {
	ac.order.scheduling = gsa.Spec.Scheduling
	ac.order.priorities = gsa.Spec.Priorities
	sort.Slice(ac.gameServers, func(first, second int) bool {
		return ac.order.sortsBefore(ac.gameServers[first], ac.gameServers[second])
	})
	ac.sortCriteriaHash = sortCriteriaHash
	ac.isSorted = true
}

// reorderAfterAllocation moves the allocated GameServer to its correct position in the sorted list of candidates, maintaining the order
func (ac *allocationCandidates) reorderAfterAllocation(index int, allocated *agonesv1.GameServer) {
	replaced := ac.gameServers[index]

	newIndex := index
	switch {
	case ac.order.sortsBefore(replaced, allocated):
		newIndex += sort.Search(len(ac.gameServers)-index-1, func(offset int) bool {
			return ac.order.sortsBefore(allocated, ac.gameServers[index+1+offset])
		})
		copy(ac.gameServers[index:newIndex], ac.gameServers[index+1:newIndex+1])
	case ac.order.sortsBefore(allocated, replaced):
		newIndex = sort.Search(index, func(position int) bool {
			return ac.order.sortsBefore(allocated, ac.gameServers[position])
		})
		copy(ac.gameServers[newIndex+1:index+1], ac.gameServers[newIndex:index])
	}
	ac.gameServers[newIndex] = allocated
}

// applyAllocationInMemory applies the allocation specified by the GameServerAllocation to the given GameServer in memory
// It returns the allocated GameServer, the Counter action errors, the List action errors, and an error if the Wasm plugin failed
func (c *Allocator) applyAllocationInMemory(ctx context.Context, gs *agonesv1.GameServer, gsa *allocationv1.GameServerAllocation) (*agonesv1.GameServer, error, error, error) {
	metaPatch := gsa.Spec.MetaPatch
	if gs.ObjectMeta.Annotations == nil {
		gs.ObjectMeta.Annotations = make(map[string]string, 1+len(metaPatch.Annotations))
	}
	maps.Copy(gs.ObjectMeta.Annotations, metaPatch.Annotations)
	gs.ObjectMeta.Annotations[LastAllocatedAnnotationKey] = time.Now().Format(time.RFC3339Nano)
	gs.Status.State = agonesv1.GameServerStateAllocated

	if metaPatch.Labels != nil {
		if gs.ObjectMeta.Labels == nil {
			gs.ObjectMeta.Labels = make(map[string]string, len(metaPatch.Labels))
		}
		maps.Copy(gs.ObjectMeta.Labels, metaPatch.Labels)
	}

	var counterErrors, listErrors error
	for counter, counterAction := range gsa.Spec.Counters {
		counterErrors = goErrors.Join(counterErrors, counterAction.CounterActions(counter, gs))
	}
	for list, listAction := range gsa.Spec.Lists {
		listErrors = goErrors.Join(listErrors, listAction.ListActions(list, gs, c.listMaxCapacity))
	}

	if gsa.Spec.Wasm != nil {
		var err error
		gs, err = c.applyWasmPolicy(ctx, gsa.Spec.Wasm, gs)
		if err != nil {
			return nil, counterErrors, listErrors, err
		}
	}

	return gs, counterErrors, listErrors, nil
}
