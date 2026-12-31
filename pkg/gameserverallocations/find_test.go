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
	"testing"

	"agones.dev/agones/pkg/apis"
	agonesv1 "agones.dev/agones/pkg/apis/agones/v1"
	allocationv1 "agones.dev/agones/pkg/apis/allocation/v1"
	agtesting "agones.dev/agones/pkg/testing"
	"agones.dev/agones/pkg/util/runtime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"
)

func TestFindGameServerForAllocationPacked(t *testing.T) {
	t.Parallel()

	oneLabel := map[string]string{"role": "gameserver"}
	twoLabels := map[string]string{"role": "gameserver", "preferred": "true"}

	gsa := &allocationv1.GameServerAllocation{
		ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
		Spec: allocationv1.GameServerAllocationSpec{
			Selectors: []allocationv1.GameServerSelector{{LabelSelector: metav1.LabelSelector{
				MatchLabels: oneLabel,
			}}},
			Scheduling: apis.Packed,
		},
	}

	n := metav1.Now()
	twoLabelsGsa := gsa.DeepCopy()
	twoLabelsGsa.Spec.Selectors = append(
		[]allocationv1.GameServerSelector{{LabelSelector: metav1.LabelSelector{
			MatchLabels: map[string]string{"preferred": "true"},
		}}}, twoLabelsGsa.Spec.Selectors...)

	fixtures := map[string]struct {
		list     []agonesv1.GameServer
		test     func(*testing.T, []*agonesv1.GameServer)
		features string
		gsa      *allocationv1.GameServerAllocation
	}{
		"empty selector": {
			list: []agonesv1.GameServer{{ObjectMeta: metav1.ObjectMeta{Name: "gs1", Namespace: defaultNs, Labels: oneLabel}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady}}},
			test: func(t *testing.T, list []*agonesv1.GameServer) {
				require.Len(t, list, 1)

				emptyGSA := &allocationv1.GameServerAllocation{
					ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
					Spec: allocationv1.GameServerAllocationSpec{
						Scheduling: apis.Packed,
					},
				}
				emptyGSA.ApplyDefaults()
				emptyGSA.Converter()
				allErrs := emptyGSA.Validate()
				require.Empty(t, allErrs)
				require.Len(t, emptyGSA.Spec.Selectors, 1)

				gs, index, err := findGameServerForAllocation(emptyGSA, list)
				assert.NotNil(t, gs)
				assert.Equal(t, 0, index)
				assert.NoError(t, err)
			},
		},
		"one label with player state (StateAllocationFilter)": {
			list: []agonesv1.GameServer{
				{ObjectMeta: metav1.ObjectMeta{Name: "gs6", Namespace: defaultNs, Labels: oneLabel, DeletionTimestamp: &n}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs1", Namespace: defaultNs, Labels: oneLabel}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs2", Namespace: defaultNs, Labels: oneLabel}, Status: agonesv1.GameServerStatus{NodeName: "node2", State: agonesv1.GameServerStateReady}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs3", Namespace: defaultNs, Labels: oneLabel}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateAllocated}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs4", Namespace: defaultNs, Labels: oneLabel}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateAllocated}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs5", Namespace: defaultNs, Labels: oneLabel}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateError}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs6", Namespace: "does-not-apply", Labels: oneLabel}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady}},
			},
			test: func(t *testing.T, list []*agonesv1.GameServer) {
				require.Len(t, list, 5)
				require.Equal(t, agonesv1.GameServerStateReady, *gsa.Spec.Selectors[0].GameServerState)

				gs, index, err := findGameServerForAllocation(gsa, list)
				require.NoError(t, err)
				require.NotNil(t, gs)
				assert.Equal(t, "node1", gs.Status.NodeName)
				assert.Equal(t, "gs1", gs.ObjectMeta.Name)
				assert.Equal(t, gs, list[index])
				assert.Equal(t, agonesv1.GameServerStateReady, gs.Status.State)

				// remove the allocated game server
				list = append(list[:index], list[index+1:]...)
				assert.Len(t, list, 4)

				gs, index, err = findGameServerForAllocation(gsa, list)
				require.NoError(t, err)
				require.NotNil(t, gs)

				assert.Equal(t, "node2", gs.Status.NodeName)
				assert.Equal(t, "gs2", gs.ObjectMeta.Name)
				assert.Equal(t, gs, list[index])
				assert.Equal(t, agonesv1.GameServerStateReady, gs.Status.State)

				// now try an allocated state
				gsa := gsa.DeepCopy()
				allocated := agonesv1.GameServerStateAllocated
				gsa.Spec.Selectors[0].GameServerState = &allocated

				gs, index, err = findGameServerForAllocation(gsa, list)
				require.NoError(t, err)
				require.NotNil(t, gs)
				assert.Equal(t, "node1", gs.Status.NodeName)
				// either is valid
				assert.Contains(t, []string{"gs3", "gs4"}, gs.ObjectMeta.Name)
				assert.Equal(t, gs, list[index])
				assert.Equal(t, allocated, gs.Status.State)

				// finally, we have nothing left
				list = nil
				gs, _, err = findGameServerForAllocation(gsa, list)
				require.Error(t, err)
				assert.Equal(t, ErrNoGameServer, err)
				assert.Nil(t, gs)
			},
		},
		"preferred": {
			list: []agonesv1.GameServer{
				{ObjectMeta: metav1.ObjectMeta{Name: "gs1", Namespace: defaultNs, Labels: twoLabels}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs2", Namespace: defaultNs, Labels: oneLabel}, Status: agonesv1.GameServerStatus{NodeName: "node2", State: agonesv1.GameServerStateReady}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs3", Namespace: defaultNs, Labels: oneLabel}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs4", Namespace: defaultNs, Labels: twoLabels}, Status: agonesv1.GameServerStatus{NodeName: "node2", State: agonesv1.GameServerStateReady}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs5", Namespace: defaultNs, Labels: oneLabel}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs6", Namespace: defaultNs, Labels: oneLabel}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady}},
			},
			test: func(t *testing.T, list []*agonesv1.GameServer) {
				assert.Len(t, list, 6)

				gs, index, err := findGameServerForAllocation(twoLabelsGsa, list)
				require.NoError(t, err)
				assert.Equal(t, "node1", gs.Status.NodeName)
				assert.Equal(t, "gs1", gs.ObjectMeta.Name)
				assert.Equal(t, gs, list[index])
				assert.Equal(t, agonesv1.GameServerStateReady, gs.Status.State)

				list = append(list[:index], list[index+1:]...)
				gs, index, err = findGameServerForAllocation(twoLabelsGsa, list)
				require.NoError(t, err)
				assert.Equal(t, "node2", gs.Status.NodeName)
				assert.Equal(t, "gs4", gs.ObjectMeta.Name)
				assert.Equal(t, gs, list[index])
				assert.Equal(t, agonesv1.GameServerStateReady, gs.Status.State)

				list = append(list[:index], list[index+1:]...)
				gs, index, err = findGameServerForAllocation(twoLabelsGsa, list)
				require.NoError(t, err)
				assert.Equal(t, "node1", gs.Status.NodeName)
				assert.Contains(t, []string{"gs3", "gs5", "gs6"}, gs.ObjectMeta.Name)
				assert.Equal(t, gs, list[index])
				assert.Equal(t, agonesv1.GameServerStateReady, gs.Status.State)
			},
		},
		"allocation trap": {
			list: []agonesv1.GameServer{
				{ObjectMeta: metav1.ObjectMeta{Name: "gs1", Labels: oneLabel, Namespace: defaultNs}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateAllocated}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs2", Labels: oneLabel, Namespace: defaultNs}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateAllocated}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs3", Labels: oneLabel, Namespace: defaultNs}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateAllocated}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs4", Labels: oneLabel, Namespace: defaultNs}, Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateAllocated}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs5", Labels: oneLabel, Namespace: defaultNs}, Status: agonesv1.GameServerStatus{NodeName: "node2", State: agonesv1.GameServerStateReady}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs6", Labels: oneLabel, Namespace: defaultNs}, Status: agonesv1.GameServerStatus{NodeName: "node2", State: agonesv1.GameServerStateReady}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs7", Labels: oneLabel, Namespace: defaultNs}, Status: agonesv1.GameServerStatus{NodeName: "node2", State: agonesv1.GameServerStateReady}},
				{ObjectMeta: metav1.ObjectMeta{Name: "gs8", Labels: oneLabel, Namespace: defaultNs}, Status: agonesv1.GameServerStatus{NodeName: "node2", State: agonesv1.GameServerStateReady}},
			},
			test: func(t *testing.T, list []*agonesv1.GameServer) {
				assert.Len(t, list, 8)

				gs, index, err := findGameServerForAllocation(gsa, list)
				require.NoError(t, err)
				assert.Equal(t, "node2", gs.Status.NodeName)
				assert.Equal(t, gs, list[index])
				assert.Equal(t, agonesv1.GameServerStateReady, gs.Status.State)
			},
		},
	}

	for k, v := range fixtures {
		t.Run(k, func(t *testing.T) {
			runtime.FeatureTestMutex.Lock()
			defer runtime.FeatureTestMutex.Unlock()
			// we always set the feature flag in all these tests, so always process it.
			require.NoError(t, runtime.ParseFeatures(v.features))

			gsa.ApplyDefaults()
			allErrs := gsa.Validate()
			require.Empty(t, allErrs)

			twoLabelsGsa.ApplyDefaults()
			allErrs = twoLabelsGsa.Validate()
			require.Empty(t, allErrs)

			controller, m := newFakeController()
			c := controller.allocator.allocationCache

			m.AgonesClient.AddReactor("list", "gameservers", func(_ k8stesting.Action) (bool, k8sruntime.Object, error) {
				return true, &agonesv1.GameServerList{Items: v.list}, nil
			})

			ctx, cancel := agtesting.StartInformers(m, c.gameServerSynced)
			defer cancel()

			// This call initializes the cache
			err := c.syncCache()
			require.NoError(t, err)

			err = c.counter.Run(ctx, 0)
			require.NoError(t, err)

			list := c.ListSortedGameServers(v.gsa)
			v.test(t, list)
		})
	}
}

func TestFindGameServerForAllocationDistributed(t *testing.T) {
	t.Parallel()

	controller, m := newFakeController()
	c := controller.allocator.allocationCache
	labels := map[string]string{"role": "gameserver"}

	gsa := &allocationv1.GameServerAllocation{
		ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
		Spec: allocationv1.GameServerAllocationSpec{
			Selectors: []allocationv1.GameServerSelector{{LabelSelector: metav1.LabelSelector{
				MatchLabels: labels,
			}}},
			Scheduling: apis.Distributed,
		},
	}
	gsa.ApplyDefaults()
	allErrs := gsa.Validate()
	require.Empty(t, allErrs)

	gsList := []agonesv1.GameServer{
		{ObjectMeta: metav1.ObjectMeta{Name: "gs1", Namespace: defaultNs, Labels: labels},
			Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady}},
		{ObjectMeta: metav1.ObjectMeta{Name: "gs2", Namespace: defaultNs, Labels: labels},
			Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady}},
		{ObjectMeta: metav1.ObjectMeta{Name: "gs3", Namespace: defaultNs, Labels: labels},
			Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateReady}},
		{ObjectMeta: metav1.ObjectMeta{Name: "gs4", Namespace: defaultNs, Labels: labels},
			Status: agonesv1.GameServerStatus{NodeName: "node1", State: agonesv1.GameServerStateError}},
		{ObjectMeta: metav1.ObjectMeta{Name: "gs5", Namespace: defaultNs, Labels: labels},
			Status: agonesv1.GameServerStatus{NodeName: "node2", State: agonesv1.GameServerStateReady}},
		{ObjectMeta: metav1.ObjectMeta{Name: "gs6", Namespace: defaultNs, Labels: labels},
			Status: agonesv1.GameServerStatus{NodeName: "node2", State: agonesv1.GameServerStateReady}},
		{ObjectMeta: metav1.ObjectMeta{Name: "gs7", Namespace: defaultNs, Labels: labels},
			Status: agonesv1.GameServerStatus{NodeName: "node3", State: agonesv1.GameServerStateReady}},
	}

	m.AgonesClient.AddReactor("list", "gameservers", func(_ k8stesting.Action) (bool, k8sruntime.Object, error) {
		return true, &agonesv1.GameServerList{Items: gsList}, nil
	})

	ctx, cancel := agtesting.StartInformers(m, c.gameServerSynced)
	defer cancel()

	// This call initializes the cache
	err := c.syncCache()
	require.NoError(t, err)

	err = c.counter.Run(ctx, 0)
	require.NoError(t, err)

	list := c.ListSortedGameServers(gsa)
	assert.Len(t, list, 6)

	gs, index, err := findGameServerForAllocation(gsa, list)
	require.NoError(t, err)
	assert.Equal(t, gs, list[index])
	assert.Equal(t, agonesv1.GameServerStateReady, gs.Status.State)

	past := gs
	// we should get a different result in 10 tries, so we can see we get some randomness.
	for range 10 {
		gs, index, err = findGameServerForAllocation(gsa, list)
		require.NoError(t, err)
		assert.Equal(t, gs, list[index])
		assert.Equal(t, agonesv1.GameServerStateReady, gs.Status.State)

		if gs.ObjectMeta.Name != past.ObjectMeta.Name {
			return
		}
	}

	assert.FailNow(t, "We should get a different gameserver by now")
}

func TestFindGameServerForAllocationSelectorPriority(t *testing.T) {
	t.Parallel()

	ready := agonesv1.GameServerStateReady
	newGS := func(name, tier string, state agonesv1.GameServerState) *agonesv1.GameServer {
		return &agonesv1.GameServer{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: defaultNs,
				Labels:    map[string]string{"tier": tier},
			},
			Status: agonesv1.GameServerStatus{
				NodeName: "node1",
				State:    state,
			},
		}
	}

	threeSelectors := []allocationv1.GameServerSelector{
		{LabelSelector: metav1.LabelSelector{MatchLabels: map[string]string{"tier": "gold"}}, GameServerState: &ready},
		{LabelSelector: metav1.LabelSelector{MatchLabels: map[string]string{"tier": "silver"}}, GameServerState: &ready},
		{LabelSelector: metav1.LabelSelector{MatchLabels: map[string]string{"tier": "bronze"}}, GameServerState: &ready},
	}

	t.Run("packed", func(t *testing.T) {
		t.Parallel()

		gsa := &allocationv1.GameServerAllocation{
			ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
			Spec: allocationv1.GameServerAllocationSpec{
				Scheduling: apis.Packed,
				Selectors:  threeSelectors,
			},
		}

		list := []*agonesv1.GameServer{
			newGS("gs-bronze", "bronze", agonesv1.GameServerStateReady),
			newGS("gs-silver-1", "silver", agonesv1.GameServerStateReady),
			newGS("gs-silver-2", "silver", agonesv1.GameServerStateReady),
			newGS("gs-gold-alloc", "gold", agonesv1.GameServerStateAllocated),
			newGS("gs-gold-ready", "gold", agonesv1.GameServerStateReady),
		}

		gs, idx, err := findGameServerForAllocation(gsa, list)
		require.NoError(t, err)
		assert.Equal(t, "gs-gold-ready", gs.ObjectMeta.Name)
		assert.Equal(t, 4, idx)

		gs, idx, err = findGameServerForAllocation(gsa, list[:4])
		require.NoError(t, err)
		assert.Equal(t, "gs-silver-1", gs.ObjectMeta.Name)
		assert.Equal(t, 1, idx)
	})

	t.Run("distributed", func(t *testing.T) {
		t.Parallel()

		gsa := &allocationv1.GameServerAllocation{
			ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
			Spec: allocationv1.GameServerAllocationSpec{
				Scheduling: apis.Distributed,
				Selectors:  threeSelectors,
			},
		}

		list := []*agonesv1.GameServer{
			newGS("gs-bronze-1", "bronze", agonesv1.GameServerStateReady),
			newGS("gs-bronze-2", "bronze", agonesv1.GameServerStateReady),
			newGS("gs-silver-1", "silver", agonesv1.GameServerStateReady),
			newGS("gs-gold-1", "gold", agonesv1.GameServerStateReady),
		}

		for range 20 {
			gs, idx, err := findGameServerForAllocation(gsa, list)
			require.NoError(t, err)
			assert.Equal(t, "gs-gold-1", gs.ObjectMeta.Name)
			assert.Equal(t, list[idx], gs)
		}

		for range 20 {
			gs, idx, err := findGameServerForAllocation(gsa, list[:3])
			require.NoError(t, err)
			assert.Equal(t, "gs-silver-1", gs.ObjectMeta.Name)
			assert.Equal(t, list[idx], gs)
		}
	})

	t.Run("distributed single element", func(t *testing.T) {
		t.Parallel()

		gsa := &allocationv1.GameServerAllocation{
			ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
			Spec: allocationv1.GameServerAllocationSpec{
				Scheduling: apis.Distributed,
				Selectors:  threeSelectors,
			},
		}

		gs, idx, err := findGameServerForAllocation(gsa, []*agonesv1.GameServer{
			newGS("gs-bronze", "bronze", agonesv1.GameServerStateReady),
		})
		require.NoError(t, err)
		assert.Equal(t, "gs-bronze", gs.ObjectMeta.Name)
		assert.Equal(t, 0, idx)

		gs, idx, err = findGameServerForAllocation(gsa, []*agonesv1.GameServer{
			newGS("gs-other", "copper", agonesv1.GameServerStateReady),
		})
		require.ErrorIs(t, err, ErrNoGameServer)
		assert.Nil(t, gs)
		assert.Equal(t, 0, idx)
	})

	t.Run("empty selectors and invalid scheduling", func(t *testing.T) {
		t.Parallel()

		gsaNoSel := &allocationv1.GameServerAllocation{
			ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
			Spec:       allocationv1.GameServerAllocationSpec{Scheduling: apis.Packed},
		}
		gs, idx, err := findGameServerForAllocation(gsaNoSel, []*agonesv1.GameServer{
			newGS("gs-1", "gold", agonesv1.GameServerStateReady),
		})
		require.ErrorIs(t, err, ErrNoGameServer)
		assert.Nil(t, gs)
		assert.Equal(t, 0, idx)

		gsaInvalid := &allocationv1.GameServerAllocation{
			ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
			Spec:       allocationv1.GameServerAllocationSpec{Scheduling: apis.SchedulingStrategy("Invalid")},
		}
		gs, idx, err = findGameServerForAllocation(gsaInvalid, nil)
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrNoGameServer)
		assert.Nil(t, gs)
		assert.Equal(t, -1, idx)
	})
}

func BenchmarkFindGameServerForAllocation(b *testing.B) {
	const total = 1000
	ready := agonesv1.GameServerStateReady

	makeList := func(allocatedCount int) []*agonesv1.GameServer {
		list := make([]*agonesv1.GameServer, total)
		for i := range total {
			state := agonesv1.GameServerStateReady
			if i < allocatedCount {
				state = agonesv1.GameServerStateAllocated
			}
			list[i] = &agonesv1.GameServer{
				ObjectMeta: metav1.ObjectMeta{
					Name:      fmt.Sprintf("gs-%d", i),
					Namespace: defaultNs,
					Labels: map[string]string{
						"agones.dev/fleet": "fleet-a",
						"region":           "us-west",
						"mode":             "ranked",
					},
				},
				Status: agonesv1.GameServerStatus{
					NodeName: fmt.Sprintf("node-%d", i/50),
					State:    state,
				},
			}
		}
		return list
	}

	twoSel := []allocationv1.GameServerSelector{
		{
			LabelSelector: metav1.LabelSelector{
				MatchLabels: map[string]string{"agones.dev/fleet": "fleet-a", "region": "us-west", "preferred": "true"},
			},
			GameServerState: &ready,
		},
		{
			LabelSelector: metav1.LabelSelector{
				MatchLabels: map[string]string{"agones.dev/fleet": "fleet-a", "region": "us-west"},
			},
			GameServerState: &ready,
		},
	}

	b.Run("Packed_Ready1000_1Sel", func(b *testing.B) {
		list := makeList(0)
		gsa := &allocationv1.GameServerAllocation{
			ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
			Spec: allocationv1.GameServerAllocationSpec{
				Scheduling: apis.Packed,
				Selectors:  twoSel[1:],
			},
		}
		b.ReportAllocs()
		for b.Loop() {
			_, _, _ = findGameServerForAllocation(gsa, list)
		}
	})

	b.Run("Packed_Util90_2Sel_Hit", func(b *testing.B) {
		list := makeList(900)
		list[900].ObjectMeta.Labels["preferred"] = "true"
		gsa := &allocationv1.GameServerAllocation{
			ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
			Spec: allocationv1.GameServerAllocationSpec{
				Scheduling: apis.Packed,
				Selectors:  twoSel,
			},
		}
		b.ReportAllocs()
		for b.Loop() {
			_, _, _ = findGameServerForAllocation(gsa, list)
		}
	})

	b.Run("Packed_Util90_2Sel_Fallback", func(b *testing.B) {
		list := makeList(900)
		gsa := &allocationv1.GameServerAllocation{
			ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
			Spec: allocationv1.GameServerAllocationSpec{
				Scheduling: apis.Packed,
				Selectors:  twoSel,
			},
		}
		b.ReportAllocs()
		for b.Loop() {
			_, _, _ = findGameServerForAllocation(gsa, list)
		}
	})

	b.Run("Distributed_Ready1000_1Sel", func(b *testing.B) {
		list := makeList(0)
		gsa := &allocationv1.GameServerAllocation{
			ObjectMeta: metav1.ObjectMeta{Namespace: defaultNs},
			Spec: allocationv1.GameServerAllocationSpec{
				Scheduling: apis.Distributed,
				Selectors:  twoSel[1:],
			},
		}
		b.ReportAllocs()
		for b.Loop() {
			_, _, _ = findGameServerForAllocation(gsa, list)
		}
	})
}
