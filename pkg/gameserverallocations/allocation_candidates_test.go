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
	"fmt"
	"strconv"
	"testing"

	"agones.dev/agones/pkg/apis"
	agonesv1 "agones.dev/agones/pkg/apis/agones/v1"
	allocationv1 "agones.dev/agones/pkg/apis/allocation/v1"
	"agones.dev/agones/pkg/gameservers"
	utilruntime "agones.dev/agones/pkg/util/runtime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func TestAllocationCandidatesAllocateInMemory(t *testing.T) {
	t.Parallel()

	ready, allocated := agonesv1.GameServerStateReady, agonesv1.GameServerStateAllocated
	newGameServer := func(name, node string, state agonesv1.GameServerState, players int64) *agonesv1.GameServer {
		return &agonesv1.GameServer{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: defaultNs},
			Status: agonesv1.GameServerStatus{NodeName: node, State: state,
				Counters: map[string]agonesv1.CounterStatus{"players": {Count: players, Capacity: 10}}},
		}
	}
	newAllocation := func(state agonesv1.GameServerState, priorities []agonesv1.Priority, labels map[string]string) *allocationv1.GameServerAllocation {
		return &allocationv1.GameServerAllocation{
			ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
			Spec: allocationv1.GameServerAllocationSpec{
				Selectors:  []allocationv1.GameServerSelector{{GameServerState: &state}},
				Scheduling: apis.Packed,
				Priorities: priorities,
				MetaPatch:  allocationv1.MetaPatch{Labels: labels},
			},
		}
	}
	nodeCounts := map[string]gameservers.NodeCount{"node0": {Ready: 2}, "node1": {Ready: 1}}

	t.Run("allocates a copy of the first candidate in order, which replaces it", func(t *testing.T) {
		gs1, gs2, gs3 := newGameServer("gs1", "node0", ready, 0), newGameServer("gs2", "node0", ready, 0), newGameServer("gs3", "node1", ready, 0)
		candidates := newAllocationCandidates(&Allocator{}, []*agonesv1.GameServer{gs3, gs2, gs1}, nodeCounts)
		gsa := newAllocation(ready, nil, nil)

		first, err := candidates.allocateInMemory(t.Context(), gsa)
		require.NoError(t, err)
		assert.Equal(t, "gs1", first.ObjectMeta.Name)
		assert.Equal(t, allocated, first.Status.State)
		assert.Equal(t, ready, gs1.Status.State)
		assert.Equal(t, []*agonesv1.GameServer{first, gs2, gs3}, candidates.gameServers)

		second, err := candidates.allocateInMemory(t.Context(), gsa)
		require.NoError(t, err)
		assert.Equal(t, "gs2", second.ObjectMeta.Name)
		assert.Equal(t, []*agonesv1.GameServer{first, second, gs3}, candidates.gameServers)
	})

	t.Run("allocates again on an allocated copy", func(t *testing.T) {
		candidates := newAllocationCandidates(&Allocator{}, []*agonesv1.GameServer{newGameServer("gs1", "node0", ready, 0)}, nodeCounts)

		_, err := candidates.allocateInMemory(t.Context(), newAllocation(ready, nil, map[string]string{"first": "true"}))
		require.NoError(t, err)
		second, err := candidates.allocateInMemory(t.Context(), newAllocation(allocated, nil, map[string]string{"second": "true"}))
		require.NoError(t, err)

		assert.Equal(t, map[string]string{"first": "true", "second": "true"}, second.ObjectMeta.Labels)
	})

	t.Run("sorts the candidates again for another GameServerAllocation", func(t *testing.T) {
		candidates := newAllocationCandidates(&Allocator{}, []*agonesv1.GameServer{
			newGameServer("gs1", "node0", allocated, 3), newGameServer("gs2", "node0", allocated, 2), newGameServer("gs3", "node0", allocated, 1),
		}, nodeCounts)

		byName, err := candidates.allocateInMemory(t.Context(), newAllocation(allocated, nil, nil))
		require.NoError(t, err)
		assert.Equal(t, "gs1", byName.ObjectMeta.Name)

		mostAvailableFirst := []agonesv1.Priority{{Type: "Counter", Key: "players", Order: "Descending"}}
		byPriority, err := candidates.allocateInMemory(t.Context(), newAllocation(allocated, mostAvailableFirst, nil))
		require.NoError(t, err)
		assert.Equal(t, "gs3", byPriority.ObjectMeta.Name)
	})

	t.Run("a List Capacity action, bounded by listMaxCapacity, is seen by the next GameServerAllocation", func(t *testing.T) {
		gs := newGameServer("gs1", "node0", allocated, 0)
		gs.Status.Lists = map[string]agonesv1.ListStatus{"rooms": {Values: []string{"room1"}, Capacity: 1}}
		candidates := newAllocationCandidates(&Allocator{listMaxCapacity: defaultTestListMaxCapacity}, []*agonesv1.GameServer{gs}, nodeCounts)

		needsFreeRoom := newAllocation(allocated, nil, nil)
		needsFreeRoom.Spec.Selectors[0].Lists = map[string]allocationv1.ListSelector{"rooms": {MinAvailable: 1}}
		roomCapacity := int64(2)
		addsRoom := newAllocation(allocated, nil, nil)
		addsRoom.Spec.Lists = map[string]allocationv1.ListAction{"rooms": {Capacity: &roomCapacity}}

		_, err := candidates.allocateInMemory(t.Context(), needsFreeRoom)
		require.ErrorIs(t, err, ErrNoGameServer)

		_, err = candidates.allocateInMemory(t.Context(), addsRoom)
		require.NoError(t, err)

		withFreeRoom, err := candidates.allocateInMemory(t.Context(), needsFreeRoom)
		require.NoError(t, err)
		assert.Equal(t, roomCapacity, withFreeRoom.Status.Lists["rooms"].Capacity)
	})
}

func TestAllocationCandidatesReorderAfterAllocation(t *testing.T) {
	t.Parallel()

	newGs := func(i int, node string, state agonesv1.GameServerState) agonesv1.GameServer {
		name := fmt.Sprintf("gs%d", i)
		return agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: defaultNs, UID: types.UID(strconv.Itoa(i))},
			Status: agonesv1.GameServerStatus{NodeName: node, State: state}}
	}
	// withPlayers sets the same number of players in the "players" counter and the "players" list
	withPlayers := func(gs agonesv1.GameServer, count int) agonesv1.GameServer {
		values := make([]string, count)
		for i := range values {
			values[i] = fmt.Sprintf("player%d", i)
		}
		gs.Status.Counters = map[string]agonesv1.CounterStatus{"players": {Count: int64(count), Capacity: 10}}
		gs.Status.Lists = map[string]agonesv1.ListStatus{"players": {Values: values, Capacity: 10}}
		return gs
	}

	ready, allocated := agonesv1.GameServerStateReady, agonesv1.GameServerStateAllocated
	gs0Allocated := newGs(0, "node0", allocated)
	gs1, gs1Allocated := newGs(1, "node0", ready), newGs(1, "node0", allocated)
	gs2, gs2Allocated := newGs(2, "node0", ready), newGs(2, "node0", allocated)
	gs3 := newGs(3, "node1", ready)
	gs4 := withPlayers(newGs(4, "node1", allocated), 3)
	gs5, gs5Allocated := withPlayers(newGs(5, "node1", allocated), 2), withPlayers(newGs(5, "node1", allocated), 5)
	gs6 := withPlayers(newGs(6, "node1", allocated), 1)

	counterPriority := []agonesv1.Priority{{Type: "Counter", Key: "players", Order: "Ascending"}}
	listPriority := []agonesv1.Priority{{Type: "List", Key: "players", Order: "Descending"}}

	fixtures := map[string]struct {
		list             []*agonesv1.GameServer
		priorities       []agonesv1.Priority
		packingStrategy  apis.SchedulingStrategy
		gsToReorder      *agonesv1.GameServer
		gsToReorderIndex int
		want             []*agonesv1.GameServer
	}{
		"packed (no change)": {
			list:             []*agonesv1.GameServer{&gs0Allocated, &gs1, &gs2, &gs3},
			gsToReorder:      &gs1Allocated,
			gsToReorderIndex: 1,
			want:             []*agonesv1.GameServer{&gs0Allocated, &gs1Allocated, &gs2, &gs3},
		},
		"packed": {
			list:             []*agonesv1.GameServer{&gs0Allocated, &gs1, &gs2, &gs3},
			gsToReorder:      &gs2Allocated,
			gsToReorderIndex: 2,
			want:             []*agonesv1.GameServer{&gs0Allocated, &gs2Allocated, &gs1, &gs3},
		},
		"packed (sort by name)": {
			list:             []*agonesv1.GameServer{&gs0Allocated, &gs2Allocated, &gs1, &gs3},
			gsToReorder:      &gs1Allocated,
			gsToReorderIndex: 2,
			want:             []*agonesv1.GameServer{&gs0Allocated, &gs1Allocated, &gs2Allocated, &gs3},
		},
		"packed (all ready)": {
			list:             []*agonesv1.GameServer{&gs1, &gs2, &gs3},
			gsToReorder:      &gs1Allocated,
			gsToReorderIndex: 0,
			want:             []*agonesv1.GameServer{&gs1Allocated, &gs2, &gs3},
		},
		"packed (only one)": {
			list:             []*agonesv1.GameServer{&gs1},
			gsToReorder:      &gs1Allocated,
			gsToReorderIndex: 0,
			want:             []*agonesv1.GameServer{&gs1Allocated},
		},
		"packed (priority counter)": {
			list:             []*agonesv1.GameServer{&gs4, &gs5, &gs6},
			priorities:       counterPriority,
			gsToReorder:      &gs5Allocated,
			gsToReorderIndex: 1,
			want:             []*agonesv1.GameServer{&gs5Allocated, &gs4, &gs6},
		},
		"packed (priority list)": {
			list:             []*agonesv1.GameServer{&gs6, &gs5, &gs4},
			priorities:       listPriority,
			gsToReorder:      &gs5Allocated,
			gsToReorderIndex: 1,
			want:             []*agonesv1.GameServer{&gs6, &gs4, &gs5Allocated},
		},
		"distributed (no change)": {
			list:             []*agonesv1.GameServer{&gs0Allocated, &gs1, &gs2, &gs3},
			packingStrategy:  apis.Distributed,
			gsToReorder:      &gs2Allocated,
			gsToReorderIndex: 2,
			want:             []*agonesv1.GameServer{&gs0Allocated, &gs1, &gs2Allocated, &gs3},
		},
		"distributed (only one)": {
			list:             []*agonesv1.GameServer{&gs1},
			packingStrategy:  apis.Distributed,
			gsToReorder:      &gs1Allocated,
			gsToReorderIndex: 0,
			want:             []*agonesv1.GameServer{&gs1Allocated},
		},
		"distributed (priority counter)": {
			list:             []*agonesv1.GameServer{&gs4, &gs5, &gs6},
			priorities:       counterPriority,
			packingStrategy:  apis.Distributed,
			gsToReorder:      &gs5Allocated,
			gsToReorderIndex: 1,
			want:             []*agonesv1.GameServer{&gs5Allocated, &gs4, &gs6},
		},
		"distributed (priority list)": {
			list:             []*agonesv1.GameServer{&gs6, &gs5, &gs4},
			priorities:       listPriority,
			packingStrategy:  apis.Distributed,
			gsToReorder:      &gs5Allocated,
			gsToReorderIndex: 1,
			want:             []*agonesv1.GameServer{&gs6, &gs4, &gs5Allocated},
		},
	}

	nodeCounts := map[string]gameservers.NodeCount{"node0": {Ready: 2, Allocated: 1}, "node1": {Ready: 1}}

	for testName, testScenario := range fixtures {
		t.Run(testName, func(t *testing.T) {
			strategy := apis.Packed
			if testScenario.packingStrategy != "" {
				strategy = testScenario.packingStrategy
			}

			candidates := newAllocationCandidates(&Allocator{}, testScenario.list, nodeCounts)
			candidates.order.scheduling = strategy
			candidates.order.priorities = testScenario.priorities
			candidates.reorderAfterAllocation(testScenario.gsToReorderIndex, testScenario.gsToReorder)

			if !assert.Equal(t, testScenario.want, candidates.gameServers, "reordered list should match expected") {
				for _, gs := range candidates.gameServers {
					t.Logf("%s, ", gs.Name)
				}
			}
		})
	}
}

func TestApplyAllocationInMemory(t *testing.T) {
	t.Parallel()

	newGameServer := func() *agonesv1.GameServer {
		return &agonesv1.GameServer{
			ObjectMeta: metav1.ObjectMeta{Name: "gs1", Namespace: defaultNs, Labels: map[string]string{"kept": "true"}},
			Status: agonesv1.GameServerStatus{
				State:    agonesv1.GameServerStateReady,
				Counters: map[string]agonesv1.CounterStatus{"players": {Count: 0, Capacity: 10}},
				Lists:    map[string]agonesv1.ListStatus{"rooms": {Values: []string{"room1"}, Capacity: 1}},
			},
		}
	}
	increment := agonesv1.GameServerPriorityIncrement
	onePlayer, twoRooms := int64(1), int64(2)

	t.Run("allocates the GameServer with the MetaPatch, the Counter actions and the List actions", func(t *testing.T) {
		gs := newGameServer()
		gsa := &allocationv1.GameServerAllocation{Spec: allocationv1.GameServerAllocationSpec{
			MetaPatch: allocationv1.MetaPatch{Labels: map[string]string{"mode": "duel"}, Annotations: map[string]string{"map": "arena"}},
			Counters:  map[string]allocationv1.CounterAction{"players": {Action: &increment, Amount: &onePlayer}},
			Lists:     map[string]allocationv1.ListAction{"rooms": {Capacity: &twoRooms, AddValues: []string{"room2"}}},
		}}

		allocator := &Allocator{listMaxCapacity: defaultTestListMaxCapacity}
		gs, counterErrors, listErrors, err := allocator.applyAllocationInMemory(t.Context(), gs, gsa)

		require.NoError(t, err)
		require.NoError(t, counterErrors)
		require.NoError(t, listErrors)
		assert.Equal(t, agonesv1.GameServerStateAllocated, gs.Status.State)
		assert.Equal(t, map[string]string{"kept": "true", "mode": "duel"}, gs.ObjectMeta.Labels)
		assert.Equal(t, "arena", gs.ObjectMeta.Annotations["map"])
		assert.Contains(t, gs.ObjectMeta.Annotations, LastAllocatedAnnotationKey)
		assert.Equal(t, onePlayer, gs.Status.Counters["players"].Count)
		assert.Equal(t, agonesv1.ListStatus{Values: []string{"room1", "room2"}, Capacity: twoRooms}, gs.Status.Lists["rooms"])
	})

	t.Run("returns the Counter action errors then the List action errors, and still allocates the GameServer", func(t *testing.T) {
		gs := newGameServer()
		gsa := &allocationv1.GameServerAllocation{Spec: allocationv1.GameServerAllocationSpec{
			Counters: map[string]allocationv1.CounterAction{"unknown": {Action: &increment, Amount: &onePlayer}},
			Lists:    map[string]allocationv1.ListAction{"rooms": {Capacity: &twoRooms}},
		}}
		allocator := &Allocator{listMaxCapacity: twoRooms - 1}

		gs, counterErrors, listErrors, err := allocator.applyAllocationInMemory(t.Context(), gs, gsa)

		require.NoError(t, err)
		require.ErrorContains(t, counterErrors, "Counter not found")
		require.ErrorContains(t, listErrors, "unable to UpdateListCapacity")
		assert.Equal(t, agonesv1.GameServerStateAllocated, gs.Status.State)
	})
}

func TestAllocationCandidatesAllocateInMemoryWasm(t *testing.T) {
	t.Parallel()

	utilruntime.FeatureTestMutex.Lock()
	defer utilruntime.FeatureTestMutex.Unlock()
	require.NoError(t, utilruntime.ParseFeatures(string(utilruntime.FeatureWasmAllocation)+"=true"))

	gsa := wasmFixtures(t)
	allocator, _ := newFakeAllocator()
	allocator.wasmCache = wasmCache

	t.Run("the changes of the plugin are seen by the next GameServerAllocation", func(t *testing.T) {
		candidates := newAllocationCandidates(allocator, []*agonesv1.GameServer{wasmGameServer()}, nil)

		first, err := candidates.allocateInMemory(t.Context(), gsa(""))
		require.NoError(t, err)
		assert.Equal(t, "session-1", first.ObjectMeta.Annotations["session"])

		again := gsa("")
		allocated := agonesv1.GameServerStateAllocated
		again.Spec.Selectors[0].GameServerState = &allocated
		second, err := candidates.allocateInMemory(t.Context(), again)
		require.NoError(t, err)
		assert.Equal(t, "session-2", second.ObjectMeta.Annotations["session"])
		assert.Equal(t, []string{"session-3"}, second.Status.Lists[wasmListName].Values)
	})

	t.Run("a plugin failure leaves the candidates unchanged", func(t *testing.T) {
		candidates := newAllocationCandidates(allocator, []*agonesv1.GameServer{wasmGameServer()}, nil)

		gs, err := candidates.allocateInMemory(t.Context(), gsa("allocateInvalid"))
		require.ErrorIs(t, err, ErrWasmPlugin)
		assert.Nil(t, gs)
		assert.Equal(t, []*agonesv1.GameServer{wasmGameServer()}, candidates.gameServers)
	})
}
