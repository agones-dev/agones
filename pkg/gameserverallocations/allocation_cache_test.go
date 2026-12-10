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
	"testing"
	"time"

	agonesv1 "agones.dev/agones/pkg/apis/agones/v1"
	allocationv1 "agones.dev/agones/pkg/apis/allocation/v1"
	"agones.dev/agones/pkg/gameservers"
	agtesting "agones.dev/agones/pkg/testing"
	"agones.dev/agones/pkg/util/runtime"
	"github.com/heptiolabs/healthcheck"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/apimachinery/pkg/watch"
	k8stesting "k8s.io/client-go/testing"
)

func TestAllocationCacheListSortedGameServers(t *testing.T) {
	t.Parallel()
	runtime.FeatureTestMutex.Lock()
	defer runtime.FeatureTestMutex.Unlock()

	gs1 := agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: "gs1", Namespace: defaultNs, UID: "1"},
		Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady}}
	gs2 := agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: "gs2", Namespace: defaultNs, UID: "2"},
		Status: agonesv1.GameServerStatus{NodeName: "node2", State: agonesv1.GameServerStateReady}}
	gs3 := agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: "gs3", Namespace: defaultNs, UID: "3"},
		Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateAllocated}}
	gs4 := agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: "gs4", Namespace: defaultNs, UID: "4"},
		Status: agonesv1.GameServerStatus{NodeName: "node2", State: agonesv1.GameServerStateReady}}
	gs5 := agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: "gs5", Namespace: defaultNs, UID: "5"},
		Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady,
			Counters: map[string]agonesv1.CounterStatus{
				"players": {
					Count:    4,
					Capacity: 40, // Available Capacity == 36
				},
			}},
	}
	gs6 := agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: "gs6", Namespace: defaultNs, UID: "6"},
		Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady,
			Counters: map[string]agonesv1.CounterStatus{
				"players": {
					Count:    14,
					Capacity: 40, // Available Capacity == 26
				},
			}},
	}

	fixtures := map[string]struct {
		list     []agonesv1.GameServer
		test     func(*testing.T, []*agonesv1.GameServer)
		features string
		gsa      *allocationv1.GameServerAllocation
	}{
		"allocated first (StateAllocationFilter)": {
			list: []agonesv1.GameServer{gs1, gs2, gs3},
			test: func(t *testing.T, list []*agonesv1.GameServer) {
				assert.Equal(t, []*agonesv1.GameServer{&gs3, &gs1, &gs2}, list)
			},
		},
		"list ready": {
			// node1: 1 ready, node2: 2 ready
			list: []agonesv1.GameServer{gs1, gs2, gs4},
			test: func(t *testing.T, list []*agonesv1.GameServer) {
				assert.Len(t, list, 3)
				// first two items can come in any order
				assert.ElementsMatchf(t, []*agonesv1.GameServer{&gs2, &gs4}, list[:2], "GameServer Names")
				assert.Equal(t, &gs1, list[2])
			},
		},
		"lexicographical (node name)": {
			list: []agonesv1.GameServer{gs2, gs1},
			test: func(t *testing.T, list []*agonesv1.GameServer) {
				assert.Len(t, list, 2)
				if !assert.Equal(t, []*agonesv1.GameServer{&gs1, &gs2}, list) {
					for _, gs := range list {
						logrus.WithField("name", gs.Name).Info("game server")
					}
				}
			},
		},
		"counters Descending": {
			list: []agonesv1.GameServer{gs1, gs2, gs3, gs4, gs5, gs6},
			gsa: &allocationv1.GameServerAllocation{
				Spec: allocationv1.GameServerAllocationSpec{
					Priorities: []agonesv1.Priority{
						{
							Type:  "Counter",
							Key:   "players",
							Order: "Descending",
						},
					},
				},
			},
			test: func(t *testing.T, list []*agonesv1.GameServer) {
				assert.Len(t, list, 6)
				if !assert.Equal(t, []*agonesv1.GameServer{&gs3, &gs5, &gs6, &gs1, &gs2, &gs4}, list) {
					for _, gs := range list {
						logrus.WithField("game", gs.Name).Info("game server")
					}
				}
			},
		},
		"counters Ascending": {
			list: []agonesv1.GameServer{gs1, gs2, gs3, gs4, gs5, gs6},
			gsa: &allocationv1.GameServerAllocation{
				Spec: allocationv1.GameServerAllocationSpec{
					Priorities: []agonesv1.Priority{
						{
							Type:  "Counter",
							Key:   "players",
							Order: "Ascending",
						},
					},
				},
			},
			test: func(t *testing.T, list []*agonesv1.GameServer) {
				assert.Len(t, list, 6)
				if !assert.Equal(t, []*agonesv1.GameServer{&gs3, &gs6, &gs5, &gs1, &gs2, &gs4}, list) {
					for _, gs := range list {
						logrus.WithField("game", gs.Name).Info("game server")
					}
				}
			},
		},
	}

	for k, v := range fixtures {
		t.Run(k, func(t *testing.T) {
			// deliberately not resetting the Feature state, to catch any possible unknown regressions with the
			// new feature flags
			if v.features != "" {
				require.NoError(t, runtime.ParseFeatures(v.features))
			}

			cache, m := newFakeAllocationCache()

			gsList := v.list

			m.AgonesClient.AddReactor("list", "gameservers", func(_ k8stesting.Action) (bool, k8sruntime.Object, error) {
				return true, &agonesv1.GameServerList{Items: gsList}, nil
			})

			ctx, cancel := agtesting.StartInformers(m, cache.gameServerSynced)
			defer cancel()

			// This call initializes the cache
			err := cache.syncCache()
			require.NoError(t, err)

			err = cache.counter.Run(ctx, 0)
			require.NoError(t, err)

			list := cache.ListSortedGameServers(v.gsa)

			v.test(t, list)
		})
	}
}

func TestListSortedGameServersPriorities(t *testing.T) {
	t.Parallel()

	gs1 := agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: "gs1", Namespace: defaultNs, UID: "1"},
		Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady,
			Lists: map[string]agonesv1.ListStatus{
				"players": {
					Values:   []string{"player1"},
					Capacity: 100, // Available Capacity == 99
				},
				"layers": {
					Values:   []string{"layer1", "layer2", "layer3"},
					Capacity: 100, // Available Capacity == 97
				}}}}
	gs2 := agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: "gs2", Namespace: defaultNs, UID: "2"},
		Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady,
			Lists: map[string]agonesv1.ListStatus{
				"players": {
					Values:   []string{},
					Capacity: 100, // Available Capacity == 100
				},
			},
			Counters: map[string]agonesv1.CounterStatus{
				"assets": {
					Count:    101,
					Capacity: 1000, // Available Capacity = 899
				},
			}}}
	gs3 := agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: "gs3", Namespace: defaultNs, UID: "3"},
		Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady,
			Lists: map[string]agonesv1.ListStatus{
				"players": {
					Values:   []string{"player2", "player3"},
					Capacity: 100, // Available Capacity == 98
				}},
			Counters: map[string]agonesv1.CounterStatus{
				"sessions": {
					Count:    9,
					Capacity: 1000, // Available Capacity == 991
				},
				"assets": {
					Count:    100,
					Capacity: 1000, // Available Capacity == 900
				},
			}}}
	gs4 := agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: "gs4", Namespace: defaultNs, UID: "4"},
		Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady,
			Counters: map[string]agonesv1.CounterStatus{
				"sessions": {
					Count:    99,
					Capacity: 1000, // Available Capacity == 901
				},
			},
			Lists: map[string]agonesv1.ListStatus{
				"players": {
					Values:   []string{"player4"},
					Capacity: 100, // Available Capacity == 99
				},
				"layers": {
					Values:   []string{"layer4, layer5"},
					Capacity: 100, // Available Capacity == 98
				}}}}
	gs5 := agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: "gs5", Namespace: defaultNs, UID: "5"},
		Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady,
			Counters: map[string]agonesv1.CounterStatus{
				"sessions": {
					Count:    9,
					Capacity: 1000, // Available Capacity == 991
				},
				"assets": {
					Count:    99,
					Capacity: 1000, // Available Capacity == 901
				},
			},
			Lists: map[string]agonesv1.ListStatus{
				"layers": {
					Values:   []string{},
					Capacity: 100, // Available Capacity == 100
				}}}}
	gs6 := agonesv1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: "gs6", Namespace: defaultNs, UID: "6"},
		Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady,
			Counters: map[string]agonesv1.CounterStatus{
				"sessions": {
					Count:    999,
					Capacity: 1000, // Available Capacity == 1
				},
			}}}

	testScenarios := map[string]struct {
		list []agonesv1.GameServer
		gsa  *allocationv1.GameServerAllocation
		want []*agonesv1.GameServer
	}{
		"Sort by one Priority Counter Ascending": {
			list: []agonesv1.GameServer{gs4, gs5, gs6},
			gsa: &allocationv1.GameServerAllocation{
				Spec: allocationv1.GameServerAllocationSpec{
					Priorities: []agonesv1.Priority{
						{
							Type:  "Counter",
							Key:   "sessions",
							Order: "Ascending",
						},
					},
				},
			},
			want: []*agonesv1.GameServer{&gs6, &gs4, &gs5},
		},
		"Sort by one Priority Counter Descending": {
			list: []agonesv1.GameServer{gs4, gs5, gs6},
			gsa: &allocationv1.GameServerAllocation{
				Spec: allocationv1.GameServerAllocationSpec{
					Priorities: []agonesv1.Priority{
						{
							Type:  "Counter",
							Key:   "sessions",
							Order: "Descending",
						},
					},
				},
			},
			want: []*agonesv1.GameServer{&gs5, &gs4, &gs6},
		},
		"Sort by two Priority Counter Ascending and Ascending": {
			list: []agonesv1.GameServer{gs3, gs5, gs6, gs4, gs1, gs2},
			gsa: &allocationv1.GameServerAllocation{
				Spec: allocationv1.GameServerAllocationSpec{
					Priorities: []agonesv1.Priority{
						{
							Type:  "Counter",
							Key:   "sessions",
							Order: "Ascending",
						},
						{
							Type:  "Counter",
							Key:   "assets",
							Order: "Ascending",
						},
					},
				},
			},
			want: []*agonesv1.GameServer{&gs6, &gs4, &gs3, &gs5, &gs2, &gs1},
		},
		"Sort by two Priority Counter Ascending and Descending": {
			list: []agonesv1.GameServer{gs3, gs5, gs6, gs4, gs1, gs2},
			gsa: &allocationv1.GameServerAllocation{
				Spec: allocationv1.GameServerAllocationSpec{
					Priorities: []agonesv1.Priority{
						{
							Type:  "Counter",
							Key:   "sessions",
							Order: "Ascending",
						},
						{
							Type:  "Counter",
							Key:   "assets",
							Order: "Descending",
						},
					},
				},
			},
			want: []*agonesv1.GameServer{&gs6, &gs4, &gs5, &gs3, &gs2, &gs1},
		},
		"Sort by one Priority Counter game server without Counter": {
			list: []agonesv1.GameServer{gs1, gs5, gs6, gs4},
			gsa: &allocationv1.GameServerAllocation{
				Spec: allocationv1.GameServerAllocationSpec{
					Priorities: []agonesv1.Priority{
						{
							Type:  "Counter",
							Key:   "sessions",
							Order: "Ascending",
						},
					},
				},
			},
			want: []*agonesv1.GameServer{&gs6, &gs4, &gs5, &gs1},
		},
		"Sort by one Priority List Ascending": {
			list: []agonesv1.GameServer{gs3, gs2, gs1},
			gsa: &allocationv1.GameServerAllocation{
				Spec: allocationv1.GameServerAllocationSpec{
					Priorities: []agonesv1.Priority{
						{
							Type:  "List",
							Key:   "players",
							Order: "Ascending",
						},
					},
				},
			},
			want: []*agonesv1.GameServer{&gs3, &gs1, &gs2},
		},
		"Sort by one Priority List Descending": {
			list: []agonesv1.GameServer{gs3, gs2, gs1},
			gsa: &allocationv1.GameServerAllocation{
				Spec: allocationv1.GameServerAllocationSpec{
					Priorities: []agonesv1.Priority{
						{
							Type:  "List",
							Key:   "players",
							Order: "Descending",
						},
					},
				},
			},
			want: []*agonesv1.GameServer{&gs2, &gs1, &gs3},
		},
		"Sort by two Priority List Descending and Ascending": {
			list: []agonesv1.GameServer{gs1, gs2, gs3, gs4},
			gsa: &allocationv1.GameServerAllocation{
				Spec: allocationv1.GameServerAllocationSpec{
					Priorities: []agonesv1.Priority{
						{
							Type:  "List",
							Key:   "players",
							Order: "Descending",
						},
						{
							Type:  "List",
							Key:   "layers",
							Order: "Ascending",
						},
					},
				},
			},
			want: []*agonesv1.GameServer{&gs2, &gs1, &gs4, &gs3},
		},
		"Sort by two Priority List Descending and Descending": {
			list: []agonesv1.GameServer{gs6, gs5, gs4, gs3, gs2, gs1},
			gsa: &allocationv1.GameServerAllocation{
				Spec: allocationv1.GameServerAllocationSpec{
					Priorities: []agonesv1.Priority{
						{
							Type:  "List",
							Key:   "players",
							Order: "Descending",
						},
						{
							Type:  "List",
							Key:   "layers",
							Order: "Descending",
						},
					},
				},
			},
			want: []*agonesv1.GameServer{&gs2, &gs4, &gs1, &gs3, &gs5, &gs6},
		},
		"Sort lexigraphically as no game server has the priority": {
			list: []agonesv1.GameServer{gs6, gs5, gs4, gs3, gs2, gs1},
			gsa: &allocationv1.GameServerAllocation{
				Spec: allocationv1.GameServerAllocationSpec{
					Priorities: []agonesv1.Priority{
						{
							Type:  "Counter",
							Key:   "sayers",
							Order: "Ascending",
						},
					},
				},
			},
			want: []*agonesv1.GameServer{&gs1, &gs2, &gs3, &gs4, &gs5, &gs6},
		},
	}

	for testName, testScenario := range testScenarios {
		t.Run(testName, func(t *testing.T) {

			cache, m := newFakeAllocationCache()

			m.AgonesClient.AddReactor("list", "gameservers", func(_ k8stesting.Action) (bool, k8sruntime.Object, error) {
				return true, &agonesv1.GameServerList{Items: testScenario.list}, nil
			})

			ctx, cancel := agtesting.StartInformers(m, cache.gameServerSynced)
			defer cancel()

			// This call initializes the cache
			err := cache.syncCache()
			require.NoError(t, err)

			err = cache.counter.Run(ctx, 0)
			require.NoError(t, err)

			got := cache.ListSortedGameServersPriorities(testScenario.gsa)

			assert.Equal(t, testScenario.want, got)
		})
	}
}

func TestAllocationCacheListSortedGameServersWithProcessorAllocator(t *testing.T) {
	t.Parallel()
	runtime.FeatureTestMutex.Lock()
	defer runtime.FeatureTestMutex.Unlock()
	defer func() { require.NoError(t, runtime.ParseFeatures("")) }()
	require.NoError(t, runtime.ParseFeatures(string(runtime.FeatureProcessorAllocator)+"=true"))

	ready, allocated := agonesv1.GameServerStateReady, agonesv1.GameServerStateAllocated
	newGameServer := func(name, node string, state agonesv1.GameServerState) agonesv1.GameServer {
		return agonesv1.GameServer{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: defaultNs, UID: types.UID(name)},
			Status:     agonesv1.GameServerStatus{NodeName: node, State: state},
		}
	}
	withPlayers := func(gs agonesv1.GameServer, count int64) agonesv1.GameServer {
		gs.Status.Counters = map[string]agonesv1.CounterStatus{"players": {Count: count, Capacity: 40}}
		return gs
	}
	gs1 := newGameServer("gs1", "node1", ready)
	gs2 := newGameServer("gs2", "node2", ready)
	gs3 := newGameServer("gs3", "node1", allocated)
	gs4 := newGameServer("gs4", "node2", ready)
	gs5 := withPlayers(newGameServer("gs5", "node1", ready), 4)
	gs6 := withPlayers(newGameServer("gs6", "node1", ready), 14)

	fixtures := map[string]struct {
		list []agonesv1.GameServer
		gsa  *allocationv1.GameServerAllocation
		want []string
	}{
		"allocated first (StateAllocationFilter)": {
			list: []agonesv1.GameServer{gs1, gs2, gs3},
			want: []string{"gs3", "gs1", "gs2"},
		},
		"list ready": {
			// node1: 1 ready, node2: 2 ready
			list: []agonesv1.GameServer{gs1, gs2, gs4},
			want: []string{"gs2", "gs4", "gs1"},
		},
		"lexicographical (node name)": {
			list: []agonesv1.GameServer{gs2, gs1},
			want: []string{"gs1", "gs2"},
		},
		"counters Descending": {
			list: []agonesv1.GameServer{gs1, gs2, gs3, gs4, gs5, gs6},
			gsa:  allocationWithPriorities(agonesv1.Priority{Type: "Counter", Key: "players", Order: "Descending"}),
			want: []string{"gs3", "gs5", "gs6", "gs1", "gs2", "gs4"},
		},
		"counters Ascending": {
			list: []agonesv1.GameServer{gs1, gs2, gs3, gs4, gs5, gs6},
			gsa:  allocationWithPriorities(agonesv1.Priority{Type: "Counter", Key: "players", Order: "Ascending"}),
			want: []string{"gs3", "gs6", "gs5", "gs1", "gs2", "gs4"},
		},
	}

	for name, fixture := range fixtures {
		t.Run(name, func(t *testing.T) {
			cache := newFakeAllocationCacheWithGameServers(t, fixture.list)

			assert.Equal(t, fixture.want, gameServerNames(cache.ListSortedGameServers(fixture.gsa)))
		})
	}
}

func TestListSortedGameServersPrioritiesWithProcessorAllocator(t *testing.T) {
	t.Parallel()
	runtime.FeatureTestMutex.Lock()
	defer runtime.FeatureTestMutex.Unlock()
	defer func() { require.NoError(t, runtime.ParseFeatures("")) }()
	require.NoError(t, runtime.ParseFeatures(string(runtime.FeatureProcessorAllocator)+"=true"))

	type counters = map[string]agonesv1.CounterStatus
	type lists = map[string]agonesv1.ListStatus
	newGameServer := func(name string, counters counters, lists lists) agonesv1.GameServer {
		return agonesv1.GameServer{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: defaultNs, UID: types.UID(name)},
			Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady,
				Counters: counters, Lists: lists},
		}
	}
	listWith := func(valueCount int) agonesv1.ListStatus {
		return agonesv1.ListStatus{Values: make([]string, valueCount), Capacity: 100}
	}
	counterAt := func(count int64) agonesv1.CounterStatus {
		return agonesv1.CounterStatus{Count: count, Capacity: 1000}
	}
	gs1 := newGameServer("gs1", nil, lists{"players": listWith(1), "layers": listWith(3)})
	gs2 := newGameServer("gs2", counters{"assets": counterAt(101)}, lists{"players": listWith(0)})
	gs3 := newGameServer("gs3", counters{"sessions": counterAt(9), "assets": counterAt(100)}, lists{"players": listWith(2)})
	gs4 := newGameServer("gs4", counters{"sessions": counterAt(99)}, lists{"players": listWith(1), "layers": listWith(1)})
	gs5 := newGameServer("gs5", counters{"sessions": counterAt(9), "assets": counterAt(99)}, lists{"layers": listWith(0)})
	gs6 := newGameServer("gs6", counters{"sessions": counterAt(999)}, nil)

	fixtures := map[string]struct {
		list []agonesv1.GameServer
		gsa  *allocationv1.GameServerAllocation
		want []string
	}{
		"Sort by one Priority Counter Ascending": {
			list: []agonesv1.GameServer{gs4, gs5, gs6},
			gsa:  allocationWithPriorities(agonesv1.Priority{Type: "Counter", Key: "sessions", Order: "Ascending"}),
			want: []string{"gs6", "gs4", "gs5"},
		},
		"Sort by one Priority Counter Descending": {
			list: []agonesv1.GameServer{gs4, gs5, gs6},
			gsa:  allocationWithPriorities(agonesv1.Priority{Type: "Counter", Key: "sessions", Order: "Descending"}),
			want: []string{"gs5", "gs4", "gs6"},
		},
		"Sort by two Priority Counter Ascending and Ascending": {
			list: []agonesv1.GameServer{gs3, gs5, gs6, gs4, gs1, gs2},
			gsa: allocationWithPriorities(
				agonesv1.Priority{Type: "Counter", Key: "sessions", Order: "Ascending"},
				agonesv1.Priority{Type: "Counter", Key: "assets", Order: "Ascending"}),
			want: []string{"gs6", "gs4", "gs3", "gs5", "gs2", "gs1"},
		},
		"Sort by two Priority Counter Ascending and Descending": {
			list: []agonesv1.GameServer{gs3, gs5, gs6, gs4, gs1, gs2},
			gsa: allocationWithPriorities(
				agonesv1.Priority{Type: "Counter", Key: "sessions", Order: "Ascending"},
				agonesv1.Priority{Type: "Counter", Key: "assets", Order: "Descending"}),
			want: []string{"gs6", "gs4", "gs5", "gs3", "gs2", "gs1"},
		},
		"Sort by one Priority Counter game server without Counter": {
			list: []agonesv1.GameServer{gs1, gs5, gs6, gs4},
			gsa:  allocationWithPriorities(agonesv1.Priority{Type: "Counter", Key: "sessions", Order: "Ascending"}),
			want: []string{"gs6", "gs4", "gs5", "gs1"},
		},
		"Sort by one Priority List Ascending": {
			list: []agonesv1.GameServer{gs3, gs2, gs1},
			gsa:  allocationWithPriorities(agonesv1.Priority{Type: "List", Key: "players", Order: "Ascending"}),
			want: []string{"gs3", "gs1", "gs2"},
		},
		"Sort by one Priority List Descending": {
			list: []agonesv1.GameServer{gs3, gs2, gs1},
			gsa:  allocationWithPriorities(agonesv1.Priority{Type: "List", Key: "players", Order: "Descending"}),
			want: []string{"gs2", "gs1", "gs3"},
		},
		"Sort by two Priority List Descending and Ascending": {
			list: []agonesv1.GameServer{gs1, gs2, gs3, gs4},
			gsa: allocationWithPriorities(
				agonesv1.Priority{Type: "List", Key: "players", Order: "Descending"},
				agonesv1.Priority{Type: "List", Key: "layers", Order: "Ascending"}),
			want: []string{"gs2", "gs1", "gs4", "gs3"},
		},
		"Sort by two Priority List Descending and Descending": {
			list: []agonesv1.GameServer{gs6, gs5, gs4, gs3, gs2, gs1},
			gsa: allocationWithPriorities(
				agonesv1.Priority{Type: "List", Key: "players", Order: "Descending"},
				agonesv1.Priority{Type: "List", Key: "layers", Order: "Descending"}),
			want: []string{"gs2", "gs4", "gs1", "gs3", "gs5", "gs6"},
		},
		"Sort lexigraphically as no game server has the priority": {
			list: []agonesv1.GameServer{gs6, gs5, gs4, gs3, gs2, gs1},
			gsa:  allocationWithPriorities(agonesv1.Priority{Type: "Counter", Key: "sayers", Order: "Ascending"}),
			want: []string{"gs1", "gs2", "gs3", "gs4", "gs5", "gs6"},
		},
	}

	for name, fixture := range fixtures {
		t.Run(name, func(t *testing.T) {
			cache := newFakeAllocationCacheWithGameServers(t, fixture.list)

			assert.Equal(t, fixture.want, gameServerNames(cache.ListSortedGameServersPriorities(fixture.gsa)))
		})
	}
}

func TestAllocatorRunCacheSync(t *testing.T) {
	t.Parallel()
	cache, m := newFakeAllocationCache()
	gsWatch := watch.NewFake()

	m.AgonesClient.AddWatchReactor("gameservers", k8stesting.DefaultWatchReactor(gsWatch, nil))

	ctx, cancel := agtesting.StartInformers(m, cache.gameServerSynced)
	defer cancel()

	assertCacheEntries := func(expected int) {
		count := 0
		err := wait.PollUntilContextTimeout(context.Background(), time.Second, 5*time.Second, true, func(_ context.Context) (done bool, err error) {
			count = 0
			cache.cache.Range(func(_ string, _ *agonesv1.GameServer) bool {
				count++
				return true
			})

			return count == expected, nil
		})

		assert.NoError(t, err, "Should be %d values", expected)
	}

	go func() {
		err := cache.Run(ctx)
		assert.NoError(t, err)
	}()

	gs := agonesv1.GameServer{
		ObjectMeta: metav1.ObjectMeta{Name: "gs1", Namespace: "default", ResourceVersion: "1"},
		Status:     agonesv1.GameServerStatus{State: agonesv1.GameServerStateStarting},
	}

	logrus.Info("adding ready game server")
	gsWatch.Add(gs.DeepCopy())

	assertCacheEntries(0)

	gs.Status.State = agonesv1.GameServerStateReady
	gs.ObjectMeta.ResourceVersion = "2"
	gsWatch.Modify(gs.DeepCopy())

	assertCacheEntries(1)

	// try again, should be no change
	gs.Status.State = agonesv1.GameServerStateReady
	gs.ObjectMeta.ResourceVersion = "3"
	gsWatch.Modify(gs.DeepCopy())

	assertCacheEntries(1)

	// now move it to Shutdown
	gs.Status.State = agonesv1.GameServerStateShutdown
	gs.ObjectMeta.ResourceVersion = "4"
	gsWatch.Modify(gs.DeepCopy())
	assertCacheEntries(0)

	// add it back in as Allocated
	gs.Status.State = agonesv1.GameServerStateAllocated
	gs.ObjectMeta.ResourceVersion = "5"
	gsWatch.Modify(gs.DeepCopy())
	assertCacheEntries(1)

	// now move it to Shutdown
	gs.Status.State = agonesv1.GameServerStateShutdown
	gs.ObjectMeta.ResourceVersion = "6"
	gsWatch.Modify(gs.DeepCopy())
	assertCacheEntries(0)

	// do not add back in with stale resource version
	gs.Status.State = agonesv1.GameServerStateAllocated
	gs.ObjectMeta.ResourceVersion = "6"
	gsWatch.Modify(gs.DeepCopy())
	assertCacheEntries(0)

	// add back in ready gameserver
	gs.Status.State = agonesv1.GameServerStateReady
	gs.ObjectMeta.ResourceVersion = "7"
	gsWatch.Modify(gs.DeepCopy())
	assertCacheEntries(1)

	// update with deletion timestamp
	n := metav1.Now()
	deletedCopy := gs.DeepCopy()
	deletedCopy.ObjectMeta.DeletionTimestamp = &n
	deletedCopy.ObjectMeta.ResourceVersion = "8"
	gsWatch.Modify(deletedCopy.DeepCopy())
	assertCacheEntries(0)

	// add back in ready gameserver
	gs.Status.State = agonesv1.GameServerStateReady
	deletedCopy.ObjectMeta.ResourceVersion = "9"
	gsWatch.Modify(gs.DeepCopy())
	assertCacheEntries(1)

	// now actually delete it
	gsWatch.Delete(gs.DeepCopy())
	assertCacheEntries(0)
}

func TestAllocationCacheRestoreGameServer(t *testing.T) {
	t.Parallel()

	original := &agonesv1.GameServer{
		ObjectMeta: metav1.ObjectMeta{Name: "gs1", Namespace: defaultNs, UID: "1", ResourceVersion: "5", Generation: 2},
		Status:     agonesv1.GameServerStatus{State: agonesv1.GameServerStateReady},
	}
	now := metav1.Now()

	fixtures := map[string]struct {
		// current is what the informer has for the GameServer, nil if it has been deleted.
		current  func(gs *agonesv1.GameServer) *agonesv1.GameServer
		expected func(gs *agonesv1.GameServer) *agonesv1.GameServer
	}{
		"unchanged": {
			current:  func(gs *agonesv1.GameServer) *agonesv1.GameServer { return gs },
			expected: func(gs *agonesv1.GameServer) *agonesv1.GameServer { return gs },
		},
		"deleted": {
			current:  func(_ *agonesv1.GameServer) *agonesv1.GameServer { return nil },
			expected: func(_ *agonesv1.GameServer) *agonesv1.GameServer { return nil },
		},
		"replaced by a GameServer with the same name": {
			current: func(gs *agonesv1.GameServer) *agonesv1.GameServer {
				gs.ObjectMeta.UID = "2"
				gs.ObjectMeta.ResourceVersion = "9"
				return gs
			},
			expected: func(_ *agonesv1.GameServer) *agonesv1.GameServer { return nil },
		},
		"updated at the same generation": {
			current: func(gs *agonesv1.GameServer) *agonesv1.GameServer {
				gs.ObjectMeta.ResourceVersion = "6"
				gs.ObjectMeta.Labels = map[string]string{"foo": "bar"}
				return gs
			},
			expected: func(gs *agonesv1.GameServer) *agonesv1.GameServer {
				gs.ObjectMeta.ResourceVersion = "6"
				gs.ObjectMeta.Labels = map[string]string{"foo": "bar"}
				return gs
			},
		},
		"no longer allocatable": {
			current: func(gs *agonesv1.GameServer) *agonesv1.GameServer {
				gs.ObjectMeta.ResourceVersion = "6"
				gs.ObjectMeta.Generation = 3
				gs.Status.State = agonesv1.GameServerStateUnhealthy
				return gs
			},
			expected: func(_ *agonesv1.GameServer) *agonesv1.GameServer { return nil },
		},
		"being deleted": {
			current: func(gs *agonesv1.GameServer) *agonesv1.GameServer {
				gs.ObjectMeta.ResourceVersion = "6"
				gs.ObjectMeta.DeletionTimestamp = &now
				return gs
			},
			expected: func(_ *agonesv1.GameServer) *agonesv1.GameServer { return nil },
		},
		// the informer's next event replaces it with the newer version.
		"informer is behind at the same generation": {
			current: func(gs *agonesv1.GameServer) *agonesv1.GameServer {
				gs.ObjectMeta.ResourceVersion = "4"
				return gs
			},
			expected: func(gs *agonesv1.GameServer) *agonesv1.GameServer {
				gs.ObjectMeta.ResourceVersion = "4"
				return gs
			},
		},
		"informer is behind at an older generation": {
			current: func(gs *agonesv1.GameServer) *agonesv1.GameServer {
				gs.ObjectMeta.ResourceVersion = "4"
				gs.ObjectMeta.Generation = 1
				return gs
			},
			expected: func(gs *agonesv1.GameServer) *agonesv1.GameServer {
				gs.ObjectMeta.ResourceVersion = "4"
				gs.ObjectMeta.Generation = 1
				return gs
			},
		},
	}

	for k, v := range fixtures {
		t.Run(k, func(t *testing.T) {
			cache, m := newFakeAllocationCache()
			if current := v.current(original.DeepCopy()); current != nil {
				require.NoError(t, m.AgonesInformerFactory.Agones().V1().GameServers().Informer().GetIndexer().Add(current))
			}

			cache.RestoreGameServer(original.DeepCopy())

			cached, ok := cache.cache.Load(defaultNs + "/gs1")
			expected := v.expected(original.DeepCopy())
			if expected == nil {
				assert.False(t, ok)
				return
			}
			require.True(t, ok)
			assert.Equal(t, expected, cached)
		})
	}
}

func newFakeAllocationCache() (*AllocationCache, agtesting.Mocks) {
	m := agtesting.NewMocks()
	cache := NewAllocationCache(m.AgonesInformerFactory.Agones().V1().GameServers(), gameservers.NewPerNodeCounter(m.KubeInformerFactory, m.AgonesInformerFactory), healthcheck.NewHandler())
	return cache, m
}

// newFakeAllocationCacheWithGameServers returns a synced cache that holds the given GameServers
func newFakeAllocationCacheWithGameServers(t *testing.T, gsList []agonesv1.GameServer) *AllocationCache {
	cache, m := newFakeAllocationCache()
	m.AgonesClient.AddReactor("list", "gameservers", func(_ k8stesting.Action) (bool, k8sruntime.Object, error) {
		return true, &agonesv1.GameServerList{Items: gsList}, nil
	})
	ctx, cancel := agtesting.StartInformers(m, cache.gameServerSynced)
	t.Cleanup(cancel)
	require.NoError(t, cache.syncCache())
	require.NoError(t, cache.counter.Run(ctx, 0))
	return cache
}

func allocationWithPriorities(priorities ...agonesv1.Priority) *allocationv1.GameServerAllocation {
	return &allocationv1.GameServerAllocation{Spec: allocationv1.GameServerAllocationSpec{Priorities: priorities}}
}

func gameServerNames(list []*agonesv1.GameServer) []string {
	names := make([]string, 0, len(list))
	for _, gs := range list {
		names = append(names, gs.ObjectMeta.Name)
	}
	return names
}
