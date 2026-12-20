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
	"math/rand"

	"agones.dev/agones/pkg/apis"
	agonesv1 "agones.dev/agones/pkg/apis/agones/v1"
	allocationv1 "agones.dev/agones/pkg/apis/allocation/v1"
)

// findGameServerForAllocation finds an optimal gameserver, given the
// set of preferred and required selectors on the GameServerAllocation. This also returns the index
// that the gameserver was found at in `list`, in case you want to remove it from the list
// Packed: will search list from start to finish
// Distributed: will search in a random order through the list
// It is assumed that all gameservers passed in, are Ready and not being deleted, and are sorted in Packed priority order
func findGameServerForAllocation(gsa *allocationv1.GameServerAllocation, list []*agonesv1.GameServer) (*agonesv1.GameServer, int, error) {
	randomOrder := false
	switch gsa.Spec.Scheduling {
	case apis.Packed:
	case apis.Distributed:
		// When Priorities are set we do not do randomized looping -- instead choose the game
		// server based on the list of Priorities. (The order in which the game servers were sorted
		// in ListSortedGameServersPriorities.)
		randomOrder = len(gsa.Spec.Priorities) == 0
	default:
		return nil, -1, errs.Errorf("scheduling strategy of '%s' is not supported", gsa.Spec.Scheduling)
	}

	if len(list) == 0 || len(gsa.Spec.Selectors) == 0 {
		return nil, 0, ErrNoGameServer
	}

	matchers := make([]func(*agonesv1.GameServer) bool, len(gsa.Spec.Selectors))
	for j := range gsa.Spec.Selectors {
		matchers[j] = gsa.Spec.Selectors[j].Matcher()
	}

	var bestGS *agonesv1.GameServer
	bestIdx := 0
	bestSel := len(matchers)

	check := func(i int, gs *agonesv1.GameServer) bool {
		// only search the same namespace
		if gs.ObjectMeta.Namespace != gsa.ObjectMeta.Namespace {
			return false
		}

		for j := range bestSel {
			if matchers[j](gs) {
				bestGS = gs
				bestIdx = i
				bestSel = j
				return j == 0
			}
		}
		return false
	}

	if randomOrder {
		l := len(list)
		first := rand.Intn(l) //nolint:gosec
		if !check(first, list[first]) && l > 1 {
			// shuffle an index slice rather than mutating list
			indices := make([]int, l)
			for i := range l {
				indices[i] = i
			}
			indices[0], indices[first] = indices[first], indices[0]
			for step := 1; step < l; step++ {
				r := step + rand.Intn(l-step) //nolint:gosec
				indices[step], indices[r] = indices[r], indices[step]
				idx := indices[step]
				if check(idx, list[idx]) {
					break
				}
			}
		}
	} else {
		for i, gs := range list {
			if check(i, gs) {
				break
			}
		}
	}

	if bestGS != nil {
		return bestGS, bestIdx, nil
	}

	return nil, 0, ErrNoGameServer
}
